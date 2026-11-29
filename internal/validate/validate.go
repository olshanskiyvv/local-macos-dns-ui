// Package validate holds conflict checks for zones, records and tool settings.
package validate

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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

var (
	reservedTLDs = map[string]bool{
		"local": true, "localhost": true, "localdomain": true, "invalid": true,
		"example": true, "onion": true, "arpa": true,
	}
	realGTLDs = map[string]bool{
		"dev": true, "app": true, "com": true, "org": true, "net": true, "io": true,
	}
	labelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
)

func norm(tld string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(tld), "."))
}

// ValidLabel reports whether s is exactly one safe DNS label (1..63 chars).
func ValidLabel(s string) bool {
	return len(s) > 0 && len(s) <= 63 && labelRe.MatchString(s)
}

// ReservedTLD reports whether the TLD is system/special-use.
func ReservedTLD(tld string) bool {
	return reservedTLDs[norm(tld)]
}

// CheckZone validates one zone TLD, naming the setting to change on block.
func CheckZone(tld string) []Issue {
	t := norm(tld)
	if !ValidLabel(t) {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q must be a single DNS label (a-z, 0-9, hyphen, max 63)", tld), Severity: SeverityBlock}}
	}
	if ReservedTLD(t) {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a reserved/system domain; change the zone setting", tld), Severity: SeverityBlock}}
	}
	if realGTLDs[t] {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a real public gTLD; choose a private zone such as .internal", tld), Severity: SeverityWarn}}
	}
	return nil
}

// CheckConfig runs deterministic checks: zones, default_tld, DNS port, TTL.
func CheckConfig(cfg config.Config) []Issue {
	var out []Issue
	if len(cfg.Zones) == 0 {
		out = append(out, Issue{Field: "zones", Message: "at least one zone is required; add a zone", Severity: SeverityBlock})
	}
	zoneSet := map[string]bool{}
	for _, z := range cfg.Zones {
		out = append(out, CheckZone(z.TLD)...)
		zoneSet[norm(z.TLD)] = true
	}
	if cfg.DefaultTLD != "" && !zoneSet[norm(cfg.DefaultTLD)] {
		out = append(out, Issue{Field: "default_tld", Message: fmt.Sprintf("default_tld %q is not one of the configured zones; add it or change default_tld", cfg.DefaultTLD), Severity: SeverityBlock})
	}
	if cfg.DNS.Port < 1 || cfg.DNS.Port > 65535 {
		out = append(out, Issue{Field: "dns.port", Message: fmt.Sprintf("DNS port %d is out of range 1..65535; change the DNS server port", cfg.DNS.Port), Severity: SeverityBlock})
	}
	for _, r := range cfg.Records {
		out = append(out, recordZoneIssue(cfg, r.Name)...)
	}
	limit := time.Now().Add(24 * time.Hour)
	for _, o := range cfg.Overrides {
		if o.ExpiresAt.After(limit) {
			out = append(out, Issue{Field: "override.ttl", Message: fmt.Sprintf("override for %q exceeds the 24h TTL limit; shorten the TTL", o.Name), Severity: SeverityBlock})
		}
	}
	return out
}

// Checker performs environment-aware conflict checks.
type Checker struct {
	HostsPath    string
	ResolverDir  string
	LookupHost   func(string) ([]string, error)
	PortFree     func(int) bool
	Nameserver   string
	ExpectedPort int
}

func NewChecker() *Checker {
	return &Checker{
		HostsPath:    "/etc/hosts",
		ResolverDir:  "/etc/resolver",
		LookupHost:   net.LookupHost,
		Nameserver:   "127.0.0.1",
		ExpectedPort: 5300,
		PortFree: func(port int) bool {
			pc, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				return false
			}
			_ = pc.Close()
			return true
		},
	}
}

func (c *Checker) CheckPort(port int) []Issue {
	if c.PortFree == nil || c.PortFree(port) {
		return nil
	}
	return []Issue{{Field: "dns.port", Message: fmt.Sprintf("port of the DNS server %d is already in use; change the DNS server port", port), Severity: SeverityBlock}}
}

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
				return []Issue{{Field: "name", Message: fmt.Sprintf("name %q is already defined in /etc/hosts (%s); remove the old entry first", name, trimmed), Severity: SeverityBlock}}
			}
		}
	}
	return nil
}

func parseResolverFile(b []byte) (ns string, port int) {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "nameserver") {
			ns = strings.TrimSpace(strings.TrimPrefix(line, "nameserver"))
		}
		if strings.HasPrefix(line, "port") {
			port, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "port")))
		}
	}
	return ns, port
}

