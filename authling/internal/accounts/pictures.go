package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/authling/internal/evtstream"
	"github.com/chattocorp/chatto/authling/internal/ids"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/datacrypto"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PictureMediaType is the media type of every stored profile picture.
const PictureMediaType = "image/jpeg"

// ErrPictureNotFound indicates that a picture ID is not the current picture
// of an active account, or that its object no longer exists. Callers must not
// distinguish these cases in public responses.
var ErrPictureNotFound = errors.New("profile picture not found")

// ErrForbidden indicates that the caller is not an administrator.
var ErrForbidden = errors.New("administrator access required")

// PictureObjects stores encrypted picture objects at the location that the
// picture events record. Implementations never decrypt.
type PictureObjects interface {
	// Location returns the location of a new object for pictureID.
	Location(pictureID string) *corev1.ProfilePictureLocation
	// Put writes ciphertext at location.
	Put(ctx context.Context, location *corev1.ProfilePictureLocation, ciphertext []byte) error
	// Get returns the ciphertext at location, or ErrPictureNotFound.
	Get(ctx context.Context, location *corev1.ProfilePictureLocation) ([]byte, error)
	// Delete removes the object at location. A missing object is not an error.
	Delete(ctx context.Context, location *corev1.ProfilePictureLocation) error
}

// protectedPicture is the projected, still encrypted current picture of one
// account. Its object holds only ciphertext.
type protectedPicture struct {
	pictureID                    string
	location                     *corev1.ProfilePictureLocation
	mediaType                    string
	userKeyRef, credentialKeyRef string
	nonce, aad                   []byte
}

func pictureAAD(eventID, accountID, pictureID, userRef, dataRef, mediaType string) []byte {
	return []byte("authling:profile-picture:v1\x00" + eventID + "\x00" + accountID + "\x00" + pictureID + "\x00" + userRef + "\x00" + dataRef + "\x00" + mediaType)
}

// sameLocation compares two recorded locations. Absent locations are equal
// only to each other.
func sameLocation(a, b *corev1.ProfilePictureLocation) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return proto.Equal(a, b)
}

// checkCurrentPicture validates that an event names the account's current
// picture exactly, or no picture when pictureID is empty. The caller must
// hold the projection lock.
func (p *Projection) checkCurrentPicture(accountID, pictureID string, location *corev1.ProfilePictureLocation) error {
	current, has := p.pictures[accountID]
	if has != (pictureID != "") {
		return fmt.Errorf("profile picture event references another current picture")
	}
	if has && (current.pictureID != pictureID || !sameLocation(current.location, location)) {
		return fmt.Errorf("profile picture event references another current picture")
	}
	return nil
}

// applyPicture materializes picture events. It returns false for other events.
func (p *Projection) applyPicture(event *corev1.Event) (bool, error) {
	if set := event.GetProfilePictureSet(); set != nil {
		p.Lock()
		defer p.Unlock()
		accountID := set.GetAccountId()
		if _, ok := p.accounts[accountID]; !ok {
			return true, fmt.Errorf("profile picture references an absent account")
		}
		credential, ok := p.credentials[accountID]
		if !ok || credential.userKeyRef != set.GetUserKeyRef() || credential.credentialKeyRef != set.GetCredentialKeyRef() {
			return true, fmt.Errorf("profile picture references another key hierarchy")
		}
		if set.GetPictureEnvelopeVersion() != 1 || set.GetMediaType() != PictureMediaType {
			return true, fmt.Errorf("unsupported profile picture envelope")
		}
		if err := p.checkCurrentPicture(accountID, set.GetReplacedPictureId(), set.GetReplacedLocation()); err != nil {
			return true, err
		}
		// A cleanup job deletes the object of every replaced or removed
		// picture, so an ID must never become current twice.
		if _, used := p.usedPictureIDs[set.GetPictureId()]; used {
			return true, fmt.Errorf("profile picture id was used before")
		}
		if p.pictures == nil {
			p.pictures = make(map[string]protectedPicture)
			p.pictureOwners = make(map[string]string)
			p.usedPictureIDs = make(map[string]struct{})
		}
		p.usedPictureIDs[set.GetPictureId()] = struct{}{}
		if current, has := p.pictures[accountID]; has {
			delete(p.pictureOwners, current.pictureID)
		}
		p.pictures[accountID] = protectedPicture{
			pictureID: set.GetPictureId(), location: proto.CloneOf(set.GetLocation()), mediaType: set.GetMediaType(),
			userKeyRef: set.GetUserKeyRef(), credentialKeyRef: set.GetCredentialKeyRef(),
			nonce: append([]byte(nil), set.GetPictureNonce()...),
			aad:   pictureAAD(event.GetId(), accountID, set.GetPictureId(), set.GetUserKeyRef(), set.GetCredentialKeyRef(), set.GetMediaType()),
		}
		p.pictureOwners[set.GetPictureId()] = accountID
		return true, nil
	}
	if removed := event.GetProfilePictureRemoved(); removed != nil {
		p.Lock()
		defer p.Unlock()
		accountID := removed.GetAccountId()
		if _, ok := p.accounts[accountID]; !ok {
			return true, fmt.Errorf("profile picture removal references an absent account")
		}
		if err := p.checkCurrentPicture(accountID, removed.GetPictureId(), removed.GetLocation()); err != nil {
			return true, err
		}
		delete(p.pictureOwners, removed.GetPictureId())
		delete(p.pictures, accountID)
		return true, nil
	}
	return false, nil
}

