// Command localdns runs the local DNS manager and its installer.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/miekg/dns"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/certs"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/doctor"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/dnsserver"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/launcher"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/proxy"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/resolver"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/validate"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/webui"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "proxy":
		port := 0
		useTLS := false
		args := os.Args[2:]
		for i := 0; i < len(args); i++ {
			if args[i] == "--port" && i+1 < len(args) {
				port, _ = strconv.Atoi(args[i+1])
			}
			if args[i] == "--tls" {
				useTLS = true
			}
		}
		if err := runProxy(port, useTLS); err != nil {
			fmt.Fprintln(os.Stderr, "proxy:", err)
			os.Exit(1)
		}
	case "serve":
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "serve:", err)
			os.Exit(1)
		}
	case "install":
		keepAgent := false
		for _, a := range os.Args[2:] {
			if a == "--keep-agent" {
				keepAgent = true
			}
		}
		os.Exit(install(keepAgent))
	case "uninstall":
		os.Exit(uninstall())
	case "certs":
		if err := generateCerts(); err != nil {
			fmt.Fprintln(os.Stderr, "certs:", err)
			os.Exit(1)
		}
	case "doctor":
		if !doctorCmd() {
			os.Exit(1)
		}
	case "status":
		status()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: localdns <serve|proxy|certs|install|uninstall|doctor|status>")
}

func configPath() string {
	if p := os.Getenv("LOCALDNS_CONFIG"); p != "" {
		return p
	}
	if os.Geteuid() == 0 {
		if su := os.Getenv("SUDO_USER"); su != "" {
			if u, err := user.Lookup(su); err == nil {
				return filepath.Join(u.HomeDir, "Library", "Application Support", "localdns", "config.json")
			}
		}
	}
	p, err := config.DefaultPath()
	if err != nil {
		return "config.json"
	}
	return p
}

func serve() error {
	path := configPath()
	dnsSrv, err := dnsserver.NewFromPath(path, "")
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	web := webui.NewServer(path)
	addr := fmt.Sprintf("%s:%d", cfg.WebUI.Listen, cfg.WebUI.Port)
	httpSrv := &http.Server{Addr: addr, Handler: web.Handler()}

	errCh := make(chan error, 2)
	go func() { errCh <- dnsSrv.ListenAndServe() }()
	go func() { errCh <- httpSrv.ListenAndServe() }()

	fmt.Printf("DNS on %s:%d, WebUI on http://%s\n", cfg.DNS.Listen, cfg.DNS.Port, addr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	return dnsSrv.Shutdown(ctx)
}

// ourDNSUp reports whether our own DNS server already answers on cfg.DNS.Port.
func ourDNSUp(cfg config.Config) bool {
	zone := cfg.DefaultTLD
	if zone == "" && len(cfg.Zones) > 0 {
		zone = cfg.Zones[0].TLD
	}
	if zone == "" {
		return false
	}
	c := &dns.Client{Net: "udp", Timeout: 400 * time.Millisecond}
	m := new(dns.Msg)
	m.SetQuestion("localdns-probe."+zone+".", dns.TypeA)
	resp, _, err := c.Exchange(m, net.JoinHostPort(cfg.DNS.Listen, strconv.Itoa(cfg.DNS.Port)))
	return err == nil && resp != nil && len(resp.Answer) > 0
}

func certsDir() string {
	return filepath.Join(filepath.Dir(configPath()), "certs")
}

func certNames(cfg config.Config) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
		if n == "" || !strings.Contains(n, ".") || seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
	}
	for _, r := range cfg.Records {
		add(r.Name)
	}
	add(cfg.WebUI.Name)
	now := time.Now()
	for _, o := range cfg.Overrides {
		if now.Before(o.ExpiresAt) {
			add(o.Name)
		}
	}
	return out
}

func generateCerts() error {
	cfg, err := config.Load(configPath())
	if err != nil {
		return err
	}
	dir := certsDir()
	if err := certs.Ensure(dir, certNames(cfg)); err != nil {
		return err
	}
	fmt.Printf("CA:   %s\nleaf: %s\n", certs.CAPath(dir), filepath.Join(dir, "leaf.crt"))
	fmt.Printf("trust it (once):\n  sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain %s\n", certs.CAPath(dir))
	return nil
}

