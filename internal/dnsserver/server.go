// Package dnsserver answers DNS queries for the configured local zones.
package dnsserver

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Server struct {
	mu      sync.Mutex
	cfg     config.Config
	cfgPath string
	addr    string
	modTime time.Time
	srv     *dns.Server
}

// New builds a server from a fixed config (used by tests).
func New(cfg config.Config, listen string) (*Server, error) {
	if listen == "" {
		listen = fmt.Sprintf("%s:%d", cfg.DNS.Listen, cfg.DNS.Port)
	}
	return &Server{cfg: cfg, addr: listen}, nil
}

// NewFromPath builds a server that reloads cfgPath when it changes on disk.
func NewFromPath(path, listen string) (*Server, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	s, err := New(cfg, listen)
	if err != nil {
		return nil, err
	}
	s.cfgPath = path
	if fi, err := os.Stat(path); err == nil {
		s.modTime = fi.ModTime()
	}
	return s, nil
}

func (s *Server) Handler() dns.Handler { return dns.HandlerFunc(s.handle) }

// ListenAndServe binds UDP explicitly so bind failures surface immediately.
func (s *Server) ListenAndServe() error {
	pc, err := net.ListenPacket("udp", s.addr)
	if err != nil {
		return err
	}
	s.srv = &dns.Server{PacketConn: pc, Handler: s.Handler()}
	return s.srv.ActivateAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.srv == nil {
		return nil
	}
	return s.srv.ShutdownContext(ctx)
}

// current returns the config, reloading from disk if the file changed.
func (s *Server) current() config.Config {
	if s.cfgPath != "" {
		if fi, err := os.Stat(s.cfgPath); err == nil {
			s.mu.Lock()
			if !fi.ModTime().Equal(s.modTime) {
				if c, err := config.Load(s.cfgPath); err == nil {
					s.cfg = c
					s.modTime = fi.ModTime()
				}
			}
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func inZone(cfg config.Config, name string) bool {
	for _, z := range cfg.Zones {
		zone := strings.ToLower(strings.TrimSuffix(z.TLD, "."))
		if name == zone || strings.HasSuffix(name, "."+zone) {
			return true
		}
	}
	return false
}

func recordTarget(cfg config.Config, name string) (string, bool) {
	for _, r := range cfg.Records {
		if strings.EqualFold(strings.TrimSuffix(r.Name, "."), name) {
			return r.Target, true
		}
	}
	return "", false
}

// overrideTarget returns the target and a TTL capped to the remaining lifetime.
func overrideTarget(cfg config.Config, name string) (string, int, bool) {
	now := time.Now()
	for _, o := range cfg.Overrides {
		if !strings.EqualFold(strings.TrimSuffix(o.Name, "."), name) {
			continue
		}
		if !now.Before(o.ExpiresAt) {
			continue
		}
		ttl := int(time.Until(o.ExpiresAt).Seconds())
		if ttl > 60 {
			ttl = 60
		}
		if ttl < 1 {
			ttl = 1
		}
		return o.Target, ttl, true
	}
	return "", 0, false
}

func (s *Server) handle(w dns.ResponseWriter, req *dns.Msg) {
	if len(req.Question) == 0 {
		return
	}
	cfg := s.current()
	q := req.Question[0]
	m := new(dns.Msg)
	m.SetReply(req)

	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	target, ttl, ok := overrideTarget(cfg, name)
	if !ok {
		if rt, found := recordTarget(cfg, name); found {
			target, ttl, ok = rt, 60, true
		}
	}
	if !ok {
		if !inZone(cfg, name) {
			m.Rcode = dns.RcodeNameError
			_ = w.WriteMsg(m)
			return
		}
		target, ttl = "127.0.0.1", 60
	}
	m.Authoritative = true

	switch q.Qtype {
	case dns.TypeA:
		if ip := net.ParseIP(target).To4(); ip != nil {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: uint32(ttl)},
				A:   ip,
			})
		}
	case dns.TypeAAAA:
		if ip := net.ParseIP(target); ip != nil && ip.To4() == nil {
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: uint32(ttl)},
				AAAA: ip,
			})
		} else if target == "127.0.0.1" {
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: uint32(ttl)},
				AAAA: net.ParseIP("::1"),
			})
		}
	}
	_ = w.WriteMsg(m)
}
