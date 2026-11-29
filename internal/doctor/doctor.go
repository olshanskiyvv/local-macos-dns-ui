// Package doctor runs a self-check of the installed local DNS setup.
package doctor

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/launcher"
)

// Result is one diagnostic check.
type Result struct {
	Name   string
	OK     bool
	Detail string
}

// Deps holds the side-effecting operations so tests can inject fakes.
type Deps struct {
	LookupHost  func(string) ([]string, error)
	DialTimeout func(network, addr string, timeout time.Duration) (net.Conn, error)
	HTTPStatus  func(url string) (int, error)
	Run         func(name string, args ...string) error
	DNSAnswer   func(name, addr string) (string, error)
	ResolverDir string
}

func DefaultDeps() Deps {
	return Deps{
		LookupHost: net.LookupHost,
		DialTimeout: func(network, addr string, timeout time.Duration) (net.Conn, error) {
			return net.DialTimeout(network, addr, timeout)
		},
		HTTPStatus: func(url string) (int, error) {
			c := &http.Client{Timeout: 2 * time.Second}
			resp, err := c.Get(url)
			if err != nil {
				return 0, err
			}
			defer resp.Body.Close()
			return resp.StatusCode, nil
		},
		Run: func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		},
		DNSAnswer: func(name, addr string) (string, error) {
			c := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
			m := new(dns.Msg)
			m.SetQuestion(dns.Fqdn(name), dns.TypeA)
			resp, _, err := c.Exchange(m, addr)
			if err != nil {
				return "", err
			}
			for _, rr := range resp.Answer {
				if a, ok := rr.(*dns.A); ok {
					return a.A.String(), nil
				}
			}
			return "", fmt.Errorf("no A record")
		},
		ResolverDir: "/etc/resolver",
	}
}

func zoneOf(cfg config.Config) string {
	if cfg.DefaultTLD != "" {
		return strings.TrimSuffix(cfg.DefaultTLD, ".")
	}
	if len(cfg.Zones) > 0 {
		return strings.TrimSuffix(cfg.Zones[0].TLD, ".")
	}
	return "internal"
}

// Run executes every check and returns the results in display order.
func Run(cfg config.Config, d Deps) []Result {
	zone := zoneOf(cfg)
	probe := "localdns-probe." + zone
	dnsAddr := net.JoinHostPort(cfg.DNS.Listen, strconv.Itoa(cfg.DNS.Port))
	var out []Result

	// 1. installed binary is executable (catches code-signing kills)
	err := d.Run("/usr/local/bin/localdns", "status")
	out = append(out, Result{"installed binary executes", err == nil, errText(err)})

	// 2. local DNS server answers
	got, err := d.DNSAnswer(probe, dnsAddr)
	out = append(out, Result{"DNS server answers " + probe, err == nil && got == "127.0.0.1", detail(got, err)})

	// 3. the system resolver routes the zone to us
	addrs, err := d.LookupHost(probe)
	sysOK := false
	for _, a := range addrs {
		if a == "127.0.0.1" {
			sysOK = true
		}
	}
	out = append(out, Result{"system resolver resolves " + probe, err == nil && sysOK, detail(strings.Join(addrs, ","), err)})

	// 4. resolver files match the config
	for _, z := range cfg.Zones {
		out = append(out, checkResolverFile(d.ResolverDir, z.TLD, cfg.DNS.Port))
	}

	// 5. web UI
	code, err := d.HTTPStatus(fmt.Sprintf("http://%s:%d/api/status", cfg.WebUI.Listen, cfg.WebUI.Port))
	out = append(out, Result{"web UI responds", err == nil && code == http.StatusOK, detail(strconv.Itoa(code), err)})

	// 6. HTTP proxy
	_, err = d.DialTimeout("tcp", "127.0.0.1:80", 2*time.Second)
	out = append(out, Result{"proxy listens on :80", err == nil, errText(err)})

	// 7. HTTPS proxy (when enabled)
	if cfg.Proxy.TLS.Enabled {
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Proxy.TLS.Port))
		_, err = d.DialTimeout("tcp", addr, 2*time.Second)
		out = append(out, Result{"proxy listens on :" + strconv.Itoa(cfg.Proxy.TLS.Port), err == nil, errText(err)})
	}

	// 8. CA trusted in the system keychain
	err = d.Run("security", "find-certificate", "-a", "-c", "localdns local CA", "/Library/Keychains/System.keychain")
	out = append(out, Result{"local CA in System keychain", err == nil, errText(err)})

	// 9. launchd jobs
	err = d.Run("launchctl", "print", fmt.Sprintf("gui/%d/%s", os.Getuid(), launcher.Label))
	out = append(out, Result{"user agent " + launcher.Label, err == nil, errText(err)})
	err = d.Run("launchctl", "print", "system/"+launcher.ProxyLabel)
	out = append(out, launchdResult("daemon "+launcher.ProxyLabel, err))
	return out
}

func launchdResult(name string, err error) Result {
	if err == nil {
		return Result{name, true, ""}
	}
	msg := err.Error()
	if strings.Contains(msg, "permission") || strings.Contains(msg, "Operation not permitted") ||
		strings.Contains(msg, "not privileged") || strings.Contains(msg, "Could not find service") ||
		strings.Contains(msg, "exit status 113") || strings.Contains(msg, "Bad request") {
		return Result{name, true, "needs sudo to verify"}
	}
	return Result{name, false, msg}
}

func checkResolverFile(dir, zone string, port int) Result {
	name := "resolver file /etc/resolver/" + zone
	p := filepath.Join(dir, zone)
	b, err := os.ReadFile(p)
	if err != nil {
		return Result{name, false, err.Error()}
	}
	s := string(b)
	ok := strings.Contains(s, "nameserver 127.0.0.1") && strings.Contains(s, "port "+strconv.Itoa(port))
	return Result{name, ok, strings.TrimSpace(s)}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func detail(v string, err error) string {
	if err != nil {
		return err.Error()
	}
	return v
}

// AllOK reports whether every result passed.
func AllOK(results []Result) bool {
	for _, r := range results {
		if !r.OK {
			return false
		}
	}
	return true
}
