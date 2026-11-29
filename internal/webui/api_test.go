package webui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	return NewServer(p), p
}

func TestGetConfigReturnsJSON(t *testing.T) {
	s, _ := newTestServer(t)
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest("GET", "/api/config", nil))
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "internal") {
		t.Fatalf("body=%s", rr.Body)
	}
}

func TestAddRecordPersists(t *testing.T) {
	s, p := newTestServer(t)
	body := `{"name":"myapp.internal","target":"127.0.0.1"}`
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest("POST", "/api/records", strings.NewReader(body)))
	if rr.Code != 201 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Records) != 1 || cfg.Records[0].Name != "myapp.internal" {
		t.Fatalf("records=%v", cfg.Records)
	}
}

func TestValidateEndpointBlocksReservedZone(t *testing.T) {
	s, _ := newTestServer(t)
	cfg := config.Default()
	cfg.Zones = []config.Zone{{TLD: "local"}}
	b, _ := json.Marshal(cfg)
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest("PUT", "/api/config", bytes.NewReader(b)))
	if rr.Code != 422 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}
