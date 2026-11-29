// Package dnsserver answers DNS queries for the configured local zones and
// forwards everything it does not own to upstream resolvers.
package dnsserver

import (
	"bufio"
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

func New(cfg config.Config, listen string) (*Server, error) {
	if listen == "" {
		listen = fmt.Sprintf("%s:%d", cfg.DNS.Listen, cfg.DNS.Port)
	}
	return &Server{cfg: cfg, addr: listen}, nil
}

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

func systemUpstreams() []string {
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return []string{"8.8.8.8:53"}
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(strings.TrimSpace(sc.Text()))
		if len(fields) >= 2 && fields[0] == "nameserver" {
			out = append(out, net.JoinHostPort(fields[1], "53"))
		}
	}
	if len(out) == 0 {
		return []string{"8.8.8.8:53"}
	}
	return out
}

func upstreamList(cfg config.Config) []string {
	if len(cfg.DNS.Upstream) > 0 {
		return cfg.DNS.Upstream
	}
	return systemUpstreams()
}

// forwardUpstream relays a query we do not own, skipping our own listener
// (otherwise an override resolver file would create a forwarding loop).
func forwardUpstream(cfg config.Config, req *dns.Msg) (*dns.Msg, error) {
	self := fmt.Sprintf("%s:%d", cfg.DNS.Listen, cfg.DNS.Port)
	c := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	var lastErr error
	for _, u := range upstreamList(cfg) {
		if u == "" || u == self {
			continue
		}
		resp, _, err := c.Exchange(req, u)
		if err == nil && resp != nil {
			return resp, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no upstream resolvers")
	}
	return nil, lastErr
}

func (s *Server) handle(w dns.ResponseWriter, req *dns.Msg) {
	if len(req.Question) == 0 {
		return
	}
	cfg := s.current()
	q := req.Question[0]
	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))

	if target, ttl, ok := overrideTarget(cfg, name); ok {
		s.answer(w, req, target, ttl)
		return
	}
	if target, ok := recordTarget(cfg, name); ok {
		s.answer(w, req, target, 60)
		return
	}
	if inZone(cfg, name) {
		s.answer(w, req, "127.0.0.1", 60)
		return
	}

	if resp, err := forwardUpstream(cfg, req); err == nil && resp != nil {
		_ = w.WriteMsg(resp)
		return
	}
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = false
	m.Rcode = dns.RcodeServerFailure
	_ = w.WriteMsg(m)
}

func (s *Server) answer(w dns.ResponseWriter, req *dns.Msg, target string, ttl int) {
	q := req.Question[0]
	m := new(dns.Msg)
	m.SetReply(req)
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
