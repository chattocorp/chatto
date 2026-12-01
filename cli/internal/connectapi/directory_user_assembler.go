package connectapi

import (
	"context"
	"errors"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/parallel"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

// directoryUserAssembler resolves a bounded batch in request order. Encryption
// keys are shared only within this request; failed reads fail the whole batch.
type directoryUserAssembler struct{ api *API }

func (a *directoryUserAssembler) assemble(ctx context.Context, ids []string) ([]*apiv1.DirectoryMember, error) {
	ctx = core.WithDEKRequestCache(ctx)
	presences, err := a.api.core.GetUserPresences(ctx, ids)
	if err != nil {
		return nil, err
	}
	return parallel.MapNonNil(ctx, maxConnectAPIHydrationConcurrency, ids, func(ctx context.Context, _ int, id string) (*apiv1.DirectoryMember, error) {
		user, err := a.api.core.GetUser(ctx, id)
		if errors.Is(err, core.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		roles, err := a.api.core.GetUserRoles(ctx, id)
		if err != nil {
			return nil, err
		}
		if user.GetIsBot() {
			roles = nil
		} else {
			roles = append([]string{core.RoleEveryone}, roles...)
		}
		return directoryMemberWithPresence(ctx, a.api, user, roles, presences[id])
	})
}

// assembleSync builds the rows of one user directory sync page in the order
// of changes. A deleted account is a tombstone with only its ID. A live user
// without a readable profile is left out.
func (a *directoryUserAssembler) assembleSync(ctx context.Context, changes []core.UserDirectorySyncChange) ([]*apiv1.DirectoryMember, error) {
	liveIDs := make([]string, 0, len(changes))
	for _, change := range changes {
		if !change.Deleted {
			liveIDs = append(liveIDs, change.UserID)
		}
	}
	members, err := a.assemble(ctx, liveIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*apiv1.DirectoryMember, len(members))
	for _, member := range members {
		byID[member.GetUser().GetId()] = member
	}
	out := make([]*apiv1.DirectoryMember, 0, len(changes))
	for _, change := range changes {
		if change.Deleted {
			out = append(out, &apiv1.DirectoryMember{User: &apiv1.User{Id: change.UserID, Deleted: true}})
		} else if member := byID[change.UserID]; member != nil {
			out = append(out, member)
		}
	}
	return out, nil
}
