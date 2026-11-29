package dnsserver

import (
	"testing"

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
