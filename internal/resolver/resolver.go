// Package resolver registers zones with the OS resolver and manages single-word
// names in /etc/hosts. All privileged operations are injectable for tests.
package resolver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// HostEntry is one single-word name mapped in /etc/hosts.
type HostEntry struct {
	Name   string
	Target string
}

// Manager is the OS-specific resolver surface used by the installer.
type Manager interface {
	InstallZone(tld string) error
	RemoveZone(tld string) error
	InstallOverride(domain string) error
	RemoveOverride(domain string) error
	SyncHosts(entries []HostEntry, enabled bool) error
	FlushCache() error
}

const (
	beginMarker = "# BEGIN localdns"
	endMarker   = "# END localdns"
)

// MacOS implements Manager for macOS split-DNS via /etc/resolver.
type MacOS struct {
	ResolverDir string
	HostsPath   string
	Nameserver  string
	Port        int
	Run         func(name string, args ...string) error
}

func NewMacOS() *MacOS {
	return &MacOS{
		ResolverDir: "/etc/resolver",
		HostsPath:   "/etc/hosts",
		Nameserver:  "127.0.0.1",
		Port:        5300,
		Run: func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		},
	}
}

func (m *MacOS) ns() string {
	if m.Nameserver == "" {
		return "127.0.0.1"
	}
	return m.Nameserver
}

func (m *MacOS) port() int {
	if m.Port == 0 {
		return 5300
	}
	return m.Port
}

// safeLabel rejects anything that is not a single path-safe DNS label.
func safeLabel(tld string) bool {
	if tld == "" || tld == "." || tld == ".." {
		return false
	}
	if strings.ContainsAny(tld, "/\\") {
		return false
	}
	return filepath.Base(tld) == tld
}

func (m *MacOS) InstallZone(tld string) error {
	if !safeLabel(tld) {
		return fmt.Errorf("refusing unsafe zone label %q", tld)
	}
	if err := os.MkdirAll(m.ResolverDir, 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf("nameserver %s\nport %d\n", m.ns(), m.port())
	return os.WriteFile(filepath.Join(m.ResolverDir, tld), []byte(body), 0o644)
}

func (m *MacOS) RemoveZone(tld string) error {
	if !safeLabel(tld) {
		return fmt.Errorf("refusing unsafe zone label %q", tld)
	}
	err := os.Remove(filepath.Join(m.ResolverDir, tld))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// SyncHosts rewrites only the localdns-managed block in /etc/hosts.
func (m *MacOS) SyncHosts(entries []HostEntry, enabled bool) error {
	b, err := os.ReadFile(m.HostsPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var out []string
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == beginMarker:
			inBlock = true
		case t == endMarker:
			inBlock = false
		case inBlock:
			// drop managed lines
		default:
			out = append(out, line)
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if enabled {
		out = append(out, beginMarker)
		for _, e := range entries {
			out = append(out, e.Target+" "+e.Name)
		}
		out = append(out, endMarker)
	}
	return os.WriteFile(m.HostsPath, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// RemoveStaleZones deletes resolver files that point at our DNS server but are
// no longer configured (only files we clearly own are touched).
func (m *MacOS) RemoveStaleZones(keep []string) error {
	entries, err := os.ReadDir(m.ResolverDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	keepSet := map[string]bool{}
	for _, k := range keep {
		keepSet[k] = true
	}
	for _, e := range entries {
		if e.IsDir() || keepSet[e.Name()] {
			continue
		}
		p := filepath.Join(m.ResolverDir, e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		ns, port := "\x00", -1
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "nameserver") {
				ns = strings.TrimSpace(strings.TrimPrefix(line, "nameserver"))
			}
			if strings.HasPrefix(line, "port") {
				if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "port"))); err == nil {
					port = n
				}
			}
		}
		if ns == m.ns() && port == m.port() {
			_ = os.Remove(p)
		}
	}
	return nil
}

func (m *MacOS) FlushCache() error {
	if m.Run == nil {
		return nil
	}
	return m.Run("killall", "-HUP", "mDNSResponder")
}

// safeDomain allows a dotted FQDN but rejects traversal and unsafe characters.
func safeDomain(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.ContainsAny(s, "/\\") || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.Contains(s, "..") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// InstallOverride routes a specific public domain to our DNS server.
func (m *MacOS) InstallOverride(domain string) error {
	if !safeDomain(domain) {
		return fmt.Errorf("refusing unsafe override domain %q", domain)
	}
	if err := os.MkdirAll(m.ResolverDir, 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf("nameserver %s\nport %d\n", m.ns(), m.port())
	return os.WriteFile(filepath.Join(m.ResolverDir, domain), []byte(body), 0o644)
}

// RemoveOverride drops the override resolver file, restoring normal resolution.
func (m *MacOS) RemoveOverride(domain string) error {
	if !safeDomain(domain) {
		return fmt.Errorf("refusing unsafe override domain %q", domain)
	}
	err := os.Remove(filepath.Join(m.ResolverDir, domain))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
