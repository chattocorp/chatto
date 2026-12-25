package core

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccessWatchers(t *testing.T) {
	var lock sync.Mutex
	watchers := newAccessWatchers()
	watch := func(active bool, subject, verifier string) (<-chan struct{}, func()) {
		lock.Lock()
		defer lock.Unlock()
		return watchers.watch(&lock, active, subject, verifier)
	}
	isClosed := func(ended <-chan struct{}) bool {
		select {
		case <-ended:
			return true
		default:
			return false
		}
	}

	inactive, stopInactive := watch(false, "A", "1")
	require.True(t, isClosed(inactive))
	stopInactive()
	require.Zero(t, watchers.Len())

	first, stopFirst := watch(true, "A", "1")
	same, _ := watch(true, "A", "1")
	second, stopSecond := watch(true, "A", "2")
	other, stopOther := watch(true, "B", "1")
	require.Equal(t, 4, watchers.Len())

	watchers.endMatching("A", func(verifier string) bool { return verifier == "1" })
	require.True(t, isClosed(first))
	require.True(t, isClosed(same))
	require.False(t, isClosed(second))
	require.False(t, isClosed(other))
	stopFirst() // A stop after the end must not close the channel again.

	stopSecond()
	stopSecond()
	watchers.end("A")
	require.False(t, isClosed(second), "a stopped watcher must stay open")

	watchers.end("B")
	watchers.end("B")
	require.True(t, isClosed(other))
	stopOther()
	require.Zero(t, watchers.Len())
	require.Zero(t, watchers.bySubject.Len())
}

// Run with -race. Each connection stops while its subject loses access.
func TestAccessWatchersStopDuringEnd(t *testing.T) {
	var lock sync.Mutex
	watchers := newAccessWatchers()
	var group sync.WaitGroup
	for range 200 {
		lock.Lock()
		_, stop := watchers.watch(&lock, true, "A", "")
		lock.Unlock()
		group.Go(stop)
		group.Go(func() {
			lock.Lock()
			defer lock.Unlock()
			watchers.end("A")
		})
	}
	group.Wait()
	require.Zero(t, watchers.Len())
}
