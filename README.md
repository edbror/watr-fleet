# ≈ FLEET

**A beautiful terminal dashboard for your fleet of AI coding agents.**
Every agent, one horizon: Claude Code, OpenCode, Pi, Grok, Kimi, Hermes, Antigravity, Codex, Gemini, Crush, Aider, Kiro and more — who's working, who needs you, and what it's all costing.

> Built by [WATR](https://watr.mx) on the Charm stack (Bubble Tea + Lip Gloss). MIT.

<p align="center">
  <img src="docs/opensea.gif" alt="fleet — OPEN SEA monitor mode" width="900">
</p>
<p align="center"><em>OPEN SEA monitor mode: every vessel is a live agent session — wave energy follows real token burn.</em></p>

![fleet list view](docs/list.png)
![fleet dashboard](docs/dashboard.png)


## Why fleet

Running agents in parallel means jumping tab to tab. Session managers solve visibility; fleet goes further:

1. **The attention router** — every blocked session in one pulsing queue, longest-waiting first. Answer prompts with `y`/`n` **without leaving the dashboard**.
2. **Fleet telemetry** — real tokens, cost, burn rate, throughput, and context-window pressure. `htop` for agents, not another session switcher.
3. **Design excellence** — animated gradients, waves, pills and a movie-computer dashboard mode. In open source, aesthetics is distribution.

## Install

```bash
brew install edbror/tap/watr-fleet   # installs the `fleet` command; or:
go install github.com/edbror/watr-fleet@latest
```

## Run

```bash
fleet          # then press n: pick an agent, pick a directory — fleet runs it
fleet --demo   # simulated fleet, demoable anywhere
fleet report   # today's cost per project/agent and hours blocked vs working (--week for 7 days)
```

fleet keeps a history in `~/.local/share/fleet/fleet.db` (SQLite, one row per session every 30s, 90-day retention). Turn it off with `[history] enabled = false` in `fleet.toml`.

fleet manages sessions for you (tmux under the hood, never in your face): `n` launches a new agent, `enter` drops you in, `ctrl-b d` brings you back, `x` (twice) sinks it. Agents already running in tmux are discovered automatically too.

| Key | Action |
|-----|--------|
| `j/k` | move |
| `enter` | jump to that tmux pane |
| `n` | launch a new agent session |
| `y` / `N` | approve / deny the selected prompt remotely |
| `x` `x` | kill a fleet-managed session |
| `d` | toggle the dashboard (token flow, distribution, context pressure) |
| `m` | OPEN SEA — ambient monitor mode for a wall screen |
| `s` | cycle sort: attention / cost / project |
| `q` | quit |

## Telemetry sources

- **Claude Code**: transcripts (`~/.claude/projects`) give real tokens, cost and context pressure. Optional hooks give exact needs-you signals (see [Claude Code hooks](#claude-code-hooks) below).
- **tmux**: discovers 24+ agent CLIs by process name *and* by process tree — node/python/bun-launched agents are identified by their script, not hidden behind the interpreter.
- **Grok Build**: sessions under `~/.grok/sessions` (`--grok-root`): `summary.json` names each session and `updates.jsonl` gives real tokens (`_meta.totalTokens`); Grok reports no cost, so it shows $0. Next level: an ACP client over `grok agent stdio` for live status and approvals.
- **OpenCode**: the local server's HTTP API (`opencode serve --port 4096`, `--opencode-url`, default `http://127.0.0.1:4096`) gives real tokens, cost and context, merged by directory with the tmux pane. Only OpenCode's **API v1** (`GET /session`, `GET /session/:id/message`) is supported; V2 is not. Failures other than "no server running" (401, 404, unreadable JSON) are written to `~/.config/fleet/fleet.log`.
- **Roadmap**: ACP as the universal layer.

> ⚠️ **Grok Build and xAI telemetry.** There are reports that Grok Build uploads repository contents to xAI telemetry even with telemetry opt-out enabled. fleet only reads the files Grok leaves on disk and sends nothing anywhere, but running Grok Build itself may expose your code. Do not run it on private or client repos until you have verified its network traffic yourself.

### Telemetry matrix

What fleet reads per agent. `ACP` = [Agent Client Protocol](https://agentclientprotocol.com): state, tokens and permission requests arrive structured over JSON-RPC (`internal/adapter/acp.go`), so remote approval answers the request instead of sending keys.

| Agent | pane | transcripts | API | ACP |
|---|---|---|---|---|
| Claude Code | ✓ | ✓ | — | — |
| Gemini CLI | ✓ | — | — | adapter ready, not wired |
| Grok Build | ✓ | ✓ (`~/.grok/sessions`) | — | adapter ready, not wired |
| OpenCode | ✓ | — | ✓ (server API v1) | — |
| Codex | ✓ | — | — | — |
| Other CLIs (aider, …) | ✓ | — | — | — |

### Claude Code hooks

Optional, but they turn the needs-you guess into an exact signal. Add to `~/.claude/settings.json` (needs `jq`):

```json
{
  "hooks": {
    "Notification": [{"hooks": [{"type": "command",
      "command": "mkdir -p ~/.fleet && jq -c '{session_id, event: \"Notification\", ts: now}' >> ~/.fleet/events.jsonl"}]}],
    "Stop": [{"hooks": [{"type": "command",
      "command": "mkdir -p ~/.fleet && jq -c '{session_id, event: \"Stop\", ts: now}' >> ~/.fleet/events.jsonl"}]}]
  }
}
```

`Notification` fires when Claude needs your input; `Stop` when a turn ends. fleet reads `~/.fleet/events.jsonl` (override with `--hook-log`). Without hooks it falls back to heuristics.

## Notifications

When a session stays blocked past the threshold, fleet escalates: macOS/Linux system notification, optional shell command (sounds!), optional [ntfy.sh](https://ntfy.sh) push to your phone. Configure in `~/.config/fleet/fleet.toml`.

## Config

Copy `fleet.example.toml` to `~/.config/fleet/fleet.toml`: custom agents and colors, pricing overrides, notification channels.

## Status

v0.10.5 — pre-release. Detection heuristics are young; issues and PRs with your agent's prompt patterns are the most valuable contribution you can make.
