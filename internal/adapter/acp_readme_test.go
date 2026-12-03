package adapter

import (
	"os"
	"strings"
	"testing"
)

func TestREADMETelemetryMatrix(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "| Agent | pane | transcripts | API | ACP |") {
		t.Fatal("README sin matriz agente → pane/transcripts/API/ACP")
	}
	for _, a := range []string{"| Claude Code |", "| Gemini CLI |", "| Grok Build |"} {
		if !strings.Contains(s, a) {
			t.Errorf("matriz sin fila %q", a)
		}
	}
}
