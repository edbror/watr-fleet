package adapter

import (
	"testing"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// The working→idle downgrade follows the configured StableAfter, not a const.
func TestReconcileRespectsStableAfter(t *testing.T) {
	original := StableAfter
	defer func() { StableAfter = original }()

	StableAfter = 10 * time.Second
	if got := reconcileWithActivity(fleet.StatusWorking, 5*time.Second, true); got != fleet.StatusWorking {
		t.Errorf("5s static, threshold 10s: got %v, want working", got)
	}
	if got := reconcileWithActivity(fleet.StatusWorking, 11*time.Second, true); got != fleet.StatusIdle {
		t.Errorf("11s static, threshold 10s: got %v, want idle", got)
	}
}
