package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultHasInternalZoneAndPort5300(t *testing.T) {
	c := Default()
	if c.DefaultTLD != "internal" {
		t.Fatalf("DefaultTLD=%q", c.DefaultTLD)
	}
	if len(c.Zones) != 1 || c.Zones[0].TLD != "internal" {
		t.Fatalf("zones=%v", c.Zones)
	}
	if c.DNS.Port != 5300 || c.DNS.Listen != "127.0.0.1" {
		t.Fatalf("dns=%v", c.DNS)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	c := Default()
	c.Records = []Record{{ID: "1", Name: "myapp.internal", Target: "127.0.0.1"}}
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Records) != 1 || got.Records[0].Name != "myapp.internal" {
		t.Fatalf("records=%v", got.Records)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.DNS.Port != 5300 {
		t.Fatalf("dns=%v", got.DNS)
	}
}

func TestDefaultProxyPort8080(t *testing.T) {
	c := Default()
	if c.Proxy.Port != 8080 || c.Proxy.Listen != "127.0.0.1" {
		t.Fatalf("proxy=%v", c.Proxy)
	}
}
