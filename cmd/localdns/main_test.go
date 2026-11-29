package main

import (
	"net"
	"testing"

	"github.com/miekg/dns"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func TestOurDNSUpDetectsServer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := dns.NewServeMux()
	mux.HandleFunc(".", func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		m.Answer = append(m.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
			A:   net.ParseIP("127.0.0.1").To4(),
		})
		_ = w.WriteMsg(m)
	})
	srv := &dns.Server{PacketConn: pc, Handler: mux}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })

	cfg := config.Default()
	cfg.DNS.Listen = "127.0.0.1"
	cfg.DNS.Port = pc.LocalAddr().(*net.UDPAddr).Port
	if !ourDNSUp(cfg) {
		t.Fatal("expected our DNS server to be detected")
	}
}

func TestOurDNSUpFalseForFreePort(t *testing.T) {
	cfg := config.Default()
	cfg.DNS.Listen = "127.0.0.1"
	cfg.DNS.Port = 1
	if ourDNSUp(cfg) {
		t.Fatal("expected no server on port 1")
	}
}
