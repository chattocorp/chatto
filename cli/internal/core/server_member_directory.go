package core

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// ListServerMemberIDs selects one page of the server member directory and
// returns its account IDs in directory order, with the count of all matches.
// Search matches against login and displayName (case-insensitive partial
// match). Callers read the profiles of the page themselves.
//
// Every authenticated user is implicitly a server member, so this iterates the
// full user list. There are no membership records for the server.
//
// A request without a search selects the page from projection metadata and
// reads no profiles. Each profile read costs NATS round trips for its keys, so
// reading every profile makes each page as slow as the full directory. A
// search must read every profile to match names. An account without a readable
// profile can be in an unfiltered page and in its count.
func (c *ChattoCore) ListServerMemberIDs(ctx context.Context, search string, limit, offset int) ([]string, int, error) {
	candidates, err := c.userModel.directoryCandidates(ctx, search)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list users: %w", err)
	}
	members, totalCount := serverMemberUserPage(candidates, search, limit, offset)
	ids := make([]string, 0, len(members))
	for _, member := range members {
		ids = append(ids, member.GetId())
	}
	return ids, totalCount, nil
}

func serverMemberUserPage(allUsers []*readmodel.User, search string, limit, offset int) ([]*readmodel.User, int) {
	searchLower := strings.ToLower(strings.TrimSpace(search))
	matches := make([]*readmodel.User, 0, len(allUsers))
	for _, user := range allUsers {
		if searchLower != "" {
			loginMatch := strings.Contains(strings.ToLower(user.GetLogin()), searchLower)
			displayNameMatch := strings.Contains(strings.ToLower(user.GetDisplayName()), searchLower)
			if !loginMatch && !displayNameMatch {
				continue
			}
		}
		matches = append(matches, user)
	}

	// Sort by created_at (oldest first), with null values sorted to end by login
	sort.Slice(matches, func(i, j int) bool {
		// Both null: sort alphabetically by login
		if matches[i].GetCreatedAt() == nil && matches[j].GetCreatedAt() == nil {
			left, right := strings.ToLower(matches[i].GetLogin()), strings.ToLower(matches[j].GetLogin())
			if left == right {
				return matches[i].GetId() < matches[j].GetId()
			}
			return left < right
		}
		// Null timestamps sort to the end
		if matches[i].GetCreatedAt() == nil {
			return false
		}
		if matches[j].GetCreatedAt() == nil {
			return true
		}
		// Both have timestamps: sort by time (oldest first)
		if matches[i].GetCreatedAt().AsTime().Equal(matches[j].GetCreatedAt().AsTime()) {
			return matches[i].GetId() < matches[j].GetId()
		}
		return matches[i].GetCreatedAt().AsTime().Before(matches[j].GetCreatedAt().AsTime())
	})

	// Get total count before pagination
	totalCount := len(matches)

	// Apply pagination
	if offset >= len(matches) {
		return []*readmodel.User{}, totalCount
	}
	matches = matches[offset:]
	if limit > 0 && len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, totalCount
}
