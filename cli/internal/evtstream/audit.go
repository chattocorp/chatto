package evtstream

import (
	"context"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/proto"
)

// The authenticated principal owns the audit name, even for an import
// with a mapped historical actor. Never mutate the caller's event on retry.
func auditEvent(ctx context.Context, e *evtv1.Event) *evtv1.Event {
	p, state := authctx.PrincipalForContext(ctx)
	name := ""
	if state == authctx.PrincipalValid && p.Kind == authctx.PrincipalSystem {
		name = p.SystemKeyName
	}
	if e == nil || e.SystemApiKeyName == name {
		return e
	}
	copy := proto.CloneOf(e)
	copy.SystemApiKeyName = name
	return copy
}

func (p *Publisher) AppendEventually(ctx context.Context, subject string, e *evtv1.Event) (uint64, error) {
	return p.TypedEventLog.AppendEventually(ctx, subject, auditEvent(ctx, e))
}

func (p *Publisher) AppendAt(ctx context.Context, subject string, e *evtv1.Event, expect events.Expectation) (uint64, error) {
	return p.TypedEventLog.AppendAt(ctx, subject, auditEvent(ctx, e), expect)
}

func (p *Publisher) AppendBatch(ctx context.Context, entries []BatchEntry) ([]uint64, error) {
	out := entries
	cloned := false
	for i, entry := range entries {
		if e := auditEvent(ctx, entry.Event); e != entry.Event {
			if !cloned {
				out = slices.Clone(entries)
				cloned = true
			}
			out[i].Event = e
		}
	}
	return p.TypedEventLog.AppendBatch(ctx, out)
}

func (p *Publisher) ExecuteMutation(ctx context.Context, boundary events.MutationBoundary, decide func(context.Context, events.MutationAttempt) ([]MutationEntry, error)) (events.MutationResult, error) {
	if decide == nil {
		return events.MutationResult{}, events.ErrInvalidMutationDecision
	}
	return p.TypedEventLog.ExecuteMutation(ctx, boundary, func(attemptCtx context.Context, attempt events.MutationAttempt) ([]MutationEntry, error) {
		entries, err := decide(attemptCtx, attempt)
		if err != nil {
			return nil, err
		}
		out := slices.Clone(entries)
		for i, entry := range entries {
			out[i].Event = auditEvent(ctx, entry.Event)
		}
		return out, nil
	})
}
