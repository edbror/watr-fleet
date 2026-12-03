package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/edbror/watr-fleet/internal/adapter"
	"github.com/edbror/watr-fleet/internal/config"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The README hooks snippet must be valid JSON wiring Notification and Stop
// into ~/.fleet/events.jsonl, so it works pasted as-is.
func TestREADMEHooksSnippet(t *testing.T) {
	readme := readFile(t, "README.md")
	m := regexp.MustCompile("(?s)### Claude Code hooks.*?```json\n(.*?)```").FindStringSubmatch(readme)
	if m == nil {
		t.Fatal("README sin snippet json de hooks de Claude Code")
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(m[1]), &settings); err != nil {
		t.Fatalf("snippet no es JSON válido: %v", err)
	}
	for _, event := range []string{"Notification", "Stop"} {
		groups := settings.Hooks[event]
		if len(groups) == 0 || len(groups[0].Hooks) == 0 ||
			!strings.Contains(groups[0].Hooks[0].Command, "~/.fleet/events.jsonl") {
			t.Errorf("hook %s no escribe a ~/.fleet/events.jsonl", event)
		}
	}
}

// GoReleaser deprecated brews:; the cask needs the quarantine hook because
// fleet is not signed.
func TestGoReleaserUsesHomebrewCasks(t *testing.T) {
	cfg := readFile(t, ".goreleaser.yaml")
	if regexp.MustCompile(`(?m)^brews:`).MatchString(cfg) {
		t.Error(".goreleaser.yaml todavía usa brews: (deprecado)")
	}
	for _, want := range []string{
		"homebrew_casks:",
		"binaries: [fleet]",
		"install_steps:",
		`run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{ .StagedPath }}/fleet"]`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf(".goreleaser.yaml sin %q", want)
		}
	}
}

// Builds fleet with the exact -X flag GoReleaser uses and checks
// `fleet --version` reports the injected value.
func TestVersionFromGoReleaserLdflags(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	m := regexp.MustCompile(`-X (\S+)=\{\{ \.(?:Tag|Version) \}\}`).FindStringSubmatch(readFile(t, ".goreleaser.yaml"))
	if m == nil {
		t.Fatal(".goreleaser.yaml sin -X ...={{ .Tag }} en ldflags")
	}
	bin := filepath.Join(t.TempDir(), "fleet")
	if out, err := exec.Command("go", "build", "-ldflags", "-X "+m[1]+"=v7.7.7", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "fleet v7.7.7" {
		t.Errorf("fleet --version = %q, want %q", got, "fleet v7.7.7")
	}
	if strings.Contains(readFile(t, "internal/ui/view.go"), `"v0.10.1"`) {
		t.Error("internal/ui/view.go todavía hardcodea v0.10.1")
	}
}

// [tmux] stable_after_seconds in fleet.toml drives the working→idle downgrade.
func TestStableAfterFromFleetToml(t *testing.T) {
	original := adapter.StableAfter
	defer func() { adapter.StableAfter = original }()

	path := filepath.Join(t.TempDir(), "fleet.toml")
	if err := os.WriteFile(path, []byte("[tmux]\nstable_after_seconds = 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	applyConfig(cfg)
	if adapter.StableAfter != 10*time.Second {
		t.Fatalf("StableAfter = %v, want 10s", adapter.StableAfter)
	}

	cfg, _ = config.Load(filepath.Join(t.TempDir(), "missing.toml"))
	applyConfig(cfg)
	if adapter.StableAfter != 3*time.Second {
		t.Errorf("sin config StableAfter = %v, want 3s", adapter.StableAfter)
	}
}
