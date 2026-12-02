package ratelimit

import (
	"testing"
	"time"
)

func TestPolicyTakeAllowsBurstThenRefills(t *testing.T) {
	policy := Every(10*time.Second, 3)
	now := time.Unix(1000, 0).UnixNano()
	var tat int64

	for i := range 3 {
		var decision Decision
		tat, decision = policy.take(tat, now)
		if !decision.Allowed {
			t.Fatalf("unit %d denied, want allowed", i+1)
		}
	}
	next, decision := policy.take(tat, now)
	if decision.Allowed || decision.RetryAfter != 10*time.Second {
		t.Fatalf("fourth unit = %+v, want denied for 10s", decision)
	}
	if next != tat {
		t.Fatal("a denied unit changed the TAT")
	}

	// One unit is free after one interval, not two.
	now += int64(10 * time.Second)
	tat, decision = policy.take(tat, now)
	if !decision.Allowed {
		t.Fatal("unit after one interval denied, want allowed")
	}
	if _, decision = policy.take(tat, now); decision.Allowed {
		t.Fatal("second unit after one interval allowed, want denied")
	}

	// A key that was idle for the complete window has its complete burst.
	now += int64(30 * time.Second)
	for i := range 3 {
		if tat, decision = policy.take(tat, now); !decision.Allowed {
			t.Fatalf("unit %d after idle window denied", i+1)
		}
	}
}

// The largest valid policy, at a time far after today, must not wrap the TAT.
func TestPolicyTakeAtMaxWindowDoesNotOverflow(t *testing.T) {
	policy := Every(MaxWindow, 1)
	now := time.Date(2240, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano()
	tat, decision := policy.take(0, now)
	if !decision.Allowed || tat <= now {
		t.Fatalf("first unit = %+v with TAT %d, want allowed with a later TAT", decision, tat)
	}
	if _, decision = policy.take(tat, now); decision.Allowed || decision.RetryAfter != MaxWindow {
		t.Fatalf("second unit = %+v, want denied for MaxWindow", decision)
	}
	if ttl := recordTTL(tat, now); ttl <= 0 {
		t.Fatalf("recordTTL = %v, want positive", ttl)
	}
}

func TestPolicyPeekDoesNotUseUnits(t *testing.T) {
	policy := Every(time.Minute, 1)
	now := time.Unix(1000, 0).UnixNano()
	for range 3 {
		if !policy.peek(0, now).Allowed {
			t.Fatal("peek denied a fresh key")
		}
	}
}

func TestPolicyValidate(t *testing.T) {
	tests := []struct {
		name   string
		policy Policy
		valid  bool
	}{
		{"valid", Every(time.Second, 1), true},
		{"zero interval", Every(0, 1), false},
		{"negative interval", Every(-time.Second, 1), false},
		{"zero burst", Every(time.Second, 0), false},
		{"overflow", Every(time.Hour, 1<<40), false},
		{"interval longer than max window", Every(time.Duration(1<<62), 1), false},
		{"max window", Every(MaxWindow, 1), true},
		{"burst beyond max window", Every(MaxWindow, 2), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.policy.validate(); (err == nil) != test.valid {
				t.Fatalf("validate() = %v, want valid %v", err, test.valid)
			}
		})
	}
}

func TestDecisionRetryAfterSeconds(t *testing.T) {
	tests := []struct {
		decision Decision
		want     int
	}{
		{Decision{Allowed: true}, 0},
		{Decision{RetryAfter: time.Millisecond}, 1},
		{Decision{RetryAfter: time.Second}, 1},
		{Decision{RetryAfter: 1500 * time.Millisecond}, 2},
	}
	for _, test := range tests {
		if got := test.decision.RetryAfterSeconds(); got != test.want {
			t.Errorf("%+v.RetryAfterSeconds() = %d, want %d", test.decision, got, test.want)
		}
	}
}

func TestRecordTTLCoversTheTATInWholeSeconds(t *testing.T) {
	now := time.Unix(1000, 0).UnixNano()
	tests := []struct {
		until time.Duration
		want  time.Duration
	}{
		{0, time.Second},
		{time.Millisecond, time.Second},
		{1500 * time.Millisecond, 2 * time.Second},
		{time.Minute, time.Minute + time.Second},
	}
	for _, test := range tests {
		if got := recordTTL(now+int64(test.until), now); got != test.want {
			t.Errorf("recordTTL(+%v) = %v, want %v", test.until, got, test.want)
		}
	}
}
