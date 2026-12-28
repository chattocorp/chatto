package projectionsnapshot

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"github.com/chattocorp/chatto/pkg/events"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	objectRootPrefix    = "internal/projection-snapshots/"
	maxPayloadSize      = 64 << 20
	maxEncryptedSize    = 80 << 20
	maxDecompressedSize = 72 << 20
	contentType         = "application/vnd.chatto.projection-snapshot"
	objectPurpose       = "projection-snapshot"
)

// ObjectContentType and object-purpose metadata identify encrypted snapshot
// generations before age-based S3 cleanup deletes them.
const (
	ObjectContentType        = contentType
	ObjectPurpose            = objectPurpose
	ObjectPurposeMetadataKey = "chatto-object-type"
)

const (
	ProjectionThreadsKey               = "threads"
	ProjectionRoomDirectoryKey         = "room_directory"
	ProjectionRoomInvitationsKey       = "room_invitations"
	ProjectionNotificationDecisionsKey = "notification_decisions"
	ProjectionNotificationsKey         = "notifications"
	ProjectionServerConfigKey          = "server_config"
	ProjectionRoomGroupLayoutKey       = "room_group_layout"
	ProjectionRoomTimelineKey          = "room_timeline"
	ProjectionCallStateKey             = "call_state"
	ProjectionAssetsKey                = "assets"
	ProjectionReactionsKey             = "reactions"
	ProjectionContentKeysKey           = "content_keys"
	ProjectionRBACKey                  = "rbac"
	ProjectionMentionablesKey          = "mentionables"
	ProjectionUsersKey                 = "users"
	ProjectionServerContentViewKey     = "server_content_view"
)

var (
	// ErrStorageUnavailable marks provider or pointer-store read failures.
	ErrStorageUnavailable = errors.New("snapshot storage unavailable")
	ErrBlobNotFound       = errors.New("projection snapshot blob not found")
	ErrPointerNotFound    = errors.New("projection snapshot pointer not found")
	ErrPointerConflict    = errors.New("projection snapshot pointer revision conflict")
	ErrSnapshotNotFound   = events.ErrProjectionSnapshotNotFound
	ErrSnapshotRegressed  = errors.New("projection snapshot cutoff regresses the current generation")
	ErrSnapshotFresh      = errors.New("projection snapshot is already fresh")
	ErrIncompatible       = errors.New("incompatible projection snapshot")
	errInvalidPointer     = errors.New("invalid projection snapshot pointer")
)

type Logger interface {
	Debug(msg any, keyvals ...any)
	Info(msg any, keyvals ...any)
	Warn(msg any, keyvals ...any)
	Error(msg any, keyvals ...any)
}

// BlobStore is the private binary-storage boundary used by snapshots. Keys are
// internal and must never be exposed through asset APIs or lifecycle events.
type BlobStore interface {
	Backend() string
	Put(context.Context, string, []byte, string) error
	Get(context.Context, string, int64) ([]byte, error)
	Delete(context.Context, string) error
	Walk(context.Context, string, func(BlobInfo) error) error
	Stat(context.Context, string) (BlobInfo, error)
}

// PointerStore provides durable optimistic concurrency for the encrypted
// latest-generation pointer. Payload blobs may live in NATS or S3, but pointer
// publication must be revisioned so a stale writer cannot regress history.
type PointerStore interface {
	GetPointer(context.Context, string) ([]byte, uint64, error)
	CreatePointer(context.Context, string, []byte) (uint64, error)
	UpdatePointer(context.Context, string, []byte, uint64) (uint64, error)
}

// BlobInfo is the storage metadata required for conservative snapshot cleanup.
// Keys are private logical locators and must not be logged or exposed through
// operator APIs.
type BlobInfo struct {
	Key         string
	Size        int64
	ModifiedAt  time.Time
	ContentType string
	Purpose     string
}

type RepositoryOptions struct {
	Pointers        PointerStore
	SecretHex       string
	ProducerVersion string
	Logger          Logger
	Rand            io.Reader
	Now             func() time.Time
}

type Repository struct {
	blobs           BlobStore
	pointers        PointerStore
	codec           *envelopeCodec
	secret          []byte
	producerVersion string
	logger          Logger
	rand            io.Reader
	now             func() time.Time
	maxPayloadSize  int
}

