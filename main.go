// fleet — a beautiful terminal dashboard for your fleet of AI coding agents.
//
//	fleet          monitor agents running in tmux
//	fleet --demo   simulated fleet, demoable anywhere
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/edbror/watr-fleet/internal/adapter"
	"github.com/edbror/watr-fleet/internal/buildinfo"
	"github.com/edbror/watr-fleet/internal/config"
	"github.com/edbror/watr-fleet/internal/fleet"
	"github.com/edbror/watr-fleet/internal/notify"
	"github.com/edbror/watr-fleet/internal/ui"
)

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	demo := flag.Bool("demo", false, "run with a simulated fleet")
	refresh := flag.Duration("refresh", 800*time.Millisecond, "dashboard refresh interval")
	seed := flag.Int64("seed", 7, "seed for the demo fleet")
	claudeRoot := flag.String("claude-root", adapter.DefaultClaudeRoot(), "Claude Code transcripts directory")
	grokRoot := flag.String("grok-root", adapter.DefaultGrokRoot(), "Grok Build sessions directory")
	openCodeURL := flag.String("opencode-url", adapter.DefaultOpenCodeURL, "OpenCode server address (opencode serve, API v1)")
	hookLogPath := flag.String("hook-log", adapter.DefaultHookLogPath(), "fleet hook events file")
	configPath := flag.String("config", config.DefaultPath(), "fleet.toml path")
	flag.Parse()

	// Answer before touching config or tmux: `fleet --version` must work on a
	// machine where neither is set up yet.
	if *showVersion {
		fmt.Println("fleet", buildinfo.Version())
		return
	}

	if *refresh < 200*time.Millisecond {
		*refresh = 200 * time.Millisecond // floor: protect tmux and CPU from a zero-interval poll loop
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet: bad config:", err)
		os.Exit(1)
	}
	applyConfig(cfg)

	source, err := buildSource(*demo, *seed, *claudeRoot, *grokRoot, *hookLogPath, *openCodeURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet:", err)
		os.Exit(1)
	}

	notifier := &notify.Notifier{
		Threshold: time.Duration(cfg.Notify.ThresholdSeconds) * time.Second,
		NtfyTopic: cfg.Notify.NtfyTopic,
		Command:   cfg.Notify.Command,
	}
	model := ui.NewModel(source, *refresh).WithNotifier(notifier).WithTheme(cfg.Theme)
	program := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "fleet:", err)
		os.Exit(1)
	}
}

// applyConfig registers custom agents, pricing overrides and tmux tuning.
func applyConfig(cfg config.Config) {
	adapter.StableAfter = time.Duration(cfg.Tmux.StableAfterSeconds * float64(time.Second))
	for name, agent := range cfg.Agents {
		fleet.RegisterAgent(name, agent.Hex, agent.Aliases...)
	}
	for family, p := range cfg.Pricing {
		adapter.OverridePricing(family, p.Input, p.Output, p.CacheRead, p.CacheWrite)
	}
}

// buildSource composes the fleet view: tmux and native terminals
// (iTerm2/Kitty/WezTerm, when installed) discover sessions, and the
// Claude Code, Grok Build and OpenCode sources enrich matching sessions with real telemetry.
func buildSource(demo bool, seed int64, claudeRoot, grokRoot, hookLogPath, openCodeURL string) (adapter.Source, error) {
	if demo {
		return adapter.NewDemoFleet(seed), nil
	}
	sources := adapter.NativeTerminalSources()
	tmux, err := adapter.NewTmuxSource()
	if err != nil && len(sources) == 0 {
		return nil, err
	}
	if err == nil {
		sources = append([]adapter.Source{tmux}, sources...)
	}
	claude := adapter.NewClaudeSource(claudeRoot, adapter.NewHookLog(hookLogPath))
	return adapter.NewMultiSource(append(sources, claude, adapter.NewGrokSource(grokRoot), adapter.NewOpenCodeSource(openCodeURL))...), nil
}
