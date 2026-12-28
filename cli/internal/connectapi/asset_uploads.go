package connectapi

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type assetUploadService struct {
	api *API
}

func (s *assetUploadService) CreateUpload(ctx context.Context, req *connect.Request[apiv1.CreateUploadRequest]) (*connect.Response[apiv1.CreateUploadResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	source := req.Msg.GetImportContext()
	owner := caller.UserID
	if caller.Kind == authctx.PrincipalSystem {
		if req.Msg.GetAllowDirectUpload() {
			return nil, invalidArgument("system uploads require chunks")
		}
		if source.GetAuthorId() == "" {
			return nil, invalidArgument("a system upload requires a mapped author")
		}
		owner = source.AuthorId
	} else if source != nil {
		return nil, core.ErrPermissionDenied
	}
	// Canonicalize before the video check so that a type such as "Video/MP4"
	// cannot bypass it.
	contentType, _ := core.CanonicalContentType(req.Msg.GetContentType())
	if !s.api.config.Video.Enabled && strings.HasPrefix(contentType, "video/") {
		return nil, invalidArgument("video uploads are disabled on this server")
	}
	upload, err := s.api.core.AssetUploads().CreateUpload(ctx, core.AssetUploadCreateInput{
		ActorID: owner, Historical: source.GetHistorical(), Operator: caller.Kind == authctx.PrincipalSystem,
		RoomID:      req.Msg.GetRoomId(),
		Filename:    req.Msg.GetFilename(),
		ContentType: contentType,
		Size:        req.Msg.GetSize(),
		SHA256:      req.Msg.GetSha256(),
		AllowDirect: req.Msg.GetAllowDirectUpload(),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.CreateUploadResponse{Upload: apiAssetUpload(upload)}), nil
}

func (s *assetUploadService) UploadChunk(ctx context.Context, req *connect.Request[apiv1.UploadChunkRequest]) (*connect.Response[apiv1.UploadChunkResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	upload, err := s.api.core.AssetUploads().UploadChunk(ctx, core.AssetUploadChunkInput{
		ActorID: targetActorID(caller), Operator: caller.Kind == authctx.PrincipalSystem,
		UploadID:    req.Msg.GetUploadId(),
		Offset:      req.Msg.GetOffset(),
		Content:     req.Msg.GetContent(),
		ChunkSHA256: req.Msg.GetChunkSha256(),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.UploadChunkResponse{Upload: apiAssetUpload(upload)}), nil
}

func (s *assetUploadService) CreateUploadPartUrls(ctx context.Context, req *connect.Request[apiv1.CreateUploadPartUrlsRequest]) (*connect.Response[apiv1.CreateUploadPartUrlsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	urls, err := s.api.core.AssetUploads().CreateUploadPartURLs(ctx, caller.UserID, req.Msg.GetUploadId(), req.Msg.GetPartNumbers())
	if err != nil {
		return nil, err
	}
	resp := &apiv1.CreateUploadPartUrlsResponse{PartUrls: make([]*apiv1.AssetUploadPartUrl, len(urls))}
	for i, url := range urls {
		resp.PartUrls[i] = &apiv1.AssetUploadPartUrl{PartNumber: url.PartNumber, Url: url.URL, Size: url.Size, ExpiresAt: timestamppb.New(url.ExpiresAt)}
	}
	return connect.NewResponse(resp), nil
}

func (s *assetUploadService) GetUpload(ctx context.Context, req *connect.Request[apiv1.GetUploadRequest]) (*connect.Response[apiv1.GetUploadResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	upload, err := s.api.core.AssetUploads().GetUpload(ctx, targetActorID(caller), req.Msg.GetUploadId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.GetUploadResponse{Upload: apiAssetUpload(upload)}), nil
}

func (s *assetUploadService) CompleteUpload(ctx context.Context, req *connect.Request[apiv1.CompleteUploadRequest]) (*connect.Response[apiv1.CompleteUploadResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	upload, attachment, err := s.api.core.AssetUploads().CompleteUpload(ctx, core.AssetUploadCompleteInput{
		ActorID: targetActorID(caller), Operator: caller.Kind == authctx.PrincipalSystem,
		UploadID: req.Msg.GetUploadId(),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.CompleteUploadResponse{
		Upload: apiAssetUpload(upload),
		Asset:  apiAsset(ctx, s.api, attachment, caller.UserID, assetThumbnailOptions(nil)),
	}), nil
}

func (s *assetUploadService) CancelUpload(ctx context.Context, req *connect.Request[apiv1.CancelUploadRequest]) (*connect.Response[apiv1.CancelUploadResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	upload, err := s.api.core.AssetUploads().CancelUpload(ctx, core.AssetUploadCancelInput{
		ActorID: targetActorID(caller), Operator: caller.Kind == authctx.PrincipalSystem,
		UploadID: req.Msg.GetUploadId(),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.CancelUploadResponse{Upload: apiAssetUpload(upload)}), nil
}

func apiAssetUpload(upload *core.AssetUploadSession) *apiv1.AssetUpload {
	if upload == nil {
		return nil
	}
	var direct *apiv1.DirectAssetUpload
	if upload.Direct != nil {
		direct = &apiv1.DirectAssetUpload{PartSize: upload.Direct.PartSize, PartCount: upload.Direct.PartCount}
	}
	return &apiv1.AssetUpload{
		Direct:          direct,
		UploadId:        upload.UploadID,
		RoomId:          upload.RoomID,
		Status:          apiAssetUploadStatus(upload.Status),
		CommittedOffset: upload.CommittedOffset,
		Size:            upload.Size,
		MaxChunkSize:    upload.MaxChunkSize,
		Sha256:          upload.SHA256,
		ExpiresAt:       timestamppb.New(upload.ExpiresAt),
		AssetId:         upload.AssetID,
	}
}

func apiAssetUploadStatus(status core.AssetUploadStatus) apiv1.AssetUploadStatus {
	switch status {
	case core.AssetUploadStatusOpen:
		return apiv1.AssetUploadStatus_ASSET_UPLOAD_STATUS_OPEN
	case core.AssetUploadStatusCompleted:
		return apiv1.AssetUploadStatus_ASSET_UPLOAD_STATUS_COMPLETED
	case core.AssetUploadStatusCancelled:
		return apiv1.AssetUploadStatus_ASSET_UPLOAD_STATUS_CANCELLED
	default:
		return apiv1.AssetUploadStatus_ASSET_UPLOAD_STATUS_UNSPECIFIED
	}
}
