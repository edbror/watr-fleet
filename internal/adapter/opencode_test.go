// Pruebas de opencode.go contra fixtures del API v1 del server de OpenCode.
package adapter

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/edbror/watr-fleet/internal/fleet"
)

// servidorOpenCode sirve fixtures con la forma del API v1 de OpenCode:
// una sesión raíz en /repo/api, una subagente suya y una vieja fuera de la
// ventana. La raíz tiene un paso de assistant en curso.
func servidorOpenCode(t *testing.T) *httptest.Server {
	t.Helper()
	ahora := time.Now().UnixMilli()
	viejo := time.Now().Add(-48 * time.Hour).UnixMilli()
	sesiones := fmt.Sprintf(`[
	  {"id":"ses_raiz","projectID":"p","directory":"/repo/api","title":"migrar el esquema\ncon detalle","version":"0.15.0","time":{"created":%[1]d,"updated":%[1]d}},
	  {"id":"ses_hija","parentID":"ses_raiz","projectID":"p","directory":"/repo/api","title":"subtarea","version":"0.15.0","time":{"created":%[1]d,"updated":%[1]d}},
	  {"id":"ses_vieja","projectID":"p","directory":"/otro","title":"vieja","version":"0.15.0","time":{"created":%[2]d,"updated":%[2]d}}
	]`, ahora, viejo)
	mensajes := map[string]string{
		"ses_raiz": `[
		  {"info":{"id":"m1","sessionID":"ses_raiz","role":"user","time":{"created":1}},"parts":[]},
		  {"info":{"id":"m2","sessionID":"ses_raiz","role":"assistant","modelID":"claude-sonnet-4","providerID":"anthropic","cost":0.5,
		    "tokens":{"input":1000,"output":200,"reasoning":0,"cache":{"read":3000,"write":800}},"time":{"created":2,"completed":3}},"parts":[]},
		  {"info":{"id":"m3","sessionID":"ses_raiz","role":"assistant","modelID":"claude-sonnet-4","providerID":"anthropic","cost":0.25,
		    "tokens":{"input":2000,"output":500,"reasoning":100,"cache":{"read":7000,"write":400}},"time":{"created":4}},"parts":[]}
		]`,
		"ses_hija": `[
		  {"info":{"id":"h1","sessionID":"ses_hija","role":"assistant","modelID":"claude-haiku","providerID":"anthropic","cost":0.1,
		    "tokens":{"input":50,"output":50,"reasoning":0,"cache":{"read":0,"write":0}},"time":{"created":1,"completed":2}},"parts":[]}
		]`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /session", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sesiones) })
	mux.HandleFunc("GET /session/{id}/message", func(w http.ResponseWriter, r *http.Request) {
		m, ok := mensajes[r.PathValue("id")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, m)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenCodeSnapshotTelemetria(t *testing.T) {
	var src Source = NewOpenCodeSource(servidorOpenCode(t).URL)
	ses, err := src.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(ses) != 1 {
		t.Fatalf("filas = %d, se esperaba 1 (la hija se suma al padre, la vieja queda fuera)", len(ses))
	}
	s := ses[0]
	// 5000 + 10000 de la raíz, 100 de la hija.
	if s.Tokens != 15_100 {
		t.Errorf("tokens = %d, se esperaba 15100", s.Tokens)
	}
	if s.CostUSD < 0.849 || s.CostUSD > 0.851 {
		t.Errorf("costo = %.3f, se esperaba 0.85", s.CostUSD)
	}
	// El contexto es el último paso: 10000 / 200000.
	if s.ContextPct != 0.05 {
		t.Errorf("contexto = %.3f, se esperaba 0.05", s.ContextPct)
	}
	if s.ID != "oc:ses_raiz" || s.Agent != fleet.AgentOpenCode || s.Dir != "/repo/api" || s.Project != "api" {
		t.Errorf("identidad = %+v", s)
	}
	if s.Status != fleet.StatusWorking {
		t.Errorf("estado = %q, un paso sin completar es trabajo", s.Status)
	}
	if s.LastEvent != "migrar el esquema" {
		t.Errorf("evento = %q", s.LastEvent)
	}
}

// Sin server de OpenCode corriendo, la fuente no aporta filas ni error:
// es el caso normal, no una falla que deba ensuciar la flota.
func TestOpenCodeSinServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	ses, err := NewOpenCodeSource(url).Snapshot()
	if err != nil || len(ses) != 0 {
		t.Errorf("sin server: %d filas, err %v; se esperaba 0 y nil", len(ses), err)
	}
}

// La telemetría de OpenCode cae sobre el pane de tmux del mismo directorio,
// igual que la de Claude: una fila, con salto y con números.
func TestOpenCodeSeFusionaConTmux(t *testing.T) {
	pane := fakeSource{"tmux", []fleet.Session{{
		ID: "oc_X:0.0", Agent: fleet.AgentOpenCode, Status: fleet.StatusIdle,
		Dir: "/repo", Target: "oc_X:0.0", ContextPct: -1,
	}}}
	ses, err := NewMultiSource(pane, NewOpenCodeSource(servidorOpenCode(t).URL)).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(ses) != 1 {
		t.Fatalf("filas = %d, se esperaba 1", len(ses))
	}
	s := ses[0]
	if s.Target != "oc_X:0.0" || s.Tokens != 15_100 || s.ContextPct != 0.05 || s.Status != fleet.StatusWorking {
		t.Errorf("fila fusionada = %+v", s)
	}
}

// Un 401, un 404 o un JSON ilegible llegan a fleet.log aunque multiSource
// descarte el error porque tmux sí trajo filas; repetidos, se escriben una vez.
func TestOpenCodeFallasVanAlLog(t *testing.T) {
	casos := map[string]http.HandlerFunc{
		"401":  func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) },
		"404":  http.NotFound,
		"json": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"v2":`) },
	}
	for nombre, h := range casos {
		t.Run(nombre, func(t *testing.T) {
			var buf bytes.Buffer
			saved := logger
			logger = log.New(&buf, "", 0)
			t.Cleanup(func() { logger = saved })
			srv := httptest.NewServer(h)
			t.Cleanup(srv.Close)
			pane := fakeSource{"tmux", []fleet.Session{{ID: "p", Dir: "/repo", ContextPct: -1}}}
			src := NewMultiSource(pane, NewOpenCodeSource(srv.URL))
			for range 3 {
				if ses, err := src.Snapshot(); err != nil || len(ses) != 1 {
					t.Fatalf("filas %d, err %v", len(ses), err)
				}
			}
			if n := strings.Count(buf.String(), "opencode"); n != 1 {
				t.Errorf("log tiene %d líneas de opencode, se esperaba 1:\n%s", n, buf.String())
			}
		})
	}
}
