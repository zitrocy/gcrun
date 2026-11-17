package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Persisted is the small bit of state gcrun remembers across runs
// (~/.config/gcrun/state.json on Linux/macOS).
type Persisted struct {
	Project     string `json:"project"`
	Region      string `json:"region"`
	Impersonate string `json:"impersonate"`
	MonWindow   int    `json:"monWindow"`
}

func statePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "gcrun", "state.json")
}

// LoadState reads the persisted state, returning a zero value on any error.
func LoadState() Persisted {
	var p Persisted
	path := statePath()
	if path == "" {
		return p
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	_ = json.Unmarshal(b, &p)
	return p
}

// Save writes the persisted state (best-effort).
func (p Persisted) Save() {
	path := statePath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if b, err := json.MarshalIndent(p, "", "  "); err == nil {
		_ = os.WriteFile(path, b, 0o644)
	}
}

// WithPrefs applies persisted UI preferences (region filter, monitoring window).
func (m Model) WithPrefs(region string, monWindow int) Model {
	if region != "" {
		m.regionFilter = region
	}
	if monWindow > 0 {
		m.monWindow = monWindow
	}
	return m
}

// savePrefs persists the current project/region/impersonate/window.
func (m Model) savePrefs() {
	Persisted{
		Project:     m.cli.Project,
		Region:      m.regionFilter,
		Impersonate: m.cli.Impersonate,
		MonWindow:   m.monWindow,
	}.Save()
}
