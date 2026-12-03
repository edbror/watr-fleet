package adapter

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// acpSource speaks the Agent Client Protocol (JSON-RPC 2.0 over stdio, one
// message per line) to any agent that exposes it — Gemini CLI
// (`gemini --experimental-acp`), Grok (`grok agent stdio`) and friends.
// State, tokens, cost and permissions arrive as structured messages, so
// there is no pane regex and no send-keys: a permission is a JSON-RPC
// request whose id we answer with the chosen option.
//
// ponytail: only the client side of a live stream is handled — no
// initialize/session/new handshake, no fs/terminal capabilities, and no
// process spawning. The caller wires r/w to an agent's stdio. Next step is
// a launcher that starts the agent, does the handshake and registers this
// Source next to tmux/claude in main.go.
type acpSource struct {
	agent    fleet.Agent
	mu       sync.Mutex // guards sessions and serializes writes to w
	w        io.Writer
	sessions map[string]*acpSession
}

type acpSession struct {
	s       fleet.Session
	pending json.RawMessage // id of the unanswered session/request_permission
	options []acpOption
}

type acpOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

type acpMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
		ToolCall  *struct {
			Title string `json:"title"`
		} `json:"toolCall"`
		Options []acpOption `json:"options"`
		Update  struct {
			SessionUpdate string `json:"sessionUpdate"`
			Title         string `json:"title"`
			Used          int    `json:"used"`
			Size          int    `json:"size"`
			Cost          *struct {
				Amount   float64 `json:"amount"`
				Currency string  `json:"currency"`
			} `json:"cost"`
		} `json:"update"`
	} `json:"params"`
}

// ErrNoPendingPermission means the session has nothing to approve.
var ErrNoPendingPermission = errors.New("acp: no pending permission request")

// NewACPSource consumes an ACP stream: r is the agent's stdout, w its stdin.
func NewACPSource(agent fleet.Agent, r io.Reader, w io.Writer) *acpSource {
	a := &acpSource{agent: agent, w: w, sessions: map[string]*acpSession{}}
	go a.consume(r)
	return a
}

func (a *acpSource) Name() string { return "acp:" + string(a.agent) }

func (a *acpSource) Snapshot() ([]fleet.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]fleet.Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		out = append(out, s.s)
	}
	return out, nil
}

func (a *acpSource) consume(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		a.handle(sc.Bytes())
	}
}

func (a *acpSource) handle(line []byte) {
	var m acpMessage
	if json.Unmarshal(line, &m) != nil || m.Params.SessionID == "" {
		return // responses to our own requests and junk carry no session state
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.session(m.Params.SessionID)
	now := time.Now()
	s.s.LastActive = now
	switch m.Method {
	case "session/request_permission":
		s.pending, s.options = m.ID, m.Params.Options
		s.s.Status, s.s.NeedsYouSince = fleet.StatusNeedsYou, now
		s.s.LastEvent = m.Params.Title
		if m.Params.ToolCall != nil && m.Params.ToolCall.Title != "" {
			s.s.LastEvent = m.Params.ToolCall.Title
		}
	case "session/update":
		u := m.Params.Update
		switch u.SessionUpdate {
		case "usage_update":
			s.s.Tokens = u.Used
			if u.Size > 0 {
				s.s.ContextPct = float64(u.Used) / float64(u.Size)
			}
			if u.Cost != nil && u.Cost.Currency == "USD" {
				s.s.CostUSD = u.Cost.Amount
			}
		case "session_info_update":
			if u.Title != "" {
				s.s.Project = u.Title
			}
		default:
			if s.pending == nil {
				s.s.Status = fleet.StatusWorking
			}
		}
	}
}

func (a *acpSource) session(id string) *acpSession {
	s, ok := a.sessions[id]
	if !ok {
		s = &acpSession{s: fleet.Session{
			ID: id, Project: id, Agent: a.agent,
			Status: fleet.StatusWorking, ContextPct: -1,
		}}
		a.sessions[id] = s
	}
	return s
}

// Approve answers the session's pending permission request with the
// agent's own allow/reject option. With no reject option on offer the
// request is cancelled, which the protocol treats as a denial.
func (a *acpSource) Approve(sessionID string, allow bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[sessionID]
	if !ok || s.pending == nil {
		return ErrNoPendingPermission
	}
	outcome := map[string]string{"outcome": "cancelled"}
	if id := pickOption(s.options, allow); id != "" {
		outcome = map[string]string{"outcome": "selected", "optionId": id}
	} else if allow {
		return fmt.Errorf("acp: session %s offers no allow option", sessionID)
	}
	reply, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": s.pending,
		"result": map[string]any{"outcome": outcome},
	})
	if _, err := a.w.Write(append(reply, '\n')); err != nil {
		return err
	}
	s.pending, s.options = nil, nil
	s.s.Status, s.s.NeedsYouSince = fleet.StatusWorking, time.Time{}
	return nil
}

// pickOption only ever approves once: approving from a dashboard must
// never silently widen the agent's standing permissions. Rejecting may
// fall back to reject_always — narrowing is safe.
func pickOption(options []acpOption, allow bool) string {
	fallback := ""
	for _, o := range options {
		switch {
		case allow && o.Kind == "allow_once", !allow && o.Kind == "reject_once":
			return o.OptionID
		case !allow && o.Kind == "reject_always":
			fallback = o.OptionID
		}
	}
	return fallback
}