// currentPicture returns a copy of the account's current picture.
func (p *Projection) currentPicture(accountID string) (protectedPicture, bool) {
	p.RLock()
	defer p.RUnlock()
	picture, ok := p.pictures[accountID]
	return picture, ok
}

// accountAtTail waits until the projection includes the account's tail and
// returns that tail. A missing account is ErrInvalidCredentials.
func (s *Service) accountAtTail(ctx context.Context, accountID string) (uint64, error) {
	tail, err := s.publisher.AccountTail(ctx, accountID)
	if err != nil {
		return 0, fmt.Errorf("read account tail: %w", err)
	}
	if tail == 0 {
		return 0, ErrInvalidCredentials
	}
	subject, err := evtstream.AccountSubject(accountID)
	if err != nil {
		return 0, ErrInvalidCredentials
	}
	if err := s.handle.Projector().WaitFor(ctx, events.SubjectPosition(subject, tail)); err != nil {
		return 0, err
	}
	if _, ok := s.handle.Projection().Get(accountID); !ok {
		return 0, ErrInvalidCredentials
	}
	return tail, nil
}

// SetProfilePicture stores an already processed picture and makes it the
// account's current picture. It writes the encrypted object before it appends
// the event. If the append is rejected, it deletes the object again. A
// cleanup job deletes the replaced object after the event commits. It returns
// the new picture ID.
func (s *Service) SetProfilePicture(ctx context.Context, accountID string, encoded []byte) (string, error) {
	if s.pictures == nil {
		return "", fmt.Errorf("profile pictures are unavailable")
	}
	if len(encoded) == 0 {
		return "", fmt.Errorf("profile picture is empty")
	}
	if _, err := s.accountAtTail(ctx, accountID); err != nil {
		return "", err
	}
	credential, ok := s.handle.Projection().credentialForAccount(accountID)
	if !ok || credential.userKeyRef == "" {
		return "", ErrCredentialChanged
	}
	dataKey, err := s.vault.ResolveDataKey(ctx, credential.credentialKeyRef, credential.userKeyRef)
	if err != nil {
		return "", fmt.Errorf("resolve profile key: %w", err)
	}
	defer clear(dataKey)
	pictureID, err := ids.New("pic")
	if err != nil {
		return "", err
	}
	eventID, err := ids.New("evt")
	if err != nil {
		return "", err
	}
	location := s.pictures.Location(pictureID)
	sealed, err := datacrypto.Seal(dataKey, encoded, pictureAAD(eventID, accountID, pictureID, credential.userKeyRef, credential.credentialKeyRef, PictureMediaType))
	if err != nil {
		return "", err
	}
	if err := s.pictures.Put(ctx, location, sealed.Ciphertext); err != nil {
		return "", err
	}
	// keepObject becomes true once the event commits or its outcome is unknown.
	// Only a known rejection makes deletion of the new object safe.
	keepObject := false
	defer func() {
		if !keepObject {
			cleanupContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.pictures.Delete(cleanupContext, location)
		}
	}()
	for range 5 {
		tail, err := s.accountAtTail(ctx, accountID)
		if err != nil {
			return "", err
		}
		current, ok := s.handle.Projection().credentialForAccount(accountID)
		if !ok || current.userKeyRef != credential.userKeyRef || current.credentialKeyRef != credential.credentialKeyRef {
			return "", ErrCredentialChanged
		}
		payload := &corev1.ProfilePictureSetEvent{
			AccountId: accountID, PictureId: pictureID, Location: location, MediaType: PictureMediaType,
			PictureEnvelopeVersion: 1, UserKeyRef: credential.userKeyRef, CredentialKeyRef: credential.credentialKeyRef,
			PictureNonce: sealed.Nonce,
		}
		if replaced, has := s.handle.Projection().currentPicture(accountID); has {
			payload.ReplacedPictureId, payload.ReplacedLocation = replaced.pictureID, replaced.location
		}
		event := &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: payload}}
		position, err := s.publisher.AppendProfilePictureSet(ctx, event, tail)
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			keepObject = s.pictureMayBeCurrent(accountID, pictureID)
			return "", fmt.Errorf("commit profile picture: %w", err)
		}
		keepObject = true
		if err := s.handle.Projector().WaitFor(ctx, position); err != nil {
			return "", err
		}
		return pictureID, nil
	}
	return "", fmt.Errorf("profile picture conflict")
}