// CheckZoneResolver blocks a foreign resolver file but accepts our own.
func (c *Checker) CheckZoneResolver(tld string) []Issue {
	if c.ResolverDir == "" {
		return nil
	}
	p := filepath.Join(c.ResolverDir, tld)
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Issue{{Field: "zone", Message: fmt.Sprintf("cannot read existing %s; refusing to overwrite it", p), Severity: SeverityBlock}}
	}
	ns, port := parseResolverFile(b)
	wantNS := c.Nameserver
	if wantNS == "" {
		wantNS = "127.0.0.1"
	}
	wantPort := c.ExpectedPort
	if wantPort == 0 {
		wantPort = 5300
	}
	if ns == wantNS && port == wantPort {
		return nil
	}
	return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is already registered by another tool (%s, nameserver %s); remove the old resolver file first", tld, p, ns), Severity: SeverityBlock}}
}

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
			return []Issue{{Field: "name", Message: fmt.Sprintf("name %q resolves on the public internet (%s); confirm with the risk checkbox and set a TTL <= 24h", name, a), Severity: SeverityWarn}}
		}
	}
	return nil
}

func (c *Checker) CheckSingleWord(name string) []Issue {
	if !ValidLabel(name) {
		return []Issue{{Field: "name", Message: fmt.Sprintf("single-word name %q must be a single valid label; change the name", name), Severity: SeverityBlock}}
	}
	return c.CheckNameInHosts(name)
}

// recordZoneIssue blocks names outside every configured zone; such names need
// an Override, not a regular record.
func recordZoneIssue(cfg config.Config, name string) []Issue {
	normName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if !strings.Contains(normName, ".") {
		return nil
	}
	for _, z := range cfg.Zones {
		zone := norm(z.TLD)
		if normName == zone || strings.HasSuffix(normName, "."+zone) {
			return nil
		}
	}
	hint := norm(cfg.DefaultTLD)
	if hint == "" && len(cfg.Zones) > 0 {
		hint = norm(cfg.Zones[0].TLD)
	}
	return []Issue{{
		Field:    "name",
		Message:  fmt.Sprintf("record %q is outside your zones; use a .%s name, or add it via Overrides for a public domain", name, hint),
		Severity: SeverityBlock,
	}}
}

// CheckRecord validates a record before it is written.
func CheckRecord(cfg config.Config, rec config.Record) []Issue {
	var out []Issue
	if strings.TrimSpace(rec.Name) == "" {
		out = append(out, Issue{Field: "name", Message: "record name is required; set a name", Severity: SeverityBlock})
	}
	if net.ParseIP(rec.Target) == nil {
		out = append(out, Issue{Field: "target", Message: fmt.Sprintf("target %q is not a valid IP address; set a target IP", rec.Target), Severity: SeverityBlock})
	}
	out = append(out, recordZoneIssue(cfg, rec.Name)...)
	if !strings.Contains(rec.Name, ".") && !cfg.SingleWordNames.Enabled {
		out = append(out, Issue{Field: "name", Message: fmt.Sprintf("single-word name %q requires enabling single-word names in settings", rec.Name), Severity: SeverityBlock})
	}
	for _, r := range cfg.Records {
		if r.ID != rec.ID && strings.EqualFold(r.Name, rec.Name) {
			out = append(out, Issue{Field: "name", Message: fmt.Sprintf("record %q already exists; edit or remove it first", rec.Name), Severity: SeverityBlock})
			break
		}
	}
	return out
}

// CheckOverride validates a global-domain override.
func CheckOverride(cfg config.Config, o config.Override) []Issue {
	var out []Issue
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(o.Name), "."))
	if !strings.Contains(name, ".") {
		out = append(out, Issue{Field: "override.name", Message: "override domain must be fully-qualified (e.g. example.com)", Severity: SeverityBlock})
	}
	for _, z := range cfg.Zones {
		zone := norm(z.TLD)
		if name == zone || strings.HasSuffix(name, "."+zone) {
			out = append(out, Issue{Field: "override.name", Message: fmt.Sprintf("%q is inside zone .%s; use a zone record instead", o.Name, zone), Severity: SeverityBlock})
		}
	}
	if net.ParseIP(o.Target) == nil {
		out = append(out, Issue{Field: "override.target", Message: fmt.Sprintf("target %q is not a valid IP address", o.Target), Severity: SeverityBlock})
	}
	for _, x := range cfg.Overrides {
		if x.ID != o.ID && strings.EqualFold(x.Name, o.Name) {
			out = append(out, Issue{Field: "override.name", Message: fmt.Sprintf("override for %q already exists", o.Name), Severity: SeverityBlock})
		}
	}
	return out
}
