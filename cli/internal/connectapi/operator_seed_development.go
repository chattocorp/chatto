//go:build bootstrap || test_endpoints

package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	developmentv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/development/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/development/v1/developmentv1connect"
	operatorv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
)

func (a *API) operatorSeedHandlers() []Handler {
	// Seed requests can carry a bounded avatar pool, including JSON's base64 overhead.
	options := handlerOptionsWithReadMax(core.MaxSeedAvatarBytes*4/3+MaxRequestMessageBytes, a.config.Webserver)
	path, handler := operatorv1connect.NewOperatorSeedServiceHandler(&operatorSeedService{api: a}, options...)
	return []Handler{{ServicePath: path, Handler: handler, AuthPolicy: AuthPolicyPublic}}
}

type operatorSeedService struct{ api *API }

func (s *operatorSeedService) SeedData(ctx context.Context, req *connect.Request[operatorv1.SeedDataRequest]) (*connect.Response[operatorv1.SeedDataResponse], error) {
	r, err := s.api.core.SeedData(ctx, core.SeedOptions{Seed: req.Msg.Seed,
		Users: int(req.Msg.Users), Rooms: int(req.Msg.Rooms), Messages: int(req.Msg.Messages), ThreadReplies: int(req.Msg.ThreadReplies),
		AvatarImages:          req.Msg.AvatarImages,
		NotificationRecipient: req.Msg.NotificationRecipient, Notifications: int(req.Msg.Notifications), NotificationDays: int(req.Msg.NotificationDays)})
	if err != nil {
		return nil, err
	}
	response := &operatorv1.SeedDataResponse{Version: r.Version, Seed: r.Seed, NotificationCount: int32(r.NotificationCount)}
	for _, user := range r.Users {
		response.Users = append(response.Users, &operatorv1.SeedUser{Id: user.ID, Login: user.Login, DisplayName: user.DisplayName})
	}
	for _, room := range r.Rooms {
		response.Rooms = append(response.Rooms, &operatorv1.SeedRoom{Id: room.ID, Name: room.Name, MemberIds: room.MemberIDs})
	}
	for _, message := range r.Messages {
		response.Messages = append(response.Messages, &operatorv1.SeedMessage{Id: message.ID, RoomId: message.RoomID, AuthorId: message.AuthorID, Body: message.Body, ThreadRootId: message.ThreadRootID})
	}
	return connect.NewResponse(response), nil
}

// DevelopmentSeedProcedure is empty in release builds.
const DevelopmentSeedProcedure = developmentv1connect.DevelopmentSeedServiceSeedDataProcedure

func (a *API) developmentHandlers() []Handler {
	options := a.publicHandlerOptions(core.MaxSeedAvatarBytes*4/3 + MaxRequestMessageBytes)
	path, h := developmentv1connect.NewDevelopmentSeedServiceHandler(&developmentSeedService{api: a}, options...)
	return []Handler{{ServicePath: path, Handler: h, AuthPolicy: AuthPolicyAuthenticatedUser}}
}

type developmentSeedService struct{ api *API }

func (s *developmentSeedService) SeedData(ctx context.Context, req *connect.Request[developmentv1.SeedDataRequest]) (*connect.Response[developmentv1.SeedDataResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	r, err := s.api.core.SeedData(ctx, core.SeedOptions{Seed: req.Msg.Seed,
		Users: int(req.Msg.Users), Rooms: int(req.Msg.Rooms), Messages: int(req.Msg.Messages), ThreadReplies: int(req.Msg.ThreadReplies),
		AvatarImages:          req.Msg.AvatarImages,
		NotificationRecipient: req.Msg.NotificationRecipient, Notifications: int(req.Msg.Notifications), NotificationDays: int(req.Msg.NotificationDays)})
	if err != nil {
		return nil, err
	}
	response := &developmentv1.SeedDataResponse{Version: r.Version, Seed: r.Seed, NotificationCount: int32(r.NotificationCount)}
	for _, user := range r.Users {
		response.Users = append(response.Users, &developmentv1.SeedUser{Id: user.ID, Login: user.Login, DisplayName: user.DisplayName})
	}
	for _, room := range r.Rooms {
		response.Rooms = append(response.Rooms, &developmentv1.SeedRoom{Id: room.ID, Name: room.Name, MemberIds: room.MemberIDs})
	}
	for _, message := range r.Messages {
		response.Messages = append(response.Messages, &developmentv1.SeedMessage{Id: message.ID, RoomId: message.RoomID, AuthorId: message.AuthorID, Body: message.Body, ThreadRootId: message.ThreadRootID})
	}
	return connect.NewResponse(response), nil
}
