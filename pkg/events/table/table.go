// Package table stores projection rows in memory by primary key and keeps
// secondary indexes in step with them. See the README for its limits.
package table

import (
	"iter"
	"maps"
	"math"
	"slices"

	"github.com/chattocorp/chatto/pkg/events/memsize"
)

// Table holds one row for each primary key. It does no locking: the owner
// serializes writes and keeps them apart from reads. Iterators read live state,
// so consume them under the same lock. During an iteration, the only permitted
// change is to delete the current row.
//
// Rows have no gaps between them. The key map and the indexes refer to them by
// slot number, so an entry costs four bytes instead of a copy of the key. Use
// interned IDs in rows and keys when many rows repeat them.
type Table[K comparable, R any] struct {
	key     func(R) K
	rows    pages[R]
	slots   map[K]uint32
	indexes []rowIndex[R]
	peak    int // Largest number of rows so far.
}

// rowIndex follows the slots of a table. A table with n rows uses slots 0 to
// n-1.
type rowIndex[R any] interface {
	// insert indexes row at the next slot.
	insert(row *R)
	// change moves a slot from the key of old to the key of next.
	change(slot uint32, old, next *R)
	// remove drops row from slot. The row at the last slot then takes its place.
	remove(slot uint32, row, last *R)
	estimatedBytes() int64
}

// New returns an empty table. key must depend only on the row.
func New[K comparable, R any](key func(R) K) *Table[K, R] {
	return &Table[K, R]{key: key, slots: make(map[K]uint32)}
}

// Insert adds a row and reports true. It changes nothing and reports false if
// the key exists.
func (t *Table[K, R]) Insert(row R) bool {
	key := t.key(row)
	if _, exists := t.slots[key]; exists {
		return false
	}
	if uint64(t.rows.length) > math.MaxUint32 {
		panic("table: too many rows")
	}
	slot := uint32(t.rows.length)
	t.slots[key] = slot
	t.rows.push(row)
	t.peak = max(t.peak, t.rows.length)
	for _, index := range t.indexes {
		index.insert(t.rows.at(slot))
	}
	return true
}

// Put adds a row or replaces the row with the same key.
func (t *Table[K, R]) Put(row R) {
	if t.Insert(row) {
		return
	}
	slot := t.slots[t.key(row)]
	current := t.rows.at(slot)
	for _, index := range t.indexes {
		index.change(slot, current, &row)
	}
	*current = row
}

// Delete removes the row with this key, if there is one.
func (t *Table[K, R]) Delete(key K) {
	if slot, exists := t.slots[key]; exists {
		t.deleteSlot(slot)
	}
}

func (t *Table[K, R]) deleteSlot(slot uint32) {
	row, last := t.rows.at(slot), t.rows.at(uint32(t.rows.length-1))
	for _, index := range t.indexes {
		index.remove(slot, row, last)
	}
	t.slots[t.key(*last)] = slot
	delete(t.slots, t.key(*row))
	*row = *last
	t.rows.pop()
}

// Get returns a copy of the row with this key.
func (t *Table[K, R]) Get(key K) (R, bool) {
	if slot, exists := t.slots[key]; exists {
		return *t.rows.at(slot), true
	}
	var zero R
	return zero, false
}

// Len returns the number of rows.
func (t *Table[K, R]) Len() int { return t.rows.length }

// All iterates over the rows in no particular order.
func (t *Table[K, R]) All() iter.Seq[R] {
	return func(yield func(R) bool) {
		// Removal fills the gap with the last row. Going backward, that row was
		// already visited.
		for i := t.rows.length - 1; i >= 0; i-- {
			if !yield(*t.rows.at(uint32(i))) {
				return
			}
		}
	}
}

// EstimatedBytes approximates the heap memory of the rows, the key map and all
// indexes. It excludes data that rows and keys point to, such as the text of
// strings. It reads each index key, so do not call it on a hot path.
func (t *Table[K, R]) EstimatedBytes() int64 {
	bytes := t.rows.estimatedBytes() + memsize.MapWithPeak[K, uint32](t.peak)
	for _, index := range t.indexes {
		bytes += index.estimatedBytes()
	}
	return bytes
}

