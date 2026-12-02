package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chattocorp/chatto/authling/internal/ids"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/datacrypto"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ProfileChange is one Save profile submission: the names and, optionally, a
// new or removed picture.
type ProfileChange struct {
	PreferredUsername string
	FullName          string
	// Picture is an already processed picture to make current, or nil to keep
	// the current picture.
	Picture []byte
	// RemovePicture removes the current picture. Picture takes precedence.
	RemovePicture bool
}

// profileNames are validated, trimmed name values.
type profileNames struct {
	preferredUsername, fullName string
}

// SaveProfile replaces the names and applies the picture change in one atomic
// event batch: either all of it commits or nothing does. It returns
// ErrInvalidProfile for invalid names before it stores anything.
func (s *Service) SaveProfile(ctx context.Context, accountID string, change ProfileChange) (Profile, error) {
	if !ValidProfileNames(change.PreferredUsername, change.FullName) {
		return Profile{}, ErrInvalidProfile
	}
	names := profileNames{strings.TrimSpace(change.PreferredUsername), strings.TrimSpace(change.FullName)}
	return s.commitProfile(ctx, accountID, &names, change.Picture, change.RemovePicture)
}

// ValidProfileNames reports whether SaveProfile accepts the names: a preferred
// username of 2 to 64 characters and a full name of at most 128 characters,
// after trimming spaces, without control characters. Callers can check the
// names before they do expensive work, such as picture processing.
func ValidProfileNames(preferredUsername, fullName string) bool {
	preferredUsername, fullName = strings.TrimSpace(preferredUsername), strings.TrimSpace(fullName)
	return utf8.RuneCountInString(preferredUsername) >= 2 && utf8.RuneCountInString(preferredUsername) <= 64 &&
		utf8.RuneCountInString(fullName) <= 128 && !containsControl(preferredUsername) && !containsControl(fullName)
}

// commitProfile appends the name event when names is set, and the picture
// event when picture is set or removePicture is true. A picture object is
// written before the batch and deleted again only when the batch is known to
// be rejected. A cleanup job deletes a replaced or removed object after the
// batch commits.
func (s *Service) commitProfile(ctx context.Context, accountID string, names *profileNames, picture []byte, removePicture bool) (Profile, error) {
	if err := s.RequireActive(ctx, accountID); err != nil {
		return Profile{}, err
	}
	if picture != nil && s.pictures == nil {
		return Profile{}, fmt.Errorf("profile pictures are unavailable")
	}
	credential, ok := s.handle.Projection().credentialForAccount(accountID)
	if !ok || credential.userKeyRef == "" {
		if names != nil {
			return Profile{}, ErrInvalidProfile
		}
		return Profile{}, ErrCredentialChanged
	}
	dataKey, err := s.vault.ResolveDataKey(ctx, credential.credentialKeyRef, credential.userKeyRef)
	if err != nil {
		return Profile{}, fmt.Errorf("resolve profile key: %w", err)
	}
	defer clear(dataKey)

	// Event IDs are fixed before sealing: each ciphertext binds its event ID.
	var namesEvent *corev1.Event
	if names != nil {
		namesEvent, err = s.profileUpdatedEvent(accountID, credential, dataKey, *names)
		if err != nil {
			return Profile{}, err
		}
	}
	var draft *pictureDraft
	// keepObject becomes true once the batch commits or its outcome is
	// unknown. Only a known rejection makes deletion of the object safe.
	keepObject := false
	if picture != nil {
		draft, err = s.storePictureDraft(ctx, accountID, credential, dataKey, picture)
		if err != nil {
			return Profile{}, err
		}
		defer func() {
			if !keepObject {
				cleanupContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = s.pictures.Delete(cleanupContext, draft.location)
			}
		}()
	}
	removalID := ""
	if picture == nil && removePicture {
		if removalID, err = ids.New("evt"); err != nil {
			return Profile{}, err
		}
	}

	for range 5 {
		tail, _, err := s.identityCredentialAtTail(ctx, accountID, credential.eventID)
		if err != nil {
			return Profile{}, err
		}
		batch := make([]*corev1.Event, 0, 2)
		if namesEvent != nil {
			batch = append(batch, namesEvent)
		}
		current, hasPicture := s.handle.Projection().currentPicture(accountID)
		switch {
		case draft != nil:
			batch = append(batch, draft.event(accountID, credential, current, hasPicture))
		case removalID != "" && hasPicture:
			batch = append(batch, &corev1.Event{Id: removalID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureRemoved{ProfilePictureRemoved: &corev1.ProfilePictureRemovedEvent{
				AccountId: accountID, PictureId: current.pictureID, Location: current.location,
			}}})
		}
		if len(batch) == 0 {
			return s.Profile(ctx, accountID)
		}
		position, err := s.publisher.AppendProfileChange(ctx, batch, tail)
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			// The outcome is unknown: a timed-out batch can still commit after
			// any read that tries to settle it. Keep the object, so a committed
			// event never names a deleted object. At worst it is an orphan.
			keepObject = true
			return Profile{}, fmt.Errorf("commit profile change: %w", err)
		}
		keepObject = true
		if err := s.handle.Projector().WaitFor(ctx, position); err != nil {
			return Profile{}, err
		}
		return s.Profile(ctx, accountID)
	}
	return Profile{}, fmt.Errorf("profile change conflict")
}