// pictureMayBeCurrent resolves an unknown append outcome. It reports false
// only when the authoritative projection shows that the picture did not
// become current, so deleting the object cannot break a committed event.
func (s *Service) pictureMayBeCurrent(accountID, pictureID string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.accountAtTail(ctx, accountID); err != nil {
		return !errors.Is(err, ErrInvalidCredentials)
	}
	current, ok := s.handle.Projection().currentPicture(accountID)
	return ok && current.pictureID == pictureID
}

// RemoveProfilePicture removes the account owner's current picture. Without a
// picture it does nothing.
func (s *Service) RemoveProfilePicture(ctx context.Context, accountID string) error {
	return s.removeProfilePicture(ctx, accountID, "")
}

// RemoveProfilePictureAsAdministrator removes another account's current
// picture. It checks the actor's administrator access from current durable
// state and the configured override list before it appends the event.
func (s *Service) RemoveProfilePictureAsAdministrator(ctx context.Context, actorAccountID, accountID string, adminEmails []string) error {
	access, err := s.Administrator(ctx, actorAccountID, adminEmails)
	if err != nil {
		return err
	}
	if !access.Allowed() {
		return ErrForbidden
	}
	return s.removeProfilePicture(ctx, accountID, actorAccountID)
}

func (s *Service) removeProfilePicture(ctx context.Context, accountID, administratorAccountID string) error {
	for range 5 {
		tail, err := s.accountAtTail(ctx, accountID)
		if err != nil {
			return err
		}
		current, ok := s.handle.Projection().currentPicture(accountID)
		if !ok {
			return nil
		}
		eventID, err := ids.New("evt")
		if err != nil {
			return err
		}
		event := &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureRemoved{ProfilePictureRemoved: &corev1.ProfilePictureRemovedEvent{
			AccountId: accountID, PictureId: current.pictureID, Location: current.location, AdministratorAccountId: administratorAccountID,
		}}}
		position, err := s.publisher.AppendProfilePictureRemoved(ctx, event, tail)
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			return fmt.Errorf("commit profile picture removal: %w", err)
		}
		return s.handle.Projector().WaitFor(ctx, position)
	}
	return fmt.Errorf("profile picture removal conflict")
}

// ProfilePictureID returns the active account's current picture ID, or "".
func (s *Service) ProfilePictureID(ctx context.Context, accountID string) (string, error) {
	if err := s.RequireActive(ctx, accountID); err != nil {
		return "", err
	}
	picture, _ := s.handle.Projection().currentPicture(accountID)
	return picture.pictureID, nil
}

// ReadProfilePicture decrypts a current picture for public serving. It
// returns ErrPictureNotFound for an unknown, replaced, or removed picture, and
// for a picture whose account keys were destroyed.
func (s *Service) ReadProfilePicture(ctx context.Context, pictureID string) ([]byte, string, error) {
	if s.pictures == nil || !strings.HasPrefix(pictureID, "pic_") || len(pictureID) > 128 || !evtstream.ValidSubjectToken(pictureID) {
		return nil, "", ErrPictureNotFound
	}
	p := s.handle.Projection()
	p.RLock()
	accountID, ok := p.pictureOwners[pictureID]
	picture := p.pictures[accountID]
	p.RUnlock()
	if !ok {
		return nil, "", ErrPictureNotFound
	}
	dataKey, err := s.vault.ResolveDataKey(ctx, picture.credentialKeyRef, picture.userKeyRef)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, "", ErrPictureNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("resolve profile key: %w", err)
	}
	defer clear(dataKey)
	ciphertext, err := s.pictures.Get(ctx, picture.location)
	if err != nil {
		return nil, "", err
	}
	plaintext, err := datacrypto.Open(dataKey, ciphertext, picture.nonce, picture.aad)
	if err != nil {
		return nil, "", fmt.Errorf("decrypt profile picture: %w", err)
	}
	return plaintext, picture.mediaType, nil
}