// Index finds the rows that share a secondary key.
type Index[I comparable, R any] struct {
	key   func(R) (I, bool)
	rows  *pages[R]
	slots map[I][]uint32
	// deleteSlot removes a row from the table and all its indexes.
	deleteSlot func(slot uint32)
	// positions holds, for each slot, its place in the list in slots. Removal
	// then does not search the list. It has no meaning for unindexed rows.
	positions pages[uint32]
	peak      int // Largest number of distinct keys so far.
}

// NewIndex adds an index to an empty table. key must depend only on the row.
// Rows for which it returns false are not in the index.
func NewIndex[I, K comparable, R any](t *Table[K, R], key func(R) (I, bool)) *Index[I, R] {
	if t.rows.length != 0 {
		panic("table: index added after the first row")
	}
	index := &Index[I, R]{key: key, rows: &t.rows, slots: make(map[I][]uint32), deleteSlot: t.deleteSlot}
	t.indexes = append(t.indexes, index)
	return index
}

// Find iterates over the rows with this key in no particular order.
func (x *Index[I, R]) Find(key I) iter.Seq[R] {
	return func(yield func(R) bool) {
		// Go backward for the same reason as All.
		for _, slot := range slices.Backward(x.slots[key]) {
			if !yield(*x.rows.at(slot)) {
				return
			}
		}
	}
}

// First returns one row with this key. Use it when at most one row can match.
func (x *Index[I, R]) First(key I) (R, bool) {
	for row := range x.Find(key) {
		return row, true
	}
	var zero R
	return zero, false
}

// DeleteAll removes the rows with this key from the table.
func (x *Index[I, R]) DeleteAll(key I) {
	for slots := x.slots[key]; len(slots) != 0; slots = x.slots[key] {
		x.deleteSlot(slots[len(slots)-1])
	}
}

// Count returns the number of rows with this key.
func (x *Index[I, R]) Count(key I) int { return len(x.slots[key]) }

// Len returns the number of distinct keys.
func (x *Index[I, R]) Len() int { return len(x.slots) }

// Keys iterates over the distinct keys in no particular order.
func (x *Index[I, R]) Keys() iter.Seq[I] { return maps.Keys(x.slots) }

func (x *Index[I, R]) insert(row *R) {
	slot := uint32(x.positions.length)
	x.positions.push(0)
	if key, ok := x.key(*row); ok {
		x.link(slot, key)
	}
}

func (x *Index[I, R]) change(slot uint32, old, next *R) {
	oldKey, wasIn := x.key(*old)
	newKey, isIn := x.key(*next)
	if wasIn == isIn && oldKey == newKey {
		return
	}
	if wasIn {
		x.unlink(slot, oldKey)
	}
	if isIn {
		x.link(slot, newKey)
	}
}

func (x *Index[I, R]) remove(slot uint32, row, last *R) {
	if key, ok := x.key(*row); ok {
		x.unlink(slot, key)
	}
	if lastSlot := uint32(x.positions.length - 1); slot != lastSlot {
		if key, ok := x.key(*last); ok {
			position := *x.positions.at(lastSlot)
			x.slots[key][position] = slot
			*x.positions.at(slot) = position
		}
	}
	x.positions.pop()
}

func (x *Index[I, R]) link(slot uint32, key I) {
	*x.positions.at(slot) = uint32(len(x.slots[key]))
	x.slots[key] = append(x.slots[key], slot)
	x.peak = max(x.peak, len(x.slots))
}

func (x *Index[I, R]) estimatedBytes() int64 {
	bytes := x.positions.estimatedBytes() + memsize.MapWithPeak[I, []uint32](x.peak)
	for _, slots := range x.slots {
		bytes += memsize.Slice(slots)
	}
	return bytes
}

func (x *Index[I, R]) unlink(slot uint32, key I) {
	slots := x.slots[key]
	last := len(slots) - 1
	if last == 0 {
		delete(x.slots, key)
		return
	}
	position := *x.positions.at(slot)
	slots[position] = slots[last]
	*x.positions.at(slots[position]) = position
	x.slots[key] = slots[:last]
}
