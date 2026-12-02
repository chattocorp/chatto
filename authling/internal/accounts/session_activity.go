package accounts

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/authling/internal/ids"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RecordSignIn appends a SignedInEvent for an account whose credential was
// just verified. Call it before the browser session is created: a sign-in
// without a durable record must fail. It returns ErrInvalidCredentials when
// the account is unknown or deleted.
func (s *Service) RecordSignIn(ctx context.Context, accountID string, method corev1.SignInMethod) error {
	return s.recordSessionActivity(ctx, accountID, func(id string, createdAt *timestamppb.Timestamp) *corev1.Event {
		return &corev1.Event{Id: id, CreatedAt: createdAt, Event: &corev1.Event_SignedIn{SignedIn: &corev1.SignedInEvent{AccountId: accountID, Method: method}}}
	})
}

// RecordSignOut appends a SignedOutEvent after the account's owner signed out
// a browser session. It returns ErrInvalidCredentials when the account is
// unknown or deleted.
func (s *Service) RecordSignOut(ctx context.Context, accountID string) error {
	return s.recordSessionActivity(ctx, accountID, func(id string, createdAt *timestamppb.Timestamp) *corev1.Event {
		return &corev1.Event{Id: id, CreatedAt: createdAt, Event: &corev1.Event_SignedOut{SignedOut: &corev1.SignedOutEvent{AccountId: accountID}}}
	})
}

// recordSessionActivity appends one audit-only session fact at the account
// tail. The account must be active at that tail; account OCC rejects the
// append when another event, such as an erasure request, lands first.
func (s *Service) recordSessionActivity(ctx context.Context, accountID string, build func(string, *timestamppb.Timestamp) *corev1.Event) error {
	if _, ok := s.Get(accountID); !ok {
		return ErrInvalidCredentials
	}
	eventID, err := ids.New("evt")
	if err != nil {
		return err
	}
	event := build(eventID, timestamppb.Now())
	for range 5 {
		tail, err := s.publisher.AccountTail(ctx, accountID)
		if err != nil {
			return err
		}
		if err := s.RequireActive(ctx, accountID); err != nil {
			return err
		}
		position, err := s.publisher.AppendSessionActivity(ctx, event, tail)
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			return fmt.Errorf("commit session activity: %w", err)
		}
		if err := s.handle.Projector().WaitFor(ctx, position); err != nil {
			return fmt.Errorf("wait for session activity: %w", err)
		}
		return nil
	}
	return fmt.Errorf("session activity conflict")
}

// sessionActivityAccount returns the account of a sign-in or sign-out fact,
// or empty for any other event.
func sessionActivityAccount(event *corev1.Event) string {
	switch payload := event.GetEvent().(type) {
	case *corev1.Event_SignedIn:
		return payload.SignedIn.GetAccountId()
	case *corev1.Event_SignedOut:
		return payload.SignedOut.GetAccountId()
	}
	return ""
}
