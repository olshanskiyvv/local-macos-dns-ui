package webui

import (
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

func serve(s *Server, method, path, body, ctype string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1"
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestGetConfigReturnsJSON(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "GET", "/api/config", "", "")
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "internal") {
		t.Fatalf("body=%s", rr.Body)
	}
}

func TestAddRecordPersists(t *testing.T) {
	s, p := newTestServer(t)
	rr := serve(s, "POST", "/api/records", `{"name":"myapp.internal","target":"127.0.0.1"}`, "application/json")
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

func TestAddRecordRejectsBadTarget(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "POST", "/api/records", `{"name":"x.internal","target":"not-an-ip"}`, "application/json")
	if rr.Code != 422 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}

func TestValidateEndpointBlocksReservedZone(t *testing.T) {
	s, _ := newTestServer(t)
	cfg := config.Default()
	cfg.Zones = []config.Zone{{TLD: "local"}}
	b, _ := json.Marshal(cfg)
	rr := serve(s, "PUT", "/api/config", string(b), "application/json")
	if rr.Code != 422 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}

func TestRejectsForeignHost(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/config", nil)
	req.Host = "evil.example"
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	if rr.Code != 403 {
		t.Fatalf("code=%d", rr.Code)
	}
}

func TestRejectsNonJSONPost(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "POST", "/api/records", `{}`, "text/plain")
	if rr.Code != 415 {
		t.Fatalf("code=%d", rr.Code)
	}
}

func TestLocalIPEndpointReturnsIPv4(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "GET", "/api/local-ip", "", "")
	if rr.Code != 200 {
		t.Fatalf("code=%d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `"ip"`) {
		t.Fatalf("body=%s", rr.Body)
	}
}

func TestUpdateRecordKeepsPort(t *testing.T) {
	s, p := newTestServer(t)
	cfg := config.Default()
	cfg.Records = []config.Record{{ID: "r1", Name: "myapp.internal", Target: "127.0.0.1", Port: 3000}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	rr := serve(s, "PUT", "/api/records/r1", `{"name":"myapp.internal","target":"127.0.0.1","port":3000}`, "application/json")
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	got, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Records[0].Port != 3000 {
		t.Fatalf("port lost: %+v", got.Records)
	}
}

func TestAllowsLocalZoneHost(t *testing.T) {
	s, p := newTestServer(t)
	cfg := config.Default()
	cfg.Records = []config.Record{{ID: "1", Name: "dns.internal", Target: "127.0.0.1", Port: 8080}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/config", nil)
	req.Host = "dns.internal"
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}

func TestAllowsLocalZoneOrigin(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/records", strings.NewReader(`{"name":"x.internal","target":"127.0.0.1"}`))
	req.Host = "dns.internal"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://dns.internal")
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	if rr.Code == 403 {
		t.Fatalf("origin rejected: %d", rr.Code)
	}
}

func TestApplyRequiresCustomHeader(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "POST", "/api/apply", "{}", "application/json")
	if rr.Code != 403 {
		t.Fatalf("code=%d", rr.Code)
	}
}

func TestApplyRunsHandler(t *testing.T) {
	s, _ := newTestServer(t)
	s.apply = func() (string, error) { return "installed ok", nil }
	req := httptest.NewRequest("POST", "/api/apply", strings.NewReader("{}"))
	req.Host = "127.0.0.1"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-LocalDNS", "1")
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "installed ok") {
		t.Fatalf("body=%s", rr.Body)
	}
}
