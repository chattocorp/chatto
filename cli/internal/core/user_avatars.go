package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// UpdateUserAvatar uploads and sets an avatar for targetUserID after applying
// the target-aware user and bot management authorization policy.
func (c *ChattoCore) UpdateUserAvatar(ctx context.Context, actorID, targetUserID string, reader io.Reader) (*readmodel.User, error) {
	if _, err := c.requireCanManageUserIdentity(ctx, actorID, targetUserID); err != nil {
		return nil, err
	}

	asset, err := c.storeUserAvatarAsset(ctx, targetUserID, reader)
	if err != nil {
		return nil, err
	}
	event := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_AssetCreated{
		AssetCreated: &evtv1.AssetCreatedEvent{
			Asset:                   asset,
			OriginalBinaryAvailable: true,
			UserId:                  targetUserID,
		},
	}})
	previous, committed, err := c.appendManagedAvatarEvent(ctx, actorID, targetUserID, event, false)
	if err != nil {
		if !committed {
			c.CleanupAsset(ctx, DeprecatedAssetFromAsset(asset))
		} else if previous != nil && previous.GetId() != asset.GetId() {
			c.deleteAsset(ctx, assetStorageFromAsset(previous), "avatar", targetUserID)
		}
		return nil, fmt.Errorf("failed to store avatar: %w", err)
	}
	if previous != nil && previous.GetId() != asset.GetId() {
		c.deleteAsset(ctx, assetStorageFromAsset(previous), "avatar", targetUserID)
	}

	c.logger.Info("Updated user avatar", "actor_id", actorID, "user_id", targetUserID)
	return c.GetUser(ctx, targetUserID)
}

// ClearUserAvatar removes the target user's avatar after applying the same
// authorization policy as UpdateUserAvatar. The operation is idempotent.
func (c *ChattoCore) ClearUserAvatar(ctx context.Context, actorID, targetUserID string) (*readmodel.User, error) {
	if _, err := c.requireCanManageUserIdentity(ctx, actorID, targetUserID); err != nil {
		return nil, err
	}
	event := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserAvatarCleared{
		UserAvatarCleared: &evtv1.UserAvatarClearedEvent{UserId: targetUserID},
	}})
	previous, committed, err := c.appendManagedAvatarEvent(ctx, actorID, targetUserID, event, true)
	if err != nil {
		if committed && previous != nil {
			c.deleteAsset(ctx, assetStorageFromAsset(previous), "avatar", targetUserID)
		}
		return nil, fmt.Errorf("failed to delete avatar reference: %w", err)
	}
	if previous == nil {
		return c.GetUser(ctx, targetUserID)
	}
	c.deleteAsset(ctx, assetStorageFromAsset(previous), "avatar", targetUserID)
	c.logger.Info("Deleted user avatar", "actor_id", actorID, "user_id", targetUserID)
	return c.GetUser(ctx, targetUserID)
}

func (c *ChattoCore) requireCanManageUserIdentity(ctx context.Context, actorID, targetUserID string) (*readmodel.User, error) {
	if actorID == "" {
		return nil, ErrNotAuthenticated
	}
	if targetUserID == "" {
		return nil, invalidArgument("target user ID is required")
	}
	if !isCanonicalUserID(targetUserID) {
		return nil, invalidArgument("target user ID is invalid")
	}
	target, err := c.GetUser(ctx, targetUserID)
	if err != nil {
		return nil, err
	}
	if actorID == targetUserID {
		return target, nil
	}
	if !systemAuthority(ctx, actorID) {
		if _, err := c.GetUser(ctx, actorID); err != nil {
			return nil, err
		}
	}
	canManageAccounts, err := c.CanManageUserAccounts(ctx, actorID)
	if err != nil {
		return nil, fmt.Errorf("check user.manage-accounts: %w", err)
	}
	if !target.GetIsBot() {
		if !canManageAccounts {
			return nil, ErrPermissionDenied
		}
		return target, nil
	}
	if target.GetBotOwnerUserId() == actorID || canManageAccounts {
		return target, nil
	}
	canManageBots, err := c.CanManageBots(ctx, actorID)
	if err != nil {
		return nil, fmt.Errorf("check bot.manage: %w", err)
	}
	if !canManageBots {
		return nil, ErrPermissionDenied
	}
	return target, nil
}

