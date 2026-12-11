package exporter

import (
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/core"
)

// activeAccountDays is the number of UTC days, today included, in which an
// account must have used Chatto for chatto_accounts to count it as active.
// The window moves with the clock, so the gauge drops without new data.
const activeAccountDays = 30

// accountActivity holds the `last_seen.{userId}` records of RUNTIME_STATE:
// the latest UTC day on which each account used Chatto. Core writes them; the
// exporter only reads them.
type accountActivity struct {
	lastSeen map[string]time.Time
}

func newAccountActivity() accountActivity {
	return accountActivity{lastSeen: make(map[string]time.Time)}
}

// applyLastSeen replaces the day of one account from a `last_seen.{userId}`
// entry. A removed or unreadable entry removes the account's day.
func (a *accountActivity) applyLastSeen(key string, value []byte, removed bool) {
	userID, ok := strings.CutPrefix(key, core.LastSeenRuntimeStatePrefix)
	if !ok || userID == "" {
		return
	}
	delete(a.lastSeen, userID)
	if removed {
		return
	}
	if day, ok := core.LastSeenDayFromValue(value); ok {
		a.lastSeen[userID] = day
	}
}

// firstActiveDay returns the first UTC day of the window that ends today.
func firstActiveDay(now time.Time) time.Time {
	return core.LastSeenDay(now).AddDate(0, 0, -(activeAccountDays - 1))
}

// activeSince reports whether the account was last seen on firstDay or later.
func (a *accountActivity) activeSince(userID string, firstDay time.Time) bool {
	day, ok := a.lastSeen[userID]
	return ok && !day.Before(firstDay)
}
