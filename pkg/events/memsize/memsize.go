// Package memsize estimates how much heap memory values, slices and maps
// retain. Go has no API for this. The tests compare the estimates with the real
// heap, so they fail if a Go release changes the layout of maps too much.
//
// Each function counts one allocation or one map. Add the data that elements,
// keys and values point to, such as the text of strings. Use the estimates for
// diagnostics only.
package memsize

import (
	"runtime/metrics"
	"slices"
	"sync"
	"unsafe"
)

const (
	pageBytes = 8 << 10
	// Go maps keep entries in groups of 8. A map table has at most 1024 slots
	// and grows when it is 7/8 full.
	groupSlots    = 8
	maxTableSlots = 1024
	mapHeader     = 48
)

// sizeClasses returns the sizes to which Go rounds small allocations.
var sizeClasses = sync.OnceValue(func() []int {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs-by-size:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindFloat64Histogram {
		return nil
	}
	var classes []int
	for _, bound := range sample[0].Value.Float64Histogram().Buckets {
		// A bucket starts one byte after the size class before it.
		if size := int(min(bound, 1<<30)) - 1; size > 0 && size < 1<<30-1 {
			classes = append(classes, size)
		}
	}
	return classes
})

// Alloc returns the heap memory that one allocation of size bytes takes.
func Alloc(size int) int64 {
	if size == 0 {
		return 0
	}
	classes := sizeClasses()
	if i, _ := slices.BinarySearch(classes, size); i < len(classes) {
		return int64(classes[i])
	}
	return int64((size + pageBytes - 1) / pageBytes * pageBytes)
}

// Slice returns the size of the array behind s, including spare capacity. It
// excludes data that the elements point to.
func Slice[T any](s []T) int64 {
	var element T
	return Alloc(cap(s) * int(unsafe.Sizeof(element)))
}

// Value returns the size of the value that p points to, or zero for nil. It
// excludes data that the value points to.
func Value[T any](p *T) int64 {
	if p == nil {
		return 0
	}
	return Alloc(int(unsafe.Sizeof(*p)))
}

// Map estimates the size of m from its current length. The estimate excludes
// data that the keys and values point to. A Go map does not shrink. If m lost
// many entries, the estimate is too low; then use MapWithPeak. An empty map
// that is not nil also has a size.
func Map[K comparable, V any](m map[K]V) int64 {
	if m != nil && len(m) == 0 {
		return mapHeader
	}
	return MapWithPeak[K, V](len(m))
}

// MapWithPeak estimates the size of a map[K]V that held at most peak entries.
func MapWithPeak[K comparable, V any](peak int) int64 {
	if peak == 0 {
		return 0
	}
	slots := groupSlots
	if peak > groupSlots {
		for slots*7/8 < peak {
			slots *= 2
		}
	}
	type group struct {
		control uint64
		slots   [groupSlots]struct {
			key   K
			value V
		}
	}
	tableSlots := min(slots, maxTableSlots)
	table := Alloc(tableSlots / groupSlots * int(unsafe.Sizeof(group{})))
	return mapHeader + int64(slots/tableSlots)*table
}
