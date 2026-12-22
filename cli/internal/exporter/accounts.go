package exporter

import (
	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// accountSeries is one label set of chatto_accounts.
type accountSeries struct {
	Kind   string
	Status string
}

// accountSeriesList holds every label set that can occur, in output order.
// Bots are never unverified.
var accountSeriesList = []accountSeries{
	{"bot", "active"},
	{"bot", "deactivated"},
	{"human", "active"},
	{"human", "deactivated"},
	{"human", "unverified"},
}

// accountStats counts chatto_accounts from EVT facts. Chatto Cloud bills from
// the active humans. Active accounts are those that
// core.ChattoCore.CountUserLimitAccounts counts, without deactivated accounts,
// so a change to what the user limit counts must change this type too.
// TestAccountMetricsMatchUserLimit compares both.
type accountStats struct {
	humans        map[string]struct{}
	bots          map[string]struct{}
	verifiedEmail map[string]struct{}
	// identities maps an external identity hash to the account that holds it.
	identities map[string]string
	// reversibleEvents holds the IDs of applied facts that a later fact can
	// undo: identity links and unlinks, and deactivation changes. EVT history
	// can hold the same event twice, and the user projections apply only the
	// first copy during replay. A second copy must not undo a later fact. The
	// other facts only add to a set, so a second copy has no effect.
	reversibleEvents map[string]struct{}
	// deactivated holds accounts that are deactivated now. Reactivation
	// removes them.
	deactivated map[string]struct{}
	// removed holds deleted and key-shredded accounts. They never count again.
	removed map[string]struct{}
}

func newAccountStats() accountStats {
	return accountStats{
		humans:           make(map[string]struct{}),
		bots:             make(map[string]struct{}),
		verifiedEmail:    make(map[string]struct{}),
		identities:       make(map[string]string),
		reversibleEvents: make(map[string]struct{}),
		deactivated:      make(map[string]struct{}),
		removed:          make(map[string]struct{}),
	}
}

func (a *accountStats) apply(event *evtv1.Event) {
	switch event.GetEvent().(type) {
	case *evtv1.Event_UserExternalIdentityLinked,
		*evtv1.Event_UserOidcSubjectLinked,
		*evtv1.Event_UserExternalIdentityUnlinked,
		*evtv1.Event_UserAccountDeactivationChanged:
		if id := event.GetId(); id != "" {
			if _, ok := a.reversibleEvents[id]; ok {
				return
			}
			a.reversibleEvents[id] = struct{}{}
		}
	}

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		created := e.UserAccountCreated
		switch {
		case created.GetUserId() == "":
		case !created.GetIsBot():
			a.humans[created.GetUserId()] = struct{}{}
		case created.GetEncryptedLogin() != nil && created.GetEncryptedDisplayName() != nil:
			a.bots[created.GetUserId()] = struct{}{}
		}
	case *evtv1.Event_UserVerifiedEmailAdded:
		added := e.UserVerifiedEmailAdded
		if added.GetUserId() != "" && added.GetEncryptedEmail() != nil {
			a.verifiedEmail[added.GetUserId()] = struct{}{}
		}
	case *evtv1.Event_UserExternalIdentityLinked:
		linked := e.UserExternalIdentityLinked
		a.link(linked.GetUserId(), linked.GetSubjectHash(), linked.GetIssuer(), linked.GetSubject())
	case *evtv1.Event_UserOidcSubjectLinked:
		linked := e.UserOidcSubjectLinked
		a.link(linked.GetUserId(), linked.GetSubjectHash(), linked.GetIssuer(), linked.GetSubject())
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

func (a *accountStats) link(userID, hash, issuer, subject string) {
	if hash == "" && issuer != "" && subject != "" {
		hash = core.ExternalIdentityHash(issuer, subject)
	}
	if userID == "" || hash == "" {
		return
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

// counts returns the number of accounts for each series of
// accountSeriesList, zeros included. A bot with a verified factor is a bot.
// Deleted and key-shredded accounts do not count.
func (a *accountStats) counts() map[accountSeries]int {
	verified := make(map[string]struct{}, len(a.verifiedEmail)+len(a.identities))
	for userID := range a.verifiedEmail {
		verified[userID] = struct{}{}
	}
	for _, userID := range a.identities {
		verified[userID] = struct{}{}
	}
	accounts := make(map[string]struct{}, len(a.humans)+len(a.bots)+len(verified))
	for _, set := range []map[string]struct{}{a.humans, a.bots, verified} {
		for userID := range set {
			accounts[userID] = struct{}{}
		}
	}

	counts := make(map[accountSeries]int, len(accountSeriesList))
	for _, series := range accountSeriesList {
		counts[series] = 0
	}
	for userID := range accounts {
		if _, ok := a.removed[userID]; ok {
			continue
		}
		series := accountSeries{Kind: "human", Status: "active"}
		if _, ok := a.bots[userID]; ok {
			series.Kind = "bot"
		}
		if _, ok := a.deactivated[userID]; ok {
			series.Status = "deactivated"
		} else if _, ok := verified[userID]; !ok && series.Kind == "human" {
			series.Status = "unverified"
		}
		counts[series]++
	}
	return counts
}
