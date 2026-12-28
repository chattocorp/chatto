// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"google.golang.org/protobuf/proto"
)

// ErrEmojiNameTaken includes built-in aliases.
var ErrEmojiNameTaken = errors.New("emoji name already in use")
var emojiName = regexp.MustCompile("^[A-Za-z0-9_-]{2,64}$")
var builtinNames = func() map[string]bool {
	names := make(map[string]bool, len(emojiNameToUnicode))
	for k := range emojiNameToUnicode {
		names[strings.ToLower(k)] = true
	}
	return names
}()

// ReservedEmojiName derives conflicts from this version's bundled names.
func ReservedEmojiName(name string) bool { return builtinNames[strings.ToLower(name)] }

// Rows are immutable after publication. ConfigProjection guards all indexes.
type emojiCatalogue struct {
	rows  map[string]*projectionv1.CustomEmojiSnapshot
	names map[string]string
	ids   []string
}

// Replay checks index invariants. Only new writes must satisfy today’s name syntax.
func (m *emojiCatalogue) validateInsert(row *projectionv1.CustomEmojiSnapshot) error {
	if row.GetId() == "" || row.GetName() == "" || row.GetImages().GetImage().GetId() == "" || row.CreatedAt == nil {
		return errors.New("incomplete custom emoji")
	}
	key := strings.ToLower(row.Name)
	if m.rows[row.Id] != nil || m.names[key] != "" {
		return errors.New("duplicate custom emoji")
	}
	return nil
}
func (m *emojiCatalogue) insert(row *projectionv1.CustomEmojiSnapshot) {
	key := strings.ToLower(row.Name)
	if m.rows == nil {
		m.rows = map[string]*projectionv1.CustomEmojiSnapshot{}
		m.names = map[string]string{}
	}
	m.rows[row.Id] = row
	m.names[key] = row.Id
	i, _ := slices.BinarySearch(m.ids, row.Id)
	m.ids = slices.Insert(m.ids, i, row.Id)
}

func (m *emojiCatalogue) prepare(event *evtv1.Event) (func(), error) {
	switch e := event.Event.(type) {
	case *evtv1.Event_CustomEmojiCreated:
		v := e.CustomEmojiCreated
		row := &projectionv1.CustomEmojiSnapshot{Id: v.GetEmojiId(), Name: v.GetName(), Images: v.GetImages(), CreatorId: v.GetCreatorId(), CreatedAt: event.CreatedAt}
		if err := m.validateInsert(row); err != nil {
			return nil, err
		}
		return func() { m.insert(row) }, nil
	case *evtv1.Event_CustomEmojiImageReplaced:
		v := e.CustomEmojiImageReplaced
		old := m.rows[v.GetEmojiId()]
		if old == nil || v.Images.GetImage().GetId() == "" {
			return nil, errors.New("invalid custom emoji replacement")
		}
		row := proto.CloneOf(old)
		row.Images = v.Images
		return func() { m.rows[row.Id] = row }, nil
	case *evtv1.Event_CustomEmojiDeleted:
		v := e.CustomEmojiDeleted
		old := m.rows[v.GetEmojiId()]
		if old == nil {
			return nil, errors.New("invalid custom emoji deletion")
		}
		return func() {
			delete(m.rows, v.EmojiId)
			delete(m.names, strings.ToLower(old.Name))
			i, _ := slices.BinarySearch(m.ids, v.EmojiId)
			m.ids = slices.Delete(m.ids, i, i+1)
		}, nil
	}
	return nil, nil
}

func (m *emojiCatalogue) detach(actor string) {
	for id, old := range m.rows {
		if old.CreatorId == actor {
			row := proto.CloneOf(old)
			row.CreatorId = ""
			m.rows[id] = row
		}
	}
}

// CustomEmoji returns an immutable entry or nil.
func (c *ChattoCore) CustomEmoji(id string) *projectionv1.CustomEmojiSnapshot {
	p := c.configModel.config.Projection()
	p.RLock()
	defer p.RUnlock()
	return p.server.emojis.rows[id]
}

// ResolveCustomEmoji excludes entries shadowed by built-ins.
func (c *ChattoCore) ResolveCustomEmoji(name string) *projectionv1.CustomEmojiSnapshot {
	if c == nil || c.configModel == nil {
		return nil
	}
	p := c.configModel.config.Projection()
	p.RLock()
	defer p.RUnlock()
	return p.server.emojis.resolve(name)
}
func (m *emojiCatalogue) resolve(name string) *projectionv1.CustomEmojiSnapshot {
	if len(m.names) == 0 || !emojiName.MatchString(name) || ReservedEmojiName(name) {
		return nil
	}
	return m.rows[m.names[strings.ToLower(name)]]
}

