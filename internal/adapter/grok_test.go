package adapter

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// grokSession writes one session in Grok's on-disk layout:
// <root>/sessions/<cwd url-encoded>/<uuid>/{summary.json,updates.jsonl}.
func grokSession(t *testing.T, root, cwd, uuid, summary, updates string) {
	t.Helper()
	dir := filepath.Join(root, "sessions", url.PathEscape(cwd), uuid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte(summary), 0o644); err != nil {
		t.Fatal(err)
	}
	if updates != "" {
		if err := os.WriteFile(filepath.Join(dir, "updates.jsonl"), []byte(updates), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func grokUpdateLine(total string) string {
	return `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"x","update":{"sessionUpdate":"agent_message_chunk"},"_meta":{"totalTokens":` + total + `}}}` + "\n"
}

func TestGrokSessionsLoadFromDotGrok(t *testing.T) {
	root := t.TempDir()
	grokSession(t, root, "/src/api", "0b6e7c1a-1111-4c1e-9a1b-000000000001",
		`{"info":{"id":"s-a"},"generated_title":"fix login","last_active_at":"2020-01-01T00:00:00Z"}`, grokUpdateLine("120"))
	grokSession(t, root, "/src/web", "0b6e7c1a-2222-4c1e-9a1b-000000000002",
		`{"info":{"id":"s-b"}}`, "")
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	sessions, err := NewGrokSource(root).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 {
		t.Fatalf("want 2 sessions, got %d: %+v", len(sessions), sessions)
	}
	dirs := map[string]bool{}
	for _, s := range sessions {
		if s.Agent != fleet.AgentGrok || !strings.HasPrefix(s.ID, "grok:s-") || s.CostUSD != 0 {
			t.Errorf("bad session %+v", s)
		}
		dirs[s.Dir] = true
	}
	if !dirs["/src/api"] || !dirs["/src/web"] {
		t.Errorf("cwd not decoded from dir name: %v", dirs)
	}
}

func TestGrokDedupesBySessionID(t *testing.T) {
	root := t.TempDir()
	grokSession(t, root, "/src/api", "u1", `{"info":{"id":"same"}}`, grokUpdateLine("10"))
	grokSession(t, root, "/src/other", "u2", `{"info":{"id":"same"}}`, grokUpdateLine("10"))

	sessions, err := NewGrokSource(root).Snapshot()
	if err != nil || len(sessions) != 1 || sessions[0].ID != "grok:same" {
		t.Fatalf("got %+v, %v", sessions, err)
	}
}

func TestGrokMissingRootIsEmptyNotError(t *testing.T) {
	sessions, err := NewGrokSource(filepath.Join(t.TempDir(), "nope")).Snapshot()
	if err != nil || len(sessions) != 0 {
		t.Fatalf("got %v, %v", sessions, err)
	}
}

func TestGrokHeadlessJSONTokensAndCost(t *testing.T) {
	root := t.TempDir()
	// totalTokens is a running total; the last line is still being written.
	grokSession(t, root, "/src/api", "u1", `{"info":{"id":"s1"},"generated_title":"refactor auth\nmore"}`,
		grokUpdateLine("800")+`{"jsonrpc":"2.0","method":"session/update","params":{"update":{}}}`+"\n"+
			grokUpdateLine("2000")+`{"params":{"_meta":{"totalTok`)

	sessions, err := NewGrokSource(root).Snapshot()
	if err != nil || len(sessions) != 1 {
		t.Fatalf("got %v, %v", sessions, err)
	}
	s := sessions[0]
	if s.Tokens != 2000 || s.CostUSD != 0 || s.LastEvent != "refactor auth" || s.Project != "api" || s.ID != "grok:s1" {
		t.Fatalf("bad telemetry %+v", s)
	}
}

func TestReadmeWarnsAboutXAITelemetryAndACP(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"xAI telemetry", "opt-out", "grok agent stdio"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README missing %q", want)
		}
	}
}

// The ACP client (`grok agent stdio`) lands as one more Source next to this
// one; the plug point is NewMultiSource.
func TestGrokPlugsIntoMultiSourceForACP(t *testing.T) {
	root := t.TempDir()
	grokSession(t, root, "/src/api", "u1", `{"info":{"id":"s1"}}`, grokUpdateLine("5"))

	sessions, err := NewMultiSource(NewGrokSource(root)).Snapshot()
	if err != nil || len(sessions) != 1 || sessions[0].Agent != fleet.AgentGrok || sessions[0].Tokens != 5 {
		t.Fatalf("got %+v, %v", sessions, err)
	}
}
