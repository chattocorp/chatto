// Package evtstream adapts Authling's protobuf event contract to the shared
// envelope-neutral event framework.
package evtstream

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/chattocorp/chatto/authling/internal/config"
	"strings"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/proto"
)

const (
	accountSubjectPrefix   = "authling.evt.account."
	accountRegistrySubject = "authling.evt.account-registry"
	issuerSubject          = "authling.evt.issuer"
	siteSettingsSubject    = "authling.evt.site-settings"
	// AccountSubjectFilter contains every account aggregate.
	AccountSubjectFilter = accountSubjectPrefix + "*"
)

// IssuerSubject is the singleton aggregate that permanently identifies this
// Authling deployment as one OpenID Connect issuer.
func IssuerSubject() string { return issuerSubject }

// SiteSettingsSubject identifies the singleton presentation-settings aggregate.
func SiteSettingsSubject() string { return siteSettingsSubject }

// AppendSiteSettingsChanged appends a replacement at the editor's observed tail.
func (p *Publisher) AppendSiteSettingsChanged(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	if event.GetSiteSettingsChanged() == nil || event.GetSiteSettingsChanged().GetPreviousRevision() != expectedTail {
		return events.StreamPosition{}, fmt.Errorf("settings change requires the expected prior revision")
	}
	return p.appendAtPosition(ctx, siteSettingsSubject, event, expectedTail)
}

// IssuerTail returns the singleton issuer aggregate's current OCC token.
func (p *Publisher) IssuerTail(ctx context.Context) (uint64, error) {
	return p.LastSubjectSeq(ctx, issuerSubject)
}

// Publisher validates and appends Authling events through the shared event
// log. The embedded framework typed log supplies the mechanical encode and
// publish mapping; this type adds only Authling's subjects, validation, and
// aggregate-command methods.
type Publisher struct {
	events.TypedEventLog[*corev1.Event]
}

// NewPublisher constructs an Authling protobuf publisher.
func NewPublisher(log *events.EncodedEventLog) *Publisher {
	return &Publisher{
		TypedEventLog: *events.NewTypedEventLog(log, encode, decodeEventData),
	}
}

// AccountEvents returns every event on one account's subject in stream order.
// Each page reads at most 100 records and 1 MiB; one account has few events,
// so the result stays small.
func (p *Publisher) AccountEvents(ctx context.Context, accountID string) ([]*corev1.Event, error) {
	subject, err := AccountSubject(accountID)
	if err != nil {
		return nil, err
	}
	records, _, err := p.SubjectEventsWithSubjectsAfter(ctx, subject, 0, 100, 1<<20)
	if err != nil {
		return nil, err
	}
	result := make([]*corev1.Event, len(records))
	for i, record := range records {
		result[i] = record.Event
	}
	return result, nil
}

// AccountRegistrySubject is the PII-free serialization point for local email
// claims. It prevents duplicate registrations across replicas without putting
// identifier digests into durable subjects.
func AccountRegistrySubject() string { return accountRegistrySubject }

// AccountRegistryTail returns the current OCC token for local account claims.
func (p *Publisher) AccountRegistryTail(ctx context.Context) (uint64, error) {
	return p.LastSubjectSeq(ctx, accountRegistrySubject)
}

// AccountTail returns the current OCC token for one account aggregate.
func (p *Publisher) AccountTail(ctx context.Context, accountID string) (uint64, error) {
	subject, err := AccountSubject(accountID)
	if err != nil {
		return 0, err
	}
	return p.LastSubjectSeq(ctx, subject)
}

