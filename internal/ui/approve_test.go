package ui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// Captured verbatim on 29-nov-2026 from OpenCode v1.18.34 with a real file
// write pending (WE-1236). Buttons, not y/n: y and n were sent and nothing
// moved; Enter wrote the file; Escape rejected and the session answered the
// next prompt.
const permisoOpenCode = `  ┃  △ Permission required
  ┃    → Edit nota.txt
  ┃
  ┃                                                         1 + hola
  ┃
  ┃   Allow once   Allow always   Reject                               ctrl+f fullscreen  ⇆ select  enter confirm
  ┃                                                                                                                     • OpenCode 1.18.34`

// Same session, first screen after launch. y and n were sent: nothing moved.
const actualizacionOpenCode = `                                                    Update Available                                     esc
                                                    A new release v1.19.6 is available. Would you like to
                                                    update now?
                                                                                              Skip  Confirm
                                           ┃
                                           ┃  Ask anything… "Fix broken tests"`

func TestOpenCodeApruebaConEnterYRechazaConEscape(t *testing.T) {
	if got := approvalKeys(fleet.AgentOpenCode, true); !slices.Equal(got, []string{"Enter"}) {
		t.Errorf("aprobar = %q, el prompt real sólo se contesta con Enter", got)
	}
	if got := approvalKeys(fleet.AgentOpenCode, false); !slices.Equal(got, []string{"Escape"}) {
		t.Errorf("rechazar = %q, el prompt real sólo rechaza con Escape", got)
	}
}

func TestNoSeContestaElModalDeActualizacionDeOpenCode(t *testing.T) {
	if !enLaPuertaDeConfianza(actualizacionOpenCode) {
		t.Error("no reconoció el modal de actualización")
	}
	if enLaPuertaDeConfianza(permisoOpenCode) {
		t.Error("tomó el prompt de permisos de OpenCode por el modal")
	}
}

// sendAnswer mira el pane de verdad antes de teclear, también en OpenCode.
func TestSendAnswerSeNiegaAnteElModalEnUnPaneReal(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("sin tmux")
	}
	dir := t.TempDir()
	pantalla := filepath.Join(dir, "pantalla")
	if err := os.WriteFile(pantalla, []byte(actualizacionOpenCode+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sesion := "we1236-" + filepath.Base(dir)
	if err := exec.Command("tmux", "new-session", "-d", "-s", sesion, "-x", "160", "-y", "20",
		"cat "+pantalla+"; sleep 30").Run(); err != nil {
		t.Skipf("no se pudo abrir un pane: %v", err)
	}
	t.Cleanup(func() { exec.Command("tmux", "kill-session", "-t", sesion).Run() })
	for range 50 {
		if out, _ := capturarPane(sesion); enLaPuertaDeConfianza(out) {
			break
		}
		exec.Command("sleep", "0.05").Run()
	}
	s := fleet.Session{Agent: fleet.AgentOpenCode, Target: sesion}
	if err := sendAnswer(s, true); !errors.Is(err, ErrPuertaDeConfianza) {
		t.Errorf("sendAnswer = %v, tenía que negarse ante el modal", err)
	}
}

// Si el bloqueo es el modal de actualización, el aviso no puede mandar al
// usuario a buscar una pantalla de confianza que no está ahí.
func TestElAvisoNombraElModalDeActualizacion(t *testing.T) {
	aviso := answerFlash(answerResultMsg{project: "aoe_X", err: ErrPuertaDeConfianza})
	if !strings.Contains(aviso, "update modal") {
		t.Errorf("aviso = %q, tenía que nombrar el modal de actualización", aviso)
	}
}
