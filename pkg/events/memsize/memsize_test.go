package memsize_test

import (
	"math"
	"runtime"
	"testing"

	"github.com/chattocorp/chatto/pkg/events/memsize"
)

// heapBytes returns the heap memory that the result of build retains.
func heapBytes[T any](build func() T) int64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	value := build()
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(value)
	return int64(after.HeapAlloc) - int64(before.HeapAlloc)
}

func expectNear(t *testing.T, name string, got, want int64, tolerance float64) {
	t.Helper()
	if diff := float64(got-want) / float64(want); math.Abs(diff) > tolerance {
		t.Errorf("%s: estimate = %d bytes, heap = %d bytes, difference %+.0f%%", name, got, want, 100*diff)
	}
}

func TestAllocMatchesHeap(t *testing.T) {
	for _, size := range []int{24, 100, 1000, 5000, 33_000} {
		// Use several megabytes, so that other allocations do not matter.
		count := 8 << 20 / size
		blocks := make([][]byte, count)
		heap := heapBytes(func() [][]byte {
			for i := range blocks {
				blocks[i] = make([]byte, size)
			}
			return blocks
		})
		expectNear(t, "Alloc", int64(count)*memsize.Alloc(size), heap, 0.03)
		expectNear(t, "Slice", int64(count)*memsize.Slice(blocks[0]), heap, 0.03)
	}
	if memsize.Alloc(0) != 0 {
		t.Error("an empty allocation must have no size")
	}
}

// Most maps of a projection are small, so check them in large numbers.
func TestSmallMapAndValueMatchHeap(t *testing.T) {
	const count = 20_000
	for _, entries := range []int{0, 1, 8, 20} {
		var maps []map[key]uint32
		heap := heapBytes(func() []map[key]uint32 {
			maps = make([]map[key]uint32, count)
			for i := range maps {
				maps[i] = map[key]uint32{}
				for n := range entries {
					maps[i][key{a: uint32(n)}] = 1
				}
			}
			return maps
		})
		expectNear(t, "Map", memsize.Slice(maps)+count*memsize.Map(maps[0]), heap, 0.1)
	}

	var values []*[100]byte
	heap := heapBytes(func() []*[100]byte {
		values = make([]*[100]byte, count)
		for i := range values {
			values[i] = new([100]byte)
		}
		return values
	})
	expectNear(t, "Value", memsize.Slice(values)+count*memsize.Value(values[0]), heap, 0.03)
	if memsize.Value[int](nil) != 0 {
		t.Error("a nil pointer must have no size")
	}
}

type key struct{ a, b, c uint32 }

func TestMapMatchesHeap(t *testing.T) {
	// These counts are not close to a point at which the map grows.
	for _, count := range []int{5000, 10_000, 40_000, 80_000} {
		small := heapBytes(func() map[key]uint32 {
			m := map[key]uint32{}
			for i := range count {
				m[key{a: uint32(i), b: uint32(i % 7)}] = 1
			}
			return m
		})
		expectNear(t, "MapWithPeak[key, uint32]", memsize.MapWithPeak[key, uint32](count), small, 0.1)

		large := heapBytes(func() map[uint64][]uint32 {
			m := map[uint64][]uint32{}
			for i := range count {
				m[uint64(i)] = nil
			}
			for i := range count - 10 {
				delete(m, uint64(i)) // The map keeps its size.
			}
			return m
		})
		expectNear(t, "MapWithPeak[uint64, []uint32]", memsize.MapWithPeak[uint64, []uint32](count), large, 0.1)
	}
	if memsize.Map[int, int](nil) != 0 {
		t.Error("a nil map must have no size")
	}
	if got, want := memsize.Map(map[int]int{1: 1, 2: 2}), memsize.MapWithPeak[int, int](2); got != want {
		t.Errorf("Map = %d bytes, want %d", got, want)
	}
}