// AppendRegisteredAccount commits a local account against a previously read
// registry tail. A conflict proves rejection. Other errors can leave the
// outcome unknown, including a lost reply after the atomic batch committed.
// Callers must retain referenced key material when the outcome is unknown.
func (p *Publisher) AppendRegisteredAccount(ctx context.Context, accountEvent, claimEvent *corev1.Event, expectedRegistry uint64) (events.StreamPosition, error) {
	account := accountEvent.GetAccountCreated()
	claim := claimEvent.GetEmailClaimed()
	if account == nil || claim == nil || account.GetAccountId() != claim.GetAccountId() {
		return events.StreamPosition{}, fmt.Errorf("append registered account: matching account_created and email_claimed payloads are required")
	}
	accountSubject, err := AccountSubject(account.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	sequences, err := p.AppendBatch(ctx, []events.TypedBatchEntry[*corev1.Event]{
		{Subject: accountSubject, Event: accountEvent, Expect: events.ExpectSubjectSeq(0)},
		{Subject: accountRegistrySubject, Event: claimEvent, Expect: events.ExpectSubjectSeq(expectedRegistry)},
	})
	if err != nil {
		return events.StreamPosition{}, err
	}
	return events.SubjectPosition(accountRegistrySubject, sequences[1]), nil
}

// appendAtPosition publishes one event at an explicitly observed aggregate
// tail and reports its position on that aggregate.
func (p *Publisher) appendAtPosition(ctx context.Context, subject string, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	sequence, err := p.AppendAt(ctx, subject, event, events.ExpectSubjectSeq(expectedTail))
	if err != nil {
		return events.StreamPosition{}, err
	}
	return events.SubjectPosition(subject, sequence), nil
}

// AppendAccountCreated creates a new account aggregate at expected sequence
// zero. A non-zero tail is returned as an events.ErrConflict.
func (p *Publisher) AppendAccountCreated(
	ctx context.Context,
	event *corev1.Event,
) (events.StreamPosition, error) {
	payload := event.GetAccountCreated()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append account created: event payload is not account_created")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, 0)

}

// AppendPasswordChanged replaces a credential at an explicitly observed
// account tail so concurrent reset flows cannot overwrite each other.
func (p *Publisher) AppendPasswordChanged(
	ctx context.Context,
	event *corev1.Event,
	expectedTail uint64,
) (events.StreamPosition, error) {
	payload := event.GetPasswordChanged()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append password changed: event payload is not password_changed")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)

}

// AppendProfileChange commits one profile save at an observed account tail:
// profile_updated, profile_picture_set, and profile_picture_removed events of
// one account. Two or more events form one atomic batch, so either all of them
// commit or none does. Only the first entry carries the subject guard,
// because JetStream checks every entry against the state before the batch.
// It returns the position of the last event. A conflict proves rejection;
// other errors can leave the outcome unknown.
func (p *Publisher) AppendProfileChange(ctx context.Context, batch []*corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	if len(batch) == 0 {
		return events.StreamPosition{}, fmt.Errorf("append profile change: no events")
	}
	accountID := ""
	for _, event := range batch {
		var eventAccount string
		switch {
		case event.GetProfileUpdated() != nil:
			eventAccount = event.GetProfileUpdated().GetAccountId()
		case event.GetProfilePictureSet() != nil:
			eventAccount = event.GetProfilePictureSet().GetAccountId()
		case event.GetProfilePictureRemoved() != nil:
			eventAccount = event.GetProfilePictureRemoved().GetAccountId()
		default:
			return events.StreamPosition{}, fmt.Errorf("append profile change: unsupported event payload")
		}
		if accountID != "" && eventAccount != accountID {
			return events.StreamPosition{}, fmt.Errorf("append profile change: events of different accounts")
		}
		accountID = eventAccount
	}
	subject, err := AccountSubject(accountID)
	if err != nil {
		return events.StreamPosition{}, err
	}
	if len(batch) == 1 {
		return p.appendAtPosition(ctx, subject, batch[0], expectedTail)
	}
	entries := make([]events.TypedBatchEntry[*corev1.Event], len(batch))
	for i, event := range batch {
		entries[i] = events.TypedBatchEntry[*corev1.Event]{Subject: subject, Event: event}
	}
	entries[0].Expect = events.ExpectSubjectSeq(expectedTail)
	sequences, err := p.AppendBatch(ctx, entries)
	if err != nil {
		return events.StreamPosition{}, err
	}
	return events.SubjectPosition(subject, sequences[len(sequences)-1]), nil
}

// AppendProfilePictureRemoved removes the current picture at an observed account tail.
func (p *Publisher) AppendProfilePictureRemoved(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	payload := event.GetProfilePictureRemoved()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append profile picture removal: event payload is not profile_picture_removed")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)
}

// AppendAdministratorChanged replaces the stored flag at the observed account tail.
// AppendSessionActivity appends a sign-in or sign-out fact to its account
// subject at the expected account tail.
func (p *Publisher) AppendSessionActivity(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	var accountID string
	switch payload := event.GetEvent().(type) {
	case *corev1.Event_SignedIn:
		accountID = payload.SignedIn.GetAccountId()
	case *corev1.Event_SignedOut:
		accountID = payload.SignedOut.GetAccountId()
	default:
		return events.StreamPosition{}, fmt.Errorf("append session activity: event payload is not signed_in or signed_out")
	}
	subject, err := AccountSubject(accountID)
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)
}