// appendManagedAvatarEvent commits one avatar fact against the target user.
// Authorization uses a stable request-time read. It returns the avatar that
// was current at the successful OCC attempt. When skipIfMissing is true, an
// absent avatar is an authorized no-op and no event is appended.
func (c *ChattoCore) appendManagedAvatarEvent(ctx context.Context, actorID, targetUserID string, event *evtv1.Event, skipIfMissing bool) (*evtv1.AssetRecord, bool, error) {
	filter := evtstream.UserAggregate(targetUserID).AllEventsFilter()
	subject := evtstream.UserAggregate(targetUserID).SubjectFor(event)
	type avatarCommit struct {
		previous *evtv1.AssetRecord
		appended bool
	}
	commit, err := retryOnConflict(ctx, "avatar mutation", nil, func(int) (avatarCommit, error) {
		filterSeq, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
		if err != nil {
			return avatarCommit{}, fmt.Errorf("read user OCC filter seq: %w", err)
		}
		if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(filter, filterSeq)); err != nil {
			return avatarCommit{}, fmt.Errorf("wait for user projection: %w", err)
		}
		// The command reads only the Users and RBAC state, not the User Auth
		// projection, so it does not wait for that projection.
		if err := c.authorizeAtStableInputs(ctx, func() error {
			_, authorizeErr := c.requireCanManageUserIdentity(ctx, actorID, targetUserID)
			return authorizeErr
		}); err != nil {
			return avatarCommit{}, stopRetry(err)
		}
		previous, _ := c.GetUserAvatar(ctx, targetUserID)
		if skipIfMissing && previous == nil {
			return avatarCommit{}, nil
		}
		seqs, err := c.EventPublisher.AppendBatch(ctx, []evtstream.BatchEntry{{
			Subject: subject,
			Event:   event,
			Expect:  events.ExpectFilterSeq(filter, filterSeq),
		}})
		if err != nil {
			return avatarCommit{}, err
		}
		if err := c.userModel.waitForUsers(ctx, events.SubjectPosition(subject, seqs[0])); err != nil {
			return avatarCommit{previous: previous, appended: true}, fmt.Errorf("wait for user projection: %w", err)
		}
		return avatarCommit{previous: previous, appended: true}, nil
	})
	return commit.previous, commit.appended, err
}

// UploadUserAvatar processes an image (resizes to 512x512 max, converts to WebP),
// uploads it to the object store (NATS or S3), and returns the asset reference.
// If the user already has an avatar, the old one is deleted after successful upload.
func (c *ChattoCore) UploadUserAvatar(ctx context.Context, userID string, reader io.Reader) (*evtv1.AssetRecord, error) {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return nil, err
	}

	// Capture old avatar reference for cleanup after successful upload
	oldAvatar, _ := c.GetUserAvatar(ctx, userID)

	asset, err := c.storeUserAvatarAsset(ctx, userID, reader)
	if err != nil {
		return nil, err
	}

	// Preserve the legacy two-step helper's replacement cleanup behavior.
	if oldAvatar != nil {
		c.deleteAsset(ctx, assetStorageFromAsset(oldAvatar), "avatar", userID)
	}

	return asset, nil
}

