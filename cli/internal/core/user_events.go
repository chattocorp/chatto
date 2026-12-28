package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

const maxUserMutationRetries = 5

func (c *ChattoCore) appendUserEvent(ctx context.Context, userID string, event *evtv1.Event, filter string, check func() error) (uint64, error) {
	return c.appendUserEventWithDecision(ctx, userID, event, filter, nil, check)
}

// appendUserProfileEvent appends event only if the account still exists at the
// same user position, so that a deletion that commits first wins.
func (c *ChattoCore) appendUserProfileEvent(ctx context.Context, userID string, event *evtv1.Event) error {
	_, err := c.appendUserEvent(ctx, userID, event, "", func() error {
		_, err := c.GetUser(ctx, userID)
		return err
	})
	return err
}

func (c *ChattoCore) appendUserEventWithDecision(ctx context.Context, userID string, event *evtv1.Event, filter string, decision *caseDecision, check func() error) (uint64, error) {
	if filter == "" {
		filter = evtstream.UserAggregate(userID).AllEventsFilter()
	}
	subject := evtstream.UserAggregate(userID).SubjectFor(event)

	return retryOnConflict(ctx, "append user event", nil, func(int) (uint64, error) {
		filterSeq, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
		if err != nil {
			return 0, fmt.Errorf("read user OCC filter seq: %w", err)
		}
		if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(filter, filterSeq)); err != nil {
			return 0, fmt.Errorf("wait for user projection: %w", err)
		}
		if err := c.userModel.waitForUserAuthCurrent(ctx, "user mutation"); err != nil {
			return 0, fmt.Errorf("wait for user auth projection: %w", err)
		}
		if check != nil {
			if err := check(); err != nil {
				return 0, stopRetry(err)
			}
		}

		expect := events.ExpectFilterSeq(filter, filterSeq)
		var seq uint64
		if decision == nil {
			seq, err = c.EventPublisher.AppendAt(ctx, subject, event, expect)
		} else {
			entries := []evtstream.BatchEntry{{Subject: subject, Event: event, Expect: expect}}
			seqs, commitErr := decision.commit(ctx, c.EventPublisher, entries)
			if commitErr != nil {
				return 0, commitErr
			}
			seq = seqs[0]
		}
		if err != nil {
			return 0, err
		}
		if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(subject, seq)); err != nil {
			return 0, fmt.Errorf("wait for user projection: %w", err)
		}
		if isUserAuthEvent(event) {
			if err := c.userModel.waitForUserAuth(ctx, events.SubjectPosition(subject, seq)); err != nil {
				return 0, fmt.Errorf("wait for user auth projection: %w", err)
			}
		}
		return seq, nil
	})
}

func (c *ChattoCore) appendUserBatch(ctx context.Context, userID string, entries []evtstream.BatchEntry, filter string, check func() error) (uint64, error) {
	return c.appendUserBatchAttempts(ctx, userID, entries, filter, check, maxUserMutationRetries)
}

// appendUserBatchOnce preserves OCC conflicts for interactive commands whose
// intent must be refreshed instead of replayed after an intervening write.
func (c *ChattoCore) appendUserBatchOnce(ctx context.Context, userID string, entries []evtstream.BatchEntry, filter string, check func() error) (uint64, error) {
	return c.appendUserBatchAttempts(ctx, userID, entries, filter, check, 1)
}

func (c *ChattoCore) appendUserBatchAttempts(ctx context.Context, userID string, entries []evtstream.BatchEntry, filter string, check func() error, attempts int) (uint64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	if filter == "" {
		filter = evtstream.UserAggregate(userID).AllEventsFilter()
	}

	for attempt := range attempts {
		filterSeq, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
		if err != nil {
			return 0, fmt.Errorf("read user OCC filter seq: %w", err)
		}
		if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(filter, filterSeq)); err != nil {
			return 0, fmt.Errorf("wait for user projection: %w", err)
		}
		if err := c.userModel.waitForUserAuthCurrent(ctx, "user mutation"); err != nil {
			return 0, fmt.Errorf("wait for user auth projection: %w", err)
		}
		if check != nil {
			if err := check(); err != nil {
				return 0, err
			}
		}

		chunk := append([]evtstream.BatchEntry(nil), entries...)
		chunk[0].Expect = events.ExpectFilterSeq(filter, filterSeq)

		seqs, err := c.EventPublisher.AppendBatch(ctx, chunk)
		if err == nil {
			lastDomainIndex := len(chunk) - 1
			lastSeq := seqs[lastDomainIndex]
			lastSubject := chunk[lastDomainIndex].Subject
			if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(lastSubject, lastSeq)); err != nil {
				return 0, fmt.Errorf("wait for user projection: %w", err)
			}
			for i, entry := range slices.Backward(chunk) {
				if isUserAuthEvent(entry.Event) {
					if err := c.userModel.waitForUserAuth(ctx, events.SubjectPosition(entry.Subject, seqs[i])); err != nil {
						return 0, fmt.Errorf("wait for user auth projection: %w", err)
					}
					break
				}
			}
			return lastSeq, nil
		}
		if !errors.Is(err, events.ErrConflict) {
			return 0, err
		}
		if attempt+1 >= attempts {
			break
		}

		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(time.Duration(1<<attempt) * time.Millisecond):
		}
	}
	return 0, fmt.Errorf("user batch OCC conflict after %d attempts: %w", attempts, events.ErrConflict)
}