type SaveInput struct {
	ProjectionKey  string
	ContractID     string
	StreamName     string
	StreamIdentity string
	CutoffSequence uint64
	Payload        []byte
	RefreshAge     time.Duration
	ClockSkew      time.Duration
}

type LoadedSnapshot struct {
	// RestoreSource and RestoreReason describe Load results only; they are not persisted.
	RestoreSource   string
	RestoreReason   string
	GenerationID    string
	CutoffSequence  uint64
	StreamIdentity  string
	Payload         []byte
	CreatedAt       time.Time
	ProducerVersion string
}

func NewRepository(blobs BlobStore, opts RepositoryOptions) (*Repository, error) {
	if blobs == nil {
		return nil, fmt.Errorf("snapshot blob store is nil")
	}
	if opts.Pointers == nil {
		return nil, fmt.Errorf("snapshot pointer store is nil")
	}
	secret, err := hex.DecodeString(opts.SecretHex)
	if err != nil || len(secret) != 32 {
		return nil, fmt.Errorf("decode core.secret_key for snapshots: expected 32-byte hex secret")
	}
	random := opts.Rand
	if random == nil {
		random = rand.Reader
	}
	codec, err := newEnvelopeCodec(secret, random)
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	version := opts.ProducerVersion
	if version == "" {
		version = "unknown"
	}
	return &Repository{
		blobs: blobs, pointers: opts.Pointers, codec: codec, secret: secret, producerVersion: version,
		logger: opts.Logger, rand: random, now: now, maxPayloadSize: maxPayloadSize,
	}, nil
}

func (r *Repository) Backend() string { return r.blobs.Backend() }

func (r *Repository) Save(ctx context.Context, input SaveInput) (LoadedSnapshot, error) {
	if err := r.validateSaveInput(input); err != nil {
		return LoadedSnapshot{}, err
	}
	pointer, pointerRevision, err := r.pointerForSave(ctx, input.ProjectionKey, input.ContractID, input.StreamIdentity, input.CutoffSequence)
	if err != nil {
		return LoadedSnapshot{}, err
	}
	if input.RefreshAge > 0 &&
		pointer.GetCurrentGenerationId() != "" &&
		pointer.GetCurrentStreamIdentity() == input.StreamIdentity &&
		input.CutoffSequence == pointer.GetCurrentCutoffSequence() &&
		pointer.GetCurrentCreatedAt() != nil {
		createdAt := pointer.GetCurrentCreatedAt().AsTime()
		now := r.now().UTC()
		if createdAt.After(now.Add(-input.RefreshAge)) && !createdAt.After(now.Add(input.ClockSkew)) {
			loaded, loadErr := r.loadGeneration(ctx, pointer.GetCurrentGenerationId(), input.ProjectionKey,
				input.ContractID, input.StreamName, input.StreamIdentity, input.CutoffSequence)
			if loadErr == nil && loaded.CreatedAt.After(now.Add(-input.RefreshAge)) && !loaded.CreatedAt.After(now.Add(input.ClockSkew)) {
				loaded.Payload = nil
				return loaded, ErrSnapshotFresh
			}
		}
	}

	generation, objectKey, err := r.writeUnpublishedGeneration(ctx, input, r.now().UTC())
	if err != nil {
		return LoadedSnapshot{}, err
	}

	dropped := pointer.GetPreviousGenerationId()
	droppedContract := pointer.GetPreviousCompatibilityId()
	rotatePointer(pointer, input.ContractID, generation)
	if err := r.savePointer(ctx, input.ProjectionKey, input.ContractID, pointer, pointerRevision); err != nil {
		if cleanupErr := r.blobs.Delete(ctx, objectKey); cleanupErr != nil && !errors.Is(cleanupErr, ErrBlobNotFound) {
			r.logWarn("Unpublished projection snapshot cleanup failed", input.ProjectionKey, "publish_rollback", cleanupErr, "generation_id", generation.GenerationID)
		}
		return LoadedSnapshot{}, fmt.Errorf("publish snapshot pointer: %w", err)
	}
	if dropped != "" && dropped != pointer.GetPreviousGenerationId() && droppedContract == input.ContractID {
		if err := r.blobs.Delete(ctx, r.generationObjectKey(input.ProjectionKey, input.ContractID, dropped)); err != nil && !errors.Is(err, ErrBlobNotFound) {
			r.logWarn("Projection snapshot cleanup failed", input.ProjectionKey, "cleanup", err)
		}
	}
	return generation, nil
}

