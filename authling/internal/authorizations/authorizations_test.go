package authorizations

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestProjectionRejectsForkedAndReusedGrantHistory(t *testing.T) {
	projection := NewProjection()
	if err := projection.Apply(accountCreated("evt_account"), 1); err != nil {
		t.Fatal(err)
	}
	if err := projection.Apply(grantAuthorized("evt_grant", "grant_one", ""), 2); err != nil {
		t.Fatal(err)
	}
	if err := projection.Apply(grantAuthorized("evt_fork", "grant_one", "evt_other"), 3); err == nil || !strings.Contains(err.Error(), "another active authorization") {
		t.Fatalf("forked renewal error = %v", err)
	}
	if err := projection.Apply(grantRevoked("evt_revoke", "grant_one", "evt_other"), 4); err == nil || !strings.Contains(err.Error(), "another active authorization") {
		t.Fatalf("forked revocation error = %v", err)
	}
	if err := projection.Apply(grantRevoked("evt_revoke", "grant_one", "evt_grant"), 5); err != nil {
		t.Fatal(err)
	}
	if err := projection.Apply(grantAuthorized("evt_reuse", "grant_one", ""), 6); err == nil || !strings.Contains(err.Error(), "reused after its generation ended") {
		t.Fatalf("reused grant id error = %v", err)
	}
}

func TestProjectionRejectsGrantForAbsentAccount(t *testing.T) {
	projection := NewProjection()
	if err := projection.Apply(grantAuthorized("evt_grant", "grant_one", ""), 1); err == nil || !strings.Contains(err.Error(), "absent account") {
		t.Fatalf("absent-account grant error = %v", err)
	}
}

