package intern_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/chattocorp/chatto/pkg/events/intern"
)

func TestEstimatedBytesMatchesHeap(t *testing.T) {
	heap := func() int64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return int64(stats.HeapAlloc)
	}
	for name, create := range map[string]func() idTable{
		"local":      func() idTable { return &intern.Table[testKind]{} },
		"concurrent": func() idTable { return intern.NewConcurrentTable[testKind]() },
	} {
		for _, count := range []int{10_000, 80_000} {
			before := heap()
			table := create()
			for i := range count {
				table.Intern(fmt.Sprintf("U%013d", i))
			}
			used, estimate := heap()-before, table.EstimatedBytes()
			t.Logf("%s, %d IDs: difference %+.1f%%", name, count, 100*float64(estimate-used)/float64(used))
			if diff := float64(estimate-used) / float64(used); math.Abs(diff) > 0.15 {
				t.Errorf("%s, %d IDs: estimate = %d bytes, heap = %d bytes, difference %+.0f%%", name, count, estimate, used, 100*diff)
			}
			runtime.KeepAlive(table)
		}
	}
}
