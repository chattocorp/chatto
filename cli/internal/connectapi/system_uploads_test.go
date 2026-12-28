package connectapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
)

func systemKeyContext(ctx context.Context, name string) context.Context {
	ctx = authctx.WithSystem(ctx, name)
	p, _ := authctx.PrincipalForContext(ctx)
	return authn.SetInfo(ctx, p)
}

func TestSystemKeyUploadIsolation(t *testing.T) {
	e := newConnectAPITestEnv(t)
	room := e.createJoinedRoom("upload-scope")
	first := systemKeyContext(e.ctx, "original")
	rotated := systemKeyContext(e.ctx, "replacement")
	viewer := withCaller(e.ctx, e.viewer)
	data := connectAPITestPNG()
	digest := sha256.Sum256(data)
	req := &api.CreateUploadRequest{RoomId: room.Id, Filename: "photo.png", ContentType: "image/png", Size: int64(len(data)), Sha256: hex.EncodeToString(digest[:])}
	uploads := e.assetUploads
	_, err := uploads.CreateUpload(first, connect.NewRequest(req))
	require.Error(t, err)
	normal, err := uploads.CreateUpload(viewer, connect.NewRequest(req))
	require.NoError(t, err)
	_, err = uploads.GetUpload(first, connect.NewRequest(&api.GetUploadRequest{UploadId: normal.Msg.Upload.UploadId}))
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	req.ImportContext = &api.ImportUploadContext{AuthorId: e.viewer.Id, Historical: true}
	_, err = uploads.CreateUpload(viewer, connect.NewRequest(req))
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	req.AllowDirectUpload = true
	_, err = uploads.CreateUpload(first, connect.NewRequest(req))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	req.AllowDirectUpload = false
	created, err := uploads.CreateUpload(first, connect.NewRequest(req))
	require.NoError(t, err)
	id := created.Msg.Upload.UploadId
	get := connect.NewRequest(&api.GetUploadRequest{UploadId: id})
	_, err = uploads.GetUpload(viewer, get)
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	_, err = uploads.GetUpload(rotated, get)
	require.NoError(t, err)
	chunk := connect.NewRequest(&api.UploadChunkRequest{UploadId: id, Content: data, ChunkSha256: req.Sha256})
	_, err = uploads.UploadChunk(viewer, chunk)
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	_, err = uploads.UploadChunk(rotated, chunk)
	require.NoError(t, err)
	for range 2 {
		completed, err := uploads.CompleteUpload(rotated, connect.NewRequest(&api.CompleteUploadRequest{UploadId: id}))
		require.NoError(t, err)
		require.NotEmpty(t, completed.Msg.Asset.Id)
		require.Nil(t, completed.Msg.Asset.AssetUrl)
		require.Nil(t, completed.Msg.Asset.ThumbnailAssetUrl)
		require.Nil(t, completed.Msg.Asset.VideoProcessing)
	}
	another, err := uploads.CreateUpload(first, connect.NewRequest(req))
	require.NoError(t, err)
	cancel := connect.NewRequest(&api.CancelUploadRequest{UploadId: another.Msg.Upload.UploadId})
	_, err = uploads.CancelUpload(viewer, cancel)
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	_, err = uploads.CancelUpload(rotated, cancel)
	require.NoError(t, err)
}
