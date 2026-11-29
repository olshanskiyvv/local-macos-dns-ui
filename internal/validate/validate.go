// Package validate holds conflict checks for zones, records and tool settings.
package validate

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Severity int

const (
	SeverityBlock Severity = iota
	SeverityWarn
)

type Issue struct {
	Field    string   `json:"field"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity"`
}

var reservedTLDs = map[string]bool{
	"local": true, "localhost": true, "localdomain": true, "invalid": true, "example": true,
}

var realGTLDs = map[string]bool{
	"dev": true, "app": true, "com": true, "org": true, "net": true, "io": true,
}

func norm(tld string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(tld), "."))
}

// ReservedTLD reports whether the TLD is system/special-use and must not be registered.
func ReservedTLD(tld string) bool {
	return reservedTLDs[norm(tld)]
}

// CheckZone validates one zone TLD, naming the setting to change on block.
func CheckZone(tld string) []Issue {
	t := norm(tld)
	if ReservedTLD(t) {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a reserved/system domain; change the zone setting", tld), Severity: SeverityBlock}}
	}
	if realGTLDs[t] {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a real public gTLD; choose a private zone such as .internal", tld), Severity: SeverityWarn}}
	}
	return nil
}

// CheckConfig runs deterministic checks: zones plus override TTL limits.
func CheckConfig(cfg config.Config) []Issue {
	var out []Issue
	for _, z := range cfg.Zones {
		out = append(out, CheckZone(z.TLD)...)
	}
	limit := time.Now().Add(24 * time.Hour)
	for _, o := range cfg.Overrides {
		if o.ExpiresAt.After(limit) {
			out = append(out, Issue{
				Field:    "override.ttl",
				Message:  fmt.Sprintf("override for %q exceeds the 24h TTL limit; shorten the TTL", o.Name),
				Severity: SeverityBlock,
			})
		}
	}
	return out
}

// Checker performs environment-aware conflict checks. Nil deps are skipped
// so tests can exercise one check in isolation.
type Checker struct {
	HostsPath   string
	ResolverDir string
	LookupHost  func(string) ([]string, error)
	PortFree    func(int) bool
}

// NewChecker returns a checker bound to the real system paths.
func NewChecker() *Checker {
	return &Checker{
		HostsPath:   "/etc/hosts",
		ResolverDir: "/etc/resolver",
		LookupHost:  net.LookupHost,
		PortFree: func(port int) bool {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				return false
			}
			_ = ln.Close()
			return true
		},
	}
}

// CheckPort blocks when the DNS port is taken, naming the setting to change.
func (c *Checker) CheckPort(port int) []Issue {
	if c.PortFree == nil || c.PortFree(port) {
		return nil
	}
	return []Issue{{
		Field:    "dns.port",
		Message:  fmt.Sprintf("port of the DNS server %d is already in use; change the DNS server port", port),
		Severity: SeverityBlock,
	}}
}

// CheckNameInHosts blocks when the name already has an /etc/hosts entry.
func (c *Checker) CheckNameInHosts(name string) []Issue {
	if c.HostsPath == "" {
		return nil
	}
	b, err := os.ReadFile(c.HostsPath)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		for _, h := range fields[1:] {
			if h == "#" {
				break
			}
			if strings.EqualFold(h, name) {
				return []Issue{{
					Field:    "name",
					Message:  fmt.Sprintf("name %q is already defined in /etc/hosts (%s); remove the old entry first", name, trimmed),
					Severity: SeverityBlock,
				}}
			}
		}
	}
	return nil
}

// CheckZoneResolver blocks when another tool already owns /etc/resolver/<tld>.
func (c *Checker) CheckZoneResolver(tld string) []Issue {
	if c.ResolverDir == "" {
		return nil
	}
	p := filepath.Join(c.ResolverDir, tld)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	ns := "unknown"
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "nameserver") {
			ns = strings.TrimSpace(strings.TrimPrefix(line, "nameserver"))
			break
		}
	}
	return []Issue{{
		Field:    "zone",
		Message:  fmt.Sprintf("zone %q is already registered by another tool (%s, nameserver %s); remove the old resolver file first", tld, p, ns),
		Severity: SeverityBlock,
	}}
}

// CheckExternal warns when a name resolves on the public internet.
func (c *Checker) CheckExternal(name string) []Issue {
	if c.LookupHost == nil {
		return nil
	}
	addrs, err := c.LookupHost(name)
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		ip := net.ParseIP(a)
		if ip != nil && !ip.IsLoopback() {
			return []Issue{{
				Field:    "name",
				Message:  fmt.Sprintf("name %q resolves on the public internet (%s); confirm with the risk checkbox and set a TTL <= 24h", name, a),
				Severity: SeverityWarn,
			}}
		}
	}
	return nil
}

// CheckSingleWord validates a bare single-label name (no dots).
func (c *Checker) CheckSingleWord(name string) []Issue {
	if strings.Contains(name, ".") {
		return []Issue{{
			Field:    "name",
			Message:  fmt.Sprintf("single-word name %q must not contain dots; change the name", name),
			Severity: SeverityBlock,
		}}
	}
	return c.CheckNameInHosts(name)
}
