package adapter

import (
	"bufio"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// grokSource reads Grok Build sessions from the layout Grok leaves on disk
// (recon WE-546):
//
//	~/.grok/sessions/<cwd url-encoded>/<uuid>/summary.json
//	~/.grok/sessions/<cwd url-encoded>/<uuid>/updates.jsonl
//
// summary.json names the session; updates.jsonl carries the ACP session
// updates, whose params._meta.totalTokens is the session's running total.
// Grok reports no cost, so CostUSD stays 0.
//
// Level 3 (not built): Grok Build speaks ACP through `grok agent stdio`. A
// client on that pipe would give live status and remote approvals the way the
// tmux source does for panes; it plugs in as one more Source in
// NewMultiSource, so nothing here has to change shape when it lands.
//
// ponytail: `grok sessions list` is not shelled out to; add it as the
// fallback if a Grok release stops writing sessions to disk.
type grokSource struct {
	root     string
	lookback time.Duration
	mu       sync.Mutex
	cache    map[string]cachedGrok
}

type cachedGrok struct {
	mtime  time.Time
	size   int64
	tokens int
}

// NewGrokSource builds the Grok Build adapter over a ~/.grok directory.
func NewGrokSource(root string) Source {
	return &grokSource{root: root, lookback: 12 * time.Hour, cache: map[string]cachedGrok{}}
}

// DefaultGrokRoot resolves ~/.grok for the current user.
func DefaultGrokRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".grok")
}

func (g *grokSource) Name() string { return "grok" }

// grokSummary is the subset of summary.json fleet needs.
type grokSummary struct {
	Info struct {
		ID  string `json:"id"`
		Cwd string `json:"cwd"`
	} `json:"info"`
	GeneratedTitle string `json:"generated_title"`
	LastActiveAt   string `json:"last_active_at"`
}

// grokUpdate is the subset of an updates.jsonl line fleet needs.
type grokUpdate struct {
	Params struct {
		Meta struct {
			TotalTokens int `json:"totalTokens"`
		} `json:"_meta"`
	} `json:"params"`
}

func (g *grokSource) Snapshot() ([]fleet.Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.root == "" {
		return nil, nil
	}
	summaries, err := filepath.Glob(filepath.Join(g.root, "sessions", "*", "*", "summary.json"))
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-g.lookback)
	seen := map[string]bool{}
	byID := map[string]fleet.Session{}
	for _, summaryPath := range summaries {
		dir := filepath.Dir(summaryPath)
		raw, err := os.ReadFile(summaryPath)
		if err != nil {
			continue
		}
		var sum grokSummary
		if json.Unmarshal(raw, &sum) != nil {
			continue // half-written: the next poll rereads it
		}
		info, err := os.Stat(summaryPath)
		if err != nil {
			continue
		}
		active := info.ModTime()
		if t, err := time.Parse(time.RFC3339Nano, sum.LastActiveAt); err == nil && t.After(active) {
			active = t
		}
		updatesPath := filepath.Join(dir, "updates.jsonl")
		tokens := 0
		if uinfo, err := os.Stat(updatesPath); err == nil {
			seen[updatesPath] = true
			tokens = g.tokens(updatesPath, uinfo)
			if uinfo.ModTime().After(active) {
				active = uinfo.ModTime()
			}
		}
		if active.Before(cutoff) {
			continue
		}
		id := sum.Info.ID
		if id == "" {
			id = filepath.Base(dir)
		}
		cwd := sum.Info.Cwd
		if cwd == "" {
			cwd, _ = url.PathUnescape(filepath.Base(filepath.Dir(dir)))
		}
		status := fleet.StatusIdle
		if time.Since(active) < 20*time.Second {
			status = fleet.StatusWorking
		}
		s := fleet.Session{
			ID:         "grok:" + id,
			Project:    filepath.Base(cwd),
			Agent:      fleet.AgentGrok,
			Status:     status,
			LastEvent:  firstLine(strings.TrimSpace(sum.GeneratedTitle)),
			Tokens:     tokens,
			ContextPct: -1,
			LastActive: active,
			Dir:        cwd,
		}
		// One session can appear under several dirs; keep its freshest copy.
		if prev, ok := byID[s.ID]; !ok || s.LastActive.After(prev.LastActive) {
			byID[s.ID] = s
		}
	}
	for path := range g.cache {
		if !seen[path] {
			delete(g.cache, path)
		}
	}
	sessions := make([]fleet.Session, 0, len(byID))
	for _, s := range byID {
		sessions = append(sessions, s)
	}
	return sessions, nil
}

// tokens returns the last totalTokens in updates.jsonl, reparsing only when
// the file changed. A line still being written is skipped.
func (g *grokSource) tokens(path string, info os.FileInfo) int {
	if hit, ok := g.cache[path]; ok && hit.mtime.Equal(info.ModTime()) && hit.size == info.Size() {
		return hit.tokens
	}
	file, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer file.Close()
	total := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		var u grokUpdate
		if json.Unmarshal(scanner.Bytes(), &u) == nil && u.Params.Meta.TotalTokens > 0 {
			total = u.Params.Meta.TotalTokens
		}
	}
	g.cache[path] = cachedGrok{mtime: info.ModTime(), size: info.Size(), tokens: total}
	return total
}
