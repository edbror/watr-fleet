// fleet — a beautiful terminal dashboard for your fleet of AI coding agents.
//
//	fleet          monitor agents running in tmux
//	fleet --demo   simulated fleet, demoable anywhere
//	fleet report   today's cost and hours from history (--week for 7 days)
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/edbror/watr-fleet/internal/adapter"
	"github.com/edbror/watr-fleet/internal/buildinfo"
	"github.com/edbror/watr-fleet/internal/config"
	"github.com/edbror/watr-fleet/internal/fleet"
	"github.com/edbror/watr-fleet/internal/history"
	"github.com/edbror/watr-fleet/internal/notify"
	"github.com/edbror/watr-fleet/internal/ui"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "report" {
		os.Exit(runReport(os.Args[2:], os.Stdout, history.DefaultPath()))
	}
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

	source, closeHistory := withHistory(cfg, source, history.DefaultPath())

	notifier := &notify.Notifier{
		Threshold: time.Duration(cfg.Notify.ThresholdSeconds) * time.Second,
		NtfyTopic: cfg.Notify.NtfyTopic,
		Command:   cfg.Notify.Command,
	}
	model := ui.NewModel(source, *refresh).WithNotifier(notifier).WithTheme(cfg.Theme)
	program := tea.NewProgram(model, tea.WithAltScreen())
	_, err = program.Run()
	closeHistory()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet:", err)
		os.Exit(1)
	}
}

// historyInterval is how often a row per session lands in fleet.db.
const historyInterval = 30 * time.Second

// withHistory records snapshots into fleet.db unless [history] is disabled.
// A database that fails to open degrades to in-memory monitoring, never to a
// dead dashboard.
func withHistory(cfg config.Config, source adapter.Source, dbPath string) (adapter.Source, func()) {
	if !cfg.History.Enabled || dbPath == "" {
		return source, func() {}
	}
	store, err := history.Open(dbPath, time.Duration(cfg.History.RetentionDays)*24*time.Hour)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet: history disabled:", err)
		return source, func() {}
	}
	rec := history.NewRecorder(source, store, historyInterval)
	var once sync.Once
	return rec, func() { once.Do(func() { rec.Close() }) }
}

// runReport prints today's (or the last week's) costs and hours from fleet.db.
func runReport(args []string, out io.Writer, dbPath string) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	week := fs.Bool("week", false, "cover the last 7 days instead of today")
	configPath := fs.String("config", config.DefaultPath(), "fleet.toml path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet: bad config:", err)
		return 1
	}
	if _, err := os.Stat(dbPath); err != nil {
		fmt.Fprintln(os.Stderr, "fleet: no history yet at", dbPath)
		return 1
	}
	store, err := history.Open(dbPath, time.Duration(cfg.History.RetentionDays)*24*time.Hour)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet:", err)
		return 1
	}
	defer store.Close()
	now := time.Now()
	y, m, d := now.Date()
	since := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	if *week {
		since = since.AddDate(0, 0, -6)
	}
	r, err := store.Report(since, now.Add(time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fleet:", err)
		return 1
	}
	fmt.Fprint(out, ui.RenderReport(r, cfg.Theme))
	return 0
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
