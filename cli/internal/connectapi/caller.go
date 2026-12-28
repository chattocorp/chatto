package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
)

// Caller is the authenticated identity available to ConnectRPC handlers.
// Keep this intentionally narrow: operation models should receive only the
// actor identity they need, not the full user profile resolved at the HTTP edge.
type Caller = authctx.Principal

func requirePrincipal(ctx context.Context) (Caller, error) {
	caller, ok := authn.GetInfo(ctx).(Caller)
	principal, state := authctx.PrincipalForContext(ctx)
	if ok && state == authctx.PrincipalValid && caller == principal {
		return caller, nil
	}
	if !ok || state != authctx.PrincipalAbsent || !caller.IsAccount() {
		return Caller{}, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	return caller, nil
}

func requireCaller(ctx context.Context) (Caller, error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return Caller{}, err
	}
	if !caller.IsAccount() {
		return Caller{}, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	return caller, nil
}

// targetActorID supplies the event actor only after principal validation.
// The actor ID itself never grants system authority.
func targetActorID(caller Caller) string {
	if caller.Kind == authctx.PrincipalSystem {
		return core.SystemActorID
	}
	return caller.UserID
}

// requireSystem gates sensitive selectors and commands independently of roles.
func requireSystem(ctx context.Context) error {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return err
	}
	if caller.Kind != authctx.PrincipalSystem {
		return core.ErrPermissionDenied
	}
	return nil
}