func runProxy(port int, useTLS bool) error {
	s, err := proxy.NewFromPath(configPath(), port)
	if err != nil {
		return err
	}
	fmt.Printf("proxy on %s\n", configPath())
	cfg, err := config.Load(configPath())
	if err != nil {
		return err
	}
	if !useTLS && !cfg.Proxy.TLS.Enabled {
		return s.ListenAndServe()
	}
	tlsCfg, err := certs.TLSConfig(certsDir())
	if err != nil {
		return fmt.Errorf("TLS certificates missing (run `localdns certs`): %w", err)
	}
	addr := net.JoinHostPort(cfg.Proxy.Listen, strconv.Itoa(cfg.Proxy.TLS.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go func() {
		if err := s.ListenAndServe(); err != nil {
			fmt.Fprintln(os.Stderr, "http proxy:", err)
		}
	}()
	fmt.Printf("HTTPS proxy on %s\n", addr)
	return s.ServeTLS(ln, tlsCfg)
}

func checkConfig(cfg config.Config) (issues []validate.Issue) {
	checker := validate.NewChecker()
	checker.Nameserver = cfg.DNS.Listen
	checker.ExpectedPort = cfg.DNS.Port
	issues = validate.CheckConfig(cfg)
	if portIssues := checker.CheckPort(cfg.DNS.Port); len(portIssues) > 0 && !ourDNSUp(cfg) {
		issues = append(issues, portIssues...)
	}
	for _, z := range cfg.Zones {
		issues = append(issues, checker.CheckZoneResolver(z.TLD)...)
	}
	for _, o := range cfg.Overrides {
		if time.Now().Before(o.ExpiresAt) {
			domain := strings.ToLower(strings.TrimSuffix(o.Name, "."))
			issues = append(issues, checker.CheckZoneResolver(domain)...)
		}
	}
	return issues
}

// chownToUser hands a root-written file back to the invoking user so the
// unprivileged daemon can keep writing it.
func chownToUser(path string) {
	uidStr, gidStr := os.Getenv("SUDO_UID"), os.Getenv("SUDO_GID")
	if uidStr == "" || gidStr == "" {
		return
	}
	uid, err1 := strconv.Atoi(uidStr)
	gid, err2 := strconv.Atoi(gidStr)
	if err1 != nil || err2 != nil {
		return
	}
	_ = os.Chown(path, uid, gid)
	_ = os.Chown(filepath.Dir(path), uid, gid)
}

func removeLegacy() {
	_ = exec.Command("launchctl", "bootout", "system/"+launcher.LegacyProxyLabel).Run()
	_ = os.Remove(filepath.Join("/Library/LaunchDaemons", launcher.LegacyProxyLabel+".plist"))
	uid := os.Getenv("SUDO_UID")
	if uid == "" {
		uid = fmt.Sprintf("%d", os.Getuid())
	}
	_ = exec.Command("launchctl", "asuser", uid, "launchctl", "bootout", "gui/"+uid+"/"+launcher.LegacyLabel).Run()
	_ = os.Remove(filepath.Join(userHome(), "Library", "LaunchAgents", launcher.LegacyLabel+".plist"))
}

func install(keepAgent bool) int {
	path := configPath()
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	blocked := false
	for _, i := range checkConfig(cfg) {
		label := "warn"
		if i.Severity == validate.SeverityBlock {
			label = "block"
			blocked = true
		}
		fmt.Printf("[%s] %s: %s\n", label, i.Field, i.Message)
	}
	if blocked {
		fmt.Fprintln(os.Stderr, "aborting: fix the blocking issues above, then re-run install")
		return 1
	}

	if os.Geteuid() != 0 {
		fmt.Fprintf(os.Stderr, "resolver files need root. Re-run:\n  sudo %s install\n", os.Args[0])
		return 2
	}

	removeLegacy()
	bin, err := installBinary()
	if err != nil {
		fmt.Fprintln(os.Stderr, "install binary:", err)
		return 1
	}
	if err := certs.Ensure(certsDir(), certNames(cfg)); err != nil {
		fmt.Fprintln(os.Stderr, "certificates:", err)
		return 1
	}
	if out, err := exec.Command("security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", certs.CAPath(certsDir())).CombinedOutput(); err != nil {
		fmt.Printf("could not trust the CA automatically: %v %s\n  add it manually:\n  sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain %s\n", err, strings.TrimSpace(string(out)), certs.CAPath(certsDir()))
	} else {
		fmt.Println("CA trusted in the system keychain")
	}
	m := resolver.NewMacOS()
	m.Port = cfg.DNS.Port
	m.Nameserver = cfg.DNS.Listen
	for _, z := range cfg.Zones {
		if err := m.InstallZone(z.TLD); err != nil {
			fmt.Fprintln(os.Stderr, "install zone:", err)
			return 1
		}
	}
	active := map[string]bool{}
	for _, o := range cfg.Overrides {
		domain := strings.ToLower(strings.TrimSuffix(o.Name, "."))
		if time.Now().Before(o.ExpiresAt) {
			if err := m.InstallOverride(domain); err != nil {
				fmt.Fprintln(os.Stderr, "install override:", err)
				return 1
			}
			active[domain] = true
		} else {
			_ = m.RemoveOverride(domain)
		}
	}
	for _, d := range cfg.AppliedOverrides {
		if !active[d] {
			_ = m.RemoveOverride(d)
		}
	}
	cfg.AppliedOverrides = cfg.AppliedOverrides[:0]
	for d := range active {
		cfg.AppliedOverrides = append(cfg.AppliedOverrides, d)
	}
	if err := config.Save(path, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "save config:", err)
		return 1
	}
	chownToUser(path)
	zoneNames := make([]string, 0, len(cfg.Zones))
	for _, z := range cfg.Zones {
		zoneNames = append(zoneNames, z.TLD)
	}
	if err := m.RemoveStaleZones(zoneNames); err != nil {
		fmt.Fprintln(os.Stderr, "remove stale zones:", err)
	}
	entries := hostEntries(cfg)
	if err := m.SyncHosts(entries, cfg.SingleWordNames.Enabled); err != nil {
		fmt.Fprintln(os.Stderr, "sync hosts:", err)
		return 1
	}
	if err := m.FlushCache(); err != nil {
		fmt.Fprintln(os.Stderr, "flush cache:", err)
		return 1
	}
	if p, err := writeProxyDaemon(bin, cfg.Proxy.TLS.Enabled); err == nil {
		if err := reloadDaemon(launcher.ProxyLabel, p); err != nil {
			fmt.Printf("could not bootstrap proxy daemon: %v\n", err)
			if st := daemonState(launcher.ProxyLabel); st != "" {
				fmt.Printf("daemon state:\n%s\n", st)
			}
		} else {
			fmt.Printf("proxy daemon loaded: %s\n", p)
		}
	}
	if p, err := writePlist(bin); err == nil {
		chownToUser(p)
		uid := os.Getenv("SUDO_UID")
		if uid == "" {
			uid = fmt.Sprintf("%d", os.Getuid())
		}
		running := exec.Command("launchctl", "asuser", uid, "launchctl", "print", "gui/"+uid+"/"+launcher.Label).Run() == nil
		if keepAgent && running {
			fmt.Printf("kept running LaunchAgent %s (no restart requested)\n", p)
		} else {
			_ = exec.Command("launchctl", "asuser", uid, "launchctl", "bootout", "gui/"+uid+"/"+launcher.Label).Run()
			time.Sleep(400 * time.Millisecond)
			if out, err := exec.Command("launchctl", "asuser", uid, "launchctl", "bootstrap", "gui/"+uid, p).CombinedOutput(); err != nil {
				fmt.Printf("could not bootstrap user agent: %v\n  %s\n", err, strings.TrimSpace(string(out)))
			} else {
				fmt.Printf("user agent loaded: %s\n", p)
			}
		}
	}
	if err := waitReady(cfg, 8*time.Second); err != nil {
		fmt.Fprintln(os.Stderr, "install failed:", err)
		if tail := proxyLogTail(); tail != "" {
			fmt.Fprintln(os.Stderr, "proxy log tail:\n"+tail)
		}
		return 1
	}
	fmt.Println("installed resolver zones; all services ready")
	return 0
}

func hostEntries(cfg config.Config) []resolver.HostEntry {
	var out []resolver.HostEntry
	for _, r := range cfg.Records {
		if filepath.Base(r.Name) == r.Name && !containsDot(r.Name) {
			out = append(out, resolver.HostEntry{Name: r.Name, Target: r.Target})
		}
	}
	return out
}

func userHome() string {
	if su := os.Getenv("SUDO_USER"); su != "" {
		if u, err := user.Lookup(su); err == nil {
			return u.HomeDir
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

// copyExecutable replaces dst via a temp file + rename. Overwriting a signed
// binary in place invalidates its code-signing cache and the kernel then kills
// it with SIGKILL (OS_REASON_CODESIGNING) on the next exec; a rename gives the
// path a fresh vnode with a valid signature.
func copyExecutable(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// reloadDaemon (re)loads a system LaunchDaemon, retrying around the transient
// "Bootstrap failed: 5: Input/output error" that launchd returns while a
// previous instance is still being torn down.
func reloadDaemon(label, plist string) error {
	_ = exec.Command("launchctl", "bootout", "system/"+label).Run()
	time.Sleep(600 * time.Millisecond)

	// If a previous boot-out left the job registered, bootstrap returns EIO (5);
	// restart it in place instead.
	if err := exec.Command("launchctl", "print", "system/"+label).Run(); err == nil {
		if _, kerr := exec.Command("launchctl", "kickstart", "-k", "system/"+label).CombinedOutput(); kerr == nil {
			return nil
		}
	}

	_ = exec.Command("launchctl", "enable", "system/"+label).Run()
	var lastOut []byte
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		out, err := exec.Command("launchctl", "bootstrap", "system", plist).CombinedOutput()
		if err == nil {
			return nil
		}
		lastOut, lastErr = out, err
		time.Sleep(700 * time.Millisecond)
	}
	if _, err := exec.Command("launchctl", "load", "-w", plist).CombinedOutput(); err == nil {
		return nil
	}
	return fmt.Errorf("%v: %s", lastErr, strings.TrimSpace(string(lastOut)))
}

func daemonState(label string) string {
	out, err := exec.Command("launchctl", "print", "system/"+label).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out))
	}
	lines := strings.Split(string(out), "\n")
	var keep []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "state =") || strings.HasPrefix(t, "pid =") || strings.HasPrefix(t, "runs =") || strings.HasPrefix(t, "last exit") || strings.HasPrefix(t, "path =") {
			keep = append(keep, t)
		}
		if len(keep) >= 6 {
			break
		}
	}
	return strings.Join(keep, "\n")
}

func installBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	const dst = "/usr/local/bin/localdns"
	if exe == dst {
		return dst, nil
	}
	return dst, copyExecutable(exe, dst)
}

func writePlist(bin string) (string, error) {
	dir := filepath.Join(userHome(), "Library", "LaunchAgents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, launcher.Label+".plist")
	return p, os.WriteFile(p, launcher.Plist(bin, 8080), 0o644)
}

func writeProxyDaemon(bin string, tls bool) (string, error) {
	p := filepath.Join("/Library/LaunchDaemons", launcher.ProxyLabel+".plist")
	return p, os.WriteFile(p, launcher.ProxyPlist(bin, configPath(), tls), 0o644)
}

func uninstall() int {
	cfg, err := config.Load(configPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if os.Geteuid() != 0 {
		fmt.Fprintf(os.Stderr, "resolver files need root. Re-run:\n  sudo %s uninstall\n", os.Args[0])
		return 2
	}
	m := resolver.NewMacOS()
	for _, z := range cfg.Zones {
		if err := m.RemoveZone(z.TLD); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	_ = m.SyncHosts(nil, false)
	_ = m.FlushCache()
	_ = exec.Command("launchctl", "bootout", "system/"+launcher.ProxyLabel).Run()
	_ = os.Remove(filepath.Join("/Library/LaunchDaemons", launcher.ProxyLabel+".plist"))
	uid := os.Getenv("SUDO_UID")
	if uid == "" {
		uid = fmt.Sprintf("%d", os.Getuid())
	}
	_ = exec.Command("launchctl", "asuser", uid, "launchctl", "bootout", "gui/"+uid+"/"+launcher.Label).Run()
	_ = os.Remove(filepath.Join(userHome(), "Library", "LaunchAgents", launcher.Label+".plist"))
	removeLegacy()
	fmt.Println("removed resolver zones")
	return 0
}

func doctorCmd() bool {
	cfg, err := config.Load(configPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return false
	}
	results := doctor.Run(cfg, doctor.DefaultDeps())
	for _, r := range results {
		mark := "OK  "
		if !r.OK {
			mark = "FAIL"
		}
		fmt.Printf("[%s] %s", mark, r.Name)
		if r.Detail != "" {
			fmt.Printf(" - %s", r.Detail)
		}
		fmt.Println()
	}
	return doctor.AllOK(results)
}

func httpOK(url string) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func dialOK(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func waitReady(cfg config.Config, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		dnsOK := ourDNSUp(cfg)
		webOK := httpOK(fmt.Sprintf("http://%s:%d/api/status", cfg.WebUI.Listen, cfg.WebUI.Port))
		proxyOK := dialOK("127.0.0.1:80")
		tlsOK := true
		if cfg.Proxy.TLS.Enabled {
			tlsOK = dialOK(net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Proxy.TLS.Port)))
		}
		if dnsOK && webOK && proxyOK && tlsOK {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("not ready after %s: dns=%v webui=%v proxy80=%v tls=%v", timeout, dnsOK, webOK, proxyOK, tlsOK)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func proxyLogTail() string {
	b, err := os.ReadFile("/tmp/localdns-proxy.err")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	return strings.Join(lines, "\n")
}

func status() {
	cfg, err := config.Load(configPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("config: %s\n", configPath())
	fmt.Printf("dns: %s:%d\n", cfg.DNS.Listen, cfg.DNS.Port)
	fmt.Printf("webui: %s:%d (%s)\n", cfg.WebUI.Listen, cfg.WebUI.Port, cfg.WebUI.Name)
	fmt.Printf("zones: %v\n", cfg.Zones)
	fmt.Printf("single-word names: %v\n", cfg.SingleWordNames.Enabled)
}

func containsDot(s string) bool {
	for _, r := range s {
		if r == '.' {
			return true
		}
	}
	return false
}
