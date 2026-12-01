// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"

	"connectrpc.com/connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

// SyncUsers lists the users that changed after a sync cursor, or every user.
// Core owns the cursor, the paging, and the freshness of the rows.
func (s *userService) SyncUsers(ctx context.Context, req *connect.Request[apiv1.SyncUsersRequest]) (*connect.Response[apiv1.SyncUsersResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	page, err := s.api.core.SyncUserDirectory(ctx, caller.UserID, req.Msg.GetCursor(), int(req.Msg.GetLimit()))
	if err != nil {
		return nil, err
	}
	// Read the rows only after core returns. Core has then made sure that
	// the rows are not older than the cursor of this response.
	users, err := (&directoryUserAssembler{api: s.api}).assembleSync(ctx, page.Changes)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.SyncUsersResponse{
		Users:         users,
		NextCursor:    page.NextCursor,
		HasMore:       page.HasMore,
		Reset_:        page.Reset,
		DirectorySize: page.DirectorySize,
	}), nil
}

// ListPresences lists the effective public presence of each user who is not
// offline.
func (s *userService) ListPresences(ctx context.Context, _ *connect.Request[apiv1.ListPresencesRequest]) (*connect.Response[apiv1.ListPresencesResponse], error) {
	if _, err := requireCaller(ctx); err != nil {
		return nil, err
	}
	presences, err := s.api.core.ListPresences(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*apiv1.UserPresence, 0, len(presences))
	for _, presence := range presences {
		out = append(out, &apiv1.UserPresence{UserId: presence.UserID, Status: corePresenceStatusToAPI(presence.Status)})
	}
	return connect.NewResponse(&apiv1.ListPresencesResponse{Presences: out}), nil
}