func (p *Publisher) AppendAdministratorChanged(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	payload := event.GetAdministratorChanged()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("administrator_changed payload is required")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)
}

// AppendPasswordResetRequested records an accepted recovery request at an
// explicitly observed account tail.
func (p *Publisher) AppendPasswordResetRequested(
	ctx context.Context,
	event *corev1.Event,
	expectedTail uint64,
) (events.StreamPosition, error) {
	payload := event.GetPasswordResetRequested()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append password reset requested: event payload is not password_reset_requested")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)

}

// AppendEmailChangeRequested records successful reauthentication for an email
// change at an explicitly observed account tail.
func (p *Publisher) AppendEmailChangeRequested(
	ctx context.Context,
	event *corev1.Event,
	expectedTail uint64,
) (events.StreamPosition, error) {
	payload := event.GetEmailChangeRequested()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append email change requested: event payload is not email_change_requested")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)

}

// AppendEmailChanged atomically stages an encrypted replacement address on the
// account aggregate and activates its PII-free global claim.
func (p *Publisher) AppendEmailChanged(
	ctx context.Context,
	changeEvent, claimEvent *corev1.Event,
	expectedAccount, expectedRegistry uint64,
) (events.StreamPosition, error) {
	change := changeEvent.GetEmailChanged()
	claim := claimEvent.GetEmailClaimed()
	if change == nil || claim == nil || change.GetAccountId() != claim.GetAccountId() || claim.GetCredentialEventId() != changeEvent.GetId() {
		return events.StreamPosition{}, fmt.Errorf("append email changed: matching email_changed and email_claimed payloads are required")
	}
	accountSubject, err := AccountSubject(change.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	sequences, err := p.AppendBatch(ctx, []events.TypedBatchEntry[*corev1.Event]{
		{Subject: accountSubject, Event: changeEvent, Expect: events.ExpectSubjectSeq(expectedAccount)},
		{Subject: accountRegistrySubject, Event: claimEvent, Expect: events.ExpectSubjectSeq(expectedRegistry)},
	})
	if err != nil {
		return events.StreamPosition{}, err
	}
	return events.SubjectPosition(accountRegistrySubject, sequences[1]), nil
}

// AppendOIDCGrantAuthorized records a new or explicitly renewed OIDC grant at
// an observed account tail.
func (p *Publisher) AppendOIDCGrantAuthorized(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	payload := event.GetOidcGrantAuthorized()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append OIDC grant authorized: event payload is not oidc_grant_authorized")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)

}

// AppendOIDCGrantRevoked records revocation of an active OIDC grant at an
// observed account tail.
func (p *Publisher) AppendOIDCGrantRevoked(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	payload := event.GetOidcGrantRevoked()
	if payload == nil {
		return events.StreamPosition{}, fmt.Errorf("append OIDC grant revoked: event payload is not oidc_grant_revoked")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, expectedTail)

}

// AppendIssuerEstablished creates the singleton issuer aggregate.
func (p *Publisher) AppendIssuerEstablished(ctx context.Context, event *corev1.Event) (events.StreamPosition, error) {
	if event.GetIssuerEstablished() == nil {
		return events.StreamPosition{}, fmt.Errorf("append issuer established: event payload is not issuer_established")
	}
	return p.appendAtPosition(ctx, issuerSubject, event, 0)
}

// AppendIssuerLifecycle records a signing-key transition at an explicitly
// observed issuer tail so concurrent replicas cannot advance different keys.
func (p *Publisher) AppendIssuerLifecycle(ctx context.Context, event *corev1.Event, expectedTail uint64) (events.StreamPosition, error) {
	switch event.GetEvent().(type) {
	case *corev1.Event_OidcSigningKeyRotationRequested,
		*corev1.Event_OidcSigningKeyPrepared,
		*corev1.Event_OidcSigningKeyActivated,
		*corev1.Event_OidcSigningKeyRetirementRequested,
		*corev1.Event_OidcSigningKeyRetired:
	default:
		return events.StreamPosition{}, fmt.Errorf("append issuer lifecycle: event payload is not a signing-key lifecycle event")
	}
	return p.appendAtPosition(ctx, issuerSubject, event, expectedTail)
}

// Decode validates and decodes one persisted Authling event.
func Decode(data []byte) (events.DecodedEvent[*corev1.Event], error) {
	var event corev1.Event
	if err := proto.Unmarshal(data, &event); err != nil {
		return events.DecodedEvent[*corev1.Event]{}, fmt.Errorf("decode Authling event: %w", err)
	}
	if err := validate(&event); err != nil {
		return events.DecodedEvent[*corev1.Event]{}, err
	}
	return events.DecodedEvent[*corev1.Event]{Event: &event, ID: event.GetId()}, nil
}

// decodeEventData decodes an opaque record payload for typed subject reads;
// persisted records were validated when they were published.
func decodeEventData(data []byte) (*corev1.Event, error) {
	var event corev1.Event
	if err := proto.Unmarshal(data, &event); err != nil {
		return nil, fmt.Errorf("decode Authling event: %w", err)
	}
	return &event, nil
}

func encode(event *corev1.Event) (events.EncodedRecord, error) {
	if err := validate(event); err != nil {
		return events.EncodedRecord{}, err
	}
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(event)
	if err != nil {
		return events.EncodedRecord{}, fmt.Errorf("encode Authling event: %w", err)
	}
	return events.EncodedRecord{ID: event.GetId(), Data: data}, nil
}

func validate(event *corev1.Event) error {
	if event == nil {
		return fmt.Errorf("Authling event is nil")
	}
	if strings.TrimSpace(event.GetId()) == "" {
		return fmt.Errorf("Authling event id is required")
	}
	if !validSubjectToken(event.GetId()) {
		return fmt.Errorf("Authling event id is invalid")
	}
	if event.GetCreatedAt() == nil {
		return fmt.Errorf("Authling event created_at is required")
	}
	if err := event.GetCreatedAt().CheckValid(); err != nil {
		return fmt.Errorf("Authling event created_at: %w", err)
	}
	switch payload := event.GetEvent().(type) {
	case *corev1.Event_SiteSettingsChanged:
		change := payload.SiteSettingsChanged
		if !strings.HasPrefix(change.GetActorAccountId(), "acc_") || !validSubjectToken(change.GetActorAccountId()) || change.GetSettings() == nil {
			return fmt.Errorf("invalid site settings change envelope")
		}
		settings := change.GetSettings()
		text := config.SiteConfig{Name: settings.GetName(), Description: settings.GetDescription(), Introduction: settings.GetIntroduction()}
		if strings.TrimSpace(text.Name) == "" || text.Validate() != nil {
			return fmt.Errorf("invalid site settings text")
		}
	case *corev1.Event_AdministratorChanged:
		if !validSubjectToken(payload.AdministratorChanged.GetAccountId()) {
			return fmt.Errorf("administrator change account id is invalid")
		}
	case *corev1.Event_AccountErasureRequested:
		r := payload.AccountErasureRequested
		if !validSubjectToken(r.GetAccountId()) || !validSubjectToken(r.GetPriorCredentialEventId()) || !strings.HasPrefix(r.GetUserKeyRef(), "uk_") || !validSubjectToken(r.GetUserKeyRef()) || !strings.HasPrefix(r.GetCredentialKeyRef(), "dk_") || !validSubjectToken(r.GetCredentialKeyRef()) {
			return fmt.Errorf("invalid account erasure request")
		}
		if !validOptionalPicture(r.GetProfilePictureId(), r.GetProfilePictureLocation()) {
			return fmt.Errorf("invalid account erasure picture")
		}
	case *corev1.Event_ProfilePictureSet:
		set := payload.ProfilePictureSet
		if !validSubjectToken(set.GetAccountId()) || !validPicture(set.GetPictureId(), set.GetLocation()) || set.GetMediaType() != "image/jpeg" || set.GetPictureEnvelopeVersion() != 1 || !validSubjectToken(set.GetUserKeyRef()) || !validSubjectToken(set.GetCredentialKeyRef()) || len(set.GetPictureNonce()) != 24 {
			return fmt.Errorf("profile picture envelope is incomplete or unsupported")
		}
		if !validOptionalPicture(set.GetReplacedPictureId(), set.GetReplacedLocation()) || set.GetReplacedPictureId() == set.GetPictureId() {
			return fmt.Errorf("replaced profile picture is invalid")
		}
	case *corev1.Event_ProfilePictureRemoved:
		removed := payload.ProfilePictureRemoved
		if !validSubjectToken(removed.GetAccountId()) || !validPicture(removed.GetPictureId(), removed.GetLocation()) {
			return fmt.Errorf("profile picture removal is invalid")
		}
		if actor := removed.GetAdministratorAccountId(); actor != "" && (!strings.HasPrefix(actor, "acc_") || !validSubjectToken(actor)) {
			return fmt.Errorf("profile picture removal administrator is invalid")
		}
	case *corev1.Event_SignedIn:
		signedIn := payload.SignedIn
		if _, err := AccountSubject(signedIn.GetAccountId()); err != nil {
			return err
		}
		switch signedIn.GetMethod() {
		case corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD, corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD_RESET:
		default:
			return fmt.Errorf("sign-in method is unsupported")
		}
	case *corev1.Event_SignedOut:
		if _, err := AccountSubject(payload.SignedOut.GetAccountId()); err != nil {
			return err
		}
	case *corev1.Event_EmailReleased:
		if !validSubjectToken(payload.EmailReleased.GetAccountId()) || !validSubjectToken(payload.EmailReleased.GetErasureRequestEventId()) {
			return fmt.Errorf("invalid email release")
		}
	case *corev1.Event_AccountErased:
		if !validSubjectToken(payload.AccountErased.GetAccountId()) || !validSubjectToken(payload.AccountErased.GetErasureRequestEventId()) {
			return fmt.Errorf("invalid erasure completion")
		}
	case *corev1.Event_AccountCreated:
		if _, err := AccountSubject(payload.AccountCreated.GetAccountId()); err != nil {
			return err
		}
		credential := payload.AccountCreated
		hasPreferredUsername := len(credential.GetPreferredUsernameNonce()) != 0 || len(credential.GetPreferredUsernameCiphertext()) != 0
		if hasPreferredUsername && (len(credential.GetPreferredUsernameNonce()) == 0 || len(credential.GetPreferredUsernameCiphertext()) == 0) {
			return fmt.Errorf("account preferred username envelope is incomplete")
		}
		hasCredential := credential.GetCredentialEnvelopeVersion() != 0 || credential.GetUserKeyRef() != "" || credential.GetCredentialKeyRef() != "" || len(credential.GetEmailNonce()) != 0 || len(credential.GetEmailCiphertext()) != 0 || len(credential.GetPasswordVerifierNonce()) != 0 || len(credential.GetPasswordVerifierCiphertext()) != 0 || hasPreferredUsername
		if hasCredential {
			if credential.GetCredentialEnvelopeVersion() != 1 || !validSubjectToken(credential.GetUserKeyRef()) || !validSubjectToken(credential.GetCredentialKeyRef()) || len(credential.GetEmailNonce()) == 0 || len(credential.GetEmailCiphertext()) == 0 || len(credential.GetPasswordVerifierNonce()) == 0 || len(credential.GetPasswordVerifierCiphertext()) == 0 {
				return fmt.Errorf("account credential envelope is incomplete or unsupported")
			}
		}
	case *corev1.Event_EmailClaimed:
		if !validSubjectToken(payload.EmailClaimed.GetAccountId()) {
			return fmt.Errorf("invalid account id")
		}
		if credentialEventID := payload.EmailClaimed.GetCredentialEventId(); credentialEventID != "" && !validSubjectToken(credentialEventID) {
			return fmt.Errorf("email claim credential event id is invalid")
		}
	case *corev1.Event_PasswordChanged:
		credential := payload.PasswordChanged
		if !validSubjectToken(credential.GetAccountId()) || credential.GetCredentialEnvelopeVersion() != 1 || !validSubjectToken(credential.GetUserKeyRef()) || !validSubjectToken(credential.GetCredentialKeyRef()) || len(credential.GetPasswordVerifierNonce()) == 0 || len(credential.GetPasswordVerifierCiphertext()) == 0 {
			return fmt.Errorf("password credential envelope is incomplete or unsupported")
		}
		if requestID := credential.GetPasswordResetRequestEventId(); requestID != "" && !validSubjectToken(requestID) {
			return fmt.Errorf("password reset request event id is invalid")
		}
		if priorID := credential.GetPriorCredentialEventId(); priorID != "" && !validSubjectToken(priorID) {
			return fmt.Errorf("password prior credential event id is invalid")
		}
		switch credential.GetKind() {
		case corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_UNSPECIFIED:
			// Historical events predate explicit ceremony correlation.
		case corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_RECOVERY:
			if !validSubjectToken(credential.GetPasswordResetRequestEventId()) || !validSubjectToken(credential.GetPriorCredentialEventId()) {
				return fmt.Errorf("recovery password change correlation is incomplete")
			}
		case corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_SIGNED_IN:
			if credential.GetPasswordResetRequestEventId() != "" || !validSubjectToken(credential.GetPriorCredentialEventId()) {
				return fmt.Errorf("signed-in password change correlation is invalid")
			}
		default:
			return fmt.Errorf("password change kind is unsupported")
		}
	case *corev1.Event_PasswordResetRequested:
		request := payload.PasswordResetRequested
		if !validSubjectToken(request.GetAccountId()) || !validSubjectToken(request.GetCredentialEventId()) {
			return fmt.Errorf("password reset request is incomplete")
		}
	case *corev1.Event_EmailChangeRequested:
		request := payload.EmailChangeRequested
		if !validSubjectToken(request.GetAccountId()) || !validSubjectToken(request.GetCredentialEventId()) {
			return fmt.Errorf("email change request is incomplete")
		}
	case *corev1.Event_EmailChanged:
		credential := payload.EmailChanged
		if !validSubjectToken(credential.GetAccountId()) || credential.GetCredentialEnvelopeVersion() != 1 || !validSubjectToken(credential.GetUserKeyRef()) || !validSubjectToken(credential.GetCredentialKeyRef()) || len(credential.GetEmailNonce()) == 0 || len(credential.GetEmailCiphertext()) == 0 || !validSubjectToken(credential.GetEmailChangeRequestEventId()) || !validSubjectToken(credential.GetPriorCredentialEventId()) {
			return fmt.Errorf("email credential envelope is incomplete or unsupported")
		}
	case *corev1.Event_ProfileUpdated:
		profile := payload.ProfileUpdated
		if !validSubjectToken(profile.GetAccountId()) || profile.GetProfileEnvelopeVersion() != 1 || !validSubjectToken(profile.GetUserKeyRef()) || !validSubjectToken(profile.GetCredentialKeyRef()) || len(profile.GetPreferredUsernameNonce()) == 0 || len(profile.GetPreferredUsernameCiphertext()) == 0 || len(profile.GetFullNameNonce()) == 0 || len(profile.GetFullNameCiphertext()) == 0 {
			return fmt.Errorf("profile envelope is incomplete or unsupported")
		}
	case *corev1.Event_OidcGrantAuthorized:
		grant := payload.OidcGrantAuthorized
		if !validSubjectToken(grant.GetAccountId()) || !validSubjectToken(grant.GetGrantId()) || len(grant.GetClientIdDigest()) != sha256.Size || !validScopes(grant.GetScopes()) {
			return fmt.Errorf("OIDC grant authorization is incomplete or invalid")
		}
		if grant.GetMetadataEnvelopeVersion() != 1 || grant.GetClientName() != "" || grant.GetClientHost() != "" || !validSubjectToken(grant.GetUserKeyRef()) || !validSubjectToken(grant.GetCredentialKeyRef()) || len(grant.GetMetadataNonce()) != 24 || len(grant.GetMetadataCiphertext()) < 16 || len(grant.GetMetadataCiphertext()) > 4096 || (grant.GetConsentVersion() < 1 || grant.GetConsentVersion() > 4) {
			return fmt.Errorf("protected OIDC grant metadata is invalid")
		}
		if priorID := grant.GetPriorAuthorizationEventId(); priorID != "" && !validSubjectToken(priorID) {
			return fmt.Errorf("OIDC grant prior authorization event id is invalid")
		}
	case *corev1.Event_OidcGrantRevoked:
		grant := payload.OidcGrantRevoked
		if !validSubjectToken(grant.GetAccountId()) || !validSubjectToken(grant.GetGrantId()) || !validSubjectToken(grant.GetAuthorizationEventId()) {
			return fmt.Errorf("OIDC grant revocation is incomplete or invalid")
		}
	case *corev1.Event_IssuerEstablished:
		if payload.IssuerEstablished.GetIssuer() == "" || payload.IssuerEstablished.GetSigningKeyRef() == "" || payload.IssuerEstablished.GetSigningKeyId() == "" {
			return fmt.Errorf("issuer establishment is incomplete")
		}
	case *corev1.Event_OidcSigningKeyRotationRequested:
		if !validSigningKeyRef(payload.OidcSigningKeyRotationRequested.GetSigningKeyRef()) {
			return fmt.Errorf("OIDC signing-key rotation request is invalid")
		}
	case *corev1.Event_OidcSigningKeyPrepared:
		prepared := payload.OidcSigningKeyPrepared
		if !validSigningKeyRef(prepared.GetSigningKeyRef()) || !validSubjectToken(prepared.GetSigningKeyId()) || prepared.GetActivateAt() == nil {
			return fmt.Errorf("OIDC signing-key preparation is incomplete")
		}
		if err := prepared.GetActivateAt().CheckValid(); err != nil || !prepared.GetActivateAt().AsTime().After(event.GetCreatedAt().AsTime()) {
			return fmt.Errorf("OIDC signing-key activation time is invalid")
		}
	case *corev1.Event_OidcSigningKeyActivated:
		activated := payload.OidcSigningKeyActivated
		if !validSigningKeyRef(activated.GetSigningKeyRef()) || !validSubjectToken(activated.GetSigningKeyId()) || !validSigningKeyRef(activated.GetPreviousSigningKeyRef()) || !validSubjectToken(activated.GetPreviousSigningKeyId()) || activated.GetRetireAfter() == nil {
			return fmt.Errorf("OIDC signing-key activation is incomplete")
		}
		if err := activated.GetRetireAfter().CheckValid(); err != nil || !activated.GetRetireAfter().AsTime().After(event.GetCreatedAt().AsTime()) {
			return fmt.Errorf("OIDC signing-key retirement time is invalid")
		}
	case *corev1.Event_OidcSigningKeyRetirementRequested:
		retiring := payload.OidcSigningKeyRetirementRequested
		if !validSigningKeyRef(retiring.GetSigningKeyRef()) || !validSubjectToken(retiring.GetSigningKeyId()) {
			return fmt.Errorf("OIDC signing-key retirement request is invalid")
		}
	case *corev1.Event_OidcSigningKeyRetired:
		retired := payload.OidcSigningKeyRetired
		if !validSigningKeyRef(retired.GetSigningKeyRef()) || !validSubjectToken(retired.GetSigningKeyId()) {
			return fmt.Errorf("OIDC signing-key retirement is invalid")
		}
	default:
		return fmt.Errorf("Authling event payload is required")
	}
	return nil
}

func validScopes(scopes []string) bool {
	if len(scopes) == 0 || len(scopes) > 32 {
		return false
	}
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		if scope == "" || len(scope) > 256 || strings.ContainsAny(scope, " \t\r\n") {
			return false
		}
		if _, exists := seen[scope]; exists {
			return false
		}
		seen[scope] = struct{}{}
	}
	return true
}

