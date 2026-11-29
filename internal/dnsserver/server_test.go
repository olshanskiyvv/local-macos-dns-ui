package dnsserver

import (
	"net"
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

func TestOutsideZoneFailsWithoutUpstream(t *testing.T) {
	cfg := config.Default()
	cfg.DNS.Upstream = []string{"127.0.0.1:1"}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if m.Rcode != dns.RcodeServerFailure {
		t.Fatalf("rcode=%v", m.Rcode)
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

func startFakeUpstream(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := dns.NewServeMux()
	mux.HandleFunc(".", func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if len(r.Question) > 0 && r.Question[0].Qtype == dns.TypeA {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
				A:   net.ParseIP("10.1.2.3").To4(),
			})
		}
		_ = w.WriteMsg(m)
	})
	srv := &dns.Server{PacketConn: pc, Handler: mux}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func TestUnownedNameForwardedUpstream(t *testing.T) {
	addr := startFakeUpstream(t)
	cfg := config.Default()
	cfg.DNS.Upstream = []string{addr}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if len(m.Answer) != 1 {
		t.Fatalf("answers=%v", m.Answer)
	}
	if a := m.Answer[0].(*dns.A); a.A.String() != "10.1.2.3" {
		t.Fatalf("A=%s", a.A)
	}
}

func TestExpiredOverrideFallsThroughToUpstream(t *testing.T) {
	addr := startFakeUpstream(t)
	cfg := config.Default()
	cfg.DNS.Upstream = []string{addr}
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(-time.Minute)}}
	s, _ := New(cfg, "127.0.0.1:0")
	m := queryA(t, s, "example.com")
	if len(m.Answer) != 1 {
		t.Fatalf("answers=%v", m.Answer)
	}
	if a := m.Answer[0].(*dns.A); a.A.String() != "10.1.2.3" {
		t.Fatalf("got %s", a.A)
	}
}
