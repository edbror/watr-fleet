package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/edbror/watr-fleet/internal/config"
	"github.com/edbror/watr-fleet/internal/fleet"
)

func restaurarTema(t *testing.T) { t.Cleanup(func() { applyTheme(themes[0]) }) }

func tick(m Model) Model {
	next, _ := m.Update(animTickMsg(time.Time{}))
	return next.(Model)
}

func tecla(m Model, k string) Model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	return next.(Model)
}

// Criterio 1: theme = "synthwave" en fleet.toml pinta con la paleta synthwave.
func TestTemaDesdeFleetToml(t *testing.T) {
	restaurarTema(t)
	path := filepath.Join(t.TempDir(), "fleet.toml")
	os.WriteFile(path, []byte(`theme = "synthwave"`+"\n"), 0o644)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	NewModel(nil, time.Second).WithTheme(cfg.Theme)
	want := themes[themeIndex("synthwave")]
	if want.Name != "synthwave" || colDeep != want.Deep || colAbyss != want.Abyss || colAmber != want.Amber {
		t.Errorf("paleta activa %s/%s/%s, se esperaba la de synthwave", colDeep, colAbyss, colAmber)
	}
}

// Criterio 2: 't' rota entre los temas y vuelve al primero, sin reiniciar.
func TestTeclaTRotaTemas(t *testing.T) {
	restaurarTema(t)
	m := NewModel(nil, time.Second)
	var vistos []string
	for range themes {
		m = tecla(m, "t")
		vistos = append(vistos, themes[m.theme].Name)
		if colDeep != themes[m.theme].Deep {
			t.Fatalf("tras 't' el tema es %s pero la paleta no cambió", themes[m.theme].Name)
		}
	}
	want := []string{"synthwave", "matrix", "paper", "deep"}
	for i := range want {
		if vistos[i] != want[i] {
			t.Fatalf("ciclo %v, se esperaba %v", vistos, want)
		}
	}
}

// Criterio 3: el cursor dibujado no salta: viaja con resorte y se pasa un
// poco antes de asentarse (inercia).
func TestCursorAterrizaConResorte(t *testing.T) {
	m := NewModel(nil, time.Second)
	m.sessions = make([]fleet.Session, 5)
	m = tecla(m, "j")
	m = tecla(m, "j")
	m = tick(m)
	if p := m.cursorY.pos; p <= 0 || p >= 2 {
		t.Fatalf("tras un tick el cursor está en %.2f; tenía que ir en camino a 2", p)
	}
	max := 0.0
	for i := 0; i < 60; i++ {
		m = tick(m)
		if m.cursorY.pos > max {
			max = m.cursorY.pos
		}
	}
	if max <= 2 {
		t.Errorf("el cursor nunca se pasó de 2 (máx %.3f): sin inercia", max)
	}
	if d := m.cursorY.pos - 2; d > 0.01 || d < -0.01 {
		t.Errorf("el cursor no se asentó en 2: %.3f", m.cursorY.pos)
	}
}

// Criterio 4: la ola de OPEN SEA sigue al burn rate con suavidad, no de golpe.
func TestOlaRespondeSuaveAlBurn(t *testing.T) {
	m := NewModel(nil, time.Second)
	m.burn = []int{1_000_000} // 60M/min: energía objetivo 1
	m = tick(m)
	if e := m.sea.pos; e <= 0 || e >= 0.9 {
		t.Fatalf("tras un tick la energía es %.2f; tenía que subir de a poco", e)
	}
	for i := 0; i < 60; i++ {
		m = tick(m)
	}
	if d := m.sea.pos - 1; d > 0.01 || d < -0.01 {
		t.Errorf("la ola no se asentó en el burn: %.3f", m.sea.pos)
	}
}

// Criterio 5: una pill nueva entra creciendo con resorte, no aparece entera.
func TestPillEntraConResorte(t *testing.T) {
	m := NewModel(nil, time.Second)
	next, _ := m.Update(snapshotMsg{sessions: []fleet.Session{{ID: "a", Agent: fleet.AgentClaude}}})
	m = next.(Model)
	if m.pill(fleet.AgentClaude) == agentPill(fleet.AgentClaude) {
		t.Fatal("la pill apareció entera antes de animar")
	}
	m = tick(m)
	if p := m.pills[fleet.AgentClaude].pos; p <= 0 || p >= 1 {
		t.Fatalf("tras un tick la pill está en %.2f; tenía que ir entrando", p)
	}
	for i := 0; i < 60; i++ {
		m = tick(m)
	}
	if m.pill(fleet.AgentClaude) != agentPill(fleet.AgentClaude) {
		t.Error("la pill no terminó de entrar")
	}
}

// Criterio 6: los colores por agente no dependen del tema.
func TestColoresDeAgenteNoCambianConElTema(t *testing.T) {
	restaurarTema(t)
	agentes := []fleet.Agent{fleet.AgentClaude, fleet.AgentOpenCode, fleet.AgentPi, fleet.AgentGrok}
	base := map[fleet.Agent][2]any{}
	for _, a := range agentes {
		s := pillStyle(a)
		base[a] = [2]any{s.GetBackground(), s.GetForeground()}
	}
	for _, th := range themes {
		applyTheme(th)
		for _, a := range agentes {
			s := pillStyle(a)
			if got := [2]any{s.GetBackground(), s.GetForeground()}; got != base[a] {
				t.Errorf("tema %s cambió la pill de %s: %v, antes %v", th.Name, a, got, base[a])
			}
		}
	}
}
