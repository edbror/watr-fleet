package adapter

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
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

// embeddedPricing ships in the binary and mirrors the repo's versioned
// pricing.json (a test keeps them equal). Drop an edited copy at
// ~/.config/fleet/pricing.json to update prices without a rebuild; it
// merges per key, and [pricing] in fleet.toml still wins over both.
// ponytail: no remote fetch — zero network by default; an opt-in fetcher
// would just write that local pricing.json.
const embeddedPricing = `{
  "opus":   {"input": 15, "output": 75, "cache_read": 1.50, "cache_write": 18.75},
  "sonnet": {"input": 3,  "output": 15, "cache_read": 0.30, "cache_write": 3.75},
  "haiku":  {"input": 1,  "output": 5,  "cache_read": 0.10, "cache_write": 1.25}
}`

// pricingTable starts as the embedded prices. Package init never touches
// the home dir: ~/.config/fleet/pricing.json is overlaid on first use
// (OverridePricing or pricingFor), so fleet.toml overrides still win.
var (
	pricingTable = loadPricing("")
	localOnce    sync.Once
)

func loadLocalPricing() {
	localOnce.Do(func() { pricingTable = loadPricing(fleetDir("pricing.json")) })
}

func loadPricing(localPath string) map[string]modelPricing {
	t, err := parsePricing([]byte(embeddedPricing))
	if err != nil {
		panic("adapter: embedded pricing: " + err.Error())
	}
	if err := mergePricingFile(t, localPath); err != nil {
		pricingLog().Printf("pricing: ignoring %v", err)
	}
	return t
}

// fleetDir resolves a file under ~/.config/fleet, next to fleet.toml.
func fleetDir(name string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "fleet", name)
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

// mergePricingFile overlays a local pricing.json on t. A missing file keeps
// the embedded prices.
func mergePricingFile(t map[string]modelPricing, path string) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	local, err := parsePricing(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for k, p := range local {
		t[k] = p
	}
	return nil
}

var (
	logOnce sync.Once
	logger  *log.Logger
)

// pricingLog writes to ~/.config/fleet/fleet.log: the dashboard owns the
// terminal, so stderr would garble it.
func pricingLog() *log.Logger {
	logOnce.Do(func() {
		logger = log.New(io.Discard, "fleet ", log.LstdFlags)
		path := fleetDir("fleet.log")
		os.MkdirAll(filepath.Dir(path), 0o755)
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			logger.SetOutput(f)
		}
	})
	return logger
}

// Log is fleet.log, for packages that must not write to the dashboard's terminal.
func Log() *log.Logger { return pricingLog() }

// OverridePricing replaces one model family's (or model's) rates (fleet.toml).
func OverridePricing(family string, input, output, cacheRead, cacheWrite float64) {
	loadLocalPricing()
	pricingTable[strings.ToLower(family)] = modelPricing{
		Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
	}
}

var warnedModels sync.Map

// pricingFor picks the longest matching key, so a specific model entry
// ("claude-opus-4-5") beats its family ("opus"). Unknown models bill as
// sonnet and are logged once.
func pricingFor(model string) modelPricing {
	loadLocalPricing()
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
		pricingLog().Printf("pricing: model %q not found in pricing table, using sonnet rates", model)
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
