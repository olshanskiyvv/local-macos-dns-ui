// Package webui exposes the JSON API and embedded UI for managing records.
package webui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/validate"
)

//go:embed static
var staticFS embed.FS

type Server struct {
	mu      sync.Mutex
	cfgPath string
	mux     *http.ServeMux
	apply   func() (string, error)
}

// defaultApply runs `localdns install` as root through the standard macOS
// administrator prompt. The command is fixed; no request data is interpolated.
func defaultApply() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", "-e",
		`do shell script "/usr/local/bin/localdns install --keep-agent 2>&1" with administrator privileges`)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func NewServer(cfgPath string) *Server {
	s := &Server{cfgPath: cfgPath, mux: http.NewServeMux(), apply: defaultApply}
	s.routes()
	return s
}

// Handler wraps the routes in the loopback-only security guard.
func (s *Server) Handler() http.Handler { return s.guard(s.mux) }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/config", s.getConfig)
	s.mux.HandleFunc("PUT /api/config", s.putConfig)
	s.mux.HandleFunc("GET /api/records", s.listRecords)
	s.mux.HandleFunc("POST /api/records", s.addRecord)
	s.mux.HandleFunc("PUT /api/records/{id}", s.updateRecord)
	s.mux.HandleFunc("DELETE /api/records/{id}", s.deleteRecord)
	s.mux.HandleFunc("POST /api/validate", s.validate)
	s.mux.HandleFunc("GET /api/status", s.status)
	s.mux.HandleFunc("POST /api/apply", s.applyConfig)
	s.mux.HandleFunc("GET /api/local-ip", s.localIP)
	s.mux.HandleFunc("GET /api/overrides", s.listOverrides)
	s.mux.HandleFunc("POST /api/overrides", s.addOverride)
	s.mux.HandleFunc("POST /api/overrides/{id}/extend", s.extendOverride)
	s.mux.HandleFunc("DELETE /api/overrides/{id}", s.deleteOverride)

	sub, _ := fs.Sub(staticFS, "static")
	s.mux.Handle("GET /", http.FileServer(http.FS(sub)))
}

func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.Trim(strings.ToLower(h), "[]")
}

// allowedHost permits loopback, the WebUI's own name, and any name inside a
// configured zone. Foreign hosts (DNS rebinding) and foreign origins are
// still rejected.
func (s *Server) allowedHost(h string) bool {
	host := hostOnly(h)
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	c, err := config.Load(s.cfgPath)
	if err != nil {
		return false
	}
	if host != "" && host == strings.TrimSuffix(strings.ToLower(c.WebUI.Name), ".") {
		return true
	}
	for _, z := range c.Zones {
		zone := strings.ToLower(strings.TrimSuffix(z.TLD, "."))
		if host == zone || strings.HasSuffix(host, "."+zone) {
			return true
		}
	}
	return false
}

// guard rejects foreign Host/Origin and non-JSON writes (DNS rebinding / CSRF).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !s.allowedHost(u.Host) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
			if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
				http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func hasBlock(issues []validate.Issue) bool {
	for _, i := range issues {
		if i.Severity == validate.SeverityBlock {
			return true
		}
	}
	return false
}

func (s *Server) getConfig(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c config.Config
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if issues := validate.CheckConfig(c); hasBlock(issues) {
		writeJSON(w, http.StatusUnprocessableEntity, issues)
		return
	}
	if err := config.Save(s.cfgPath, c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) listRecords(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, c.Records)
}

func (s *Server) addRecord(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rec config.Record
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if issues := validate.CheckRecord(c, rec); hasBlock(issues) {
		writeJSON(w, http.StatusUnprocessableEntity, issues)
		return
	}
	rec.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	c.Records = append(c.Records, rec)
	if err := config.Save(s.cfgPath, c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) updateRecord(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	var rec config.Record
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i := range c.Records {
		if c.Records[i].ID != id {
			continue
		}
		rec.ID = id
		if issues := validate.CheckRecord(c, rec); hasBlock(issues) {
			writeJSON(w, http.StatusUnprocessableEntity, issues)
			return
		}
		c.Records[i] = rec
		if err := config.Save(s.cfgPath, c); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, rec)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) deleteRecord(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i, rec := range c.Records {
		if rec.ID == id {
			c.Records = append(c.Records[:i], c.Records[i+1:]...)
			if err := config.Save(s.cfgPath, c); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) validate(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, validate.CheckConfig(c))
}

// applyConfig runs the privileged install. It requires a custom header so a
// cross-origin page cannot trigger it, and the OS admin prompt is the final gate.
func (s *Server) applyConfig(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-LocalDNS") != "1" {
		http.Error(w, "missing X-LocalDNS header", http.StatusForbidden)
		return
	}
	out, err := s.apply()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "output": out, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"dns_port": c.DNS.Port,
		"zones":    c.Zones,
		"webui":    c.WebUI,
	})
}

// localIP reports the first non-loopback IPv4 address for the LAN panel.
func (s *Server) localIP(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"ip": firstIPv4()})
}

func firstIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
					return ip4.String()
				}
			}
		}
	}
	return ""
}
