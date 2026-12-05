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

// A new agent in the same tmux pane restarts the cumulative cost: the drop is
// a reset, not a refund. 5 USD yesterday, then a Claude at 3 and another at 2
// today in watr:0.0 bill 5 today, not -2.
func TestReportPaneResetCountsIncrements(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "fleet.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	today := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	pane := func(cost float64, tokens int) []fleet.Session {
		return []fleet.Session{{ID: "watr:0.0", Project: "watr", Agent: fleet.AgentClaude, CostUSD: cost, Tokens: tokens}}
	}
	for _, s := range []struct {
		at     time.Time
		cost   float64
		tokens int
	}{
		{today.Add(-2 * time.Hour), 5, 500},
		{today.Add(1 * time.Hour), 1, 100}, // new Claude: reset
		{today.Add(2 * time.Hour), 3, 300},
		{today.Add(3 * time.Hour), 2, 200}, // another new Claude: reset
	} {
		if err := store.Record(s.at, 30, pane(s.cost, s.tokens)); err != nil {
			t.Fatal(err)
		}
	}
	r, err := store.Report(today, today.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ByProject) != 1 || r.ByProject[0].CostUSD != 5 || r.ByProject[0].Tokens != 500 {
		t.Fatalf("by project = %+v, want watr $5.00 / 500 tokens", r.ByProject)
	}
}

// Close while the UI may still be snapshotting must not panic on a closed channel.
func TestRecorderCloseDuringSnapshot(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "fleet.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	rec := NewRecorder(fixedSource{{ID: "a"}}, store, 0)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				rec.Snapshot()
			}
		}
	}()
	time.Sleep(10 * time.Millisecond)
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	rec.Snapshot() // after Close: pass-through, no send
	close(stop)
}
