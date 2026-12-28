package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/interchange"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func archiveTime(s *string) *timestamppb.Timestamp {
	if s == nil {
		return nil
	}
	t, _ := time.Parse(time.RFC3339Nano, *s)
	return timestamppb.New(t)
}

func (m *cliArchiveImport) roomChange(ctx context.Context, key string, r *adminv1.ImportRoomEventRequest) error {
	if m.progress.values[key] != "" {
		return nil
	}
	r.OperationKey = m.progress.operation(key)
	res, err := m.importAPI.ImportRoomEvent(ctx, operatorRequest(r))
	if err != nil {
		return err
	}
	id := res.Msg.EventId
	if id == "" {
		id = "done" // Older servers and receipts still support reaction-free imports.
	}
	return m.progress.putReplayable(key, id)
}
func (m *cliArchiveImport) messageChange(ctx context.Context, key string, r *adminv1.ImportMessageChangeRequest) error {
	if m.progress.values[key] != "" {
		return nil
	}
	r.OperationKey = m.progress.operation(key)
	if _, err := m.importAPI.ImportMessageChange(ctx, operatorRequest(r)); err != nil {
		return err
	}
	return m.progress.putReplayable(key, "done")
}

// history rebuilds reference and membership indexes while replaying the source.
// Completed operations are skipped, but still contribute to reconciliation.
func (m *cliArchiveImport) history(ctx context.Context) error {
	members := map[string]map[string]bool{}
	reactions := map[string]map[string]map[string]bool{}
	// Only adjacent reaction changes share a commit. Flush before any other
	// source event so edits, deletes, posts, and room transitions keep their order.
	var pending []*adminv1.ImportMessageChangeRequest
	var pendingKeys []string

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		if len(pending) > 1 {
			request := &adminv1.ImportReactionChangesRequest{RoomId: pending[0].RoomId}
			for _, r := range pending {
				request.Operations = append(request.Operations, &adminv1.HistoricalReactionOperation{
					MessageId: r.MessageId, OperationKey: r.OperationKey, ActorId: r.ActorId, OccurredAt: r.OccurredAt, Change: r.GetReaction(),
				})
			}
			_, err := m.importAPI.ImportReactionChanges(ctx, operatorRequest(request))
			if err != nil {
				return err
			} else {
				for _, key := range pendingKeys {
					if err := m.progress.putReplayable(key, "done"); err != nil {
						return err
					}
				}
				pending, pendingKeys = nil, nil
				return nil
			}
		}
		for i, r := range pending {
			if err := m.messageChange(ctx, pendingKeys[i], r); err != nil {
				return err
			}
		}
		pending, pendingKeys = nil, nil
		return nil
	}
	var messageBatch []interchange.Event
	batchMessages := map[string]bool{}
	batchReactions := 0
	flushMessages := func() error {
		if len(messageBatch) == 0 {
			return nil
		}
		if err := m.importMessageBatch(ctx, messageBatch); err != nil {
			return err
		}
		messageBatch, batchMessages, batchReactions = nil, map[string]bool{}, 0
		return nil
	}
	err := m.archive.VisitEvents(func(e interchange.Event) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := "event/" + importRef(e.ID)
		room := m.rooms[e.RoomID]
		count := 0
		for _, reaction := range e.Data.Reactions {
			count += len(reaction.UserIDs)
		}
		canBatch := (e.Type == "message.posted" || e.Type == "message.snapshot") && len(e.Data.Content.AssetIDs) == 0 && m.messages[e.Data.MessageID] == "" && !batchMessages[e.Data.MessageID] && m.progress.values[key+"/post"] == "" && count <= core.MaxHistoricalReactionChanges
		if canBatch {
			if err := flush(); err != nil {
				return err
			}
			if len(messageBatch) > 0 && (messageBatch[0].RoomID != e.RoomID || batchReactions+count > core.MaxHistoricalReactionChanges) {
				if err := flushMessages(); err != nil {
					return err
				}
			}
			messageBatch = append(messageBatch, e)
			batchMessages[e.Data.MessageID] = true
			batchReactions += count
			// Keep reconciliation state even before the queued write. On failure
			// the run ends and the source plus journal rebuild all these indexes.
			reactions[e.Data.MessageID] = map[string]map[string]bool{}
			for _, r := range e.Data.Reactions {
				reactions[e.Data.MessageID][r.Emoji] = map[string]bool{}
				for _, user := range r.UserIDs {
					reactions[e.Data.MessageID][r.Emoji][m.users[user]] = true
				}
			}
			if len(messageBatch) == core.MaxHistoricalMessages {
				return flushMessages()
			}
			return nil
		}
		if err := flushMessages(); err != nil {
			return err
		}
		if (e.Type != "reaction.added" && e.Type != "reaction.removed") || (len(pending) > 0 && pending[0].RoomId != room) {
			if err := flush(); err != nil {
				return err
			}
		}
		d := e.Data
		at := archiveTime(e.OccurredAt)
		actor := ""
		if e.ActorID != nil {
			actor = m.users[*e.ActorID]
		}
		if members[room] == nil {
			members[room] = map[string]bool{}
		}
		join := func(user string, present, hidden bool) error {
			r := &adminv1.ImportRoomEventRequest{RoomId: room, ActorId: actor, OccurredAt: at, Hidden: hidden}
			if present {
				r.Change = &adminv1.ImportRoomEventRequest_JoinedUserId{JoinedUserId: user}
			} else {
				r.Change = &adminv1.ImportRoomEventRequest_LeftUserId{LeftUserId: user}
			}
			if err := m.roomChange(ctx, key+"/member/"+user, r); err != nil {
				return err
			}
			members[room][user] = present
			return nil
		}
		react := func(user, emoji string, present bool, when *timestamppb.Timestamp) error {
			if reactions[d.MessageID] == nil {
				reactions[d.MessageID] = map[string]map[string]bool{}
			}
			if reactions[d.MessageID][emoji] == nil {
				reactions[d.MessageID][emoji] = map[string]bool{}
			}
			r := &adminv1.ImportMessageChangeRequest{RoomId: room, MessageId: m.messages[d.MessageID], ActorId: actor, OccurredAt: when, Change: &adminv1.ImportMessageChangeRequest_Reaction{Reaction: &adminv1.HistoricalReactionChange{UserId: user, Emoji: emoji, Present: present}}}
			progressKey := key + "/reaction/" + emoji + "/" + user
			if m.progress.values[progressKey] == "" {
				r.OperationKey = m.progress.operation(progressKey)
				pending = append(pending, r)
				pendingKeys = append(pendingKeys, progressKey)
				if len(pending) == core.MaxHistoricalReactionChanges {
					if err := flush(); err != nil {
						return err
					}
				}
			}
			reactions[d.MessageID][emoji][user] = present
			return nil
		}
		switch e.Type {
		case "message.posted", "message.snapshot", "message.edited":
			id := m.messages[d.MessageID]
			if id == "" {
				id = m.progress.values[key+"/post"]
				if id == "" {
					assets, err := m.messageAssets(ctx, d.MessageID, room, d.Content.AssetIDs)
					if err != nil {
						return err
					}
					created := at
					if e.Type == "message.snapshot" {
						created = archiveTime(d.CreatedAt)
					}
					r := &adminv1.ImportMessageRequest{RoomId: room, AttachmentAssetIds: assets, Message: &adminv1.HistoricalMessage{AuthorId: m.users[d.AuthorID], CreatedAt: created, Body: d.Content.Body.Text, Deleted: d.Content.Status == "deleted", EditedAt: archiveTime(d.EditedAt)}, Retry: &adminv1.ImportMessageRequest_OperationKey{OperationKey: m.progress.operation(key + "/post")}}
					r.Message.SourceActorId = actor
					r.Message.DeletedAt = archiveTime(d.DeletedAt)
					if r.Message.Deleted {
						r.Message.EditedAt = nil
					}
					if d.ThreadID != nil {
						r.Thread = &adminv1.ImportMessageRequest_ThreadRootEventId{ThreadRootEventId: m.messages[*d.ThreadID]}
					}
					if d.ReplyTo != nil {
						r.InReplyTo = m.messages[*d.ReplyTo]
					}
					res, err := m.importAPI.ImportMessage(ctx, operatorRequest(r))
					if err != nil {
						return err
					}
					id = res.Msg.MessageId
					if err = m.progress.putReplayable(key+"/post", id); err != nil {
						return err
					}
				}
				m.messages[d.MessageID] = id
			} else {
				r := &adminv1.ImportMessageChangeRequest{RoomId: room, MessageId: id, ActorId: actor, OccurredAt: at}
				if d.Content.Status == "deleted" {
					r.Change = &adminv1.ImportMessageChangeRequest_Deleted{Deleted: &adminv1.HistoricalDeletion{}}
					r.OccurredAt = archiveTime(d.DeletedAt)
				} else {
					assets, err := m.messageAssets(ctx, d.MessageID, room, d.Content.AssetIDs)
					if err != nil {
						return err
					}
					r.Change = &adminv1.ImportMessageChangeRequest_Edit{Edit: &adminv1.HistoricalMessageEdit{Body: d.Content.Body.Text, AttachmentAssetIds: assets}}
					if e.Type == "message.snapshot" {
						r.OccurredAt = archiveTime(d.EditedAt)
					}
				}
				if err := m.messageChange(ctx, key+"/content", r); err != nil {
					return err
				}
			}
			if e.Type == "message.snapshot" {
				final := map[string]map[string]bool{}
				for _, r := range d.Reactions {
					final[r.Emoji] = map[string]bool{}
					for _, u := range r.UserIDs {
						final[r.Emoji][m.users[u]] = true
					}
				}
				for _, emoji := range sortedImportKeys(reactions[d.MessageID]) {
					for _, user := range sortedImportKeys(reactions[d.MessageID][emoji]) {
						if reactions[d.MessageID][emoji][user] && !final[emoji][user] {
							if err := react(user, emoji, false, nil); err != nil {
								return err
							}
						}
					}
				}
				for _, emoji := range sortedImportKeys(final) {
					for _, user := range sortedImportKeys(final[emoji]) {
						if !reactions[d.MessageID][emoji][user] {
							if err := react(user, emoji, true, nil); err != nil {
								return err
							}
						}
					}
				}
			}
		case "message.deleted":
			return m.messageChange(ctx, key, &adminv1.ImportMessageChangeRequest{RoomId: room, MessageId: m.messages[d.MessageID], ActorId: actor, OccurredAt: at, Change: &adminv1.ImportMessageChangeRequest_Deleted{Deleted: &adminv1.HistoricalDeletion{}}})
		case "reaction.added", "reaction.removed":
			return react(m.users[d.UserID], d.Emoji, e.Type == "reaction.added", at)
		case "thread.created":
			return m.messageChange(ctx, key, &adminv1.ImportMessageChangeRequest{RoomId: room, MessageId: m.messages[d.RootID], ActorId: actor, OccurredAt: at, Change: &adminv1.ImportMessageChangeRequest_CreateThread{CreateThread: &adminv1.HistoricalThreadCreation{}}})
		case "room.member_joined", "room.member_left":
			if err := join(m.users[d.UserID], e.Type == "room.member_joined", false); err != nil {
				return err
			}
			id := m.progress.values[key+"/member/"+m.users[d.UserID]]
			if len(d.Reactions) > 0 && (id == "" || id == "done") {
				return fmt.Errorf("membership reactions require an event ID from ImportRoomEvent; upgrade the destination server; older receipts cannot supply this ID")
			}
			for _, reaction := range d.Reactions {
				// ImportReaction accepts names; CHIEF also permits Unicode.
				emoji, err := core.HistoricalReactionName(reaction.Emoji)
				if err != nil {
					return err
				}
				for _, user := range reaction.UserIDs {
					progressKey := key + "/reaction/" + reaction.Emoji + "/" + m.users[user]
					if m.progress.values[progressKey] != "" {
						continue
					}
					_, err := m.importAPI.ImportReaction(ctx, operatorRequest(&adminv1.ImportReactionRequest{RoomId: room, MessageEventId: id, UserId: m.users[user], Emoji: emoji}))
					if err != nil {
						return err
					}
					if err = m.progress.put(progressKey, "done"); err != nil {
						return err
					}
				}
			}
		case "room.membership_snapshot":
			final := map[string]bool{}
			for _, id := range d.UserIDs {
				final[m.users[id]] = true
			}
			for _, id := range sortedImportKeys(members[room]) {
				if members[room][id] && !final[id] {
					if err := join(id, false, true); err != nil {
						return err
					}
				}
			}
			for _, id := range sortedImportKeys(final) {
				if !members[room][id] {
					if err := join(id, true, true); err != nil {
						return err
					}
				}
			}
		default:
			r := &adminv1.ImportRoomEventRequest{RoomId: room, ActorId: actor, OccurredAt: at}
			switch e.Type {
			case "room.name_changed":
				r.Change = &adminv1.ImportRoomEventRequest_Name{Name: m.channel(d.Value)}
			case "room.topic_changed":
				r.Change = &adminv1.ImportRoomEventRequest_Topic{Topic: d.Value}
			case "room.purpose_changed":
				r.Change = &adminv1.ImportRoomEventRequest_Purpose{Purpose: d.Value}
			case "room.archived", "room.unarchived":
				r.Change = &adminv1.ImportRoomEventRequest_Archived{Archived: e.Type == "room.archived"}
			}
			return m.roomChange(ctx, key, r)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := flushMessages(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	for _, r := range m.archive.Rooms {
		for i, change := range []*adminv1.ImportRoomEventRequest{
			{Change: &adminv1.ImportRoomEventRequest_Name{Name: m.channel(r.Name)}},
			{Change: &adminv1.ImportRoomEventRequest_Topic{Topic: r.Topic}},
			{Change: &adminv1.ImportRoomEventRequest_Purpose{Purpose: r.Purpose}},
			{Change: &adminv1.ImportRoomEventRequest_Archived{Archived: r.Archived}},
		} {
			change.RoomId = m.rooms[r.ID]
			change.Hidden = true
			if err := m.roomChange(ctx, "final/"+importRef(r.ID)+"/"+string(rune('0'+i)), change); err != nil {
				return err
			}
		}
	}
	return nil
}
