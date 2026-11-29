// Command localdns runs the local DNS manager and its installer.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
	"github.com/olshanskiyvv/local-macos-dns-ui/internal/dnsserver"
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
	case "serve":
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "serve:", err)
			os.Exit(1)
		}
	case "install":
		os.Exit(install())
	case "uninstall":
		os.Exit(uninstall())
	case "status":
		status()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: localdns <serve|install|uninstall|status>")
}

func configPath() string {
	if p := os.Getenv("LOCALDNS_CONFIG"); p != "" {
		return p
	}
	p, err := config.DefaultPath()
	if err != nil {
		return "config.json"
	}
	return p
}

func serve() error {
	path := configPath()
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	dnsSrv, err := dnsserver.New(cfg, "")
	if err != nil {
		return err
	}
	go func() {
		if err := dnsSrv.ListenAndServe(); err != nil {
			fmt.Fprintln(os.Stderr, "dns:", err)
		}
	}()

	web := webui.NewServer(path)
	addr := fmt.Sprintf("%s:%d", cfg.WebUI.Listen, cfg.WebUI.Port)
	httpSrv := &http.Server{Addr: addr, Handler: web.Handler()}
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "webui:", err)
		}
	}()

	fmt.Printf("DNS on %s:%d, WebUI on http://%s\n", cfg.DNS.Listen, cfg.DNS.Port, addr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	return dnsSrv.Shutdown(ctx)
}

func install() int {
	path := configPath()
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	checker := validate.NewChecker()
	issues := validate.CheckConfig(cfg)
	issues = append(issues, checker.CheckPort(cfg.DNS.Port)...)
	for _, z := range cfg.Zones {
		issues = append(issues, checker.CheckZoneResolver(z.TLD)...)
	}
	blocked := false
	for _, i := range issues {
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
	m := resolver.NewMacOS()
	for _, z := range cfg.Zones {
		if err := m.InstallZone(z.TLD); err != nil {
			fmt.Fprintln(os.Stderr, "install zone:", err)
			return 1
		}
	}
	if cfg.SingleWordNames.Enabled {
		var names []string
		for _, r := range cfg.Records {
			if !containsDot(r.Name) {
				names = append(names, r.Name)
			}
		}
		if err := m.SyncHosts(names, true); err != nil {
			fmt.Fprintln(os.Stderr, "sync hosts:", err)
			return 1
		}
	}
	if err := m.FlushCache(); err != nil {
		fmt.Fprintln(os.Stderr, "flush cache:", err)
		return 1
	}
	fmt.Println("installed resolver zones; start with: localdns serve")
	return 0
}

func uninstall() int {
	path := configPath()
	cfg, err := config.Load(path)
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
	fmt.Println("removed resolver zones")
	return 0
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
