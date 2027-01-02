package core

import (
	"context"

	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// PresenceModel owns live presence state and the per-process presence hub.
type PresenceModel struct {
	memoryCacheKV  *jetstreamutil.KeyValue
	runtimeStateKV *jetstreamutil.KeyValue
	logger         *log.Logger
	hub            *PresenceHub
	putWithTTL     func(context.Context, string, []byte, uint64) (uint64, error)
}

// NewPresenceModel uses the existing shared buckets: liveness in MEMORY_CACHE
// and one current private choice per user in RUNTIME_STATE. Run starts their
// watchers; no presence projection or event-log writer is installed.
func NewPresenceModel(memoryCacheKV, runtimeStateKV *jetstreamutil.KeyValue, logger *log.Logger) *PresenceModel {
	model := &PresenceModel{
		memoryCacheKV:  memoryCacheKV,
		runtimeStateKV: runtimeStateKV,
		logger:         logger,
		hub:            NewPresenceHub(memoryCacheKV, runtimeStateKV, logger),
	}
	model.putWithTTL = model.putPresenceWithTTL
	model.hub.beforeLiveRead = func(ctx context.Context, userID string) error {
		_, err := model.syncPreference(ctx, userID)
		return err
	}
	return model
}

func (s *PresenceModel) Run(ctx context.Context) error {
	return s.hub.Run(ctx)
}

// Resync replaces the presence watcher and waits for a current snapshot.
func (s *PresenceModel) Resync(ctx context.Context) error {
	return s.hub.Resync(ctx)
}

func (s *PresenceModel) Subscribe(ctx context.Context) (*PresenceSubscription, error) {
	return s.hub.Subscribe(ctx)
}

// GetUserPresences returns watcher-backed presence for bulk read hydration.
func (s *PresenceModel) GetUserPresences(ctx context.Context, userIDs []string) (map[string]string, error) {
	if len(userIDs) == 0 {
		return map[string]string{}, nil
	}
	if err := s.waitPreferencesCurrent(ctx); err != nil {
		return nil, err
	}
	return s.hub.GetUserPresences(ctx, userIDs)
}

// ListPresences returns the effective public presence of each user who is
// not offline, in ascending user ID order.
func (s *PresenceModel) ListPresences(ctx context.Context) ([]PresenceUpdate, error) {
	if err := s.waitPreferencesCurrent(ctx); err != nil {
		return nil, err
	}
	return s.hub.ListPresences(ctx)
}

func (s *PresenceModel) Unsubscribe(sub *PresenceSubscription) {
	s.hub.Unsubscribe(sub)
}

// LivePresenceCount returns the number of users with any current live presence
// record, including Online, Away, and Do Not Disturb.
func (s *PresenceModel) LivePresenceCount(ctx context.Context) (int, error) {
	if err := s.waitPreferencesCurrent(ctx); err != nil {
		return 0, err
	}
	return s.hub.LivePresenceCount(ctx)
}
