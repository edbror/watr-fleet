package adapter

import (
	"bytes"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps the whole adapter suite off the developer's home: the
// embedded table is forced and fleet.log is never written.
func TestMain(m *testing.M) {
	localOnce.Do(func() {})
	logOnce.Do(func() { logger = log.New(io.Discard, "", 0) })
	os.Exit(m.Run())
}

// withPricingTable swaps in the embedded-only table, so a developer's
// ~/.config/fleet/pricing.json can't skew results, and restores it after.
func withPricingTable(t *testing.T) {
	saved := pricingTable
	pricingTable = loadPricing("")
	t.Cleanup(func() { pricingTable = saved })
}

// panicTransport fails the test if anything reaches for the network.
type panicTransport struct{ t *testing.T }

func (p panicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	p.t.Fatalf("unexpected network call to %s", r.URL)
	return nil, nil
}

func TestPricingJSONUpdatesWithoutRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pricing.json")
	os.WriteFile(path, []byte(`{"opus": {"input": 5, "output": 25, "cache_read": 0.5, "cache_write": 6.25}}`), 0o644)
	table := loadPricing(path)
	if got := table["opus"]; got != (modelPricing{5, 25, 0.5, 6.25}) {
		t.Fatalf("opus = %+v, want pricing.json values", got)
	}
	if got := table["haiku"]; got.Input != 1 {
		t.Fatalf("haiku lost its embedded price: %+v", got)
	}
}

func TestEmbeddedPricingMatchesRepoPricingJSON(t *testing.T) {
	data, err := os.ReadFile("../../pricing.json")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := parsePricing(data)
	if err != nil {
		t.Fatal(err)
	}
	embedded, _ := parsePricing([]byte(embeddedPricing))
	if !maps.Equal(repo, embedded) {
		t.Fatalf("pricing.json %+v != embedded %+v", repo, embedded)
	}
}

func TestPricingDefaultsToEmbeddedWithoutNetwork(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = panicTransport{t}
	t.Cleanup(func() { http.DefaultTransport = old })

	table := loadPricing(filepath.Join(t.TempDir(), "pricing.json"))
	if got := table["sonnet"]; got != (modelPricing{3, 15, 0.30, 3.75}) {
		t.Fatalf("sonnet = %+v, want embedded pricing.json values", got)
	}
}

func TestUnknownModelFallsBackToSonnetAndLogs(t *testing.T) {
	withPricingTable(t)
	var buf bytes.Buffer
	logOnce.Do(func() {})
	saved := logger
	logger = log.New(&buf, "", 0)
	t.Cleanup(func() { logger = saved })

	if got := pricingFor("grok-mystery-9"); got != (modelPricing{3, 15, 0.30, 3.75}) {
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