func isUserAuthEvent(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated,
		*evtv1.Event_BotApiKeyCreated,
		*evtv1.Event_BotApiKeyRotated,
		*evtv1.Event_PersonalApiKeyCreated,
		*evtv1.Event_PersonalApiKeyRevoked,
		*evtv1.Event_BotApiKeyAdded,
		*evtv1.Event_BotApiKeyRevoked,
		*evtv1.Event_BotOwnerReassigned,
		*evtv1.Event_UserPasswordHashChanged,
		*evtv1.Event_UserSessionsRevoked,
		*evtv1.Event_UserOidcSubjectLinked,
		*evtv1.Event_UserExternalIdentityLinked,
		*evtv1.Event_UserExternalIdentityUnlinked,
		*evtv1.Event_OauthConsentGranted,
		*evtv1.Event_UserAccountDeleted,
		*evtv1.Event_UserAccountDeactivationChanged,
		*evtv1.Event_UserKeyShreddingRequested,
		*evtv1.Event_UserKeyShredded:
		return true
	default:
		return false
	}
}

func (c *ChattoCore) appendUserBatchWithMentionableCheck(ctx context.Context, userID string, entries []evtstream.BatchEntry, check func() error) (uint64, error) {
	return c.appendUserBatchWithMentionableCheckAttempts(ctx, userID, entries, check, maxUserMutationRetries)
}

func (c *ChattoCore) appendUserBatchWithMentionableCheckOnce(ctx context.Context, userID string, entries []evtstream.BatchEntry, check func() error) (uint64, error) {
	return c.appendUserBatchWithMentionableCheckAttempts(ctx, userID, entries, check, 1)
}

func (c *ChattoCore) appendUserBatchWithMentionableCheckAttempts(ctx context.Context, userID string, entries []evtstream.BatchEntry, check func() error, attempts int) (uint64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	result, err := c.appendUserBatchWithMentionableCompose(ctx, userID, attempts, func() ([]evtstream.BatchEntry, error) {
		if check != nil {
			if err := check(); err != nil {
				return nil, err
			}
		}
		return entries, nil
	})
	if err != nil {
		return 0, err
	}
	return result.seq, nil
}

// A failed projection wait or a lost commit acknowledgement does not prove
// that a write failed. Keep any keys needed by possibly committed facts.
type userBatchResult struct {
	seq              uint64
	mayHaveCommitted bool
}

// appendUserBatchWithMentionableCompose rebuilds facts after each stream-wide
// OCC conflict. The composer may read caught-up projections to choose the batch.
func (c *ChattoCore) appendUserBatchWithMentionableCompose(ctx context.Context, userID string, attempts int, compose func() ([]evtstream.BatchEntry, error)) (userBatchResult, error) {
	filter := evtstream.EventSubjectFilter()

	for attempt := range attempts {
		filterSeq, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
		if err != nil {
			return userBatchResult{}, fmt.Errorf("read mentionable OCC filter seq: %w", err)
		}
		if err := c.mentionables.waitFor(ctx, events.SubjectPosition(filter, filterSeq)); err != nil {
			return userBatchResult{}, fmt.Errorf("wait for mentionables projection: %w", err)
		}
		if err := c.userModel.waitForUsersCurrent(ctx, "user mutation", evtstream.UserSubjectFilter()); err != nil {
			return userBatchResult{}, fmt.Errorf("wait for user projection: %w", err)
		}
		if c.invitationModel != nil {
			if err := c.invitationModel.projection.Projector().WaitForCurrent(ctx); err != nil {
				return userBatchResult{}, fmt.Errorf("wait for invitation projection: %w", err)
			}
		}
		if err := c.userModel.waitForUserAuthCurrent(ctx, "user mutation"); err != nil {
			return userBatchResult{}, fmt.Errorf("wait for user auth projection: %w", err)
		}
		entries, err := compose()
		if err != nil {
			return userBatchResult{}, err
		}
		if len(entries) == 0 {
			return userBatchResult{}, nil
		}
		chunk := append([]evtstream.BatchEntry(nil), entries...)
		chunk[0].Expect = events.ExpectFilterSeq(filter, filterSeq)

		seqs, err := c.EventPublisher.AppendBatch(ctx, chunk)
		if err == nil {
			lastDomainIndex := len(chunk) - 1
			lastSeq := seqs[lastDomainIndex]
			committed := userBatchResult{seq: lastSeq, mayHaveCommitted: true}
			lastSubject := chunk[lastDomainIndex].Subject
			for i, entry := range slices.Backward(chunk) {
				if _, ok := evtstream.ParseUserSubject(entry.Subject); ok {
					if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(entry.Subject, seqs[i])); err != nil {
						return committed, fmt.Errorf("wait for user projection: %w", err)
					}
					break
				}
			}
			if err := c.mentionables.waitFor(ctx, events.SubjectPosition(lastSubject, lastSeq)); err != nil {
				return committed, fmt.Errorf("wait for mentionables projection: %w", err)
			}
			for i, entry := range slices.Backward(chunk) {
				if isUserAuthEvent(entry.Event) {
					if err := c.userModel.waitForUserAuth(ctx, events.SubjectPosition(entry.Subject, seqs[i])); err != nil {
						return committed, fmt.Errorf("wait for user auth projection: %w", err)
					}
					break
				}
			}
			return committed, nil
		}
		if !errors.Is(err, events.ErrConflict) {
			return userBatchResult{mayHaveCommitted: true}, err
		}
		if attempt+1 >= attempts {
			break
		}

		select {
		case <-ctx.Done():
			return userBatchResult{}, ctx.Err()
		case <-time.After(mentionableRetryDelay(attempt)):
		}
	}
	return userBatchResult{}, fmt.Errorf("mentionable user batch OCC conflict after %d attempts: %w", attempts, events.ErrConflict)
}
