package connectapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
)

// RealtimeMinimumCursorHeader asks any authenticated unary ConnectRPC procedure
// to wait until the serving replica's content view includes at least this
// opaque realtime boundary. It is not a historical read or an asynchronous
// effect barrier. Public and unauthenticated procedures cannot use this header.
// An expired cursor is already satisfied and does not fail the request.
const RealtimeMinimumCursorHeader = "Chatto-Realtime-Minimum-Cursor"

func (a *API) realtimeConsistencyInterceptor() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			cursor := strings.TrimSpace(req.Header().Get(RealtimeMinimumCursorHeader))
			if cursor == "" {
				return next(ctx, req)
			}
			caller, err := requireCaller(ctx)
			if err != nil {
				return nil, err
			}
			if err := a.core.WaitForRealtimeCursor(ctx, caller.UserID, cursor); err != nil {
				switch {
				case errors.Is(err, core.ErrRealtimeCursorInvalid):
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid realtime minimum cursor"))
				case errors.Is(err, context.Canceled):
					return nil, connect.NewError(connect.CodeCanceled, errors.New("realtime consistency wait canceled"))
				case errors.Is(err, context.DeadlineExceeded):
					return nil, connect.NewError(connect.CodeDeadlineExceeded, errors.New("realtime consistency wait timed out"))
				default:
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("realtime consistency boundary unavailable"))
				}
			}
			// A privilege can expire while the handler is assembling rows.
			// Never stamp an elevated read with the later ordinary scope.
			scope := a.checkpointScope(ctx, caller.UserID)
			resp, err := next(ctx, req)
			if err == nil && scope != "" && resp != nil && reusableResponse(resp.Any(), time.Now()) {
				resp.Header().Set(RealtimeReadTagHeader, readTag(scope, cursor))
			}
			return resp, err
		}
	})
}
