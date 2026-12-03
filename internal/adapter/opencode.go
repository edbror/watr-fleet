package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// DefaultOpenCodeURL is where `opencode serve` listens unless told otherwise.
const DefaultOpenCodeURL = "http://127.0.0.1:4096"

// openCodeSource reads sessions from a running OpenCode server (the v1 HTTP
// API: GET /session, GET /session/:id/message) and produces sessions with
// REAL telemetry: OpenCode already prices every assistant message, so cost
// is what it reports, not an estimate from fleet's pricing table.
//
// ponytail: one server URL. The TUI picks a random port unless launched with
// --port; reaching every running instance would need discovery (mDNS or the
// process tree), worth doing once someone runs more than one.
type openCodeSource struct {
	base       string
	client     *http.Client
	lookback   time.Duration
	contextMax int
	mu         sync.Mutex // the cache is shared by whoever calls Snapshot
	cache      map[string]openCodeCached
	lastErr    string // last failure written to the log, so a poll loop does not repeat it
}

// openCodeCached skips refetching messages of a session that has not moved.
type openCodeCached struct {
	updated int64
	sum     openCodeSummary
}

// NewOpenCodeSource builds the OpenCode server adapter.
func NewOpenCodeSource(baseURL string) Source {
	return &openCodeSource{
		base:       baseURL,
		client:     &http.Client{Timeout: 2 * time.Second},
		lookback:   12 * time.Hour,
		contextMax: 200_000,
		cache:      map[string]openCodeCached{},
	}
}

func (o *openCodeSource) Name() string { return "opencode" }

// openCodeSession is the subset of an OpenCode Session fleet needs.
type openCodeSession struct {
	ID        string `json:"id"`
	ParentID  string `json:"parentID"`
	Directory string `json:"directory"`
	Title     string `json:"title"`
	Time      struct {
		Updated int64 `json:"updated"` // unix ms
	} `json:"time"`
}

// openCodeMessage is one element of GET /session/:id/message.
type openCodeMessage struct {
	Info struct {
		Role   string  `json:"role"`
		Cost   float64 `json:"cost"`
		Tokens struct {
			Input     int `json:"input"`
			Output    int `json:"output"`
			Reasoning int `json:"reasoning"`
			Cache     struct {
				Read  int `json:"read"`
				Write int `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
		Time struct {
			Completed int64 `json:"completed"`
		} `json:"time"`
		Error json.RawMessage `json:"error"`
	} `json:"info"`
}

// openCodeSummary is what one session's messages add up to.
type openCodeSummary struct {
	tokens   int
	cost     float64
	context  int  // tokens in the window as of the last assistant step
	inFlight bool // last assistant message has not completed
	errored  bool // last assistant message ended in an error
}

func (o *openCodeSource) Snapshot() ([]fleet.Session, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var all []openCodeSession
	if err := o.get("/session", &all); err != nil {
		if errors.Is(err, errSrvDown) {
			return nil, nil // no server running is the common case, not a failure
		}
		// multiSource drops a failing source's error whenever another
		// source has rows, so a 401/404/bad JSON must reach the log here.
		o.report(err)
		return nil, err
	}
	o.lastErr = ""

	cutoff := time.Now().Add(-o.lookback).UnixMilli()
	summaries := map[string]openCodeSummary{}
	for _, s := range all {
		if s.Time.Updated < cutoff {
			continue
		}
		sum, err := o.summarize(s)
		if err != nil {
			o.report(err)
			continue // one unreadable session must not blank the roster
		}
		summaries[s.ID] = sum
	}
	o.pruneCache(summaries)

	// Subagent sessions (Task tool) are children of the one that launched
	// them: their spend belongs to the parent row, as with Claude's Tasks.
	for _, s := range all {
		child, ok := summaries[s.ID]
		if s.ParentID == "" || !ok {
			continue
		}
		if parent, ok := summaries[s.ParentID]; ok {
			parent.tokens += child.tokens
			parent.cost += child.cost
			summaries[s.ParentID] = parent
		}
	}

	var sessions []fleet.Session
	for _, s := range all {
		sum, ok := summaries[s.ID]
		if !ok || s.ParentID != "" {
			continue
		}
		updated := time.UnixMilli(s.Time.Updated)
		sessions = append(sessions, fleet.Session{
			ID:         "oc:" + s.ID,
			Project:    filepath.Base(s.Directory),
			Agent:      fleet.AgentOpenCode,
			Status:     openCodeStatus(sum, updated),
			LastEvent:  firstLine(s.Title),
			Tokens:     sum.tokens,
			CostUSD:    sum.cost,
			ContextPct: clamp01(float64(sum.context) / float64(o.contextMax)),
			LastActive: updated,
			Dir:        s.Directory,
		})
	}
	return sessions, nil
}

// errSrvDown marks a transport failure: nothing listening, or not answering.
var errSrvDown = errors.New("opencode server not reachable")

// summarize folds a session's messages, reusing the last pass when the
// session's updated stamp has not moved.
func (o *openCodeSource) summarize(s openCodeSession) (openCodeSummary, error) {
	if hit, ok := o.cache[s.ID]; ok && hit.updated == s.Time.Updated {
		return hit.sum, nil
	}
	var msgs []openCodeMessage
	if err := o.get("/session/"+url.PathEscape(s.ID)+"/message", &msgs); err != nil {
		return openCodeSummary{}, err
	}
	var sum openCodeSummary
	for _, m := range msgs {
		if m.Info.Role != "assistant" {
			continue
		}
		t := m.Info.Tokens
		size := t.Input + t.Output + t.Reasoning + t.Cache.Read + t.Cache.Write
		sum.tokens += size
		sum.cost += m.Info.Cost
		// An aborted step reports zeros; keep the last real reading.
		if size > 0 {
			sum.context = size
		}
		sum.inFlight = m.Info.Time.Completed == 0
		sum.errored = len(m.Info.Error) > 0 && string(m.Info.Error) != "null"
	}
	o.cache[s.ID] = openCodeCached{updated: s.Time.Updated, sum: sum}
	return sum, nil
}

// report logs a failure once per distinct message.
func (o *openCodeSource) report(err error) {
	if msg := err.Error(); msg != o.lastErr {
		pricingLog().Print(msg) // fleet.log; get already prefixes "opencode <path>:"
		o.lastErr = msg
	}
}

func (o *openCodeSource) pruneCache(current map[string]openCodeSummary) {
	for id := range o.cache {
		if _, ok := current[id]; !ok {
			delete(o.cache, id)
		}
	}
}

// openCodeStatus: an assistant step still streaming is work; an error is
// an error; otherwise recency decides, as with transcripts.
//
// ponytail: permission prompts are not read here (they live on the event
// stream, GET /event); the tmux pane classifier already catches them.
func openCodeStatus(sum openCodeSummary, updated time.Time) fleet.Status {
	switch {
	case sum.errored:
		return fleet.StatusError
	case sum.inFlight || time.Since(updated) < 20*time.Second:
		return fleet.StatusWorking
	default:
		return fleet.StatusIdle
	}
}

func (o *openCodeSource) get(path string, into any) error {
	resp, err := o.client.Get(o.base + path)
	if err != nil {
		return fmt.Errorf("%w: %v", errSrvDown, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("opencode %s: %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return fmt.Errorf("opencode %s: decode: %w", path, err)
	}
	return nil
}