// AccountSubject returns the durable subject for one account aggregate.
func AccountSubject(accountID string) (string, error) {
	if !validSubjectToken(accountID) {
		return "", fmt.Errorf("invalid account id")
	}
	return accountSubjectPrefix + accountID, nil
}

// ValidSubjectToken reports whether value is one NATS-safe subject token, the
// format of Authling's opaque IDs.
func ValidSubjectToken(value string) bool { return validSubjectToken(value) }

// validPicture checks a picture ID and its location. Authling has one storage
// backend: a NATS object whose name is the picture ID.
func validPicture(pictureID string, location *corev1.ProfilePictureLocation) bool {
	nats := location.GetNats()
	return strings.HasPrefix(pictureID, "pic_") && len(pictureID) <= 128 && validSubjectToken(pictureID) &&
		nats != nil && validSubjectToken(nats.GetObjectStore()) && nats.GetObjectName() == pictureID
}

// validOptionalPicture accepts no picture or one valid picture.
func validOptionalPicture(pictureID string, location *corev1.ProfilePictureLocation) bool {
	if pictureID == "" {
		return location == nil
	}
	return validPicture(pictureID, location)
}

func validSubjectToken(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' ||
			char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' ||
			char == '_' ||
			char == '-' {
			continue
		}
		return false
	}
	return true
}

