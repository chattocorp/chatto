package core

import (
	"errors"
	"slices"
	"sort"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// RBACProjection derives deployment-wide roles, role assignments, and
// explicit permission decisions from durable evt.rbac.> events.
type RBACProjection struct {
	events.MemoryProjection
	roles map[string]*readmodel.Role
	// assignments holds one row for each user and role. The owner is the identity
	// issuer of the auth provider whose group_roles mapping created the
	// assignment, or empty for an admin or configuration assignment. Only the
	// owning provider revokes an assignment (FDR-050).
	assignments       rbacAssignments
	scopedAssignments scopedRoleAssignments
	// Set only in isolated replay tests until all serving paths enforce scope.
	acceptScoped bool
	decisions    map[rbacDecisionKey]DecisionKind
	replayGuard  projectionReplayGuard
}

type rbacAssignmentKey struct {
	userID   string
	roleName string
}

type rbacAssignment struct {
	rbacAssignmentKey
	ownerIssuer string // Empty for an admin or configuration assignment.
}

type rbacAssignments struct {
	*table.Table[rbacAssignmentKey, rbacAssignment]
	byUser *table.Index[string, rbacAssignment]
	byRole *table.Index[string, rbacAssignment]
}

func newRBACAssignments() rbacAssignments {
	rows := table.New(func(a rbacAssignment) rbacAssignmentKey { return a.rbacAssignmentKey })
	return rbacAssignments{
		Table:  rows,
		byUser: table.NewIndex(rows, func(a rbacAssignment) (string, bool) { return a.userID, true }),
		byRole: table.NewIndex(rows, func(a rbacAssignment) (string, bool) { return a.roleName, true }),
	}
}

type rbacDecisionKey struct {
	scope       PermissionScope
	scopeID     string
	subjectKind evtv1.RbacPermissionSubjectKind
	subject     string
	permission  Permission
}

// ScopedRolePermissionDecision is one explicit permission decision carried by
// a role. It is used to keep delegated role assignment within the caller's own
// authority without treating display order as an authorization rank.
type ScopedRolePermissionDecision struct {
	Scope      PermissionScope
	ScopeID    string
	Permission Permission
	Decision   DecisionKind
}

func NewRBACProjection() *RBACProjection {
	return &RBACProjection{
		roles:             make(map[string]*readmodel.Role),
		assignments:       newRBACAssignments(),
		scopedAssignments: newScopedRoleAssignments(),
		decisions:         make(map[rbacDecisionKey]DecisionKind),
		replayGuard:       newProjectionReplayGuard(),
	}
}

func (p *RBACProjection) Subjects() []string {
	return []string{
		evtstream.RBACSubjectFilter(),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.AggregateEventTypeFilter(evtstream.AggregateGroup, evtstream.EventRoomGroupDeleted),
	}
}

// ErrScopedRolesUnsupported means the local assignment rollout is incomplete.
var ErrScopedRolesUnsupported = errors.New("scoped role assignments require a server with scoped authorization")

func (p *RBACProjection) validateScopedAssignment(a *evtv1.RbacScopedRoleAssignment) error {
	if err := evtstream.ValidateScopedRoleAssignment(a); err != nil {
		return err
	}
	if !p.acceptScoped {
		return ErrScopedRolesUnsupported
	}
	return nil
}

// Prepare checks the record before the content view commits any component.
func (p *RBACProjection) Prepare(event *evtv1.Event, seq uint64) (events.PreparedMutation, error) {
	if a, scoped := evtstream.ScopedRoleAssignment(event); scoped {
		if err := p.validateScopedAssignment(a); err != nil {
			return nil, err
		}
	}
	return events.PreparedMutationFunc(func() { p.apply(event, seq) }), nil
}

func (p *RBACProjection) Apply(event *evtv1.Event, seq uint64) error {
	change, err := p.Prepare(event, seq)
	if err != nil {
		return err
	}
	change.Commit()
	return nil
}

func (p *RBACProjection) apply(event *evtv1.Event, seq uint64) {
	if event == nil {
		return
	}
	p.Lock()
	defer p.Unlock()
	if p.replayGuard.seenOrMark(event, seq) {
		return
	}

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RbacScopedRoleAssigned:
		p.scopedAssignments.Insert(scopedRoleFromProto(e.RbacScopedRoleAssigned.GetAssignment()))
	case *evtv1.Event_RbacScopedRoleRevoked:
		p.scopedAssignments.Delete(scopedRoleFromProto(e.RbacScopedRoleRevoked.GetAssignment()))
	case *evtv1.Event_RoomDeleted:
		p.scopedAssignments.byResource.DeleteAll(RoleAssignmentTarget{RoomID: e.RoomDeleted.GetRoomId()})
	case *evtv1.Event_RoomGroupDeleted:
		// Deletion requires an empty group. Moved rooms keep their assignments.
		p.scopedAssignments.byResource.DeleteAll(RoleAssignmentTarget{GroupID: e.RoomGroupDeleted.GetGroupId()})
	case *evtv1.Event_UserAccountDeleted:
		p.scopedAssignments.byUser.DeleteAll(e.UserAccountDeleted.GetUserId())
	case *evtv1.Event_RbacRoleCreated:
		p.applyRoleUpsert(rbacRoleFromCreated(e.RbacRoleCreated))
	case *evtv1.Event_RbacRoleDisplayNameChanged:
		p.applyRoleDisplayNameChanged(e.RbacRoleDisplayNameChanged.GetRoleName(), e.RbacRoleDisplayNameChanged.GetDisplayName())
	case *evtv1.Event_RbacRoleDescriptionChanged:
		p.applyRoleDescriptionChanged(e.RbacRoleDescriptionChanged.GetRoleName(), e.RbacRoleDescriptionChanged.GetDescription())
	case *evtv1.Event_RbacRoleProtectionChanged:
		change := e.RbacRoleProtectionChanged
		if role := p.roles[change.GetRoleName()]; role != nil && role.Name != RoleOwner && role.Name != RoleEveryone {
			updated := role.Clone()
			updated.RequiresShieldMode = change.GetRequiresShieldMode()
			p.roles[role.Name] = updated
		}
	case *evtv1.Event_RbacRolePingableChanged:
		p.applyRolePingableChanged(e.RbacRolePingableChanged.GetRoleName(), e.RbacRolePingableChanged.GetPingable())
	case *evtv1.Event_RbacRoleDeleted:
		p.applyRoleDeleted(e.RbacRoleDeleted.GetRoleName())
	case *evtv1.Event_RbacRolesReordered:
		p.applyRolesReordered(e.RbacRolesReordered.GetRoleNames())
	case *evtv1.Event_RbacRoleAssigned:
		p.applyRoleAssigned(e.RbacRoleAssigned.GetUserId(), e.RbacRoleAssigned.GetRoleName(), e.RbacRoleAssigned.GetReason().GetProviderGroups().GetIssuer())
	case *evtv1.Event_RbacRoleRevoked:
		p.applyRoleRevoked(e.RbacRoleRevoked.GetUserId(), e.RbacRoleRevoked.GetRoleName())
	case *evtv1.Event_RbacPermissionGranted:
		p.applyPermissionDecision(
			e.RbacPermissionGranted.GetScope(),
			e.RbacPermissionGranted.GetSubject(),
			e.RbacPermissionGranted.GetPermission(),
			DecisionAllow,
			e.RbacPermissionGranted,
		)
	case *evtv1.Event_RbacPermissionDenied:
		p.applyPermissionDecision(
			e.RbacPermissionDenied.GetScope(),
			e.RbacPermissionDenied.GetSubject(),
			e.RbacPermissionDenied.GetPermission(),
			DecisionDeny,
			e.RbacPermissionDenied,
		)
	case *evtv1.Event_RbacPermissionCleared:
		p.applyPermissionCleared(
			e.RbacPermissionCleared.GetScope(),
			e.RbacPermissionCleared.GetSubject(),
			e.RbacPermissionCleared.GetPermission(),
			e.RbacPermissionCleared,
		)
	}
}

