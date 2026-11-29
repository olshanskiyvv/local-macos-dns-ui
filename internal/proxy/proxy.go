// Package proxy routes requests by Host header to a record's backend port.
package proxy

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Server struct {
	mu           sync.Mutex
	cfg          config.Config
	cfgPath      string
	portOverride int
	modTime      time.Time
}

func New(cfg config.Config) *Server { return &Server{cfg: cfg} }

// NewFromPath reloads the config when it changes; portOverride forces the
// listen port (the root daemon uses 80).
func NewFromPath(path string, portOverride int) (*Server, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, cfgPath: path, portOverride: portOverride}
	s.applyPort()
	if fi, err := os.Stat(path); err == nil {
		s.modTime = fi.ModTime()
	}
	return s, nil
}

func (s *Server) applyPort() {
	if s.portOverride > 0 {
		s.cfg.Proxy.Port = s.portOverride
	}
}

func (s *Server) current() config.Config {
	if s.cfgPath != "" {
		if fi, err := os.Stat(s.cfgPath); err == nil {
			s.mu.Lock()
			if !fi.ModTime().Equal(s.modTime) {
				if c, err := config.Load(s.cfgPath); err == nil {
					s.cfg = c
					s.applyPort()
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

func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serve) }

// ServeTLS serves the proxy over an existing listener with the given TLS config.
func (s *Server) ServeTLS(ln net.Listener, cfg *tls.Config) error {
	return (&http.Server{Handler: s.Handler()}).Serve(tls.NewListener(ln, cfg))
}

// HTTPHandler redirects to HTTPS when both TLS and redirect are enabled.
func (s *Server) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.current()
		if cfg.Proxy.TLS.Enabled && cfg.Proxy.TLS.Redirect {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			target := "https://" + host
			if cfg.Proxy.TLS.Port != 0 && cfg.Proxy.TLS.Port != 443 {
				target = "https://" + net.JoinHostPort(host, strconv.Itoa(cfg.Proxy.TLS.Port))
			}
			http.Redirect(w, r, target+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		s.serve(w, r)
	})
}

func (s *Server) ListenAndServe() error {
	cfg := s.current()
	addr := net.JoinHostPort(cfg.Proxy.Listen, strconv.Itoa(cfg.Proxy.Port))
	return (&http.Server{Addr: addr, Handler: s.HTTPHandler()}).ListenAndServe()
}

func normalizeHost(h string) string {
	h = strings.TrimSpace(h)
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}

func recordFor(cfg config.Config, host string) (config.Record, bool) {
	for _, rec := range cfg.Records {
		if rec.Port <= 0 {
			continue
		}
		if normalizeHost(rec.Name) == host {
			return rec, true
		}
	}
	return config.Record{}, false
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	cfg := s.current()
	host := normalizeHost(r.Host)
	rec, ok := recordFor(cfg, host)
	if !ok {
		http.Error(w, "no route for "+host, http.StatusNotFound)
		return
	}
	ip := net.ParseIP(rec.Target)
	if ip == nil || !ip.IsLoopback() {
		http.Error(w, "refusing non-loopback proxy target", http.StatusBadRequest)
		return
	}
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort(rec.Target, strconv.Itoa(rec.Port))}
	rp := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, fmt.Sprintf("bad gateway: %s", target.Host), http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}
