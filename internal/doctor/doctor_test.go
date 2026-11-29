package doctor

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func failingDeps() Deps {
	return Deps{
		LookupHost:  func(string) ([]string, error) { return nil, errors.New("nx") },
		DialTimeout: func(string, string, time.Duration) (net.Conn, error) { return nil, errors.New("refused") },
		HTTPStatus:  func(string) (int, error) { return 0, errors.New("down") },
		Run:         func(string, ...string) error { return errors.New("fail") },
		DNSAnswer:   func(string, string) (string, error) { return "", errors.New("timeout") },
		ResolverDir: "/nonexistent",
	}
}

func TestRunReportsFailures(t *testing.T) {
	res := Run(config.Default(), failingDeps())
	if len(res) == 0 {
		t.Fatal("no results")
	}
	if AllOK(res) {
		t.Fatal("expected failures")
	}
}

func TestResolverFileCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "internal"), []byte("nameserver 127.0.0.1\nport 5300\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := checkResolverFile(dir, "internal", 5300); !r.OK {
		t.Fatalf("expected OK: %+v", r)
	}
	if r := checkResolverFile(dir, "internal", 5301); r.OK {
		t.Fatalf("expected mismatch: %+v", r)
	}
}