func (p *RBACProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func rbacRoleFromCreated(event *evtv1.RbacRoleCreatedEvent) *readmodel.Role {
	if event == nil {
		return nil
	}
	// Built-in roles predate the stored setting. Replay their creation with
	// the built-in defaults, then apply any later protection changes.
	protected := event.RequiresShieldMode
	switch event.RoleName {
	case RoleOwner, RoleAdmin, RoleModerator:
		protected = true
	case RoleEveryone:
		protected = false
	}
	return &readmodel.Role{
		Name:               event.GetRoleName(),
		DisplayName:        event.GetDisplayName(),
		Description:        event.GetDescription(),
		Position:           event.GetRank(),
		Pingable:           event.GetPingable(),
		RequiresShieldMode: protected,
	}
}

func (p *RBACProjection) applyRoleUpsert(role *readmodel.Role) {
	if role == nil || role.GetName() == "" {
		return
	}
	p.roles[role.GetName()] = role.Clone()
}

func (p *RBACProjection) applyRoleDisplayNameChanged(roleName, displayName string) {
	if roleName == "" {
		return
	}
	role := p.roles[roleName]
	if role == nil {
		return
	}
	updated := role.Clone()
	updated.DisplayName = displayName
	p.roles[roleName] = updated
}

func (p *RBACProjection) applyRoleDescriptionChanged(roleName, description string) {
	if roleName == "" {
		return
	}
	role := p.roles[roleName]
	if role == nil {
		return
	}
	updated := role.Clone()
	updated.Description = description
	p.roles[roleName] = updated
}

func (p *RBACProjection) applyRolePingableChanged(roleName string, pingable bool) {
	if roleName == "" {
		return
	}
	role := p.roles[roleName]
	if role == nil {
		return
	}
	updated := role.Clone()
	updated.Pingable = pingable
	p.roles[roleName] = updated
}

func (p *RBACProjection) applyRolesReordered(roleNames []string) {
	position := PositionCustomFirst
	for _, roleName := range roleNames {
		role := p.roles[roleName]
		if role == nil || IsSystemRole(roleName) {
			continue
		}
		for isSystemPosition(position) {
			position++
		}
		updated := role.Clone()
		updated.Position = position
		p.roles[roleName] = updated
		position++
	}
}

func (p *RBACProjection) applyRoleDeleted(roleName string) {
	if roleName == "" {
		return
	}
	delete(p.roles, roleName)
	p.assignments.byRole.DeleteAll(roleName)
	p.scopedAssignments.byRole.DeleteAll(roleName)
	for key := range p.decisions {
		if key.subjectKind == evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE && key.subject == roleName {
			delete(p.decisions, key)
		}
	}
}

// applyRoleAssigned records an assignment and its owner. A repeated
// assignment keeps the owner of the assignment that already exists.
func (p *RBACProjection) applyRoleAssigned(userID, roleName, ownerIssuer string) {
	if userID == "" || roleName == "" {
		return
	}
	p.assignments.Insert(rbacAssignment{rbacAssignmentKey{userID, roleName}, ownerIssuer})
}

func (p *RBACProjection) applyRoleRevoked(userID, roleName string) {
	p.assignments.Delete(rbacAssignmentKey{userID, roleName})
}

func (p *RBACProjection) applyPermissionDecision(scope *evtv1.RbacPermissionScope, subject *evtv1.RbacPermissionSubject, permission string, decision DecisionKind, legacy proto.Message) {
	key, ok := rbacDecisionKeyFromFields(scope, subject, permission)
	if !ok {
		key, ok = legacyRBACDecisionKeyFromUnknown(legacy, permission)
	}
	if !ok {
		return
	}
	p.decisions[key] = decision
}

func (p *RBACProjection) applyPermissionCleared(scope *evtv1.RbacPermissionScope, subject *evtv1.RbacPermissionSubject, permission string, legacy proto.Message) {
	key, ok := rbacDecisionKeyFromFields(scope, subject, permission)
	if !ok {
		key, ok = legacyRBACDecisionKeyFromUnknown(legacy, permission)
	}
	if !ok {
		return
	}
	delete(p.decisions, key)
}

func rbacDecisionKeyFromFields(scope *evtv1.RbacPermissionScope, subject *evtv1.RbacPermissionSubject, permission string) (rbacDecisionKey, bool) {
	if scope == nil || subject == nil || subject.GetId() == "" || permission == "" {
		return rbacDecisionKey{}, false
	}
	if subject.GetKind() == evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_UNSPECIFIED {
		return rbacDecisionKey{}, false
	}
	permScope, ok := permissionScopeFromProto(scope)
	if !ok {
		return rbacDecisionKey{}, false
	}
	scopeID := scope.GetId()
	if permScope == ScopeServer {
		scopeID = ""
	}
	return rbacDecisionKey{
		scope:       permScope,
		scopeID:     scopeID,
		subjectKind: subject.GetKind(),
		subject:     subject.GetId(),
		permission:  Permission(permission),
	}, true
}

func legacyRBACDecisionKeyFromUnknown(msg proto.Message, permission string) (rbacDecisionKey, bool) {
	if msg == nil || permission == "" {
		return rbacDecisionKey{}, false
	}
	var location, subject string
	unknown := msg.ProtoReflect().GetUnknown()
	for len(unknown) > 0 {
		num, typ, n := protowire.ConsumeTag(unknown)
		if n < 0 {
			return rbacDecisionKey{}, false
		}
		unknown = unknown[n:]
		if typ == protowire.BytesType && (num == 1 || num == 2) {
			value, m := protowire.ConsumeString(unknown)
			if m < 0 {
				return rbacDecisionKey{}, false
			}
			if num == 1 {
				location = value
			} else {
				subject = value
			}
			unknown = unknown[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, unknown)
		if m < 0 {
			return rbacDecisionKey{}, false
		}
		unknown = unknown[m:]
	}
	return rbacDecisionKeyFromLegacyFields(location, subject, permission)
}

func rbacDecisionKeyFromLegacyFields(location, subject, permission string) (rbacDecisionKey, bool) {
	if subject == "" || permission == "" {
		return rbacDecisionKey{}, false
	}
	if location == string(ScopeServer) {
		return rbacDecisionKey{
			scope:       ScopeServer,
			subjectKind: rbacPermissionSubjectKindForID(subject),
			subject:     subject,
			permission:  Permission(permission),
		}, true
	}
	scope, ok := rbacScopeFromLegacyLocation(location)
	if !ok {
		return rbacDecisionKey{}, false
	}
	return rbacDecisionKey{
		scope:       scope,
		scopeID:     location,
		subjectKind: rbacPermissionSubjectKindForID(subject),
		subject:     subject,
		permission:  Permission(permission),
	}, true
}

func rbacScopeFromLegacyLocation(location string) (PermissionScope, bool) {
	if location == "" {
		return "", false
	}
	switch location[0] {
	case 'G':
		return ScopeGroup, true
	case 'R':
		return ScopeRoom, true
	default:
		return "", false
	}
}

func permissionScopeFromProto(scope *evtv1.RbacPermissionScope) (PermissionScope, bool) {
	if scope == nil {
		return "", false
	}
	switch scope.GetKind() {
	case evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_SERVER:
		return ScopeServer, true
	case evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_GROUP:
		return ScopeGroup, scope.GetId() != ""
	case evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_ROOM:
		return ScopeRoom, scope.GetId() != ""
	case evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_DM:
		return ScopeDM, scope.GetId() == ""
	default:
		return "", false
	}
}

func rbacDecisionKeyFor(scope PermissionScope, scopeID, subject string, perm Permission) rbacDecisionKey {
	if scope == ScopeServer || scope == ScopeDM {
		scopeID = ""
	}
	return rbacDecisionKey{
		scope:       scope,
		scopeID:     scopeID,
		subjectKind: rbacPermissionSubjectKindForID(subject),
		subject:     subject,
		permission:  perm,
	}
}

func (p *RBACProjection) GetRole(name string) (*readmodel.Role, bool) {
	p.RLock()
	defer p.RUnlock()
	role := p.roles[name]
	if role == nil {
		return nil, false
	}
	return role.Clone(), true
}

// RoleRequiresShieldMode reports whether the role's grants require selection.
func (p *RBACProjection) RoleRequiresShieldMode(name string) bool {
	p.RLock()
	defer p.RUnlock()
	role := p.roles[name]
	return role != nil && role.RequiresShieldMode
}

func (p *RBACProjection) RoleExists(name string) bool {
	p.RLock()
	defer p.RUnlock()
	return p.roles[name] != nil
}

func (p *RBACProjection) ListRoles() []*readmodel.Role {
	p.RLock()
	defer p.RUnlock()
	roles := make([]*readmodel.Role, 0, len(p.roles))
	for _, role := range p.roles {
		roles = append(roles, role.Clone())
	}
	sort.SliceStable(roles, func(i, j int) bool {
		if roles[i].GetPosition() != roles[j].GetPosition() {
			return roles[i].GetPosition() < roles[j].GetPosition()
		}
		return roles[i].GetName() < roles[j].GetName()
	})
	return roles
}

func (p *RBACProjection) GetUserRoles(userID string) []string {
	p.RLock()
	defer p.RUnlock()
	roles := make([]string, 0, p.assignments.byUser.Count(userID))
	for assignment := range p.assignments.byUser.Find(userID) {
		roles = append(roles, assignment.roleName)
	}
	sort.Strings(roles)
	return roles
}

func (p *RBACProjection) HasRole(userID, roleName string) bool {
	p.RLock()
	defer p.RUnlock()
	_, ok := p.assignments.Get(rbacAssignmentKey{userID, roleName})
	return ok
}

// ProviderAssignments returns the sorted role names of the user's assignments
// that the auth provider with identity issuer owns. An empty issuer matches
// nothing, because admin assignments have no owner.
func (p *RBACProjection) ProviderAssignments(userID, issuer string) []string {
	if issuer == "" {
		return nil
	}
	p.RLock()
	defer p.RUnlock()
	var roleNames []string
	for assignment := range p.assignments.byUser.Find(userID) {
		if assignment.ownerIssuer == issuer {
			roleNames = append(roleNames, assignment.roleName)
		}
	}
	sort.Strings(roleNames)
	return roleNames
}

// AssignmentOwner returns the identity issuer of the auth provider that owns
// the user's assignment of roleName. It is empty for an admin or
// configuration assignment. assigned is false when the user does not have the
// role.
func (p *RBACProjection) AssignmentOwner(userID, roleName string) (ownerIssuer string, assigned bool) {
	p.RLock()
	defer p.RUnlock()
	assignment, assigned := p.assignments.Get(rbacAssignmentKey{userID, roleName})
	return assignment.ownerIssuer, assigned
}

func (p *RBACProjection) GetRoleUsers(roleName string) []string {
	p.RLock()
	defer p.RUnlock()
	users := make([]string, 0, p.assignments.byRole.Count(roleName))
	for assignment := range p.assignments.byRole.Find(roleName) {
		users = append(users, assignment.userID)
	}
	sort.Strings(users)
	return users
}

func (p *RBACProjection) RolePermissionDecisions(roleName string) []ScopedRolePermissionDecision {
	p.RLock()
	defer p.RUnlock()
	decisions := make([]ScopedRolePermissionDecision, 0)
	for key, decision := range p.decisions {
		if key.subjectKind != evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE || key.subject != roleName {
			continue
		}
		decisions = append(decisions, ScopedRolePermissionDecision{
			Scope:      key.scope,
			ScopeID:    key.scopeID,
			Permission: key.permission,
			Decision:   decision,
		})
	}
	sort.Slice(decisions, func(i, j int) bool {
		if decisions[i].Scope != decisions[j].Scope {
			return decisions[i].Scope < decisions[j].Scope
		}
		if decisions[i].ScopeID != decisions[j].ScopeID {
			return decisions[i].ScopeID < decisions[j].ScopeID
		}
		return decisions[i].Permission < decisions[j].Permission
	})
	return decisions
}

func (p *RBACProjection) Assignments() []rbacSeedAssignment {
	p.RLock()
	defer p.RUnlock()
	assignments := make([]rbacSeedAssignment, 0, p.assignments.Len())
	for assignment := range p.assignments.All() {
		assignments = append(assignments, rbacSeedAssignment{userID: assignment.userID, roleName: assignment.roleName})
	}
	sort.Slice(assignments, func(i, j int) bool {
		if assignments[i].userID != assignments[j].userID {
			return assignments[i].userID < assignments[j].userID
		}
		return assignments[i].roleName < assignments[j].roleName
	})
	return assignments
}

func (p *RBACProjection) Decisions() []rbacSeedDecision {
	p.RLock()
	defer p.RUnlock()
	decisions := make([]rbacSeedDecision, 0, len(p.decisions))
	for key, decision := range p.decisions {
		decisions = append(decisions, rbacSeedDecision{
			scope:       key.scope,
			scopeID:     key.scopeID,
			subjectKind: key.subjectKind,
			subject:     key.subject,
			permission:  key.permission,
			decision:    decision,
		})
	}
	sort.Slice(decisions, func(i, j int) bool {
		a, b := decisions[i], decisions[j]
		if a.scope != b.scope {
			return a.scope < b.scope
		}
		if a.scopeID != b.scopeID {
			return a.scopeID < b.scopeID
		}
		if a.subject != b.subject {
			return a.subject < b.subject
		}
		if a.permission != b.permission {
			return a.permission < b.permission
		}
		return a.decision < b.decision
	})
	return decisions
}

func (p *RBACProjection) GetDecision(scope PermissionScope, scopeID, subject string, perm Permission) DecisionKind {
	p.RLock()
	defer p.RUnlock()
	if decision, ok := p.decisions[rbacDecisionKeyFor(scope, scopeID, subject, perm)]; ok {
		return decision
	}
	return DecisionNone
}

func (p *RBACProjection) DecisionsFor(scope PermissionScope, scopeID, subject string) (grants []Permission, denials []Permission) {
	p.RLock()
	defer p.RUnlock()
	for key, decision := range p.decisions {
		if key.scope != scope || key.scopeID != scopeID || key.subject != subject {
			continue
		}
		switch decision {
		case DecisionAllow:
			grants = append(grants, key.permission)
		case DecisionDeny:
			denials = append(denials, key.permission)
		}
	}
	sortPermissions(grants)
	sortPermissions(denials)
	return grants, denials
}

func (p *RBACProjection) DecisionsForRoleServer(roleName string) (grants []Permission, denials []Permission) {
	return p.DecisionsFor(ScopeServer, "", roleName)
}

// ProtectedRoles returns the user's assigned protected roles in name order.
func (p *RBACProjection) ProtectedRoles(userID string) []string {
	p.RLock()
	defer p.RUnlock()
	return p.protectedRolesLocked(userID)
}

func (p *RBACProjection) protectedRolesLocked(userID string) []string {
	var names []string
	for assignment := range p.assignments.byUser.Find(userID) {
		if role := p.roles[assignment.roleName]; role != nil && role.RequiresShieldMode {
			names = append(names, assignment.roleName)
		}
	}
	slices.Sort(names)
	return names
}

func (p *RBACProjection) NextAvailablePosition() int32 {
	p.RLock()
	defer p.RUnlock()
	maxCustom := PositionEveryone
	for _, role := range p.roles {
		if role == nil || IsSystemRole(role.GetName()) {
			continue
		}
		if role.GetPosition() > maxCustom {
			maxCustom = role.GetPosition()
		}
	}
	next := maxCustom + 1
	for isSystemPosition(next) {
		next++
	}
	return next
}

func sortPermissions(perms []Permission) {
	slices.Sort(perms)
}

// RoleCounts describes current human membership and explicit permission rows.
// Grants and denials count each scope separately; inherited and virtual
// permission outcomes do not add rows.
type RoleCounts struct {
	MemberCount           uint64
	PermissionGrantCount  uint64
	PermissionDenialCount uint64
}

// RoleCounts returns detached totals in one pass over active humans and
// permission decisions. The caller supplies active human IDs without profiles.
func (p *RBACProjection) RoleCounts(activeHumanIDs []string) map[string]RoleCounts {
	p.RLock()
	defer p.RUnlock()
	counts := make(map[string]RoleCounts, len(p.roles))
	for name := range p.roles {
		counts[name] = RoleCounts{}
	}
	for _, userID := range activeHumanIDs {
		for assignment := range p.assignments.byUser.Find(userID) {
			roleName := assignment.roleName
			if roleName == RoleEveryone || p.roles[roleName] == nil {
				continue
			}
			entry := counts[roleName]
			entry.MemberCount++
			counts[roleName] = entry
		}
	}
	if _, exists := counts[RoleEveryone]; exists {
		entry := counts[RoleEveryone]
		entry.MemberCount = uint64(len(activeHumanIDs))
		counts[RoleEveryone] = entry
	}
	for key, decision := range p.decisions {
		if key.subjectKind != evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE || p.roles[key.subject] == nil {
			continue
		}
		entry := counts[key.subject]
		switch decision {
		case DecisionAllow:
			entry.PermissionGrantCount++
		case DecisionDeny:
			entry.PermissionDenialCount++
		}
		counts[key.subject] = entry
	}
	return counts
}
