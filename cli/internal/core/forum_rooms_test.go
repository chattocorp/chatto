package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

const (
	forumFormat   = evtv1.RoomFormat_ROOM_FORMAT_FORUM
	chatFormat    = evtv1.RoomFormat_ROOM_FORMAT_CHAT
	requiredMode  = evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED
	enabledMode   = evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED
	encouragedMod = evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED
)

// forumFixture creates a Forum room with one joined member.
func forumFixture(t *testing.T, c *ChattoCore, ctx context.Context, name string) (*evtv1.Event, string, string) {
	t.Helper()
	user := mustCreateUser(t, ctx, c, SystemActorID, name+"-user", "Forum User", "password123")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", name, "", WithRoomFormat(forumFormat))
	_, err := c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: user.Id, RoomID: room.Id, Body: "first topic", ThreadTitle: "  First topic  ",
	})
	require.NoError(t, err)
	return root.Event, room.Id, user.Id
}

// waitForThreadTitleErasure waits until every thread_title_erasure job has
// succeeded. Reads of the title subject must not race the job's deletions.
func waitForThreadTitleErasure(t *testing.T, c *ChattoCore, ctx context.Context, minJobs int) {
	t.Helper()
	require.Eventually(t, func() bool {
		jobs := jobsOfType(t, ctx, c, jobTypeThreadTitleErasure)
		for _, job := range jobs {
			if job.Status != jobqueue.Succeeded {
				return false
			}
		}
		return len(jobs) >= minJobs
	}, 5*time.Second, 10*time.Millisecond)
}

func TestForumRoomForcesRequiredThreading(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "forum-create", "", WithRoomFormat(forumFormat))
	require.Equal(t, forumFormat, room.Format)
	require.Equal(t, requiredMode, room.GetThreadingMode())

	_, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "forum-create-enabled", "",
		WithRoomFormat(forumFormat), WithRoomThreadingMode(enabledMode))
	require.ErrorIs(t, err, ErrInvalidArgument)

	chat := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "chat-to-forum", "")
	manager := mustCreateUser(t, ctx, c, SystemActorID, "forum-format-manager", "Manager", "password123")
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, chat.Id, manager.Id, PermRoomManage))
	forum := forumFormat
	updated, err := c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: chat.Id, Format: &forum})
	require.NoError(t, err)
	require.Equal(t, forumFormat, updated.Format)
	require.Equal(t, requiredMode, updated.GetThreadingMode(), "the format change sets Required in the same batch")

	mode := encouragedMod
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: chat.Id, ThreadingMode: &mode})
	require.ErrorIs(t, err, ErrInvalidArgument, "a Forum room keeps Required")

	back := chatFormat
	updated, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: chat.Id, Format: &back})
	require.NoError(t, err)
	require.Equal(t, chatFormat, updated.Format)
	require.Equal(t, requiredMode, updated.GetThreadingMode(), "Forum to Chat keeps the threading mode")

	updated, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: chat.Id, ThreadingMode: &mode})
	require.NoError(t, err)
	require.Equal(t, encouragedMod, updated.GetThreadingMode())

	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: chat.Id, Format: &forum})
	require.NoError(t, err)
	enabled := enabledMode
	updated, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: manager.Id, RoomID: chat.Id, Format: &back, ThreadingMode: &enabled,
	})
	require.NoError(t, err, "one settings request can leave Forum and select another mode")
	require.Equal(t, chatFormat, updated.Format)
	require.Equal(t, enabledMode, updated.GetThreadingMode())
}

