// Package dnsserver answers DNS queries for the configured local zones.
package dnsserver

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Server struct {
	cfg  config.Config
	addr string
	srv  *dns.Server
}

func New(cfg config.Config, listen string) (*Server, error) {
	if listen == "" {
		listen = fmt.Sprintf("%s:%d", cfg.DNS.Listen, cfg.DNS.Port)
	}
	return &Server{cfg: cfg, addr: listen}, nil
}

// Handler returns the query handler; exported so tests can exercise it directly.
func (s *Server) Handler() dns.Handler {
	return dns.HandlerFunc(s.handle)
}

func (s *Server) ListenAndServe() error {
	s.srv = &dns.Server{Addr: s.addr, Net: "udp", Handler: s.Handler()}
	return s.srv.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.srv == nil {
		return nil
	}
	return s.srv.ShutdownContext(ctx)
}

func (s *Server) inZone(name string) bool {
	for _, z := range s.cfg.Zones {
		zone := strings.ToLower(strings.TrimSuffix(z.TLD, "."))
		if name == zone || strings.HasSuffix(name, "."+zone) {
			return true
		}
	}
	return false
}

// recordTarget returns the explicit target for a name, if one is configured.
func (s *Server) recordTarget(name string) (string, bool) {
	for _, r := range s.cfg.Records {
		if strings.EqualFold(strings.TrimSuffix(r.Name, "."), name) {
			return r.Target, true
		}
	}
	return "", false
}

// overrideTarget returns the target of an active (non-expired) override.
func (s *Server) overrideTarget(name string) (string, bool) {
	now := time.Now()
	for _, o := range s.cfg.Overrides {
		if !strings.EqualFold(strings.TrimSuffix(o.Name, "."), name) {
			continue
		}
		if now.Before(o.ExpiresAt) {
			return o.Target, true
		}
	}
	return "", false
}

func (s *Server) handle(w dns.ResponseWriter, req *dns.Msg) {
	if len(req.Question) == 0 {
		return
	}
	q := req.Question[0]
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = true

	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	target, ok := s.recordTarget(name)
	if !ok {
		target, ok = s.overrideTarget(name)
	}
	if !ok {
		if !s.inZone(name) {
			m.Rcode = dns.RcodeNameError
			_ = w.WriteMsg(m)
			return
		}
		target = "127.0.0.1" // zone catch-all
	}

	switch q.Qtype {
	case dns.TypeA:
		if ip := net.ParseIP(target).To4(); ip != nil {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
				A:   ip,
			})
		}
	case dns.TypeAAAA:
		if ip := net.ParseIP(target); ip != nil && ip.To4() == nil {
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60},
				AAAA: ip,
			})
		} else if target == "127.0.0.1" {
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60},
				AAAA: net.ParseIP("::1"),
			})
		}
	}
	_ = w.WriteMsg(m)
}
