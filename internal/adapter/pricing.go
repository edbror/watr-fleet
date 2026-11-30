package adapter

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
)

// modelPricing is USD per million tokens. Estimates for cost display —
// fleet is a dashboard, not a billing system.
type modelPricing struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

// embeddedPricing is the versioned default table, keyed by model family or
// model-name substring. A pricing.json next to fleet.toml overrides it per
// key without a rebuild; [pricing] in fleet.toml wins over both.
// ponytail: no remote fetch — zero network by default; an opt-in fetcher
// would just write that local pricing.json.
//
//go:embed pricing.json
var embeddedPricing []byte

var pricingTable = mustParsePricing(embeddedPricing)

func mustParsePricing(data []byte) map[string]modelPricing {
	t, err := parsePricing(data)
	if err != nil {
		panic("adapter: embedded pricing.json: " + err.Error())
	}
	return t
}

func parsePricing(data []byte) (map[string]modelPricing, error) {
	raw := map[string]modelPricing{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	t := make(map[string]modelPricing, len(raw))
	for k, p := range raw {
		t[strings.ToLower(k)] = p
	}
	return t, nil
}

// LoadPricingFile merges a local pricing.json over the table. A missing
// file keeps the embedded prices.
func LoadPricingFile(path string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	t, err := parsePricing(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for k, p := range t {
		pricingTable[k] = p
	}
	return nil
}

// OverridePricing replaces one model family's (or model's) rates (fleet.toml).
func OverridePricing(family string, input, output, cacheRead, cacheWrite float64) {
	pricingTable[strings.ToLower(family)] = modelPricing{
		Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
	}
}

var warnedModels sync.Map

// pricingFor picks the longest matching key, so a specific model entry
// ("claude-opus-4-5") beats its family ("opus"). Unknown models bill as
// sonnet and are logged once.
func pricingFor(model string) modelPricing {
	lower := strings.ToLower(model)
	best, found := "", false
	for key := range pricingTable {
		if strings.Contains(lower, key) && len(key) > len(best) {
			best, found = key, true
		}
	}
	if found {
		return pricingTable[best]
	}
	if _, seen := warnedModels.LoadOrStore(lower, true); !seen {
		log.Printf("pricing: model %q not found in pricing table, using sonnet rates", model)
	}
	return pricingTable["sonnet"]
}

// tokenUsage mirrors the usage block of a Claude Code transcript entry.
type tokenUsage struct {
	InputTokens         int `json:"input_tokens"`
	OutputTokens        int `json:"output_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
}

func (u tokenUsage) total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheCreationTokens
}

// contextSize approximates tokens currently in the context window.
func (u tokenUsage) contextSize() int {
	return u.InputTokens + u.CacheReadTokens + u.CacheCreationTokens + u.OutputTokens
}

func (u tokenUsage) costUSD(model string) float64 {
	p := pricingFor(model)
	return float64(u.InputTokens)*p.Input/1e6 +
		float64(u.OutputTokens)*p.Output/1e6 +
		float64(u.CacheReadTokens)*p.CacheRead/1e6 +
		float64(u.CacheCreationTokens)*p.CacheWrite/1e6
}