func TestForumRoomPostRules(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	root, roomID, userID := forumFixture(t, c, ctx, "forum-posts")

	title, ok, err := c.ThreadTitle(ctx, root.Id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "First topic", title, "titles are trimmed")
	require.True(t, c.GetThreadMetadata(root.Id).Exists)

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{ActorID: userID, RoomID: roomID, Body: "untitled topic"})
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "too long", ThreadTitle: strings.Repeat("x", ThreadTitleMaxLength+1),
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "line break", ThreadTitle: "a\nb",
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "titled reply", ThreadRootEventID: root.Id, InReplyTo: root.Id, ThreadTitle: "nope",
	})
	require.ErrorIs(t, err, ErrInvalidArgument, "only a post that starts a thread can set a title")

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "echo", ThreadRootEventID: root.Id, InReplyTo: root.Id, AlsoSendToChannel: true,
	})
	require.ErrorIs(t, err, ErrRoomThreadingPolicy)

	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "reply", ThreadRootEventID: root.Id, InReplyTo: root.Id,
	})
	require.NoError(t, err)
}

func TestChatRoomThreadTitleIsOptional(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, c, SystemActorID, "chat-title-user", "Chat Title User", "password123")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "chat-title", "")
	_, err := c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	plain, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: user.Id, RoomID: room.Id, Body: "plain root"})
	require.NoError(t, err)
	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: user.Id, RoomID: room.Id, Body: "titled without thread", ThreadTitle: "Title",
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	titled, err := c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: user.Id, RoomID: room.Id, Body: "titled root", CreateThread: true, ThreadTitle: "Chat topic",
	})
	require.NoError(t, err)
	title, ok, err := c.ThreadTitle(ctx, titled.Event.Id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Chat topic", title)

	_, ok, err = c.ThreadTitle(ctx, plain.Event.Id)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, c.UpdateThreadTitle(ctx, user.Id, room.Id, titled.Event.Id, ""))
	_, ok, err = c.ThreadTitle(ctx, titled.Event.Id)
	require.NoError(t, err)
	require.False(t, ok, "a chat thread title can be cleared")

	err = c.UpdateThreadTitle(ctx, user.Id, room.Id, plain.Event.Id, "No thread yet")
	require.ErrorIs(t, err, ErrMessageNotFound, "a title needs an established thread")
}

func TestUpdateThreadTitleAuthority(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	root, roomID, authorID := forumFixture(t, c, ctx, "forum-title-authority")
	other := mustCreateUser(t, ctx, c, SystemActorID, "forum-title-other", "Other", "password123")
	_, err := c.JoinRoom(ctx, other.Id, KindChannel, other.Id, roomID)
	require.NoError(t, err)

	require.NoError(t, c.UpdateThreadTitle(ctx, authorID, roomID, root.Id, "Renamed by author"))
	require.ErrorIs(t, c.UpdateThreadTitle(ctx, other.Id, roomID, root.Id, "Hijacked"), ErrPermissionDenied)
	require.ErrorIs(t, c.UpdateThreadTitle(ctx, authorID, roomID, root.Id, "  "), ErrInvalidArgument,
		"a Forum topic keeps its title")

	expired := func() time.Time { return root.GetCreatedAt().AsTime().Add(MessageEditWindow).Add(time.Nanosecond) }
	require.ErrorIs(t, c.updateThreadTitle(ctx, authorID, roomID, root.Id, "Too late", expired), ErrEditWindowExpired)

	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, roomID, other.Id, PermMessageManage))
	require.NoError(t, c.updateThreadTitle(ctx, other.Id, roomID, root.Id, "Renamed by manager", expired))
	title, ok, err := c.ThreadTitle(ctx, root.Id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Renamed by manager", title)

	before := c.roomModel.threads.Projection().CurrentTitle(root.Id)
	require.NoError(t, c.UpdateThreadTitle(ctx, other.Id, roomID, root.Id, "Renamed by manager"))
	require.Equal(t, before, c.roomModel.threads.Projection().CurrentTitle(root.Id), "an unchanged title writes no event")
	waitForThreadTitleErasure(t, c, ctx, 3)
	changes, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventThreadTitleChanged))
	require.NoError(t, err)
	for _, change := range changes {
		require.Equal(t, authorID, change.GetThreadTitleChanged().GetKeyOwnerId(), "the root author owns the title key")
	}

	require.NoError(t, c.DeleteMessage(ctx, authorID, KindChannel, roomID, root.Id))
	_, ok, err = c.ThreadTitle(ctx, root.Id)
	require.NoError(t, err)
	require.False(t, ok, "a retracted root has no title")
	require.ErrorIs(t, c.UpdateThreadTitle(ctx, other.Id, roomID, root.Id, "After delete"), ErrMessageNotFound)
}