// profileUpdatedEvent seals the names for a new profile_updated event.
func (s *Service) profileUpdatedEvent(accountID string, credential protectedCredential, dataKey []byte, names profileNames) (*corev1.Event, error) {
	eventID, err := ids.New("evt")
	if err != nil {
		return nil, err
	}
	seal := func(value, purpose string) (*datacrypto.SealedData, error) {
		return datacrypto.Seal(dataKey, []byte(value), profileAAD(eventID, accountID, credential.userKeyRef, credential.credentialKeyRef, purpose))
	}
	preferred, err := seal(names.preferredUsername, "preferred-username")
	if err != nil {
		return nil, err
	}
	name, err := seal(names.fullName, "full-name")
	if err != nil {
		return nil, err
	}
	return &corev1.Event{Id: eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfileUpdated{ProfileUpdated: &corev1.ProfileUpdatedEvent{
		AccountId: accountID, UserKeyRef: credential.userKeyRef, CredentialKeyRef: credential.credentialKeyRef, ProfileEnvelopeVersion: 1,
		PreferredUsernameNonce: preferred.Nonce, PreferredUsernameCiphertext: preferred.Ciphertext, FullNameNonce: name.Nonce, FullNameCiphertext: name.Ciphertext,
	}}}, nil
}

// pictureDraft is an encrypted picture object that no event references yet.
type pictureDraft struct {
	eventID, pictureID string
	location           *corev1.ProfilePictureLocation
	nonce              []byte
}

// storePictureDraft encrypts a processed picture and writes its object.
func (s *Service) storePictureDraft(ctx context.Context, accountID string, credential protectedCredential, dataKey, encoded []byte) (*pictureDraft, error) {
	pictureID, err := ids.New("pic")
	if err != nil {
		return nil, err
	}
	eventID, err := ids.New("evt")
	if err != nil {
		return nil, err
	}
	location := s.pictures.Location(pictureID)
	sealed, err := datacrypto.Seal(dataKey, encoded, pictureAAD(eventID, accountID, pictureID, credential.userKeyRef, credential.credentialKeyRef, PictureMediaType))
	if err != nil {
		return nil, err
	}
	if err := s.pictures.Put(ctx, location, sealed.Ciphertext); err != nil {
		return nil, err
	}
	return &pictureDraft{eventID: eventID, pictureID: pictureID, location: location, nonce: sealed.Nonce}, nil
}

// event builds the profile_picture_set event against the current picture.
func (d *pictureDraft) event(accountID string, credential protectedCredential, current protectedPicture, hasCurrent bool) *corev1.Event {
	payload := &corev1.ProfilePictureSetEvent{
		AccountId: accountID, PictureId: d.pictureID, Location: d.location, MediaType: PictureMediaType,
		PictureEnvelopeVersion: 1, UserKeyRef: credential.userKeyRef, CredentialKeyRef: credential.credentialKeyRef,
		PictureNonce: d.nonce,
	}
	if hasCurrent {
		payload.ReplacedPictureId, payload.ReplacedLocation = current.pictureID, current.location
	}
	return &corev1.Event{Id: d.eventID, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: payload}}
}
