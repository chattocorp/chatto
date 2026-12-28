package core

import (
	"sync"

	"github.com/chattocorp/chatto/pkg/events/table"
)

// accessWatcher is one connection that must end when a subject loses access.
type accessWatcher struct {
	ended   chan struct{}
	subject string // User or OAuth client ID.
	// verifier identifies the credential of the connection. It is empty if the
	// access of the subject does not depend on one credential.
	verifier string
}

// accessWatchers holds the process-local watchers of a projection. The
// projection lock guards all of its methods. A watcher leaves the table before
// its channel closes, so a channel closes at most once.
type accessWatchers struct {
	*table.Table[chan struct{}, accessWatcher]
	bySubject *table.Index[string, accessWatcher]
}

func newAccessWatchers() accessWatchers {
	rows := table.New(func(w accessWatcher) chan struct{} { return w.ended })
	return accessWatchers{
		Table:     rows,
		bySubject: table.NewIndex(rows, func(w accessWatcher) (string, bool) { return w.subject, true }),
	}
}

// watch returns a channel that closes when the access ends, and a function
// that stops the watch. If active is false, the channel is already closed. The
// caller must hold lock from the check of the access until watch returns, so
// that a concurrent change cannot leave a connection unwatched. The returned
// function takes the lock. It has no effect after the first call.
func (w accessWatchers) watch(lock sync.Locker, active bool, subject, verifier string) (<-chan struct{}, func()) {
	ended := make(chan struct{})
	if !active {
		close(ended)
		return ended, func() {}
	}
	w.Insert(accessWatcher{ended: ended, subject: subject, verifier: verifier})
	return ended, func() {
		lock.Lock()
		defer lock.Unlock()
		w.Delete(ended)
	}
}

// end closes all watchers of a subject.
func (w accessWatchers) end(subject string) {
	w.endMatching(subject, func(string) bool { return true })
}

// endMatching closes the watchers of a subject for whose verifier match
// returns true.
func (w accessWatchers) endMatching(subject string, match func(verifier string) bool) {
	for watcher := range w.bySubject.Find(subject) {
		if match(watcher.verifier) {
			w.Delete(watcher.ended)
			close(watcher.ended)
		}
	}
}
