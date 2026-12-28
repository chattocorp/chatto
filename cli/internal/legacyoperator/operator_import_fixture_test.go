package legacyoperator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Change the version when the fixture mix changes. The fixture contains no
// source archive data. Both cases use the same history, apart from reactions.
const importBenchmarkVersion = "v1"

func writeImportBenchmarkArchive(t testing.TB, messages, reactions int) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, records ...any) {
		f, err := os.Create(filepath.Join(dir, name))
		require.NoError(t, err)
		encoder := json.NewEncoder(f)
		for _, record := range records {
			require.NoError(t, encoder.Encode(record))
		}
		require.NoError(t, f.Close())
	}
	write("manifest.json", map[string]any{
		"format": "chatto-interchange", "version": 1,
		"export_id": "6e38caa1-c411-4a41-b340-54e1d157bbf5", "captured_at": "2020-03-15T00:00:00Z",
		"consistency": "consistent", "history": "partial", "omissions": []any{map[string]any{"category": "history", "reason": "Synthetic snapshots have no edit or reaction transition history.", "count": nil}},
		"source": map[string]any{"platform": "synthetic", "workspace_id": "benchmark-" + importBenchmarkVersion},
		"scope":  map[string]any{"kind": "channels", "coverage": "all"},
	})
	write("assets.jsonl")
	users := []any{}
	for i := range 2 {
		users = append(users, map[string]any{"id": fmt.Sprintf("u%d", i), "username": fmt.Sprintf("bench-user-%d", i), "display_name": "Benchmark user", "kind": "human", "status": "active", "emails": []any{}})
	}
	write("users.jsonl", users...)
	rooms, events := []any{}, []any{}
	for room := range 10 {
		id := fmt.Sprintf("r%d", room)
		rooms = append(rooms, map[string]any{"id": id, "kind": "channel", "name": fmt.Sprintf("bench-room-%d", room), "topic": "", "purpose": "", "visibility": "public", "archived": false})
		for user := range 2 {
			u := fmt.Sprintf("u%d", user)
			events = append(events, map[string]any{"id": fmt.Sprintf("join-%d-%d", room, user), "type": "room.member_joined", "room_id": id, "actor_id": u, "occurred_at": "2020-03-14T00:00:00Z", "data": map[string]any{"user_id": u}})
		}
		for i := range messages / 10 {
			message := fmt.Sprintf("m%d-%d", room, i)
			var thread any
			if i%10 == 9 {
				thread = fmt.Sprintf("m%d-%d", room, i-1)
			}
			r := []any{}
			for n := range reactions {
				r = append(r, map[string]any{"emoji": []string{"heart", "thumbsup"}[n], "user_ids": []string{fmt.Sprintf("u%d", n)}})
			}
			events = append(events, map[string]any{"id": message, "type": "message.snapshot", "room_id": id, "actor_id": nil, "occurred_at": nil, "data": map[string]any{
				"message_id": message, "author_id": fmt.Sprintf("u%d", i%2), "thread_id": thread, "reply_to": thread,
				"created_at": time.Date(2020, 3, 14, 1, 0, i, 0, time.UTC).Format(time.RFC3339), "edited_at": nil, "deleted_at": nil, "reactions": r,
				"content": map[string]any{"status": "available", "body": map[string]any{"format": "chatto-markdown", "text": strings.Repeat("Synthetic **history** for import measurement. ", 6)}, "asset_ids": []any{}},
			}})
		}
		events = append(events, map[string]any{"id": "members-" + id, "type": "room.membership_snapshot", "room_id": id, "actor_id": nil, "occurred_at": nil, "data": map[string]any{"user_ids": []string{"u0", "u1"}}})
	}
	write("rooms.jsonl", rooms...)
	write("events.jsonl", events...)
	return dir
}
