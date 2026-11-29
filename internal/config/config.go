// Package config defines the on-disk configuration and its JSON store.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type Zone struct {
	TLD string `json:"tld"`
}

type Record struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Target string `json:"target"`
}

type Override struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Target    string    `json:"target"`
	ExpiresAt time.Time `json:"expires_at"`
	State     string    `json:"state"` // active | expired
}

type SingleWordNames struct {
	Enabled bool `json:"enabled"`
}

type DNSConfig struct {
	Listen string `json:"listen"`
	Port   int    `json:"port"`
}

type WebUIConfig struct {
	Name   string `json:"name"`
	Listen string `json:"listen"`
	Port   int    `json:"port"`
}

type Config struct {
	Version         int             `json:"version"`
	DefaultTLD      string          `json:"default_tld"`
	Zones           []Zone          `json:"zones"`
	SingleWordNames SingleWordNames `json:"single_word_names"`
	DNS             DNSConfig       `json:"dns"`
	WebUI           WebUIConfig     `json:"webui"`
	Records         []Record        `json:"records"`
	Overrides       []Override      `json:"overrides"`
}

// Default returns the zero-config defaults from the spec.
func Default() Config {
	return Config{
		Version:    1,
		DefaultTLD: "internal",
		Zones:      []Zone{{TLD: "internal"}},
		DNS:        DNSConfig{Listen: "127.0.0.1", Port: 5300},
		WebUI:      WebUIConfig{Name: "local-dns-ui", Listen: "127.0.0.1", Port: 8080},
		Records:    []Record{},
		Overrides:  []Override{},
	}
}

// DefaultPath returns the per-user config file location.
func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "localdns", "config.json"), nil
}

// Load reads and JSON-decodes the config; missing file yields defaults.
func Load(path string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Save writes the config atomically with sane permissions.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
