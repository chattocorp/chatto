package exporter

import (
	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// accountStats mirrors core.ChattoCore.CountUserLimitAccounts from EVT facts.
// Chatto Cloud bills from this count, so a change to what the user limit counts
// must change this type too. TestActiveAccountsMatchUserLimit compares both.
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
	// removed holds deleted and key-shredded accounts. They never count again.
	removed map[string]struct{}
}

func newAccountStats() accountStats {
	return accountStats{
		bots:          make(map[string]struct{}),
		verifiedEmail: make(map[string]struct{}),
		identities:    make(map[string]string),
		linkEvents:    make(map[string]struct{}),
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

// counts returns the active accounts by kind. An account counts once, and a
// bot counts as a bot.
func (a *accountStats) counts() map[string]int {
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
	counts := map[string]int{"human": 0, "bot": 0}
	for userID, kind := range active {
		if _, ok := a.removed[userID]; !ok {
			counts[kind]++
		}
	}
	return counts
}