func (r *Repository) validateSaveInput(input SaveInput) error {
	if !validProjectionKey(input.ProjectionKey) || !validContractID(input.ContractID) || input.StreamName == "" {
		return fmt.Errorf("snapshot projection key, contract id, and stream name are required")
	}
	if input.StreamIdentity == "" {
		return fmt.Errorf("snapshot stream identity is required")
	}
	if len(input.Payload) > r.maxPayloadSize {
		return fmt.Errorf("snapshot payload exceeds %d bytes", r.maxPayloadSize)
	}
	return nil
}

// pointerForSave keeps the observed revision even when the pointer is invalid.
// A concurrent replacement must still cause a publication conflict.
func (r *Repository) pointerForSave(ctx context.Context, key, contract, identity string, cutoff uint64) (*projectionv1.ProjectionSnapshotPointer, uint64, error) {
	pointer, pointerRevision, err := r.loadPointerAtRevision(ctx, key, contract)
	switch {
	case err == nil:
	case errors.Is(err, ErrSnapshotNotFound):
		pointer = &projectionv1.ProjectionSnapshotPointer{}
	case errors.Is(err, errInvalidPointer):
		r.logWarn("Projection snapshot pointer invalid; replacing it", key, "pointer_read", err)
		pointer = &projectionv1.ProjectionSnapshotPointer{}
	default:
		return nil, 0, fmt.Errorf("read snapshot pointer: %w", err)
	}
	if pointer.GetCurrentGenerationId() != "" &&
		pointer.GetCurrentStreamIdentity() == identity &&
		cutoff < pointer.GetCurrentCutoffSequence() {
		return nil, 0, fmt.Errorf("%w: cutoff %d is older than current cutoff %d", ErrSnapshotRegressed, cutoff, pointer.GetCurrentCutoffSequence())
	}
	return pointer, pointerRevision, nil
}

func rotatePointer(pointer *projectionv1.ProjectionSnapshotPointer, contractID string, generation LoadedSnapshot) {
	pointer.PreviousGenerationId = pointer.GetCurrentGenerationId()
	pointer.PreviousCutoffSequence = pointer.GetCurrentCutoffSequence()
	pointer.PreviousStreamIdentity = pointer.GetCurrentStreamIdentity()
	pointer.PreviousCompatibilityId = pointer.GetCurrentCompatibilityId()
	pointer.PreviousCreatedAt = pointer.GetCurrentCreatedAt()
	pointer.CurrentGenerationId = generation.GenerationID
	pointer.CurrentCutoffSequence = generation.CutoffSequence
	pointer.CurrentStreamIdentity = generation.StreamIdentity
	pointer.CurrentCompatibilityId = contractID
	pointer.CurrentCreatedAt = timestamppb.New(generation.CreatedAt)
}

func (r *Repository) writeUnpublishedGeneration(ctx context.Context, input SaveInput, createdAt time.Time) (LoadedSnapshot, string, error) {
	if err := r.validateSaveInput(input); err != nil {
		return LoadedSnapshot{}, "", err
	}
	var generationID [generationIDSize]byte
	if _, err := io.ReadFull(r.rand, generationID[:]); err != nil {
		return LoadedSnapshot{}, "", fmt.Errorf("generate snapshot id: %w", err)
	}
	id := generationIDString(generationID)
	payloadHash := sha256.Sum256(input.Payload)
	generation := &projectionv1.ProjectionSnapshotGeneration{
		GenerationId: id, StreamName: input.StreamName, CutoffSequence: input.CutoffSequence,
		ProjectionKey: input.ProjectionKey, CompatibilityId: input.ContractID,
		ProducerVersion: r.producerVersion, CreatedAt: timestamppb.New(createdAt),
		Payload: input.Payload, PayloadSize: uint64(len(input.Payload)), PayloadSha256: payloadHash[:],
		StreamIdentity: input.StreamIdentity,
	}
	plain, err := proto.MarshalOptions{Deterministic: true}.Marshal(generation)
	if err != nil {
		return LoadedSnapshot{}, "", fmt.Errorf("marshal snapshot generation: %w", err)
	}
	compressed, err := compress(plain)
	if err != nil {
		return LoadedSnapshot{}, "", err
	}
	sealed, err := r.codec.seal(generationID, compressed)
	if err != nil {
		return LoadedSnapshot{}, "", fmt.Errorf("encrypt snapshot generation: %w", err)
	}
	if len(sealed) > maxEncryptedSize {
		return LoadedSnapshot{}, "", fmt.Errorf("encrypted snapshot exceeds %d bytes", maxEncryptedSize)
	}
	objectKey := r.generationObjectKey(input.ProjectionKey, input.ContractID, id)
	if err := r.blobs.Put(ctx, objectKey, sealed, contentType); err != nil {
		return LoadedSnapshot{}, "", fmt.Errorf("write snapshot generation: %w", err)
	}
	return LoadedSnapshot{
		GenerationID: id, CutoffSequence: input.CutoffSequence, StreamIdentity: input.StreamIdentity,
		Payload: input.Payload, CreatedAt: createdAt, ProducerVersion: r.producerVersion,
	}, objectKey, nil
}

