package adapter

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/edbror/watr-fleet/internal/fleet"
)

func TestACPSourceConsumesSessions(t *testing.T) {
	src := NewACPSource("gemini", strings.NewReader(""), &bytes.Buffer{})
	var _ Source = src
	src.handle([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk"}}}`))
	src.handle([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"usage_update","used":53000,"size":200000,"cost":{"amount":0.045,"currency":"USD"}}}}`))

	got, _ := src.Snapshot()
	if len(got) != 1 {
		t.Fatalf("sesiones = %d, se esperaba 1", len(got))
	}
	s := got[0]
	if s.Agent != "gemini" || s.Status != fleet.StatusWorking || s.Tokens != 53000 || s.ContextPct != 0.265 || s.CostUSD != 0.045 {
		t.Errorf("sesión ACP mal leída: %+v", s)
	}
}

func TestACPPermissionIsStructuredRequest(t *testing.T) {
	var out bytes.Buffer
	src := NewACPSource(fleet.AgentGrok, strings.NewReader(""), &out)
	src.handle([]byte(`{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"sessionId":"s1","toolCall":{"toolCallId":"t1","title":"Run tests"},"options":[{"optionId":"always","name":"Always","kind":"allow_always"},{"optionId":"once","name":"Allow","kind":"allow_once"},{"optionId":"no","name":"Reject","kind":"reject_once"}]}}`))

	got, _ := src.Snapshot()
	if got[0].Status != fleet.StatusNeedsYou || got[0].LastEvent != "Run tests" {
		t.Fatalf("el permiso no marcó needs-you: %+v", got[0])
	}
	if err := src.Approve("s1", true); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		ID     int `json:"id"`
		Result struct {
			Outcome struct{ Outcome, OptionID string } `json:"outcome"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatalf("respuesta no es JSON-RPC: %q", out.String())
	}
	if reply.ID != 7 || reply.Result.Outcome.Outcome != "selected" || reply.Result.Outcome.OptionID != "once" {
		t.Errorf("respuesta = %q, se esperaba id 7 con optionId once", out.String())
	}
	if got, _ := src.Snapshot(); got[0].Status != fleet.StatusWorking {
		t.Errorf("tras aprobar sigue en %s", got[0].Status)
	}
	if err := src.Approve("s1", false); err != ErrNoPendingPermission {
		t.Errorf("segunda respuesta al mismo request: err = %v", err)
	}
}

func TestReadmeTelemetryMatrix(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(readme)
	for _, want := range []string{"| Agent | pane | transcripts | API | ACP |", "| Gemini CLI |", "| Grok |"} {
		if !strings.Contains(text, want) {
			t.Errorf("README sin la matriz de telemetría: falta %q", want)
		}
	}
}
