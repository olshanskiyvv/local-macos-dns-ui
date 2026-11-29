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
	Port   int    `json:"port,omitempty"`
}

type Override struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Target    string    `json:"target"`
	ExpiresAt time.Time `json:"expires_at"`
	State     string    `json:"state"`
}

type SingleWordNames struct {
	Enabled bool `json:"enabled"`
}

type DNSConfig struct {
	Listen   string   `json:"listen"`
	Port     int      `json:"port"`
	Upstream []string `json:"upstream,omitempty"`
}

type WebUIConfig struct {
	Name   string `json:"name"`
	Listen string `json:"listen"`
	Port   int    `json:"port"`
}

type ProxyTLS struct {
	Enabled  bool `json:"enabled"`
	Port     int  `json:"port"`
	Redirect bool `json:"redirect"`
}

type ProxyConfig struct {
	Listen string   `json:"listen"`
	Port   int      `json:"port"`
	TLS    ProxyTLS `json:"tls"`
}

type Config struct {
	Version         int             `json:"version"`
	DefaultTLD      string          `json:"default_tld"`
	Zones           []Zone          `json:"zones"`
	SingleWordNames SingleWordNames `json:"single_word_names"`
	DNS             DNSConfig       `json:"dns"`
	WebUI           WebUIConfig     `json:"webui"`
	Proxy           ProxyConfig     `json:"proxy"`
	Records         []Record        `json:"records"`
	Overrides       []Override      `json:"overrides"`
	AppliedOverrides []string       `json:"applied_overrides,omitempty"`
}

func Default() Config {
	return Config{
		Version:    1,
		DefaultTLD: "internal",
		Zones:      []Zone{{TLD: "internal"}},
		DNS:        DNSConfig{Listen: "127.0.0.1", Port: 5300},
		WebUI:      WebUIConfig{Name: "local-dns-ui", Listen: "127.0.0.1", Port: 8080},
		Proxy:      ProxyConfig{Listen: "127.0.0.1", Port: 8081, TLS: ProxyTLS{Port: 443}},
		Records:    []Record{},
		Overrides:  []Override{},
	}
}

func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "localdns", "config.json"), nil
}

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

// Save writes via temp file + rename so a crash cannot corrupt the store.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