func (r *Repository) Load(ctx context.Context, projectionKey, contractID, streamName, streamIdentity string, maxCutoff uint64) (LoadedSnapshot, error) {
	if !validProjectionKey(projectionKey) || !validContractID(contractID) {
		return LoadedSnapshot{}, fmt.Errorf("snapshot projection key or contract id is invalid")
	}
	pointer, err := r.loadPointer(ctx, projectionKey, contractID)
	if err != nil {
		return LoadedSnapshot{}, err
	}
	positions := []string{pointer.GetCurrentGenerationId(), pointer.GetPreviousGenerationId()}
	var failures []error
	for index, generationID := range positions {
		if generationID == "" {
			continue
		}
		loaded, err := r.loadGeneration(ctx, generationID, projectionKey, contractID, streamName, streamIdentity, maxCutoff)
		if err == nil {
			loaded.RestoreSource = "current"
			loaded.RestoreReason = "none"
			if index == 1 {
				loaded.RestoreSource = "previous"
				loaded.RestoreReason = RestoreFailureReason(errors.Join(failures...))
			}
			return loaded, nil
		}
		failures = append(failures, fmt.Errorf("generation %s: %w", generationID, err))
		r.logWarn("Projection snapshot generation rejected", projectionKey, "generation_read", err, "generation_id", generationID, "pointer_slot", index)
	}
	if len(failures) == 0 {
		return LoadedSnapshot{}, ErrSnapshotNotFound
	}
	return LoadedSnapshot{}, errors.Join(failures...)
}

func (r *Repository) loadGeneration(ctx context.Context, id, projectionKey, contractID, streamName, streamIdentity string, maxCutoff uint64) (LoadedSnapshot, error) {
	expectedID, err := parseGenerationID(id)
	if err != nil {
		return LoadedSnapshot{}, err
	}
	sealed, err := r.blobs.Get(ctx, r.generationObjectKey(projectionKey, contractID, id), maxEncryptedSize)
	if err != nil {
		if !errors.Is(err, ErrBlobNotFound) && !errors.Is(err, ErrInvalidEnvelope) {
			err = errors.Join(ErrStorageUnavailable, err)
		}
		return LoadedSnapshot{}, err
	}
	envelopeID, compressed, err := r.codec.open(sealed)
	if err != nil {
		return LoadedSnapshot{}, err
	}
	if envelopeID != expectedID {
		return LoadedSnapshot{}, fmt.Errorf("%w: envelope generation id mismatch", ErrInvalidEnvelope)
	}
	plain, err := decompress(compressed)
	if err != nil {
		return LoadedSnapshot{}, err
	}
	var generation projectionv1.ProjectionSnapshotGeneration
	if err := proto.Unmarshal(plain, &generation); err != nil {
		return LoadedSnapshot{}, fmt.Errorf("unmarshal snapshot generation: %w", err)
	}
	if generation.GetGenerationId() != id {
		return LoadedSnapshot{}, fmt.Errorf("%w: manifest generation id mismatch", ErrIncompatible)
	}
	if generation.GetProjectionKey() != projectionKey {
		return LoadedSnapshot{}, fmt.Errorf("%w: projection key mismatch", ErrIncompatible)
	}
	if generation.GetCompatibilityId() != contractID {
		return LoadedSnapshot{}, fmt.Errorf("%w: contract id %q does not match %q", ErrIncompatible, generation.GetCompatibilityId(), contractID)
	}
	if generation.GetStreamName() != streamName {
		return LoadedSnapshot{}, fmt.Errorf("%w: stream name %q does not match %q", ErrIncompatible, generation.GetStreamName(), streamName)
	}
	if generation.GetStreamIdentity() == "" {
		return LoadedSnapshot{}, fmt.Errorf("%w: stream identity is missing", ErrIncompatible)
	}
	if generation.GetStreamIdentity() != streamIdentity {
		return LoadedSnapshot{}, fmt.Errorf("%w: stream identity changed", ErrIncompatible)
	}
	if generation.GetCutoffSequence() > maxCutoff {
		return LoadedSnapshot{}, fmt.Errorf("%w: cutoff %d exceeds stream target %d", ErrIncompatible, generation.GetCutoffSequence(), maxCutoff)
	}
	if generation.GetPayloadSize() != uint64(len(generation.GetPayload())) {
		return LoadedSnapshot{}, fmt.Errorf("snapshot payload size mismatch")
	}
	if len(generation.GetPayload()) > r.maxPayloadSize {
		return LoadedSnapshot{}, fmt.Errorf("snapshot payload exceeds %d bytes", r.maxPayloadSize)
	}
	hash := sha256.Sum256(generation.GetPayload())
	if !bytes.Equal(hash[:], generation.GetPayloadSha256()) {
		return LoadedSnapshot{}, fmt.Errorf("snapshot payload checksum mismatch")
	}
	if err := generation.GetCreatedAt().CheckValid(); err != nil {
		return LoadedSnapshot{}, fmt.Errorf("snapshot creation time: %w", err)
	}
	return LoadedSnapshot{GenerationID: id, CutoffSequence: generation.GetCutoffSequence(), StreamIdentity: generation.GetStreamIdentity(), Payload: generation.GetPayload(), CreatedAt: generation.GetCreatedAt().AsTime(), ProducerVersion: generation.GetProducerVersion()}, nil
}

