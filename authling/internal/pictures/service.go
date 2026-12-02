package pictures

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/storage"
)

const (
	// UploadLimit is the number of upload attempts that one account can make
	// in UploadWindow. Rejected and invalid files also count, because each
	// attempt can cost a decode.
	UploadLimit = 10
	// UploadWindow is the rate-limit window of uploads.
	UploadWindow = time.Hour
)

// ErrRateLimited indicates that the account made too many upload attempts.
var ErrRateLimited = errors.New("too many profile picture uploads")

// Service accepts uploads for the account aggregate.
type Service struct {
	accounts *accounts.Service
	kv       storage.KeyValue
	key      []byte
}

// NewService binds uploads to the account boundary and the runtime-state
// bucket that holds the upload counters. key derives opaque counter keys.
func NewService(accountService *accounts.Service, kv storage.KeyValue, key []byte) *Service {
	return &Service{accounts: accountService, kv: kv, key: append([]byte(nil), key...)}
}

// Upload counts one attempt, processes the untrusted file, and makes the
// result the account's current picture. It returns ErrRateLimited,
// ErrUnsupportedFormat, ErrImageTooLarge, or ErrInvalidImage for rejected
// uploads.
func (s *Service) Upload(ctx context.Context, accountID string, data []byte) (string, error) {
	if err := s.accounts.RequireActive(ctx, accountID); err != nil {
		return "", err
	}
	key := storage.DigestKey("picture-upload-limit.", s.key, "picture-upload\x00"+accountID)
	limited, err := storage.IncrementCounter(ctx, s.kv, key, UploadLimit, UploadWindow)
	if err != nil {
		return "", err
	}
	if limited {
		return "", ErrRateLimited
	}
	encoded, err := Process(ctx, data)
	if err != nil {
		return "", err
	}
	return s.accounts.SetProfilePicture(ctx, accountID, encoded)
}

// URL returns the absolute public URL of a picture under the issuer's public
// URL. It returns "" when pictureID is empty.
func URL(publicURL, pictureID string) string {
	if pictureID == "" {
		return ""
	}
	return strings.TrimSuffix(publicURL, "/") + "/pictures/" + pictureID
}
