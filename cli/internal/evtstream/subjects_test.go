package evtstream

import "testing"

func TestRBACDMAggregateUsesStableLane(t *testing.T) {
	aggregate := RBACDMAggregate()
	if got := aggregate.Subject(EventRBACPermissionGranted); got != "evt.rbac.dm.permission_granted" {
		t.Fatalf("DM RBAC subject = %q, want stable DM lane", got)
	}
}

// AuthorizationAggregate identifies the retired authorization-fence lane.
// Current writers do not publish to it. Keep this constructor so historical
// EVT records retain their stable subject mapping.
func AuthorizationAggregate() Aggregate {
	return Aggregate{Type: AggregateAuthorization, ID: AuthorizationSingletonID}
}