func validSigningKeyRef(value string) bool {
	if !strings.HasPrefix(value, "system.oidc-signing.") || len(value) > 256 {
		return false
	}
	suffix := strings.TrimPrefix(value, "system.oidc-signing.")
	if suffix == "" {
		return false
	}
	for _, char := range suffix {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

// AppendAccountErasure atomically denies an account and releases its email claim.
func (p *Publisher) AppendAccountErasure(ctx context.Context, request, release *corev1.Event, accountTail, registryTail uint64) (events.StreamPosition, error) {
	payload := request.GetAccountErasureRequested()
	if payload == nil || release.GetEmailReleased().GetAccountId() != payload.GetAccountId() || release.GetEmailReleased().GetErasureRequestEventId() != request.GetId() {
		return events.StreamPosition{}, fmt.Errorf("invalid erasure batch")
	}
	subject, err := AccountSubject(payload.GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	seqs, err := p.AppendBatch(ctx, []events.TypedBatchEntry[*corev1.Event]{
		{Subject: subject, Event: request, Expect: events.ExpectSubjectSeq(accountTail)},
		{Subject: accountRegistrySubject, Event: release, Expect: events.ExpectSubjectSeq(registryTail)},
	})
	if err != nil {
		return events.StreamPosition{}, err
	}
	return events.SubjectPosition(accountRegistrySubject, seqs[1]), nil
}

// AppendAccountErased confirms key destruction at the account's observed tail.
func (p *Publisher) AppendAccountErased(ctx context.Context, event *corev1.Event, tail uint64) (events.StreamPosition, error) {
	if event.GetAccountErased() == nil {
		return events.StreamPosition{}, fmt.Errorf("missing erasure completion")
	}
	subject, err := AccountSubject(event.GetAccountErased().GetAccountId())
	if err != nil {
		return events.StreamPosition{}, err
	}
	return p.appendAtPosition(ctx, subject, event, tail)
}

// EventAccountID returns the structural account identifier, if the event has one.
func EventAccountID(event *corev1.Event) string {
	message := event.ProtoReflect()
	field := message.WhichOneof(message.Descriptor().Oneofs().ByName("event"))
	if field == nil {
		return ""
	}
	payload := message.Get(field).Message()
	account := payload.Descriptor().Fields().ByName("account_id")
	if account == nil {
		return ""
	}
	return payload.Get(account).String()
}
