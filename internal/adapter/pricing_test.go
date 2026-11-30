package adapter

import (
	"bytes"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withPricingTable restores the global table after a test mutates it.
func withPricingTable(t *testing.T) {
	saved := maps.Clone(pricingTable)
	t.Cleanup(func() { pricingTable = saved })
}

// panicTransport fails the test if anything reaches for the network.
type panicTransport struct{ t *testing.T }

func (p panicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	p.t.Fatalf("unexpected network call to %s", r.URL)
	return nil, nil
}

func TestPricingJSONUpdatesWithoutRebuild(t *testing.T) {
	withPricingTable(t)
	path := filepath.Join(t.TempDir(), "pricing.json")
	os.WriteFile(path, []byte(`{"opus": {"input": 5, "output": 25, "cache_read": 0.5, "cache_write": 6.25}}`), 0o644)
	if err := LoadPricingFile(path); err != nil {
		t.Fatal(err)
	}
	if got := pricingFor("claude-opus-4-5"); got != (modelPricing{5, 25, 0.5, 6.25}) {
		t.Fatalf("opus = %+v, want pricing.json values", got)
	}
	if got := pricingFor("claude-haiku-4"); got.Input != 1 {
		t.Fatalf("haiku lost its embedded price: %+v", got)
	}
}

func TestPricingDefaultsToEmbeddedWithoutNetwork(t *testing.T) {
	withPricingTable(t)
	old := http.DefaultTransport
	http.DefaultTransport = panicTransport{t}
	t.Cleanup(func() { http.DefaultTransport = old })

	if err := LoadPricingFile(filepath.Join(t.TempDir(), "pricing.json")); err != nil {
		t.Fatal(err)
	}
	if got := pricingFor("claude-sonnet-4-5"); got != (modelPricing{3, 15, 0.30, 3.75}) {
		t.Fatalf("sonnet = %+v, want embedded pricing.json values", got)
	}
}

func TestUnknownModelFallsBackToSonnetAndLogs(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	if got := pricingFor("grok-mystery-9"); got != pricingTable["sonnet"] {
		t.Fatalf("unknown model = %+v, want sonnet", got)
	}
	if !strings.Contains(buf.String(), `model "grok-mystery-9" not found`) {
		t.Fatalf("log = %q, want a not-found line", buf.String())
	}
}

func TestFleetTomlOverridesSpecificModel(t *testing.T) {
	withPricingTable(t)
	OverridePricing("claude-opus-4-5", 5, 25, 0.5, 6.25)
	for range 20 { // map order is random; the specific key must always win
		if got := pricingFor("claude-opus-4-5-20251101"); got.Input != 5 {
			t.Fatalf("override ignored: %+v", got)
		}
	}
	if got := pricingFor("claude-opus-4-1"); got.Input != 15 {
		t.Fatalf("other opus models must keep pricing.json rates: %+v", got)
	}
}
