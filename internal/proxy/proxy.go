// Package proxy routes requests by Host header to a record's backend port.
package proxy

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Server struct {
	cfg config.Config
}

func New(cfg config.Config) *Server { return &Server{cfg: cfg} }

func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serve) }

func (s *Server) ListenAndServe() error {
	addr := net.JoinHostPort(s.cfg.Proxy.Listen, strconv.Itoa(s.cfg.Proxy.Port))
	return (&http.Server{Addr: addr, Handler: s.Handler()}).ListenAndServe()
}

func normalizeHost(h string) string {
	h = strings.TrimSpace(h)
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}

func (s *Server) recordFor(host string) (config.Record, bool) {
	for _, rec := range s.cfg.Records {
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
	host := normalizeHost(r.Host)
	rec, ok := s.recordFor(host)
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
