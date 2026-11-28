package adapter

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// Native terminals: agents running in plain iTerm2/Kitty/WezTerm tabs, no
// tmux. Each terminal is a terminalSource (enumerate via its own CLI) plus
// a Jumper (focus via the same CLI). Sessions carry their origin in
// fleet.Session.Terminal so `enter` knows which Jumper to call.
//
// ponytail: status is idle until a telemetry source (Claude transcripts)
// enriches the row by directory; reading pane text per terminal would give
// live status for agents without telemetry.

const (
	TerminalITerm2  = "iterm2"
	TerminalKitty   = "kitty"
	TerminalWezTerm = "wezterm"
)

// runCmd is swapped in tests; the terminals themselves are not available.
var runCmd = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

// Jumper brings one terminal's session to the front.
type Jumper interface {
	Jump(target string) error
}

type jumpFunc func(target string) error

func (f jumpFunc) Jump(target string) error { return f(target) }

// pane is what every terminal's listing boils down to.
type pane struct {
	id, cmdline, dir string
}

type terminalSource struct {
	name   string
	bin    string
	list   []string
	parse  func([]byte) ([]pane, error)
	jumper Jumper
}

var terminals = map[string]*terminalSource{
	TerminalKitty: {
		name: TerminalKitty, bin: "kitty",
		list: []string{"@", "ls"}, parse: parseKitty,
		jumper: jumpFunc(func(id string) error {
			_, err := runCmd("kitty", "@", "focus-window", "--match", "id:"+id)
			return err
		}),
	},
	TerminalWezTerm: {
		name: TerminalWezTerm, bin: "wezterm",
		list: []string{"cli", "list", "--format", "json"}, parse: parseWezTerm,
		jumper: jumpFunc(func(id string) error {
			_, err := runCmd("wezterm", "cli", "activate-pane", "--pane-id", id)
			return err
		}),
	},
	TerminalITerm2: {
		name: TerminalITerm2, bin: "osascript",
		list: []string{"-e", itermListScript}, parse: parseITerm2,
		jumper: jumpFunc(func(id string) error {
			_, err := runCmd("osascript", "-e", fmt.Sprintf(itermJumpScript, strconv.Quote(id)))
			return err
		}),
	},
}

// JumperFor returns the Jumper for a session's origin; nil means tmux,
// which the UI drives itself (attach needs the terminal handed over).
func JumperFor(terminal string) Jumper {
	if t, ok := terminals[terminal]; ok {
		return t.jumper
	}
	return nil
}

// NativeTerminalSources returns a Source for every terminal whose CLI is
// installed. iTerm2 only exists on macOS.
func NativeTerminalSources() []Source {
	var out []Source
	for _, name := range []string{TerminalITerm2, TerminalKitty, TerminalWezTerm} {
		t := terminals[name]
		if name == TerminalITerm2 && runtime.GOOS != "darwin" {
			continue
		}
		if _, err := exec.LookPath(t.bin); err == nil {
			out = append(out, t)
		}
	}
	return out
}

func (t *terminalSource) Name() string { return t.name }

func (t *terminalSource) Snapshot() ([]fleet.Session, error) {
	out, err := runCmd(t.bin, t.list...)
	if err != nil {
		return nil, fmt.Errorf("listing %s sessions: %w", t.name, err)
	}
	panes, err := t.parse(out)
	if err != nil {
		return nil, fmt.Errorf("parsing %s sessions: %w", t.name, err)
	}
	var sessions []fleet.Session
	for _, p := range panes {
		agent := fleet.AgentFromArgs(p.cmdline)
		if agent == fleet.AgentUnknown {
			continue
		}
		sessions = append(sessions, fleet.Session{
			ID:         t.name + ":" + p.id,
			Project:    baseDir(p.dir),
			Agent:      agent,
			Status:     fleet.StatusIdle,
			ContextPct: -1,
			Target:     p.id,
			Terminal:   t.name,
			Dir:        p.dir,
		})
	}
	return sessions, nil
}

func baseDir(dir string) string {
	dir = strings.TrimRight(dir, "/")
	if i := strings.LastIndex(dir, "/"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

// parseKitty reads `kitty @ ls`: os windows → tabs → windows, each with
// its foreground processes. The first one naming an agent wins.
func parseKitty(out []byte) ([]pane, error) {
	var osWindows []struct {
		Tabs []struct {
			Windows []struct {
				ID                  int    `json:"id"`
				Cwd                 string `json:"cwd"`
				ForegroundProcesses []struct {
					Cmdline []string `json:"cmdline"`
					Cwd     string   `json:"cwd"`
				} `json:"foreground_processes"`
			} `json:"windows"`
		} `json:"tabs"`
	}
	if err := json.Unmarshal(out, &osWindows); err != nil {
		return nil, err
	}
	var panes []pane
	for _, ow := range osWindows {
		for _, tab := range ow.Tabs {
			for _, w := range tab.Windows {
				p := pane{id: strconv.Itoa(w.ID), dir: w.Cwd}
				for _, fp := range w.ForegroundProcesses {
					cmd := strings.Join(fp.Cmdline, " ")
					if fleet.AgentFromArgs(cmd) != fleet.AgentUnknown {
						p.cmdline, p.dir = cmd, fp.Cwd
						break
					}
				}
				panes = append(panes, p)
			}
		}
	}
	return panes, nil
}

// parseWezTerm reads `wezterm cli list --format json`. WezTerm exposes no
// command line, only the pane title, which defaults to the foreground
// process name; cwd comes as a file:// URL.
func parseWezTerm(out []byte) ([]pane, error) {
	var list []struct {
		PaneID int    `json:"pane_id"`
		Title  string `json:"title"`
		Cwd    string `json:"cwd"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, err
	}
	panes := make([]pane, 0, len(list))
	for _, p := range list {
		dir := p.Cwd
		if u, err := url.Parse(p.Cwd); err == nil && u.Scheme == "file" {
			dir = u.Path
		}
		panes = append(panes, pane{id: strconv.Itoa(p.PaneID), cmdline: p.Title, dir: dir})
	}
	return panes, nil
}

// itermListScript prints one tab-separated line per session: unique id,
// foreground command line, cwd. The variables need shell integration for
// the cwd; without it the row has no directory and simply won't merge.
const itermListScript = `set out to ""
tell application "iTerm2"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in sessions of t
				tell s
					set out to out & (unique id) & tab & (variable named "session.commandLine") & tab & (variable named "session.path") & linefeed
				end tell
			end repeat
		end repeat
	end repeat
end tell
return out`

// itermJumpScript selects the window, tab and session with a unique id.
const itermJumpScript = `tell application "iTerm2"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in sessions of t
				if unique id of s is %s then
					select w
					tell t to select
					tell s to select
					activate
					return
				end if
			end repeat
		end repeat
	end repeat
end tell`

func parseITerm2(out []byte) ([]pane, error) {
	var panes []pane
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		panes = append(panes, pane{id: parts[0], cmdline: parts[1], dir: parts[2]})
	}
	return panes, nil
}
