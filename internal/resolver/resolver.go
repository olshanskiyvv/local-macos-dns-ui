// Package resolver registers zones with the OS resolver and manages single-word
// names in /etc/hosts. All privileged operations are injectable for tests.
package resolver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Manager is the OS-specific resolver surface used by the installer.
type Manager interface {
	InstallZone(tld string) error
	RemoveZone(tld string) error
	SyncHosts(names []string, enabled bool) error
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
	Port        int
	Run         func(name string, args ...string) error
}

func NewMacOS() *MacOS {
	return &MacOS{
		ResolverDir: "/etc/resolver",
		HostsPath:   "/etc/hosts",
		Port:        5300,
		Run: func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		},
	}
}

func (m *MacOS) port() int {
	if m.Port == 0 {
		return 5300
	}
	return m.Port
}

// InstallZone writes /etc/resolver/<tld> pointing at the local DNS server.
func (m *MacOS) InstallZone(tld string) error {
	if err := os.MkdirAll(m.ResolverDir, 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf("nameserver 127.0.0.1\nport %d\n", m.port())
	return os.WriteFile(filepath.Join(m.ResolverDir, tld), []byte(body), 0o644)
}

// RemoveZone deletes the zone's resolver file (missing file is not an error).
func (m *MacOS) RemoveZone(tld string) error {
	err := os.Remove(filepath.Join(m.ResolverDir, tld))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// SyncHosts rewrites only the localdns-managed block in /etc/hosts.
func (m *MacOS) SyncHosts(names []string, enabled bool) error {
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
		for _, n := range names {
			out = append(out, "127.0.0.1 "+n)
		}
		out = append(out, endMarker)
	}
	return os.WriteFile(m.HostsPath, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// FlushCache asks mDNSResponder to reload resolver configuration.
func (m *MacOS) FlushCache() error {
	if m.Run == nil {
		return nil
	}
	return m.Run("killall", "-HUP", "mDNSResponder")
}
