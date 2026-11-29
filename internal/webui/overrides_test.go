package webui

import (
	"strings"
	"testing"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func TestAddOverrideRequiresRisk(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "POST", "/api/overrides", `{"name":"example.com","target":"127.0.0.1","ttl_hours":1}`, "application/json")
	if rr.Code != 422 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}

func TestAddOverrideRejectsTTLOver24h(t *testing.T) {
	s, _ := newTestServer(t)
	rr := serve(s, "POST", "/api/overrides", `{"name":"example.com","target":"127.0.0.1","ttl_hours":25,"acknowledge_risk":true}`, "application/json")
	if rr.Code != 422 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
}

func TestAddOverrideCreatesActive(t *testing.T) {
	s, p := newTestServer(t)
	rr := serve(s, "POST", "/api/overrides", `{"name":"example.com","target":"127.0.0.1","ttl_hours":2,"acknowledge_risk":true}`, "application/json")
	if rr.Code != 201 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Overrides) != 1 || cfg.Overrides[0].State != "active" {
		t.Fatalf("overrides=%v", cfg.Overrides)
	}
	if !cfg.Overrides[0].ExpiresAt.After(time.Now()) {
		t.Fatal("expiry not in the future")
	}
}

func TestExtendReArmsExpired(t *testing.T) {
	s, p := newTestServer(t)
	cfg := config.Default()
	cfg.Overrides = []config.Override{{ID: "o1", Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(-time.Hour), State: "expired"}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	rr := serve(s, "POST", "/api/overrides/o1/extend", `{"ttl_hours":3,"acknowledge_risk":true}`, "application/json")
	if rr.Code != 200 {
		t.Fatalf("code=%d body=%s", rr.Code, rr.Body)
	}
	got, _ := config.Load(p)
	if !got.Overrides[0].ExpiresAt.After(time.Now()) {
		t.Fatal("not extended")
	}
	if got.Overrides[0].State != "active" {
		t.Fatalf("state=%s", got.Overrides[0].State)
	}
}

func TestListMarksExpired(t *testing.T) {
	s, p := newTestServer(t)
	cfg := config.Default()
	cfg.Overrides = []config.Override{{ID: "o1", Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(-time.Minute), State: "active"}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	rr := serve(s, "GET", "/api/overrides", "", "")
	if rr.Code != 200 {
		t.Fatalf("code=%d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "expired") {
		t.Fatalf("body=%s", rr.Body)
	}
}