func (r *Repository) loadPointer(ctx context.Context, projectionKey, contractID string) (*projectionv1.ProjectionSnapshotPointer, error) {
	pointer, _, err := r.loadPointerAtRevision(ctx, projectionKey, contractID)
	return pointer, err
}

func (r *Repository) loadPointerAtRevision(ctx context.Context, projectionKey, contractID string) (*projectionv1.ProjectionSnapshotPointer, uint64, error) {
	sealed, revision, err := r.pointers.GetPointer(ctx, r.pointerKey(projectionKey, contractID))
	if err != nil {
		if errors.Is(err, ErrPointerNotFound) {
			return nil, 0, ErrSnapshotNotFound
		}
		return nil, 0, errors.Join(ErrStorageUnavailable, err)
	}
	if int64(len(sealed)) > maxEncryptedSize {
		return nil, revision, fmt.Errorf("%w: pointer exceeds %d bytes", errInvalidPointer, maxEncryptedSize)
	}
	envelopeID, plain, err := r.codec.open(sealed)
	if err != nil {
		return nil, revision, fmt.Errorf("%w: %v", errInvalidPointer, err)
	}
	if envelopeID != [generationIDSize]byte{} {
		return nil, revision, fmt.Errorf("%w: envelope generation id is not empty", errInvalidPointer)
	}
	var pointer projectionv1.ProjectionSnapshotPointer
	if err := proto.Unmarshal(plain, &pointer); err != nil {
		return nil, revision, fmt.Errorf("%w: unmarshal: %v", errInvalidPointer, err)
	}
	for name, id := range map[string]string{
		"current generation id":  pointer.GetCurrentGenerationId(),
		"previous generation id": pointer.GetPreviousGenerationId(),
	} {
		if id == "" {
			continue
		}
		if _, err := parseGenerationID(id); err != nil {
			return nil, revision, fmt.Errorf("%w: %s: %v", errInvalidPointer, name, err)
		}
	}
	positions := []struct {
		name           string
		id             string
		streamIdentity string
		contractID     string
		createdAt      *timestamppb.Timestamp
	}{
		{"current", pointer.GetCurrentGenerationId(), pointer.GetCurrentStreamIdentity(), pointer.GetCurrentCompatibilityId(), pointer.GetCurrentCreatedAt()},
		{"previous", pointer.GetPreviousGenerationId(), pointer.GetPreviousStreamIdentity(), pointer.GetPreviousCompatibilityId(), pointer.GetPreviousCreatedAt()},
	}
	for _, position := range positions {
		if position.id == "" {
			if position.streamIdentity != "" || position.contractID != "" || position.createdAt != nil {
				return nil, revision, fmt.Errorf("%w: %s metadata exists without a generation", errInvalidPointer, position.name)
			}
			continue
		}
		if position.streamIdentity == "" || position.contractID != contractID {
			return nil, revision, fmt.Errorf("%w: %s generation metadata is incomplete", errInvalidPointer, position.name)
		}
		if position.createdAt != nil {
			if err := position.createdAt.CheckValid(); err != nil {
				return nil, revision, fmt.Errorf("%w: %s creation time: %v", errInvalidPointer, position.name, err)
			}
		}
	}
	return &pointer, revision, nil
}

