// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

// SyncUsers is not implemented yet.
func (s *userService) SyncUsers(ctx context.Context, req *connect.Request[apiv1.SyncUsersRequest]) (*connect.Response[apiv1.SyncUsersResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("SyncUsers is not implemented"))
}

// ListPresences is not implemented yet.
func (s *userService) ListPresences(ctx context.Context, req *connect.Request[apiv1.ListPresencesRequest]) (*connect.Response[apiv1.ListPresencesResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("ListPresences is not implemented"))
}
