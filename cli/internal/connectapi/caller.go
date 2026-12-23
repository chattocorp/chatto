package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
)

// Caller is the authenticated identity available to ConnectRPC handlers.
// Keep this intentionally narrow: operation models should receive only the
// actor identity they need, not the full user profile resolved at the HTTP edge.
type Caller = authctx.Principal

func requireCaller(ctx context.Context) (Caller, error) {
	caller, ok := authn.GetInfo(ctx).(Caller)
	principal, state := authctx.PrincipalForContext(ctx)
	if !ok || !caller.IsAccount() || state == authctx.PrincipalInvalid || (state == authctx.PrincipalValid && principal != caller) {
		return Caller{}, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	return caller, nil
}
