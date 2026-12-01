package core

import (
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestServerMemberUserPage(t *testing.T) {
	oldest := timestamppb.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	newest := timestamppb.New(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	users := []*readmodel.User{
		{Id: "nil-z", Login: "Zulu", DisplayName: "Legacy Zulu"},
		{Id: "new", Login: "bravo", DisplayName: "Second Match", CreatedAt: newest},
		{Id: "nil-a", Login: "alpha", DisplayName: "Legacy Alpha"},
		{Id: "old", Login: "FIRST-match", DisplayName: "Oldest", CreatedAt: oldest},
	}

	tests := []struct {
		name      string
		search    string
		limit     int
		offset    int
		wantIDs   []string
		wantTotal int
	}{
		{
			name:      "orders timestamps before nil timestamps and nil timestamps by login",
			wantIDs:   []string{"old", "new", "nil-a", "nil-z"},
			wantTotal: 4,
		},
		{
			name:      "matches login case insensitively",
			search:    "FiRsT",
			wantIDs:   []string{"old"},
			wantTotal: 1,
		},
		{
			name:      "matches display name substrings case insensitively",
			search:    "cOnD mAt",
			wantIDs:   []string{"new"},
			wantTotal: 1,
		},
		{
			name:      "calculates total before pagination",
			limit:     2,
			offset:    1,
			wantIDs:   []string{"new", "nil-a"},
			wantTotal: 4,
		},
		{
			name:      "returns an empty page beyond the result set",
			limit:     2,
			offset:    10,
			wantIDs:   []string{},
			wantTotal: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, total := serverMemberUserPage(users, tt.search, tt.limit, tt.offset)
			if total != tt.wantTotal {
				t.Fatalf("total = %d, want %d", total, tt.wantTotal)
			}
			gotIDs := make([]string, 0, len(got))
			for _, user := range got {
				gotIDs = append(gotIDs, user.GetId())
			}
			if len(gotIDs) != len(tt.wantIDs) {
				t.Fatalf("IDs = %v, want %v", gotIDs, tt.wantIDs)
			}
			for i := range gotIDs {
				if gotIDs[i] != tt.wantIDs[i] {
					t.Fatalf("IDs = %v, want %v", gotIDs, tt.wantIDs)
				}
			}
		})
	}
}

func TestServerMemberUserPageTieOrder(t *testing.T) {
	created := timestamppb.New(time.Unix(1, 0))
	users := []*readmodel.User{
		{Id: "b", CreatedAt: created},
		{Id: "d", Login: "legacy"},
		{Id: "a", CreatedAt: created},
		{Id: "c", Login: "LEGACY"},
	}
	page, total := serverMemberUserPage(users, "", 0, 0)
	ids := make([]string, 0, len(page))
	for _, user := range page {
		ids = append(ids, user.GetId())
	}
	if total != 4 || !slices.Equal(ids, []string{"a", "b", "c", "d"}) {
		t.Fatalf("tie order = %v, total = %d", ids, total)
	}
}

// A page without a search must not read profiles: each profile read costs
// NATS round trips for its keys.
func TestListServerMemberIDsWithoutSearchReadsNoProfiles(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)

	var created []*readmodel.User
	for _, login := range []string{"page-one", "page-two", "page-three", "page-four"} {
		user, err := c.CreateUser(ctx, SystemActorID, login, "Page Member", "password123")
		require.NoError(t, err)
		created = append(created, user)
	}
	sort.SliceStable(created, func(i, j int) bool {
		left, right := created[i].GetCreatedAt().AsTime(), created[j].GetCreatedAt().AsTime()
		if left.Equal(right) {
			return created[i].Id < created[j].Id
		}
		return left.Before(right)
	})

	wrapper := &countingKeyWrapper{KeyWrapper: c.encryption.keyWrapper}
	c.dekResolver.keyWrapper = wrapper
	// Account creation put each key into the process cache. Drop the keys,
	// so that each profile read counts as one unwrap.
	for _, user := range created {
		c.dekResolver.ForgetUser(user.Id)
	}

	ids, total, err := c.ListServerMemberIDs(ctx, "", 2, 1)
	require.NoError(t, err)
	require.Equal(t, len(created), total)
	require.Equal(t, []string{created[1].Id, created[2].Id}, ids)
	require.Zero(t, wrapper.unwraps.Load(), "an unfiltered page unwraps no profile key")

	// A search reads every profile, because it matches names.
	ids, total, err = c.ListServerMemberIDs(ctx, created[1].Login, 10, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, []string{created[1].Id}, ids)
	require.EqualValues(t, len(created), wrapper.unwraps.Load())
}
