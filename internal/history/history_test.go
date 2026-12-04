package history

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

type fixedSource []fleet.Session

func (f fixedSource) Name() string                       { return "fixed" }
func (f fixedSource) Snapshot() ([]fleet.Session, error) { return f, nil }

// Criterion 4: sampling adds under 1ms per snapshot to the refresh loop.
func TestRecorderSampleUnder1ms(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "fleet.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	var src fixedSource
	for i := range 50 {
		src = append(src, fleet.Session{ID: fmt.Sprint(i), Project: "p", Agent: fleet.AgentClaude, Tokens: i, CostUSD: float64(i)})
	}
	rec := NewRecorder(src, store, 0) // interval 0: every snapshot is a sample, the worst case
	defer rec.Close()
	const n = 500
	start := time.Now()
	for range n {
		if _, err := rec.Snapshot(); err != nil {
			t.Fatal(err)
		}
	}
	if per := time.Since(start) / n; per >= time.Millisecond {
		t.Fatalf("sampling costs %v per snapshot, want < 1ms", per)
	}
}