// CustomEmojis reads one keyset page or a bounded set of requested IDs.
func (c *ChattoCore) CustomEmojis(after string, ids []string) ([]*projectionv1.CustomEmojiSnapshot, string) {
	p := c.configModel.config.Projection()
	p.RLock()
	defer p.RUnlock()
	m := &p.server.emojis
	next := ""
	if ids == nil {
		i, found := slices.BinarySearch(m.ids, after)
		if found {
			i++
		}
		ids = m.ids[i:]
		if len(ids) > 500 {
			ids = ids[:500]
			next = ids[499]
		}
	}
	seen := map[string]bool{}
	var out []*projectionv1.CustomEmojiSnapshot
	for _, id := range ids {
		if row := m.rows[id]; row != nil && !seen[id] {
			out = append(out, row)
			seen[id] = true
		}
	}
	return out, next
}

func (c *ChattoCore) checkEmojiWrite(ctx context.Context, actor, id, name string) (*projectionv1.CustomEmojiSnapshot, error) {
	var row *projectionv1.CustomEmojiSnapshot
	err := c.authorizeAtStableInputs(ctx, func() error {
		perm := PermEmojiCreate
		if id != "" {
			row = c.CustomEmoji(id)
			if row == nil {
				return ErrNotFound
			}
			if row.CreatorId == actor && actor != "" {
				return nil
			}
			perm = PermEmojiManage
		}
		ok, err := c.HasServerPermission(ctx, actor, perm)
		if err != nil {
			return err
		}
		if !ok {
			return ErrPermissionDenied
		}
		if id == "" {
			if !emojiName.MatchString(name) {
				return invalidArgument("invalid emoji name")
			}
			if ReservedEmojiName(name) || c.ResolveCustomEmoji(name) != nil {
				return ErrEmojiNameTaken
			}
		}
		return nil
	})
	return row, err
}

// UploadCustomEmoji registers a name or replaces the image of an existing ID.
func (c *ChattoCore) UploadCustomEmoji(ctx context.Context, actor, id, name string, src EmojiSource) (*projectionv1.CustomEmojiSnapshot, error) {
	if _, err := c.checkEmojiWrite(ctx, actor, id, name); err != nil {
		return nil, err
	}
	if err := c.allowRateLimit(ctx, emojiUploadBucket, c.rateLimitHash(emojiUploadBucket, actor)); err != nil {
		return nil, err
	}
	target := id
	if target == "" {
		target = newID("EM")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	images, err := c.storeEmoji(ctx, target, src)
	if err != nil {
		return nil, err
	}
	err = c.configModel.updateSubject(ctx, ConfigSubjectServer, func(_ evtstream.Aggregate, _ string, _ uint64) ([]*evtv1.Event, error) {
		old, err := c.checkEmojiWrite(ctx, actor, id, name)
		if err != nil {
			return nil, err
		}
		var change evtv1.Event
		if old == nil {
			change.Event = &evtv1.Event_CustomEmojiCreated{CustomEmojiCreated: &evtv1.CustomEmojiCreatedEvent{EmojiId: target, Name: name, Images: images, CreatorId: actor}}
		} else {
			change.Event = &evtv1.Event_CustomEmojiImageReplaced{CustomEmojiImageReplaced: &evtv1.CustomEmojiImageReplacedEvent{EmojiId: id, Name: old.Name, Images: images, Retired: old.Images}}
		}
		return []*evtv1.Event{newEvent(actor, &change)}, nil
	})
	if err != nil {
		return nil, err
	}
	row := c.CustomEmoji(target)
	if row == nil {
		return nil, ErrNotFound
	}
	return row, nil
}

// DeleteCustomEmoji releases the name only after the deletion commits.
func (c *ChattoCore) DeleteCustomEmoji(ctx context.Context, actor, id string) error {
	if id == "" {
		return ErrNotFound
	}
	return c.configModel.updateSubject(ctx, ConfigSubjectServer, func(_ evtstream.Aggregate, _ string, _ uint64) ([]*evtv1.Event, error) {
		old, err := c.checkEmojiWrite(ctx, actor, id, "")
		if err != nil {
			return nil, err
		}
		change := &evtv1.Event{Event: &evtv1.Event_CustomEmojiDeleted{CustomEmojiDeleted: &evtv1.CustomEmojiDeletedEvent{EmojiId: id, Name: old.Name, Retired: old.Images}}}
		return []*evtv1.Event{newEvent(actor, change)}, nil
	})
}
