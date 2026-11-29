package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/certs"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

func backend(t *testing.T, body string) (string, int) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, body)
	}))
	t.Cleanup(ts.Close)
	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}

func do(s *Server, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://"+host+"/", nil)
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestRoutesByHost(t *testing.T) {
	hostA, portA := backend(t, "A")
	hostB, portB := backend(t, "B")
	cfg := config.Default()
	cfg.Records = []config.Record{
		{Name: "myapp.internal", Target: hostA, Port: portA},
		{Name: "api.internal", Target: hostB, Port: portB},
	}
	s := New(cfg)
	if got := do(s, "myapp.internal"); got.Body.String() != "A" {
		t.Fatalf("got %q", got.Body.String())
	}
	if got := do(s, "api.internal"); got.Body.String() != "B" {
		t.Fatalf("got %q", got.Body.String())
	}
}

func TestUnknownHostIs404(t *testing.T) {
	s := New(config.Default())
	if got := do(s, "unknown.internal"); got.Code != http.StatusNotFound {
		t.Fatalf("code=%d", got.Code)
	}
}

func TestHostWithPortMatches(t *testing.T) {
	host, port := backend(t, "A")
	cfg := config.Default()
	cfg.Records = []config.Record{{Name: "myapp.internal", Target: host, Port: port}}
	if got := do(New(cfg), "myapp.internal:8080"); got.Body.String() != "A" {
		t.Fatalf("got %q", got.Body.String())
	}
}

func TestBackendDownIs502(t *testing.T) {
	cfg := config.Default()
	cfg.Records = []config.Record{{Name: "down.internal", Target: "127.0.0.1", Port: 1}}
	if got := do(New(cfg), "down.internal"); got.Code != http.StatusBadGateway {
		t.Fatalf("code=%d", got.Code)
	}
}

func TestRejectsNonLoopbackTarget(t *testing.T) {
	cfg := config.Default()
	cfg.Records = []config.Record{{Name: "lan.internal", Target: "192.168.1.50", Port: 3000}}
	if got := do(New(cfg), "lan.internal"); got.Code != http.StatusBadRequest {
		t.Fatalf("code=%d", got.Code)
	}
}

func TestReloadsConfigFromDisk(t *testing.T) {
	host, port := backend(t, "A")
	dir := t.TempDir()
	p := dir + "/config.json"
	cfg := config.Default()
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	s, err := NewFromPath(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := do(s, "myapp.internal"); got.Code != http.StatusNotFound {
		t.Fatalf("expected 404 before record, got %d", got.Code)
	}
	cfg.Records = []config.Record{{Name: "myapp.internal", Target: host, Port: port}}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	if got := do(s, "myapp.internal"); got.Body.String() != "A" {
		t.Fatalf("did not reload: %q", got.Body.String())
	}
}

func TestTLSServesRecordWithLocalCA(t *testing.T) {
	host, port := backend(t, "TLS-A")
	cfg := config.Default()
	cfg.Proxy.TLS.Enabled = true
	cfg.Records = []config.Record{{Name: "myapp.internal", Target: host, Port: port}}

	dir := t.TempDir()
	if err := certs.Ensure(dir, []string{"myapp.internal"}); err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := certs.TLSConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.ServeTLS(ln, tlsCfg) }()

	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("could not add CA")
	}
	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: pool, ServerName: "myapp.internal"})
	if err != nil {
		t.Fatalf("tls dial: %v", err)
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: myapp.internal\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "TLS-A" {
		t.Fatalf("body=%q", body)
	}
}

func TestHTTPRedirectsWhenTLSEnabledAndRedirect(t *testing.T) {
	cfg := config.Default()
	cfg.Proxy.TLS.Enabled = true
	cfg.Proxy.TLS.Redirect = true
	s := New(cfg)
	req := httptest.NewRequest("GET", "http://myapp.internal/path?q=1", nil)
	req.Host = "myapp.internal"
	rr := httptest.NewRecorder()
	s.HTTPHandler().ServeHTTP(rr, req)
	if rr.Code != http.StatusPermanentRedirect {
		t.Fatalf("code=%d", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "https://myapp.internal/path?q=1" {
		t.Fatalf("location=%q", loc)
	}
}

func TestNoRedirectWhenDisabled(t *testing.T) {
	cfg := config.Default()
	cfg.Records = []config.Record{{Name: "down.internal", Target: "127.0.0.1", Port: 1}}
	s := New(cfg)
	req := httptest.NewRequest("GET", "http://down.internal/", nil)
	req.Host = "down.internal"
	rr := httptest.NewRecorder()
	s.HTTPHandler().ServeHTTP(rr, req)
	if rr.Code == http.StatusPermanentRedirect {
		t.Fatal("unexpected redirect with TLS disabled")
	}
}
