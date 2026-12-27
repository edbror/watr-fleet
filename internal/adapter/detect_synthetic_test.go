package adapter

import (
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// Fixtures for the per-agent `detectors` table in tmux.go.
// Synthetic panes written from each CLI's documented prompt wording. They
// are NOT WE-544 captures; replace them when real captures exist.
var syntheticPanes = map[fleet.Agent]map[fleet.Status]string{
	"codex": {
		fleet.StatusNeedsYou: "Would you like to run the following command?\n  $ rm -rf dist\n› 1. Yes, proceed\n  2. No, and tell Codex what to do differently (esc)",
		fleet.StatusWorking:  "• Working (14s • esc to interrupt)",
		fleet.StatusError:    "■ stream error: exceeded retry limit, last status: 429 Too Many Requests",
	},
	"qwen": {
		fleet.StatusNeedsYou: "Allow execution of: 'npm'?\n● 1. Yes, allow once\n  2. Yes, allow always ...\n  3. No, suggest changes (esc)",
		fleet.StatusWorking:  "⠼ Reticulating splines (esc to cancel, 8s)",
		fleet.StatusError:    "✕ [API Error: 429 quota exceeded]",
	},
	"kimi": {
		fleet.StatusNeedsYou: "Shell is requesting approval to run command:\n  git push --force\n> Approve\n  Approve for this session\n  Reject",
		fleet.StatusWorking:  "⠹ Thinking",
		fleet.StatusError:    "LLM provider error: Error code: 401",
	},
	"hermes": {
		fleet.StatusNeedsYou: "⚠️  DANGEROUS COMMAND: recursive delete\n  rm -rf /tmp/build\n  [o]nce | [s]ession | [a]lways | [d]eny",
		fleet.StatusWorking:  "(◕‿◕) pondering...",
		fleet.StatusError:    "API call failed after 3 retries",
	},
	fleet.AgentPi: {
		fleet.StatusNeedsYou: "extension: overwrite src/main.go? (y/n)",
		fleet.StatusWorking:  "⠋ Working... (esc to abort)",
		fleet.StatusError:    "overloaded_error: Overloaded",
	},
	"kiro": {
		fleet.StatusNeedsYou: "Allow this action? Use 't' to trust (always allow) this tool for the session. [y/n/t]:",
		fleet.StatusWorking:  "⠸ Thinking...",
		fleet.StatusError:    "Kiro is having trouble responding right now",
	},
	"crush": {
		fleet.StatusNeedsYou: "Permission Required\nTool: bash\nCommand: make deploy\n [ Allow ]  [ Allow for Session ]  [ Deny ]",
		fleet.StatusWorking:  "Generating…",
		fleet.StatusError:    "provider error: request failed with status 500",
	},
	fleet.AgentGrok: {
		fleet.StatusNeedsYou: "Do you want to proceed with this operation?\n❯ Yes\n  Yes, and don't ask again this session\n  No",
		fleet.StatusWorking:  "⠙ Grokking… (3s · esc to interrupt)",
		fleet.StatusError:    "rate limit reached, try again later",
	},
}

func TestSyntheticPanesPerAgentDetector(t *testing.T) {
	for agent, panes := range syntheticPanes {
		if _, ok := detectors[agent]; !ok {
			t.Errorf("%s has no own entry in detectors (falls back to generic)", agent)
			continue
		}
		for want, pane := range panes {
			if got, _ := classify(pane, agent); got != want {
				t.Errorf("%s: %q = %s, want %s", agent, pane, got, want)
			}
		}
	}
}

// Ordinary output every agent streams while working. None of it may raise
// "needs you" or "error" — this is what the generic detector got wrong.
var benignPanes = []string{
	"--- FAIL: TestLogin (0.01s)\n    login_test.go:42: error: want 200, got 403\nFAIL",
	"HTTP/1.1 403 Forbidden\n{\"message\": \"Permission Required\"}",
	"npm ERR! rate limit exceeded for registry fetch\nretrying in 2s",
	"git branch -D old? (y/n) y\nDeleted branch old (was 1a2b3c4).\nnext: running go vet",
	"  if !allow { return errPermission } // continue? approve later\n  Do you want me to refactor this too? Tell me.\n> ",
	"■ Conversation interrupted - tell the model what to do differently\n> ",
}

func TestSyntheticBenignOutputNeverNeedsYouOrError(t *testing.T) {
	for agent := range syntheticPanes {
		for _, pane := range benignPanes {
			if got, _ := classify(pane, agent); got == fleet.StatusNeedsYou || got == fleet.StatusError {
				t.Errorf("%s: benign pane %q classified %s", agent, pane, got)
			}
		}
	}
}