func TestProjectionRenewsAndRevokesBothLookups(t *testing.T) {
	p := NewProjection()
	first := grantAuthorized("evt_grant", "grant_one", "")
	digest := string(first.GetOidcGrantAuthorized().GetClientIdDigest())
	renew := grantAuthorized("evt_renew", "grant_one", "evt_grant")
	renew.GetOidcGrantAuthorized().Scopes = []string{"openid", "profile"}
	change := &corev1.Event{Id: "evt_change", Event: &corev1.Event_PasswordChanged{
		PasswordChanged: &corev1.PasswordChangedEvent{AccountId: "acc_one"},
	}}
	for i, event := range []*corev1.Event{accountCreated("evt_account"), first, renew, change} {
		if err := p.Apply(event, uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Apply(grantRevoked("evt_stale", "grant_one", "evt_grant"), 5); err == nil || err.Error() != "OIDC grant revocation references another active authorization" {
		t.Fatalf("stale revocation error = %v", err)
	}

	check := func(grant Grant, ok bool, version string) {
		t.Helper()
		if !ok || grant.AuthorizationEventID != "evt_renew" || grant.PasswordVersion != version || !slices.Equal(grant.Scopes, []string{"openid", "profile"}) {
			t.Fatal("expected the renewed grant with the correct password version and scopes")
		}
		grant.Scopes[0] = "changed"
	}
	client, ok := p.grantForClientDigest("acc_one", digest)
	check(client, ok, "evt_change")
	byID, ok := p.grantByID("acc_one", "grant_one")
	check(byID, ok, "")
	grants := p.list("acc_one")
	if len(grants) != 1 {
		t.Fatalf("got %d grants after renewal, want 1", len(grants))
	}
	check(grants[0], true, "")
	client, ok = p.grantForClientDigest("acc_one", digest)
	check(client, ok, "evt_change")

	if err := p.Apply(grantRevoked("evt_revoke", "grant_one", "evt_renew"), 6); err != nil {
		t.Fatal(err)
	}
	if grant, ok := p.grantForClientDigest("acc_one", digest); ok || grant.PasswordVersion != "evt_change" {
		t.Fatal("expected only the password version after revocation")
	}
	if _, ok := p.grantByID("acc_one", "grant_one"); ok || len(p.list("acc_one")) != 0 {
		t.Fatal("revoked grant remains active")
	}
}

func TestProjectionErasesOnlyTheAccountGrantsAndRetainsUsedIDs(t *testing.T) {
	p := NewProjection()
	second := accountCreated("evt_second")
	account := second.GetAccountCreated()
	account.AccountId, account.UserKeyRef, account.CredentialKeyRef = "acc_two", "uk_two", "dk_two"
	first := grantAuthorized("evt_first", "grant_one", "")
	other := grantAuthorized("evt_other", "grant_two", "")
	other.GetOidcGrantAuthorized().ClientIdDigest[0] = 1
	other.CreatedAt = first.CreatedAt
	shared := grantAuthorized("evt_shared", "grant_three", "")
	g := shared.GetOidcGrantAuthorized()
	g.AccountId, g.UserKeyRef, g.CredentialKeyRef = account.AccountId, account.UserKeyRef, account.CredentialKeyRef
	for i, event := range []*corev1.Event{accountCreated("evt_account"), second, other, shared, first} {
		if err := p.Apply(event, uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if grants := p.list("acc_one"); len(grants) != 2 || grants[0].ID != "grant_one" || grants[1].ID != "grant_two" {
		t.Fatal("expected both grants in ID order for equal timestamps")
	}
	erase := &corev1.Event{Id: "evt_erase", Event: &corev1.Event_AccountErasureRequested{
		AccountErasureRequested: &corev1.AccountErasureRequestedEvent{AccountId: "acc_one", UserKeyRef: "uk_one", CredentialKeyRef: "dk_one"},
	}}
	if err := p.Apply(erase, 6); err != nil {
		t.Fatal(err)
	}
	if len(p.list("acc_one")) != 0 {
		t.Fatal("erased account still lists grants")
	}
	for _, event := range []*corev1.Event{first, other} {
		grant := event.GetOidcGrantAuthorized()
		if _, ok := p.grantForClientDigest("acc_one", string(grant.GetClientIdDigest())); ok {
			t.Fatal("erased grant still found by client")
		}
		if _, ok := p.grantByID("acc_one", grant.GetGrantId()); ok {
			t.Fatal("erased grant still found by ID")
		}
	}
	if grant, ok := p.grantForClientDigest("acc_two", string(g.GetClientIdDigest())); !ok || grant.ID != "grant_three" {
		t.Fatal("erasure removed another account's grant")
	}
	if _, ok := p.grantByID("acc_two", "grant_three"); !ok || len(p.list("acc_two")) != 1 {
		t.Fatal("surviving grant missing from an index")
	}
	reuse := grantAuthorized("evt_reuse", "grant_one", "")
	r := reuse.GetOidcGrantAuthorized()
	r.AccountId, r.UserKeyRef, r.CredentialKeyRef = account.AccountId, account.UserKeyRef, account.CredentialKeyRef
	r.ClientIdDigest[0] = 1
	if err := p.Apply(reuse, 7); err == nil || err.Error() != "OIDC grant id was reused after its generation ended" {
		t.Fatalf("cross-account reuse error = %v", err)
	}
}

func TestClientDigestIsDeploymentKeyed(t *testing.T) {
	clientID := "https://client.example/metadata?tenant=private"
	first := (&Service{indexKey: []byte("first deployment key")}).clientDigest(clientID)
	second := (&Service{indexKey: []byte("second deployment key")}).clientDigest(clientID)
	if len(first) != 32 || first == second || bytes.Contains([]byte(first), []byte(clientID)) {
		t.Fatalf("client digests do not provide a keyed opaque index")
	}
}

func accountCreated(eventID string) *corev1.Event {
	return &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_AccountCreated{AccountCreated: &corev1.AccountCreatedEvent{AccountId: "acc_one", UserKeyRef: "uk_one", CredentialKeyRef: "dk_one"}}}
}

func grantAuthorized(eventID, grantID, priorEventID string) *corev1.Event {
	return &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_OidcGrantAuthorized{OidcGrantAuthorized: &corev1.OIDCGrantAuthorizedEvent{
		AccountId: "acc_one", GrantId: grantID, ClientIdDigest: make([]byte, 32), MetadataEnvelopeVersion: 1, ConsentVersion: 1, UserKeyRef: "uk_one", CredentialKeyRef: "dk_one", MetadataNonce: make([]byte, 24), MetadataCiphertext: make([]byte, 16),
		Scopes: []string{"openid"}, PriorAuthorizationEventId: priorEventID,
	}}}
}

func grantRevoked(eventID, grantID, authorizationEventID string) *corev1.Event {
	return &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_OidcGrantRevoked{OidcGrantRevoked: &corev1.OIDCGrantRevokedEvent{
		AccountId: "acc_one", GrantId: grantID, AuthorizationEventId: authorizationEventID,
	}}}
}
