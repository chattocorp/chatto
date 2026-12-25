package cmd

import (
	"context"
	"errors"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/interchange"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
)

// importMessageBatch owns source references. Only mapped resources and earlier
// operation keys cross the import API. Each message and reaction retains the
// same journal key and server receipt arguments as the individual-call path.
func (m *cliArchiveImport) importMessageBatch(ctx context.Context, source []interchange.Event) error {
	request := &adminv1.ImportMessagesRequest{RoomId: m.rooms[source[0].RoomID]}
	local := map[string]string{}
	postKeys := make([]string, len(source))
	reactionKeys := make([][]string, len(source))
	for i, e := range source {
		d := e.Data
		key := "event/" + importRef(e.ID)
		postKeys[i] = key + "/post"
		at := archiveTime(e.OccurredAt)
		if e.Type == "message.snapshot" {
			at = archiveTime(d.CreatedAt)
		}
		message := &adminv1.HistoricalMessage{AuthorId: m.users[d.AuthorID], CreatedAt: at, EditedAt: archiveTime(d.EditedAt), Body: d.Content.Body.Text, Deleted: d.Content.Status == "deleted", DeletedAt: archiveTime(d.DeletedAt)}
		if message.Deleted {
			message.EditedAt = nil
		}
		if e.ActorID != nil {
			message.SourceActorId = m.users[*e.ActorID]
		}
		item := &adminv1.HistoricalMessageOperation{Message: message, OperationKey: m.progress.operation(postKeys[i])}
		if d.ThreadID != nil {
			if id := m.messages[*d.ThreadID]; id != "" {
				item.Thread = &adminv1.HistoricalMessageOperation_ThreadRootEventId{ThreadRootEventId: id}
			} else if key := local[*d.ThreadID]; key != "" {
				item.Thread = &adminv1.HistoricalMessageOperation_ThreadRootOperationKey{ThreadRootOperationKey: key}
			} else {
				return errors.New("import: unresolved batch thread root")
			}
		}
		if d.ReplyTo != nil {
			if id := m.messages[*d.ReplyTo]; id != "" {
				item.Reply = &adminv1.HistoricalMessageOperation_InReplyTo{InReplyTo: id}
			} else if key := local[*d.ReplyTo]; key != "" {
				item.Reply = &adminv1.HistoricalMessageOperation_InReplyToOperationKey{InReplyToOperationKey: key}
			} else {
				return errors.New("import: unresolved batch reply target")
			}
		}
		local[d.MessageID] = item.OperationKey
		final := map[string]map[string]bool{}
		for _, reaction := range d.Reactions {
			final[reaction.Emoji] = map[string]bool{}
			for _, user := range reaction.UserIDs {
				final[reaction.Emoji][m.users[user]] = true
			}
		}
		for _, emoji := range sortedImportKeys(final) {
			for _, user := range sortedImportKeys(final[emoji]) {
				rkey := key + "/reaction/" + emoji + "/" + user
				reactionKeys[i] = append(reactionKeys[i], rkey)
				item.Reactions = append(item.Reactions, &adminv1.HistoricalMessageReaction{OperationKey: m.progress.operation(rkey), ActorId: message.SourceActorId, Change: &adminv1.HistoricalReactionChange{UserId: user, Emoji: emoji, Present: true}})
			}
		}
		request.Operations = append(request.Operations, item)
	}
	response, err := m.importAPI.ImportMessages(ctx, operatorRequest(request))
	if err != nil {
		return err
	}
	if len(response.Msg.MessageIds) != len(source) {
		return errors.New("import: incomplete message batch response")
	}
	if slices.Contains(response.Msg.MessageIds, "") {
		return errors.New("import: missing message batch identity")
	}
	for i, message := range response.Msg.MessageIds {
		m.messages[source[i].Data.MessageID] = message
		if err := m.progress.putReplayable(postKeys[i], message); err != nil {
			return err
		}
		for _, key := range reactionKeys[i] {
			if err := m.progress.putReplayable(key, "done"); err != nil {
				return err
			}
		}
	}
	return nil
}
