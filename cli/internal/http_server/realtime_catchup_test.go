package http_server

import (
	"testing"
	"time"
)

// acquireReplayForTest follows the handler's two-stage admission and releases
// the general slot when the additional replay budget rejects the plan.
func acquireReplayForTest(admission *realtimeCatchUpAdmission, userID string) (func(), *realtimeCatchUpAdmissionError) {
	release, err := admission.acquire(userID)
	if err != nil {
		return nil, err
	}
	if err := admission.consumeReplayToken(userID); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func TestRealtimeCatchUpAdmissionBoundsUserAndProcessConcurrency(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 3, time.Minute, func() time.Time { return now })

	releaseFirst, err := acquireReplayForTest(admission, "user-1")
	if err != nil {
		t.Fatalf("acquire first catch-up: %v", err)
	}
	if _, err := acquireReplayForTest(admission, "user-1"); err == nil || err.code != "catch_up_in_progress" {
		t.Fatalf("concurrent same-user acquire error = %+v, want catch_up_in_progress", err)
	}
	if _, err := acquireReplayForTest(admission, "user-2"); err == nil || err.code != "catch_up_server_busy" {
		t.Fatalf("global-capacity acquire error = %+v, want catch_up_server_busy", err)
	}

	releaseFirst()
	releaseFirst() // Release is deliberately safe on all return paths.
	releaseSecond, err := acquireReplayForTest(admission, "user-2")
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	releaseSecond()
}

// The admission keeps no per-user entry after a release. The rate-limit
// buckets bound their own memory.
func TestRealtimeCatchUpAdmissionReleaseRemovesActiveUser(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 1, time.Hour, func() time.Time { return now })

	release, err := admission.acquire("user-1")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if _, active := admission.active["user-1"]; !active {
		t.Fatal("admitted user is not active")
	}
	release()
	release()
	if len(admission.active) != 0 {
		t.Fatalf("active users after release = %d, want 0", len(admission.active))
	}
}

func TestRealtimeCatchUpAdmissionRateLimitsReplayAndBootstrapAttempts(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(2, 2, time.Minute, func() time.Time { return now })

	for attempt := range 2 {
		release, err := acquireReplayForTest(admission, "user-1")
		if err != nil {
			t.Fatalf("acquire attempt %d: %v", attempt+1, err)
		}
		release()
	}
	if _, err := acquireReplayForTest(admission, "user-1"); err == nil || err.code != "catch_up_rate_limited" || err.retryAfter != time.Minute {
		t.Fatalf("rate-limited acquire error = %+v, want one-minute retry", err)
	}

	now = now.Add(time.Minute)
	release, err := acquireReplayForTest(admission, "user-1")
	if err != nil {
		t.Fatalf("acquire after refill: %v", err)
	}
	release()
}

func TestRealtimeCatchUpAdmissionDoesNotChargeRejectedGlobalAttempt(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 1, time.Hour, func() time.Time { return now })

	releaseFirst, err := acquireReplayForTest(admission, "user-1")
	if err != nil {
		t.Fatalf("acquire first catch-up: %v", err)
	}
	if _, err := acquireReplayForTest(admission, "user-2"); err == nil || err.code != "catch_up_server_busy" {
		t.Fatalf("global-capacity acquire error = %+v, want catch_up_server_busy", err)
	}
	releaseFirst()

	releaseSecond, err := acquireReplayForTest(admission, "user-2")
	if err != nil {
		t.Fatalf("global rejection consumed user token: %v", err)
	}
	releaseSecond()
}

func TestRealtimeCatchUpAdmissionDoesNotChargeReplayBudgetForSmallGaps(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 1, time.Hour, func() time.Time { return now })

	release, err := acquireReplayForTest(admission, "user-1")
	if err != nil {
		t.Fatalf("consume rate token: %v", err)
	}
	release()

	release, err = admission.acquire("user-1")
	if err != nil {
		t.Fatalf("unmetered current-boundary reconnect: %v", err)
	}
	if _, err := admission.acquire("user-1"); err == nil || err.code != "catch_up_in_progress" {
		t.Fatalf("concurrent unmetered acquire error = %+v, want catch_up_in_progress", err)
	}
	release()

	if _, err := acquireReplayForTest(admission, "user-1"); err == nil || err.code != "catch_up_rate_limited" {
		t.Fatalf("metered replay after bypass error = %+v, want catch_up_rate_limited", err)
	}
}

func TestRealtimeCatchUpAdmissionChargesReplayBudgetDuringPlanning(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 1, time.Hour, func() time.Time { return now })

	release, err := admission.acquire("user-1")
	if err != nil {
		t.Fatalf("unmetered boundary admission: %v", err)
	}
	if err := admission.consumeReplayToken("user-1"); err != nil {
		t.Fatalf("charge newly-discovered gap: %v", err)
	}
	release()

	release, err = admission.acquire("user-1")
	if err != nil {
		t.Fatalf("second unmetered boundary admission: %v", err)
	}
	if err := admission.consumeReplayToken("user-1"); err == nil || err.code != "catch_up_rate_limited" {
		t.Fatalf("second gap charge error = %+v, want catch_up_rate_limited", err)
	}
	release()
}

func TestRealtimeCatchUpAdmissionRateLimitsSequentialGeneralCatchUps(t *testing.T) {
	now := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	admission := newRealtimeCatchUpAdmissionWithLimits(1, 1, time.Hour, func() time.Time { return now })

	for attempt := range realtimeCatchUpGeneralRateBurst {
		release, err := admission.acquire("user-1")
		if err != nil {
			t.Fatalf("general catch-up %d: %v", attempt+1, err)
		}
		release()
	}
	if _, err := admission.acquire("user-1"); err == nil || err.code != "catch_up_rate_limited" || err.retryAfter != time.Second {
		t.Fatalf("general rate-limit error = %+v, want one-second retry", err)
	}

	now = now.Add(time.Second)
	release, err := admission.acquire("user-1")
	if err != nil {
		t.Fatalf("general catch-up after refill: %v", err)
	}
	release()
}
