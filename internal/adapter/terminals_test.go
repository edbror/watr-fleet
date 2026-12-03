package adapter

import (
	"errors"
	"strings"
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// fakeCLI responde con salida fija y anota cada comando ejecutado.
func fakeCLI(t *testing.T, out string) *[]string {
	t.Helper()
	var calls []string
	prev := runCmd
	runCmd = func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return []byte(out), nil
	}
	t.Cleanup(func() { runCmd = prev })
	return &calls
}

// Enumera y comprueba que solo sale la sesión con agente, con su cwd.
func snapshotOne(t *testing.T, terminal, out, wantTarget, wantDir string) {
	t.Helper()
	calls := fakeCLI(t, out)
	ses, err := terminals[terminal].Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(ses) != 1 {
		t.Fatalf("sesiones = %d, se esperaba 1 (el shell sin agente no cuenta): %+v (cmd %v)", len(ses), ses, *calls)
	}
	s := ses[0]
	if s.Agent != fleet.AgentClaude || s.Target != wantTarget || s.Dir != wantDir || s.Terminal != terminal {
		t.Errorf("sesión = %+v", s)
	}
}

func TestITerm2Enumera(t *testing.T) {
	out := "W0T0P0:AAA\t/usr/local/bin/claude --resume\t/Users/ed/repo\n" +
		"W0T1P0:BBB\t-zsh\t/Users/ed\n"
	snapshotOne(t, TerminalITerm2, out, "W0T0P0:AAA", "/Users/ed/repo")
}

func TestKittyEnumera(t *testing.T) {
	out := `[{"id":1,"tabs":[{"id":1,"windows":[
		{"id":3,"cwd":"/home/ed","foreground_processes":[{"pid":10,"cwd":"/home/ed","cmdline":["zsh"]}]},
		{"id":7,"cwd":"/home/ed","foreground_processes":[{"pid":11,"cwd":"/home/ed/repo","cmdline":["claude","--resume"]}]}
	]}]}]`
	snapshotOne(t, TerminalKitty, out, "7", "/home/ed/repo")
	calls := fakeCLI(t, "")
	if err := JumperFor(TerminalKitty).Jump("7"); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[0]; got != "kitty @ focus-window --match id:7" {
		t.Errorf("salto = %q", got)
	}
}

func TestWezTermEnumera(t *testing.T) {
	out := `[{"window_id":0,"tab_id":0,"pane_id":4,"title":"zsh","cwd":"file://mac/Users/ed"},
		{"window_id":0,"tab_id":1,"pane_id":5,"title":"claude","cwd":"file://mac/Users/ed/repo"}]`
	snapshotOne(t, TerminalWezTerm, out, "5", "/Users/ed/repo")
	calls := fakeCLI(t, "")
	if err := JumperFor(TerminalWezTerm).Jump("5"); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[0]; got != "wezterm cli activate-pane --pane-id 5" {
		t.Errorf("salto = %q", got)
	}
}

// Source + Jumper: cada terminal tiene su Jumper, tmux no (lo maneja la UI),
// y el origen sobrevive al merge con la telemetría para que enter sepa a quién llamar.
func TestJumperPorOrigen(t *testing.T) {
	for _, term := range []string{TerminalITerm2, TerminalKitty, TerminalWezTerm} {
		if JumperFor(term) == nil {
			t.Errorf("%s sin Jumper", term)
		}
	}
	if JumperFor("") != nil {
		t.Error("tmux no debe tener Jumper nativo")
	}
	calls := fakeCLI(t, "")
	if err := JumperFor(TerminalITerm2).Jump("W0T0P0:AAA"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains((*calls)[0], `unique id of s is "W0T0P0:AAA"`) {
		t.Errorf("salto iTerm2 = %q", (*calls)[0])
	}

	native := fakeSource{"kitty", []fleet.Session{{ID: "kitty:7", Dir: "/repo", Target: "7", Terminal: TerminalKitty, ContextPct: -1}}}
	transcript := fakeSource{"claude", []fleet.Session{{ID: "cc:x", Dir: "/repo", Tokens: 5, ContextPct: 0.3}}}
	ses, _ := NewMultiSource(native, transcript).Snapshot()
	if len(ses) != 1 || ses[0].Terminal != TerminalKitty || ses[0].Tokens != 5 {
		t.Errorf("merge = %+v", ses)
	}
	ses, _ = NewMultiSource(transcript, native).Snapshot()
	if len(ses) != 1 || ses[0].Terminal != TerminalKitty || ses[0].Target != "7" {
		t.Errorf("el origen se perdió al heredar el salto: %+v", ses)
	}
}

// Una terminal cerrada no se lista (osascript abriría iTerm2), y una que
// falla sin filas deja la flota vacía, no un error que se vuelva banner.
func TestTerminalNativaCerradaOFallandoEsFlotaVacia(t *testing.T) {
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("KITTY_LISTEN_ON", "")
	var calls []string
	prev := runCmd
	runCmd = func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name)
		return nil, errors.New("exit status 1")
	}
	t.Cleanup(func() { runCmd = prev })

	for _, term := range []string{TerminalITerm2, TerminalKitty} {
		calls = nil
		if ses, err := terminals[term].Snapshot(); err != nil || len(ses) != 0 {
			t.Errorf("%s cerrada: %v %v", term, ses, err)
		}
		if len(calls) != 1 || calls[0] != "pgrep" {
			t.Errorf("%s cerrada no debe listarse: %v", term, calls)
		}
	}
	ses, err := NewMultiSource(terminals[TerminalWezTerm]).Snapshot()
	if err != nil || len(ses) != 0 {
		t.Errorf("wezterm fallando = %v, %v; se esperaba flota vacía", ses, err)
	}
}
