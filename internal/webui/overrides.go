package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/validate"
)

type overrideRequest struct {
	Name            string `json:"name"`
	Target          string `json:"target"`
	TTLHours        int    `json:"ttl_hours"`
	AcknowledgeRisk bool   `json:"acknowledge_risk"`
}

func ttlIssues(req overrideRequest) []validate.Issue {
	var out []validate.Issue
	if !req.AcknowledgeRisk {
		out = append(out, validate.Issue{Field: "override.risk", Message: "acknowledge the risk to override a public domain", Severity: validate.SeverityBlock})
	}
	if req.TTLHours < 1 || req.TTLHours > 24 {
		out = append(out, validate.Issue{Field: "override.ttl", Message: "TTL must be between 1 and 24 hours", Severity: validate.SeverityBlock})
	}
	return out
}

func (s *Server) refreshOverrideStates(c *config.Config) {
	now := time.Now()
	for i := range c.Overrides {
		if now.Before(c.Overrides[i].ExpiresAt) {
			c.Overrides[i].State = "active"
		} else {
			c.Overrides[i].State = "expired"
		}
	}
}

func (s *Server) listOverrides(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.refreshOverrideStates(&c)
	_ = config.Save(s.cfgPath, c)
	writeJSON(w, http.StatusOK, c.Overrides)
}

func (s *Server) addOverride(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var req overrideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	o := config.Override{
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		Name:      strings.TrimSpace(req.Name),
		Target:    strings.TrimSpace(req.Target),
		ExpiresAt: time.Now().Add(time.Duration(req.TTLHours) * time.Hour),
		State:     "active",
	}
	issues := append(ttlIssues(req), validate.CheckOverride(c, o)...)
	if hasBlock(issues) {
		writeJSON(w, http.StatusUnprocessableEntity, issues)
		return
	}
	c.Overrides = append(c.Overrides, o)
	if err := config.Save(s.cfgPath, c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) extendOverride(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	var req overrideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if issues := ttlIssues(req); hasBlock(issues) {
		writeJSON(w, http.StatusUnprocessableEntity, issues)
		return
	}
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i := range c.Overrides {
		if c.Overrides[i].ID != id {
			continue
		}
		c.Overrides[i].ExpiresAt = time.Now().Add(time.Duration(req.TTLHours) * time.Hour)
		c.Overrides[i].State = "active"
		if err := config.Save(s.cfgPath, c); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, c.Overrides[i])
		return
	}
	http.NotFound(w, r)
}

func (s *Server) deleteOverride(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	c, err := config.Load(s.cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for i, o := range c.Overrides {
		if o.ID == id {
			c.Overrides = append(c.Overrides[:i], c.Overrides[i+1:]...)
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
