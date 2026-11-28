package ui

import (
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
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

// WE-557 criterio 2: el caché no cambia ni un byte de lo que se pinta, y
// OPEN SEA y el dashboard salen idénticos con el caché frío y caliente.
func TestElCacheDeEstilosNoCambiaLoQueSeVe(t *testing.T) {
	for _, c := range []struct {
		fg   string
		bold bool
		text string
	}{{colDeep, true, "▓"}, {"#123456", false, "≈"}, {colViolet, false, "▰"}} {
		want := lipgloss.NewStyle().Foreground(lipgloss.Color(c.fg)).Bold(c.bold).Render(c.text)
		for i := 0; i < 2; i++ {
			if got := paint(c.fg, c.bold, c.text); got != want {
				t.Fatalf("paint(%q,%v,%q) = %q, lipgloss da %q", c.fg, c.bold, c.text, got, want)
			}
		}
	}
	for _, vista := range []string{"lista", "dashboard", "open sea"} {
		m := flotaQuieta()
		m.sessions[0].Status = fleet.StatusWorking
		m.dashboard = vista == "dashboard"
		m.monitor = vista == "open sea"
		m.frame = 17
		paintMu.Lock()
		paintCache = map[paintKey]string{}
		paintMu.Unlock()
		frio, caliente := m.View(), m.View()
		if frio != caliente {
			t.Errorf("%s: el frame con caché caliente difiere del frío", vista)
		}
	}
}