func (r *Repository) savePointer(ctx context.Context, projectionKey, contractID string, pointer *projectionv1.ProjectionSnapshotPointer, revision uint64) error {
	plain, err := proto.MarshalOptions{Deterministic: true}.Marshal(pointer)
	if err != nil {
		return err
	}
	sealed, err := r.codec.seal([generationIDSize]byte{}, plain)
	if err != nil {
		return err
	}
	if revision == 0 {
		_, err = r.pointers.CreatePointer(ctx, r.pointerKey(projectionKey, contractID), sealed)
	} else {
		_, err = r.pointers.UpdatePointer(ctx, r.pointerKey(projectionKey, contractID), sealed, revision)
	}
	return err
}

func (r *Repository) pointerKey(projectionKey, contractID string) string {
	return "projection_snapshot_pointer." + opaqueLocator(r.secret, "snapshot-contract:"+projectionKey+":"+contractID)
}

func (r *Repository) generationObjectPrefix(projectionKey, contractID string) string {
	epoch := opaqueLocator(r.secret, "generation-key-epoch:"+projectionKey+":"+contractID)
	return objectRootPrefix + projectionKey + "/" + contractID + "/objects/" + epoch + "/"
}

func (r *Repository) generationObjectKey(projectionKey, contractID, generationID string) string {
	return r.generationObjectPrefix(projectionKey, contractID) + generationID
}

func validProjectionKey(key string) bool {
	if key == "" {
		return false
	}
	for _, ch := range key {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' {
			return false
		}
	}
	return true
}

func validContractID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, ch := range id {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

func compress(plain []byte) ([]byte, error) {
	var out bytes.Buffer
	w, err := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	w.Header.ModTime = time.Unix(0, 0)
	w.Header.OS = 255
	if _, err := w.Write(plain); err != nil {
		return nil, fmt.Errorf("compress snapshot: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("finish snapshot compression: %w", err)
	}
	return out.Bytes(), nil
}

func decompress(compressed []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("open snapshot compression: %w", err)
	}
	defer r.Close()
	limited := io.LimitReader(r, maxDecompressedSize+1)
	plain, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("decompress snapshot: %w", err)
	}
	if len(plain) > maxDecompressedSize {
		return nil, fmt.Errorf("decompressed snapshot exceeds %d bytes", maxDecompressedSize)
	}
	return plain, nil
}

func (r *Repository) logFields(projection, stage string, err error, extra ...any) []any {
	fields := []any{"projection", projection, "backend", r.Backend(), "stage", stage}
	if err != nil {
		fields = append(fields, "error", err)
	}
	return append(fields, extra...)
}

func (r *Repository) logWarn(message, projection, stage string, err error, extra ...any) {
	if r.logger == nil {
		return
	}
	r.logger.Warn(message, r.logFields(projection, stage, err, extra...)...)
}

// RestoreFailureReason returns a bounded, non-sensitive diagnostic label.
// For multiple failed generations, unavailable takes precedence over rejection,
// and rejection takes precedence over absence.
func RestoreFailureReason(err error) string {
	if err == nil {
		return "none"
	}
	if errors.Is(err, ErrStorageUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "unavailable"
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		reason := "missing"
		for _, child := range joined.Unwrap() {
			if RestoreFailureReason(child) != "missing" {
				reason = "rejected"
			}
		}
		return reason
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return RestoreFailureReason(wrapped.Unwrap())
	}
	if errors.Is(err, ErrSnapshotNotFound) || errors.Is(err, ErrBlobNotFound) || errors.Is(err, ErrPointerNotFound) {
		return "missing"
	}
	return "rejected"
}

// IsSnapshotObject reports whether a logical object key belongs to the private
// snapshot namespace, including old contracts and encryption epochs.
func IsSnapshotObject(key string) bool { return strings.HasPrefix(key, objectRootPrefix) }
