package adapter

import (
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// Prueba el mapa detectors de tmux.go.
// ponytail: fixtures are representative of each CLI's documented UI, not yet
// WE-544 captures; replace the pane strings when the real ones arrive.
var agentPanes = map[fleet.Agent]struct{ needsYou, working, errored, narration string }{
	"pi":     {"Run make clean? [y/n]", "⠋ working... (esc to interrupt)", "ok\nerror: 401 unauthorized", "I will allow the user to set permission bits in the config"},
	"grok":   {"Do you want to proceed?\n❯ 1. Yes\n  2. No", "Thinking (esc to interrupt)", "done\nAPI error: overloaded", "the allow list and permission model are documented"},
	"kimi":   {"Approve once / Approve for this session / Reject", "⠙ Thinking (ctrl-c to interrupt)", "x\nError: connection error", "added an approval flow and allow rules to the handler"},
	"hermes": {"⚠ dangerous command: make clean\n[o]nce | [s]ession | [a]lways | [d]eny\nChoice [o/s/a/D]:", "⠹ working (ctrl+c to interrupt)", "x\nerror: provider failed", "this permission check should allow the call"},
	"codex":  {"Would you like to run the following command?\n❯ 1. Yes, proceed", "Working (12s • esc to interrupt)", "x\n■ stream error: connection reset", "wrote a function to allow retries and request permission"},
	"qwen":   {"Allow once\nAllow always\nNo", "⠴ Thinking… (esc to cancel, 4s)", "x\n✕ API error: 500", "the permission docs say allow lists are optional"},
	"kiro":   {"Allow this action? [y/n/t]:", "Thinking...", "x\nerror: request throttled", "to allow it, grant permission in settings"},
	"crush":  {"Permission required\nAllow   Allow for session   Deny", "⠸ Generating (esc to cancel)", "x\nerror: provider unreachable", "refactor so we allow overrides; permission is checked later"},
}

func TestPerAgentDetectors(t *testing.T) {
	for agent, p := range agentPanes {
		if _, ok := detectors[agent]; !ok {
			t.Errorf("%s: no entry in detectors", agent)
			continue
		}
		for name, c := range map[string]struct {
			pane string
			want fleet.Status
		}{
			"needsYou":  {p.needsYou, fleet.StatusNeedsYou},
			"working":   {p.working, fleet.StatusWorking},
			"errored":   {p.errored, fleet.StatusError},
			"narration": {p.narration, fleet.StatusIdle},
		} {
			if got, _ := classify(c.pane, agent); got != c.want {
				t.Errorf("%s/%s: status = %s, want %s", agent, name, got, c.want)
			}
		}
	}
}
