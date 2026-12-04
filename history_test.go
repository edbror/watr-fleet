package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edbror/watr-fleet/internal/config"
	"github.com/edbror/watr-fleet/internal/fleet"
	"github.com/edbror/watr-fleet/internal/history"
)

type fakeSource struct{ sessions []fleet.Session }

func (f fakeSource) Name() string                       { return "fake" }
func (f fakeSource) Snapshot() ([]fleet.Session, error) { return f.sessions, nil }

var sampleFleet = fakeSource{[]fleet.Session{
	{ID: "a", Project: "watr", Agent: fleet.AgentClaude, Status: fleet.StatusWorking, Tokens: 1000, CostUSD: 1.5},
	{ID: "b", Project: "api", Agent: fleet.AgentGrok, Status: fleet.StatusNeedsYou, Tokens: 500, CostUSD: 0.25},
}}

func countSamples(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Criterion 1: default config creates ~/.local/share/fleet/fleet.db with history.
func TestHistoryDefaultCreatesDB(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	src, closeHistory := withHistory(cfg, sampleFleet, history.DefaultPath())
	if _, err := src.Snapshot(); err != nil {
		t.Fatal(err)
	}
	closeHistory()
	want := filepath.Join(os.Getenv("HOME"), ".local", "share", "fleet", "fleet.db")
	if history.DefaultPath() != want {
		t.Fatalf("db path = %s, want %s", history.DefaultPath(), want)
	}
	if n := countSamples(t, want); n != 2 {
		t.Fatalf("samples = %d, want 2 (one per session)", n)
	}
}

// Criterion 3: [history] enabled = false never creates or touches fleet.db.
func TestHistoryDisabledStaysInMemory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, "fleet.toml")
	os.WriteFile(cfgPath, []byte("[history]\nenabled = false\n"), 0o644)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	src, closeHistory := withHistory(cfg, sampleFleet, history.DefaultPath())
	sessions, err := src.Snapshot()
	closeHistory()
	if err != nil || len(sessions) != 2 {
		t.Fatalf("snapshot = %v, %v", sessions, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "fleet")); !os.IsNotExist(err) {
		t.Fatalf("history dir must not exist when disabled: %v", err)
	}
}

// Criterion 2: `fleet report` shows cost per project/agent and blocked vs working hours.
func TestReportSummarizesSamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fleet.db")
	store, err := history.Open(path, 90*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// Session "a" spent $0.50 before today; only today's $1.00 counts.
	store.Record(now.AddDate(0, 0, -2), 1800, []fleet.Session{{ID: "a", Project: "watr", Agent: fleet.AgentClaude, Status: fleet.StatusWorking, CostUSD: 0.5, Tokens: 400}})
	store.Record(now.Add(-time.Minute), 3600, sampleFleet.sessions)
	store.Close()

	var out bytes.Buffer
	if code := runReport([]string{"-config="}, &out, path); code != 0 {
		t.Fatalf("exit %d", code)
	}
	got := out.String()
	for _, want := range []string{"COST BY PROJECT", "COST BY AGENT", "HOURS", "watr", "api", "claude", "grok", "$1.00", "$0.25", "working", "blocked", "1.0h"} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "$1.50") {
		t.Errorf("report counted cost spent before the window:\n%s", got)
	}
}

// Criterion 5: by default samples older than 90 days are deleted.
func TestDefaultRetentionDrops90DayOldSamples(t *testing.T) {
	cfg, _ := config.Load("")
	retention := time.Duration(cfg.History.RetentionDays) * 24 * time.Hour
	if retention != 90*24*time.Hour {
		t.Fatalf("default retention = %v, want 90 days", retention)
	}
	path := filepath.Join(t.TempDir(), "fleet.db")
	store, err := history.Open(path, retention)
	if err != nil {
		t.Fatal(err)
	}
	store.Record(time.Now().AddDate(0, 0, -91), 30, sampleFleet.sessions)
	store.Record(time.Now().AddDate(0, 0, -89), 30, sampleFleet.sessions)
	store.Close()

	store, err = history.Open(path, retention) // prune runs on open
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	if n := countSamples(t, path); n != 2 {
		t.Fatalf("samples after prune = %d, want 2 (only the 89-day-old ones)", n)
	}
}
