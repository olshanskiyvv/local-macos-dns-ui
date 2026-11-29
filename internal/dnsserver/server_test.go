package dnsserver

import (
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type captureWriter struct {
	dns.ResponseWriter
	msg *dns.Msg
}

func (w *captureWriter) WriteMsg(m *dns.Msg) error { w.msg = m; return nil }

func TestZoneCatchAllReturnsLoopback(t *testing.T) {
	cfg := config.Default()
	s, err := New(cfg, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	req := new(dns.Msg)
	req.SetQuestion("anything.internal.", dns.TypeA)
	w := &captureWriter{}
	s.Handler().ServeDNS(w, req)
	if w.msg == nil || len(w.msg.Answer) != 1 {
		t.Fatalf("answers=%v", w.msg)
	}
	a, ok := w.msg.Answer[0].(*dns.A)
	if !ok || a.A.String() != "127.0.0.1" {
		t.Fatalf("A=%v", w.msg.Answer[0])
	}
}

func TestOutsideZoneIsNXDOMAIN(t *testing.T) {
	cfg := config.Default()
	s, _ := New(cfg, "127.0.0.1:0")
	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeA)
	w := &captureWriter{}
	s.Handler().ServeDNS(w, req)
	if w.msg == nil || w.msg.Rcode != dns.RcodeNameError {
		t.Fatalf("rcode=%v", w.msg)
	}
}

func queryA(t *testing.T, s *Server, name string) *dns.Msg {
	t.Helper()
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(name), dns.TypeA)
	w := &captureWriter{}
	s.Handler().ServeDNS(w, req)
	if w.msg == nil {
		t.Fatalf("no message for %s", name)
	}
	return w.msg
}

func TestRecordOverridesCatchAll(t *testing.T) {
	cfg := config.Default()
	cfg.Records = []config.Record{{ID: "1", Name: "myapp.internal", Target: "192.168.1.50"}}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "myapp.internal")
	if len(m.Answer) != 1 {
		t.Fatalf("answers=%v", m.Answer)
	}
	if a := m.Answer[0].(*dns.A); a.A.String() != "192.168.1.50" {
		t.Fatalf("A=%s", a.A)
	}
}

func TestActiveOverrideIsServed(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(time.Hour), State: "active"}}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if len(m.Answer) != 1 {
		t.Fatalf("answers=%v", m.Answer)
	}
}

func TestExpiredOverrideIsNotServed(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(-time.Minute), State: "active"}}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if len(m.Answer) != 0 || m.Rcode != dns.RcodeNameError {
		t.Fatalf("expired override served: answers=%v rcode=%v", m.Answer, m.Rcode)
	}
}

func TestReloadsConfigFromDisk(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/config.json"
	cfg := config.Default()
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	s, err := NewFromPath(p, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	first := queryA(t, s, "anything.internal")
	if first.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
		t.Fatalf("unexpected first answer")
	}
	cfg.Records = []config.Record{{ID: "1", Name: "anything.internal", Target: "10.0.0.9"}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	second := queryA(t, s, "anything.internal")
	if got := second.Answer[0].(*dns.A).A.String(); got != "10.0.0.9" {
		t.Fatalf("did not reload: got %s", got)
	}
}

func TestOverrideTTLCappedToRemainingLifetime(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(5 * time.Second)}}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if len(m.Answer) != 1 {
		t.Fatalf("answers=%v", m.Answer)
	}
	if ttl := m.Answer[0].Header().Ttl; ttl > 5 {
		t.Fatalf("ttl=%d, want <= 5", ttl)
	}
}
