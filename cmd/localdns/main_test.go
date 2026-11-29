package main

import (
	"net"
	"os"
	"path/filepath"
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

func TestCopyExecutableReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyExecutable(src, dst); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("v2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyExecutable(src, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "v2" {
		t.Fatalf("content=%q", b)
	}
	st, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o755 {
		t.Fatalf("mode=%v", st.Mode())
	}
}

func TestHostEntriesIncludesSingleWord(t *testing.T) {
	cfg := config.Default()
	cfg.Records = []config.Record{
		{Name: "local-dns-ui", Target: "127.0.0.1"},
		{Name: "myapp.internal", Target: "127.0.0.1"},
	}
	got := hostEntries(cfg)
	if len(got) != 1 || got[0].Name != "local-dns-ui" {
		t.Fatalf("got %+v", got)
	}
}
