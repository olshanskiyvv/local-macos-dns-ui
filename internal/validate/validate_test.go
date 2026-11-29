package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func TestReservedTLD(t *testing.T) {
	for _, bad := range []string{"local", "localhost", "localdomain"} {
		if !ReservedTLD(bad) {
			t.Errorf("%q should be reserved", bad)
		}
	}
	if ReservedTLD("internal") {
		t.Error("internal must be allowed")
	}
}

func TestCheckZoneBlocksReserved(t *testing.T) {
	issues := CheckZone("local")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock {
		t.Fatalf("issues=%v", issues)
	}
	if !strings.Contains(issues[0].Message, "zone") {
		t.Fatalf("message=%q", issues[0].Message)
	}
}

func writeTempHosts(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckPortReportsOccupied(t *testing.T) {
	c := &Checker{PortFree: func(int) bool { return false }}
	issues := c.CheckPort(5300)
	if len(issues) == 0 || issues[0].Severity != SeverityBlock {
		t.Fatalf("%v", issues)
	}
	if !strings.Contains(issues[0].Message, "port of the DNS server") {
		t.Fatalf("message=%q", issues[0].Message)
	}
}

func TestCheckNameInHosts(t *testing.T) {
	c := &Checker{HostsPath: writeTempHosts(t, "127.0.0.1 myapp\n")}
	issues := c.CheckNameInHosts("myapp")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock {
		t.Fatalf("%v", issues)
	}
}

func TestCheckSingleWordCollision(t *testing.T) {
	c := &Checker{HostsPath: writeTempHosts(t, "127.0.0.1 local-dns-ui\n")}
	if got := c.CheckSingleWord("local-dns-ui"); len(got) == 0 {
		t.Fatal("expected collision")
	}
}

func TestCheckZoneResolverCollision(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "internal"), []byte("nameserver 10.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Checker{ResolverDir: dir}
	issues := c.CheckZoneResolver("internal")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock {
		t.Fatalf("%v", issues)
	}
	if !strings.Contains(issues[0].Message, "10.0.0.1") {
		t.Fatalf("owner not shown: %q", issues[0].Message)
	}
}

func TestCheckExternalWarns(t *testing.T) {
	c := &Checker{LookupHost: func(string) ([]string, error) { return []string{"93.184.216.34"}, nil }}
	issues := c.CheckExternal("example.com")
	if len(issues) == 0 || issues[0].Severity != SeverityWarn {
		t.Fatalf("%v", issues)
	}
}

func TestOverrideTTLOver24hRejected(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1", ExpiresAt: time.Now().Add(25 * time.Hour), State: "active"}}
	if got := CheckConfig(cfg); len(got) == 0 {
		t.Fatal("expected TTL block")
	}
}

func TestCheckZoneRejectsTraversal(t *testing.T) {
	for _, bad := range []string{"../../etc/hosts", "a/b", "", "..", "Foo Bar"} {
		if issues := CheckZone(bad); len(issues) == 0 || issues[0].Severity != SeverityBlock {
			t.Errorf("CheckZone(%q) = %v, want block", bad, issues)
		}
	}
}

func TestCheckZoneResolverAcceptsOwnFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "internal"), []byte("nameserver 127.0.0.1\nport 5300\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Checker{ResolverDir: dir}
	if got := c.CheckZoneResolver("internal"); len(got) != 0 {
		t.Fatalf("own file blocked: %v", got)
	}
}

func TestCheckConfigRequiresDefaultTLDInZones(t *testing.T) {
	cfg := config.Default()
	cfg.DefaultTLD = "other"
	if got := CheckConfig(cfg); len(got) == 0 {
		t.Fatal("expected block for default_tld not in zones")
	}
}

func TestCheckRecordRejectsOutOfZoneName(t *testing.T) {
	cfg := config.Default()
	issues := CheckRecord(cfg, config.Record{Name: "example.com", Target: "127.0.0.1"})
	if len(issues) == 0 {
		t.Fatal("expected block for out-of-zone record")
	}
	found := false
	for _, i := range issues {
		if strings.Contains(i.Message, "Overrides") {
			found = true
		}
	}
	if !found {
		t.Fatalf("message should point to Overrides: %v", issues)
	}
}

func TestCheckRecordAcceptsInZoneName(t *testing.T) {
	cfg := config.Default()
	if got := CheckRecord(cfg, config.Record{Name: "myapp.internal", Target: "127.0.0.1"}); len(got) != 0 {
		t.Fatalf("unexpected issues: %v", got)
	}
}
