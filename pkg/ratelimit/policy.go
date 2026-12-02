package ratelimit

import (
	"fmt"
	"time"
)

// Policy is the rate of a bucket: one unit becomes free every Interval, and at
// most Burst units are free at the same time. A key that was idle for
// Interval multiplied by Burst has its complete burst again.
type Policy struct {
	// Interval is the time after which one used unit is free again.
	Interval time.Duration
	// Burst is the number of units that a key can use at once. It is at
	// least 1.
	Burst int
}

// MaxWindow is the longest time that a complete burst can take to become
// free again: Interval multiplied by Burst. The bound keeps the theoretical
// arrival time, a Unix time in nanoseconds, inside int64 until the year 2250.
const MaxWindow = 10 * 365 * 24 * time.Hour

// Every returns a Policy that frees one unit every interval, with burst units
// at most.
func Every(interval time.Duration, burst int) Policy {
	return Policy{Interval: interval, Burst: burst}
}

func (p Policy) validate() error {
	if p.Interval <= 0 {
		return fmt.Errorf("interval must be positive")
	}
	if p.Burst < 1 {
		return fmt.Errorf("burst must be at least 1")
	}
	if int64(p.Burst) > int64(MaxWindow)/int64(p.Interval) {
		return fmt.Errorf("interval multiplied by burst is longer than MaxWindow")
	}
	return nil
}

// window is the time that a complete burst takes to become free again.
func (p Policy) window() int64 {
	return int64(p.Interval) * int64(p.Burst)
}

// take applies the generic cell rate algorithm (GCRA) to one unit. tat is the
// stored theoretical arrival time in Unix nanoseconds; zero means no state.
// When the unit is free, take returns the new TAT to store. Otherwise it
// returns tat unchanged and a Decision with the wait time.
//
// The TAT is the time at which the key has used no units. A unit is free
// while the TAT after the unit is at most one window after now.
func (p Policy) take(tat, now int64) (int64, Decision) {
	next := max(tat, now) + int64(p.Interval)
	if wait := next - now - p.window(); wait > 0 {
		return tat, Decision{RetryAfter: time.Duration(wait)}
	}
	return next, Decision{Allowed: true}
}

// peek returns the Decision that take would return, without a new TAT.
func (p Policy) peek(tat, now int64) Decision {
	_, decision := p.take(tat, now)
	return decision
}