func (c *ChattoCore) storeUserAvatarAsset(ctx context.Context, userID string, reader io.Reader) (*evtv1.AssetRecord, error) {
	if _, err := c.GetUser(ctx, userID); err != nil {
		return nil, err
	}
	// Process image: resize and convert to WebP
	webpReader, err := assets.ProcessAvatarImageWithConfig(reader, c.AssetsConfig())
	if err != nil {
		return nil, fmt.Errorf("failed to process avatar image: %w", err)
	}

	// Read the processed image into bytes (needed for both NATS and S3)
	webpData, err := io.ReadAll(webpReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read processed avatar: %w", err)
	}

	// Upload to storage with unique asset ID
	assetID := NewAssetID()
	asset := &evtv1.AssetRecord{
		Id:          assetID,
		Filename:    "avatar.webp",
		ContentType: "image/webp",
		Size:        int64(len(webpData)),
	}

	if c.ShouldUseS3() {
		// Upload to S3 - use the same assetID as NATS would use for the key
		// The S3 path is constructed from the assetID for consistency
		s3Key := S3KeyServerAsset(assetID)
		_, err := c.s3Client.PutObjectFromBytes(ctx, s3Key, webpData, "image/webp")
		if err != nil {
			return nil, fmt.Errorf("failed to upload avatar to S3: %w", err)
		}
		// Store just the assetID in Key (same as NATS) so URL generation is consistent
		asset.Storage = &evtv1.AssetRecord_S3{
			S3: &evtv1.S3Asset{
				Key:    assetID,
				Bucket: new(c.s3Client.Bucket()),
			},
		}
		c.logger.Info("Uploaded avatar to S3", "user_id", userID, "asset_id", assetID, "size", len(webpData))
	} else {
		// Upload to NATS ObjectStore
		headers := nats.Header{}
		headers.Set("Content-Type", "image/webp")
		objectKey := PublicServerAssetObjectKey(assetID)
		meta := jetstream.ObjectMeta{
			Name:    objectKey,
			Headers: headers,
		}
		info, err := c.storage.serverAssets.Put(ctx, meta, bytes.NewReader(webpData))
		if err != nil {
			return nil, fmt.Errorf("failed to upload avatar: %w", err)
		}
		asset.Storage = &evtv1.AssetRecord_Nats{
			Nats: &evtv1.NATSAsset{
				Key: objectKey,
			},
		}
		c.logger.Info("Uploaded avatar", "user_id", userID, "size", info.Size)
	}

	return asset, nil
}

// SetUserAvatar stores the user's avatar asset reference through the user aggregate.
func (c *ChattoCore) SetUserAvatar(ctx context.Context, userID string, asset *evtv1.AssetRecord) error {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}

	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_AssetCreated{
		AssetCreated: &evtv1.AssetCreatedEvent{
			Asset:                   asset,
			OriginalBinaryAvailable: true,
			UserId:                  userID,
		},
	}})
	if err := c.appendUserProfileEvent(ctx, userID, event); err != nil {
		return fmt.Errorf("failed to store avatar: %w", err)
	}

	c.logger.Info("Updated user avatar", "user_id", userID)

	return nil
}

// GetUserAvatar retrieves a user's avatar asset reference from the user projection.
// Returns nil if the user has no avatar set.
func (c *ChattoCore) GetUserAvatar(ctx context.Context, userID string) (*evtv1.AssetRecord, error) {
	if asset, ok := c.userModel.avatar(userID); ok {
		return asset, nil
	}
	return nil, nil
}

// DeleteUserAvatar removes a user's avatar from storage (NATS or S3).
// Returns nil if the user has no avatar set.
func (c *ChattoCore) DeleteUserAvatar(ctx context.Context, userID string) error {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}

	// Get current avatar to delete the file from storage
	avatar, err := c.GetUserAvatar(ctx, userID)
	if err != nil {
		return err
	}

	// If no avatar, nothing to do
	if avatar == nil {
		return nil
	}

	// Delete the asset from storage (NATS or S3)
	c.deleteAsset(ctx, assetStorageFromAsset(avatar), "avatar", userID)

	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_UserAvatarCleared{
		UserAvatarCleared: &evtv1.UserAvatarClearedEvent{UserId: userID},
	}})
	if _, err := c.appendUserEvent(ctx, userID, event, "", nil); err != nil {
		return fmt.Errorf("failed to delete avatar reference: %w", err)
	}

	c.logger.Info("Deleted user avatar", "user_id", userID)

	return nil
}

