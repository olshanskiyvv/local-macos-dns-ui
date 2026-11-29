package resolver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallZoneWritesResolverFile(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir, HostsPath: filepath.Join(dir, "hosts"), Run: func(string, ...string) error { return nil }}
	if err := m.InstallZone("internal"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "nameserver 127.0.0.1") || !strings.Contains(string(b), "port 5300") {
		t.Fatalf("file=%q", b)
	}
}

func TestInstallZoneUsesConfiguredPort(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir, Port: 5301}
	if err := m.InstallZone("internal"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "internal"))
	if !strings.Contains(string(b), "port 5301") {
		t.Fatalf("port not honoured: %q", b)
	}
}

func TestInstallAndRemoveRejectTraversal(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir}
	for _, bad := range []string{"../hosts", "../../etc/hosts", "a/b", "", ".."} {
		if err := m.InstallZone(bad); err == nil {
			t.Errorf("InstallZone(%q) accepted", bad)
		}
		if err := m.RemoveZone(bad); err == nil {
			t.Errorf("RemoveZone(%q) accepted", bad)
		}
	}
}

func TestSyncHostsReplacesMarkedBlockKeepsUserLines(t *testing.T) {
	dir := t.TempDir()
	hosts := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n# BEGIN localdns\n127.0.0.1 old\n# END localdns\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &MacOS{HostsPath: hosts, Run: func(string, ...string) error { return nil }}
	if err := m.SyncHosts([]HostEntry{{Name: "local-dns-ui", Target: "127.0.0.1"}}, true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(hosts)
	s := string(b)
	if !strings.Contains(s, "127.0.0.1 localhost") {
		t.Fatalf("user line lost: %q", s)
	}
	if !strings.Contains(s, "127.0.0.1 local-dns-ui") {
		t.Fatalf("new name missing: %q", s)
	}
	if strings.Contains(s, "127.0.0.1 old") {
		t.Fatalf("old block not replaced: %q", s)
	}
}

func TestSyncHostsWritesTarget(t *testing.T) {
	dir := t.TempDir()
	hosts := filepath.Join(dir, "hosts")
	_ = os.WriteFile(hosts, nil, 0o644)
	m := &MacOS{HostsPath: hosts}
	if err := m.SyncHosts([]HostEntry{{Name: "nas", Target: "192.168.1.50"}}, true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(hosts)
	if !strings.Contains(string(b), "192.168.1.50 nas") {
		t.Fatalf("target not written: %q", b)
	}
}

func TestSyncHostsDisabledRemovesBlock(t *testing.T) {
	dir := t.TempDir()
	hosts := filepath.Join(dir, "hosts")
	_ = os.WriteFile(hosts, []byte("127.0.0.1 localhost\n# BEGIN localdns\n127.0.0.1 local-dns-ui\n# END localdns\n"), 0o644)
	m := &MacOS{HostsPath: hosts, Run: func(string, ...string) error { return nil }}
	if err := m.SyncHosts(nil, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(hosts)
	if strings.Contains(string(b), "local-dns-ui") {
		t.Fatalf("block not removed: %q", b)
	}
	if !strings.Contains(string(b), "127.0.0.1 localhost") {
		t.Fatalf("user line lost: %q", b)
	}
}

func TestInstallOverrideWritesResolverFile(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir, Port: 5300}
	if err := m.InstallOverride("example.com"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "nameserver 127.0.0.1") || !strings.Contains(string(b), "port 5300") {
		t.Fatalf("file=%q", b)
	}
}

func TestOverrideRejectsTraversal(t *testing.T) {
	m := &MacOS{ResolverDir: t.TempDir()}
	for _, bad := range []string{"../hosts", "a/b", ".", "..", ""} {
		if err := m.InstallOverride(bad); err == nil {
			t.Errorf("InstallOverride(%q) accepted", bad)
		}
		if err := m.RemoveOverride(bad); err == nil {
			t.Errorf("RemoveOverride(%q) accepted", bad)
		}
	}
}

func TestRemoveOverride(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir}
	if err := m.InstallOverride("example.com"); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveOverride("example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "example.com")); !os.IsNotExist(err) {
		t.Fatal("file still present")
	}
}

func TestRemoveStaleZones(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir, Port: 5300}
	if err := m.InstallZone("old"); err != nil {
		t.Fatal(err)
	}
	if err := m.InstallZone("keep"); err != nil {
		t.Fatal(err)
	}
	// a foreign file must survive
	foreign := filepath.Join(dir, "foreign")
	if err := os.WriteFile(foreign, []byte("nameserver 10.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveStaleZones([]string{"keep"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "old")); !os.IsNotExist(err) {
		t.Fatal("stale zone not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "keep")); err != nil {
		t.Fatal("kept zone removed")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("foreign file removed")
	}
}