func TestThreadTitleErasureAndShredding(t *testing.T) {
	c := setupTestCoreWithEncryption(t)
	ctx := testContext(t)
	root, roomID, authorID := forumFixture(t, c, ctx, "forum-title-erasure")

	require.NoError(t, c.UpdateThreadTitle(ctx, authorID, roomID, root.Id, "Second title"))
	waitForThreadTitleErasure(t, c, ctx, 2)

	subject := evtstream.RoomAggregate(roomID).Subject(evtstream.EventThreadTitleChanged)
	require.Eventually(t, func() bool {
		changes, _, err := c.EventPublisher.SubjectEvents(ctx, subject)
		return err == nil && len(changes) == 1
	}, 5*time.Second, 10*time.Millisecond, "the replaced title fact is erased")

	title, ok, err := c.ThreadTitle(ctx, root.Id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Second title", title)

	require.NoError(t, c.DeleteUserEncryptionKeyAs(ctx, authorID, authorID))
	_, ok, err = c.ThreadTitle(ctx, root.Id)
	require.NoError(t, err)
	require.False(t, ok, "shredding the root author removes the title")
}

func TestListRoomThreads(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	first, roomID, userID := forumFixture(t, c, ctx, "forum-list")
	second, err := c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "second topic", ThreadTitle: "Second topic",
	})
	require.NoError(t, err)
	third, err := c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "third topic", ThreadTitle: "Third topic",
	})
	require.NoError(t, err)
	_, err = c.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: userID, RoomID: roomID, Body: "bump", ThreadRootEventID: first.Id, InReplyTo: first.Id,
	})
	require.NoError(t, err)

	roots := func(page *FollowedThreadsPage) []string {
		ids := make([]string, 0, len(page.Threads))
		for _, thread := range page.Threads {
			ids = append(ids, thread.ThreadRootEventID)
		}
		return ids
	}

	page, err := c.ListRoomThreads(ctx, userID, roomID, ThreadOrderCreated, 0, 0)
	require.NoError(t, err)
	require.Equal(t, []string{third.Event.Id, second.Event.Id, first.Id}, roots(page))
	require.Equal(t, 3, page.TotalCount)

	page, err = c.ListRoomThreads(ctx, userID, roomID, ThreadOrderActivity, 0, 0)
	require.NoError(t, err)
	require.Equal(t, first.Id, roots(page)[0], "a reply moves its thread to the top")

	page, err = c.ListRoomThreads(ctx, userID, roomID, ThreadOrderCreated, 2, 1)
	require.NoError(t, err)
	require.Equal(t, []string{second.Event.Id, first.Id}, roots(page))
	require.False(t, page.HasMore)
	page, err = c.ListRoomThreads(ctx, userID, roomID, ThreadOrderCreated, 1, 0)
	require.NoError(t, err)
	require.True(t, page.HasMore)

	require.NoError(t, c.DeleteMessage(ctx, userID, KindChannel, roomID, second.Event.Id))
	page, err = c.ListRoomThreads(ctx, userID, roomID, ThreadOrderCreated, 0, 0)
	require.NoError(t, err)
	require.Equal(t, []string{third.Event.Id, first.Id}, roots(page), "a retracted root is omitted")

	outsider := mustCreateUser(t, ctx, c, SystemActorID, "forum-list-outsider", "Outsider", "password123")
	_, err = c.ListRoomThreads(ctx, outsider.Id, roomID, ThreadOrderCreated, 0, 0)
	require.ErrorIs(t, err, ErrNotRoomMember)

	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, roomID, userID, PermMessageRead))
	_, err = c.ListRoomThreads(ctx, userID, roomID, ThreadOrderCreated, 0, 0)
	require.ErrorIs(t, err, ErrPermissionDenied)
}