// The account and asset tombstones both clear the projected avatar. Recover
// storage references from immutable user facts, including replaced images
// that an earlier best-effort deletion may have left behind.
func (c *ChattoCore) cleanupAccountAvatars(ctx context.Context, actorID, userID string, before uint64) error {
	agg := evtstream.UserAggregate(userID)
	var current *evtv1.AssetRecord
	var failures []error
	var after uint64
history:
	for {
		page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, agg.AllEventsFilter(), after, 128, 1<<20)
		if err != nil {
			return err
		}
		for _, record := range page.Records {
			if record.Sequence >= before {
				break history
			}
			switch record.Subject {
			case agg.Subject(evtstream.EventUserAvatarCleared):
				current = nil
			case agg.Subject(evtstream.EventAssetCreated), agg.Subject(evtstream.EventUserAvatarSet):
				event, err := decodeDurableCoreDelivery(events.DurableDelivery{Data: record.Data})
				if err != nil {
					failures = append(failures, err)
					continue
				}
				var image *evtv1.AssetRecord
				if created := event.GetAssetCreated(); created != nil && created.GetUserId() == userID {
					image = created.GetAsset()
				} else if set := event.GetUserAvatarSet(); set != nil && set.GetUserId() == userID {
					image = assetFromDeprecatedAsset(set.GetAvatar(), "avatar.webp", "image/webp")
				} else {
					failures = append(failures, errors.New("invalid account avatar"))
					continue
				}
				if image == nil {
					continue
				}
				current = image
				if err := c.removeServerImage(ctx, current); err != nil {
					failures = append(failures, err)
				}
			}
		}
		if !page.More {
			return errors.New("avatar history did not reach deletion")
		}
		after = page.LastSequence
	}
	if current != nil {
		failures = append(failures, c.recordUserAssetDeleted(ctx, actorID, userID, current.GetId()))
	}
	return errors.Join(failures...)
}

var errAvatarAlreadyDeleted = errors.New("avatar deletion already recorded")

func (c *ChattoCore) recordUserAssetDeleted(ctx context.Context, actorID, userID, assetID string) error {
	if userID == "" || assetID == "" {
		return fmt.Errorf("user asset deletion missing user or asset id")
	}
	event := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetDeleted{
			AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: assetID},
		},
	})
	_, err := c.appendUserEvent(ctx, userID, event, "", func() error {
		facts, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.UserAggregate(userID).Subject(evtstream.EventAssetDeleted))
		if err != nil {
			return err
		}
		for _, fact := range facts {
			if fact.GetAssetDeleted().GetAssetId() == assetID {
				return errAvatarAlreadyDeleted
			}
		}
		return nil
	})
	if errors.Is(err, errAvatarAlreadyDeleted) {
		return nil
	}
	return err
}

// GetUserAvatarURL returns the server-relative URL for a user's avatar.
// If width and height are provided (non-nil), returns a URL to a resized version.
// Returns empty string if no avatar is set.
func (c *ChattoCore) GetUserAvatarURL(ctx context.Context, userID string, width, height *int, fit string) (string, error) {
	avatar, err := c.GetUserAvatar(ctx, userID)
	if err != nil {
		return "", err
	}

	// No avatar set
	if avatar == nil {
		return "", nil
	}

	assetKey := ServerAssetDeliveryKey(avatar)
	if assetKey == "" {
		return "", fmt.Errorf("unknown asset type")
	}

	// Always use the standard server asset URL format - storage backend is an internal detail
	if width != nil && height != nil {
		if fit == "" {
			fit = "cover"
		}
		return c.GetTransformedServerAssetURL(assetKey, *width, *height, fit), nil
	}
	return fmt.Sprintf("/assets/server/%s", assetKey), nil
}
