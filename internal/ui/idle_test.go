package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/edbror/watr-fleet/internal/adapter"
	"github.com/edbror/watr-fleet/internal/fleet"
)

func flotaQuieta() Model {
	m := NewModel(adapter.NewDemoFleet(1), time.Second)
	m.width, m.height = 140, 45
	m.sessions = []fleet.Session{
		{ID: "a", Project: "uno", Agent: fleet.AgentClaude, Status: fleet.StatusIdle},
		{ID: "b", Project: "dos", Agent: fleet.AgentClaude, Status: fleet.StatusIdle},
	}
	return m
}

// WE-557 criterio 1: en reposo el costo de CPU es (costo de un frame) /
// (intervalo entre frames). Se mide ese ciclo de trabajo con la lista sin
// actividad y tiene que quedar bajo 3% de un core.
func TestCPUEnReposoBajoTresPorCiento(t *testing.T) {
	m := flotaQuieta()
	if got := m.animCadence(); got < 500*time.Millisecond {
		t.Fatalf("en reposo el tick sigue a %v; tenía que bajar a 500ms-1s", got)
	}
	const frames = 200
	start := time.Now()
	for i := 0; i < frames; i++ {
		next, _ := m.Update(animTickMsg(time.Now()))
		m = next.(Model)
		_ = m.View()
	}
	duty := float64(time.Since(start)/frames) / float64(m.animCadence())
	t.Logf("frame medio %v, ciclo de trabajo %.2f%%", time.Since(start)/frames, duty*100)
	if duty >= 0.03 {
		t.Errorf("CPU en reposo %.2f%%, se esperaba < 3%%", duty*100)
	}
}

// Con algo pasando, o en OPEN SEA, la animación conserva su ritmo original.
func TestLaAnimacionSoloSeFrenaEnReposo(t *testing.T) {
	m := flotaQuieta()
	m.monitor = true
	if got := m.animCadence(); got != animInterval {
		t.Errorf("OPEN SEA quieto a %v, se esperaba %v", got, animInterval)
	}
	for _, st := range []fleet.Status{fleet.StatusWorking, fleet.StatusNeedsYou} {
		m := flotaQuieta()
		m.sessions[1].Status = st
		if got := m.animCadence(); got != animInterval {
			t.Errorf("con una sesión %v el tick va a %v, se esperaba %v", st, got, animInterval)
		}
	}
}

// WE-557 criterio 2 (revisión): el tick lento no frena los springs. Al mover
// el cursor la cadencia vuelve a 130ms hasta que el cursor aterriza, y solo
// entonces baja a la de reposo; igual con una pill que entra.
func TestLaCadenciaSigueRapidaMientrasUnSpringSeMueve(t *testing.T) {
	m := flotaQuieta()
	if got := m.animCadence(); got != idleInterval {
		t.Fatalf("flota quieta a %v, se esperaba %v", got, idleInterval)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	m = next.(Model)
	ticks := 0
	for ; m.animCadence() == animInterval; ticks++ {
		if ticks > 40 {
			t.Fatalf("el cursor no se asentó en %d ticks (pos %.4f vel %.4f)", ticks, m.cursorY.pos, m.cursorY.vel)
		}
		next, _ = m.Update(animTickMsg(time.Now()))
		m = next.(Model)
	}
	if ticks < 5 {
		t.Fatalf("j con flota quieta mantuvo 130ms solo %d ticks; el glide quedó a cadencia lenta", ticks)
	}
	if got := m.animCadence(); got != idleInterval || int(m.cursorY.pos+0.5) != 1 {
		t.Errorf("tras aterrizar: cadencia %v, cursorY %.3f; se esperaba %v en la fila 1", got, m.cursorY.pos, idleInterval)
	}

	m = flotaQuieta()
	m.pills = map[fleet.Agent]*spring{fleet.AgentClaude: {}}
	if got := m.animCadence(); got != animInterval {
		t.Errorf("con una pill entrando el tick va a %v, se esperaba %v", got, animInterval)
	}
}
