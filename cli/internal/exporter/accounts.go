package exporter

import (
	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// accountStats counts the seats of chatto_accounts from EVT facts. Chatto
// Cloud bills from this count. It is core.ChattoCore.CountUserLimitAccounts
// without deactivated accounts, so a change to what the user limit counts must
// change this type too. TestAccountMetricsMatchUserLimit compares both.
//
// The one input that the exporter cannot read is the encrypted email address.
// Thus it cannot see an address that moves to a different account, which the
// uniqueness check on verified emails prevents.
type accountStats struct {
	bots          map[string]struct{}
	verifiedEmail map[string]struct{}
	// identities maps an external identity hash to the account that holds it.
	identities map[string]string
	// linkEvents holds the IDs of applied link facts. The user projections
	// ignore a repeated event ID, so a repeat must not restore an unlinked
	// identity.
	linkEvents map[string]struct{}
	// deactivated holds accounts that are deactivated now. Reactivation
	// removes them.
	deactivated map[string]struct{}
	// removed holds deleted and key-shredded accounts. They never count again.
	removed map[string]struct{}
}

func newAccountStats() accountStats {
	return accountStats{
		bots:          make(map[string]struct{}),
		verifiedEmail: make(map[string]struct{}),
		identities:    make(map[string]string),
		linkEvents:    make(map[string]struct{}),
		deactivated:   make(map[string]struct{}),
		removed:       make(map[string]struct{}),
	}
}

func (a *accountStats) apply(event *evtv1.Event) {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		created := e.UserAccountCreated
		if created.GetIsBot() && created.GetUserId() != "" && created.GetEncryptedLogin() != nil && created.GetEncryptedDisplayName() != nil {
			a.bots[created.GetUserId()] = struct{}{}
		}
	case *evtv1.Event_UserVerifiedEmailAdded:
		added := e.UserVerifiedEmailAdded
		if added.GetUserId() != "" && added.GetEncryptedEmail() != nil {
			a.verifiedEmail[added.GetUserId()] = struct{}{}
		}
	case *evtv1.Event_UserExternalIdentityLinked:
		linked := e.UserExternalIdentityLinked
		a.link(event.GetId(), linked.GetUserId(), linked.GetSubjectHash(), linked.GetIssuer(), linked.GetSubject())
	case *evtv1.Event_UserOidcSubjectLinked:
		linked := e.UserOidcSubjectLinked
		a.link(event.GetId(), linked.GetUserId(), linked.GetSubjectHash(), linked.GetIssuer(), linked.GetSubject())
	case *evtv1.Event_UserExternalIdentityUnlinked:
		unlinked := e.UserExternalIdentityUnlinked
		if a.identities[unlinked.GetSubjectHash()] == unlinked.GetUserId() {
			delete(a.identities, unlinked.GetSubjectHash())
		}
	case *evtv1.Event_UserAccountDeactivationChanged:
		changed := e.UserAccountDeactivationChanged
		if changed.GetUserId() == "" {
			break
		}
		if changed.GetDeactivated() {
			a.deactivated[changed.GetUserId()] = struct{}{}
		} else {
			delete(a.deactivated, changed.GetUserId())
		}
	case *evtv1.Event_UserAccountDeleted:
		a.remove(e.UserAccountDeleted.GetUserId())
	case *evtv1.Event_UserKeyShreddingRequested:
		a.remove(e.UserKeyShreddingRequested.GetUserId())
	case *evtv1.Event_UserKeyShredded:
		a.remove(e.UserKeyShredded.GetUserId())
	}
}

func (a *accountStats) link(eventID, userID, hash, issuer, subject string) {
	if hash == "" && issuer != "" && subject != "" {
		hash = core.ExternalIdentityHash(issuer, subject)
	}
	if userID == "" || hash == "" {
		return
	}
	if eventID != "" {
		if _, ok := a.linkEvents[eventID]; ok {
			return
		}
		a.linkEvents[eventID] = struct{}{}
	}
	// A link for a removed account must not take the identity from its holder.
	if _, ok := a.removed[userID]; ok {
		return
	}
	a.identities[hash] = userID
}

func (a *accountStats) remove(userID string) {
	if userID != "" {
		a.removed[userID] = struct{}{}
	}
}

// kinds returns the kind, "human" or "bot", of each seat: an account that
// counts toward the user limit and is not deactivated. A bot with a verified
// factor is a bot.
func (a *accountStats) kinds() map[string]string {
	active := make(map[string]string)
	for userID := range a.verifiedEmail {
		active[userID] = "human"
	}
	for _, userID := range a.identities {
		active[userID] = "human"
	}
	for userID := range a.bots {
		active[userID] = "bot"
	}
	for userID := range a.removed {
		delete(active, userID)
	}
	for userID := range a.deactivated {
		delete(active, userID)
	}
	return active
}
