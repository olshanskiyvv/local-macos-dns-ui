# Local DNS Manager — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a macOS-first, cross-platform local DNS manager: a Go daemon that resolves custom zones (`*.internal` etc.) to an IP via a split-DNS resolver file, plus a web UI to manage zones, records, and TTL-capped global overrides with conflict validation.

**Architecture:** A single Go binary (`localdns`) runs three cooperating pieces: an unprivileged DNS server (`miekg/dns`) on `127.0.0.1:5300`, an HTTP/WebUI server, and a one-shot installer that (with a single `sudo`) writes `/etc/resolver/<zone>` files and flushes the resolver cache. Everything else — config, validation, record/override management — runs as the normal user. Config is a single JSON file.

**Tech Stack:** Go 1.22, `github.com/miekg/dns`, `net/http`, `encoding/json`, `embed` for the UI, `launchd` for process supervision. Tests: standard `go test` + `miekg/dns` client for DNS assertions.

**Spec:** `docs/superpowers/specs/2026-11-29-local-dns-ui-design.md`

## Global Constraints

- Go module path: `github.com/olshanskiyvv/local-macos-dns-ui`.
- DNS server listens on `127.0.0.1:5300` by default; **never** `5353` (occupied by `mDNSResponder`).
- Default TLD `.internal`; multiple zones supported; new records default to `default_tld`.
- Catch-all is fixed `127.0.0.1` for every installed zone; per-record `target` may override to any IPv4.
- Overrides of global domains must carry `expires_at` ≤ 24h and stop being served at expiry (`state = expired`).
- Privileged ops (write `/etc/resolver/*`, `/etc/hosts`, flush cache) are isolated behind an injectable interface; the daemon itself never needs root.
- All user-facing strings go through a tiny i18n lookup with English as the default locale.
- Config path: macOS `~/Library/Application Support/localdns/config.json` (via `os.UserConfigDir`).
- Every user-visible validation error must name the concrete setting to override (e.g. “port of the DNS server”).

## Review Focus

- **Port 5300 already bound** by another process: install must fail with a message naming the DNS port setting, not start and silently fail later.
- **Zone TLD whose `/etc/resolver/<tld>` already exists** (another tool/VPN): must block and surface the existing nameserver, not overwrite it.
- **Global domain that resolves externally**: must warn and require the risk checkbox + TTL, never silently shadow.
- **Expired override**: DNS must stop answering the local target at `expires_at` and let the name resolve externally again.
- **Single-word name colliding with `/etc/hosts` / Bonjour**: must block (when the option is on) and name the conflicting entry.

---

## Task 1: Project scaffolding + config store

**Files:**
- Create: `go.mod`
- Create: `internal/config/config.go`
- Create: `internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `type Zone struct { TLD string \`json:"tld"\` }`
  - `type Record struct { ID, Name, Target string }`
  - `type Override struct { ID, Name, Target string; ExpiresAt time.Time; State string }`
  - `type Config struct { Version int; DefaultTLD string; Zones []Zone; SingleWordNames struct{ Enabled bool }; DNS struct{ Listen string; Port int }; WebUI struct{ Name, Listen string; Port int }; Records []Record; Overrides []Override }`
  - `func Default() Config`
  - `func Load(path string) (Config, error)`
  - `func Save(path string, c Config) error`
  - `func DefaultPath() (string, error)`

- [ ] **Step 1: Write the failing test** in `internal/config/config_test.go`

```go
func TestDefaultHasInternalZoneAndPort5300(t *testing.T) {
	c := Default()
	if c.DefaultTLD != "internal" { t.Fatalf("DefaultTLD=%q", c.DefaultTLD) }
	if len(c.Zones) != 1 || c.Zones[0].TLD != "internal" { t.Fatalf("zones=%v", c.Zones) }
	if c.DNS.Port != 5300 || c.DNS.Listen != "127.0.0.1" { t.Fatalf("dns=%v", c.DNS) }
}
func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	c := Default()
	c.Records = []Record{{ID: "1", Name: "myapp.internal", Target: "127.0.0.1"}}
	if err := Save(p, c); err != nil { t.Fatal(err) }
	got, err := Load(p); if err != nil { t.Fatal(err) }
	if len(got.Records) != 1 || got.Records[0].Name != "myapp.internal" { t.Fatalf("records=%v", got.Records) }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/config -v`
Expected: FAIL (package/identifiers missing).

- [ ] **Step 3: Implement `internal/config/config.go`**

`Default()` returns version 1, `DefaultTLD: "internal"`, `Zones: [{TLD:"internal"}]`, `DNS{Listen:"127.0.0.1",Port:5300}`, `WebUI{Name:"local-dns-ui",Listen:"127.0.0.1",Port:8080}`, empty slices. `Load` reads JSON and applies `Default()` for zero fields; `Save` writes JSON with `os.MkdirAll` of the parent and `0644`. `DefaultPath` uses `os.UserConfigDir()` + `localdns/config.json`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/config -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add go.mod internal/config
git commit -m "feat(config): JSON config store with defaults"
```

---

## Task 2: Validation — reserved TLDs and zone checks

**Files:**
- Create: `internal/validate/validate.go`
- Create: `internal/validate/validate_test.go`

**Interfaces:**
- Consumes: `config.Zone`, `config.Config`.
- Produces:
  - `type Severity int` with `SeverityBlock`, `SeverityWarn`
  - `type Issue struct { Field, Message string; Severity Severity }`
  - `func ReservedTLD(tld string) bool`
  - `func CheckZone(tld string) []Issue` — blocks reserved/special TLDs and real gTLDs.
  - `func CheckConfig(cfg config.Config) []Issue` — runs zone checks for every zone and port check for `DNS.Port`.

- [ ] **Step 1: Write the failing test** in `internal/validate/validate_test.go`

```go
func TestReservedTLD(t *testing.T) {
	for _, bad := range []string{"local", "localhost", "localdomain"} {
		if !ReservedTLD(bad) { t.Errorf("%q should be reserved", bad) }
	}
	if ReservedTLD("internal") { t.Error("internal must be allowed") }
}
func TestCheckZoneBlocksReserved(t *testing.T) {
	issues := CheckZone("local")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock { t.Fatalf("issues=%v", issues) }
	if !strings.Contains(issues[0].Message, "zone") { t.Fatalf("message=%q", issues[0].Message) }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/validate -v`
Expected: FAIL.

- [ ] **Step 3: Implement `internal/validate/validate.go`**

`ReservedTLD` checks a case-insensitive set: `local`, `localhost`, `localdomain`, `invalid`, `test` is *allowed* (returns false), plus a small gTLD deny-list (`dev`, `app`, `com`, `org`, `net`). `CheckZone` returns a block `Issue{Field:"zone", Message: "... change the zone setting"}` for reserved, and a warn for a real gTLD. `CheckConfig` iterates `cfg.Zones` and calls `CheckZone`, plus a placeholder-free port check that delegates to `PortFree` (added in Task 3).

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/validate -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/validate
git commit -m "feat(validate): reserved-TLD and zone checks"
```

---

## Task 3: Validation — port, hosts, external and single-word collisions

**Files:**
- Modify: `internal/validate/validate.go`
- Modify: `internal/validate/validate_test.go`

**Interfaces:**
- Produces:
  - `type Checker struct { HostsPath, ResolverDir string; LookupHost func(string)([]string,error); PortFree func(int) bool }`
  - `func NewChecker() *Checker`
  - `func (c *Checker) CheckPort(port int) []Issue`
  - `func (c *Checker) CheckNameInHosts(name string) []Issue`
  - `func (c *Checker) CheckZoneResolver(tld string) []Issue` — blocks when another tool owns `/etc/resolver/<tld>`.
  - `func (c *Checker) CheckExternal(name string) []Issue` — warn block-style advisory.
  - `func (c *Checker) CheckSingleWord(name string) []Issue`

- [ ] **Step 1: Write the failing tests**

```go
func TestCheckPortReportsOccupied(t *testing.T) {
	c := &Checker{PortFree: func(int) bool { return false }}
	issues := c.CheckPort(5300)
	if len(issues) == 0 || !strings.Contains(issues[0].Message, "port of the DNS server") { t.Fatalf("%v", issues) }
}
func TestCheckNameInHosts(t *testing.T) {
	c := &Checker{HostsPath: writeTempHosts(t, "127.0.0.1 myapp\n")}
	issues := c.CheckNameInHosts("myapp")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock { t.Fatalf("%v", issues) }
}
func TestCheckSingleWordCollision(t *testing.T) {
	c := &Checker{HostsPath: writeTempHosts(t, "127.0.0.1 local-dns-ui\n")}
	if got := c.CheckSingleWord("local-dns-ui"); len(got) == 0 { t.Fatal("expected collision") }
}
func TestCheckZoneResolverCollision(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "internal"), []byte("nameserver 10.0.0.1\n"), 0644)
	c := &Checker{ResolverDir: dir}
	issues := c.CheckZoneResolver("internal")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock { t.Fatalf("%v", issues) }
	if !strings.Contains(issues[0].Message, "10.0.0.1") { t.Fatalf("owner not shown: %q", issues[0].Message) }
}
func TestOverrideTTLOver24hRejected(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1",
		ExpiresAt: time.Now().Add(25 * time.Hour), State: "active"}}
	if got := CheckConfig(cfg); len(got) == 0 { t.Fatal("expected TTL block") }
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/validate -v`
Expected: FAIL.

- [ ] **Step 3: Implement** the `Checker` methods. `NewChecker` defaults `HostsPath=/etc/hosts`, `ResolverDir=/etc/resolver`, `LookupHost=net.LookupHost`, `PortFree` = bind `127.0.0.1:port` and close. `CheckNameInHosts` parses lines and matches the second field. `CheckZoneResolver` reads `<ResolverDir>/<tld>` and blocks if it exists, reporting its `nameserver` value. `CheckExternal` warns when `LookupHost` returns a non-loopback address. `CheckSingleWord` reuses `CheckNameInHosts` and additionally flags a bare label containing a dot as invalid single-word input. `CheckConfig` also blocks any override whose `ExpiresAt` is more than 24h from now.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/validate -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/validate
git commit -m "feat(validate): port, hosts, external and single-word checks"
```

---

## Task 4: DNS server — zone catch-all

**Files:**
- Create: `internal/dnsserver/server.go`
- Create: `internal/dnsserver/server_test.go`

**Interfaces:**
- Consumes: `config.Config`.
- Produces:
  - `type Server struct { ... }`
  - `func New(cfg config.Config, listen string) (*Server, error)`
  - `func (s *Server) ListenAndServe() error`
  - `func (s *Server) Shutdown(ctx context.Context) error`
  - `func (s *Server) Handler() dns.Handler` — exported for tests.

- [ ] **Step 1: Write the failing test** (query the handler directly, no socket)

```go
func TestZoneCatchAllReturnsLoopback(t *testing.T) {
	cfg := config.Default() // zone internal
	s, err := dnsserver.New(cfg, "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	req := new(dns.Msg); req.SetQuestion("anything.internal.", dns.TypeA)
	w := &captureWriter{}
	s.Handler().ServeDNS(w, req)
	if w.msg == nil || len(w.msg.Answer) != 1 { t.Fatalf("answers=%v", w.msg) }
	a, ok := w.msg.Answer[0].(*dns.A); if !ok || a.A.String() != "127.0.0.1" { t.Fatalf("A=%v", w.msg.Answer[0]) }
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/dnsserver -v`
Expected: FAIL.

- [ ] **Step 3: Implement** the handler: for any `A` query whose name ends in `.<zone>.` for an installed zone, reply with `127.0.0.1` and TTL 60; set `Authoritative`; return NXDOMAIN for names outside every zone. `New` stores the config and address; `ListenAndServe` uses `dns.Server{Addr,Net:"udp"}` (and a TCP variant in Task 10 if needed).

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/dnsserver -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/dnsserver
git commit -m "feat(dnsserver): zone catch-all answers 127.0.0.1"
```

---

## Task 5: DNS server — records and expiring overrides

**Files:**
- Modify: `internal/dnsserver/server.go`
- Modify: `internal/dnsserver/server_test.go`

**Interfaces:**
- Consumes: `config.Record`, `config.Override`.
- Produces: extended handler behavior (no new exported type).

- [ ] **Step 1: Write the failing tests**

```go
func TestRecordOverridesCatchAll(t *testing.T) { /* record myapp.internal -> 192.168.1.50 must win */ }
func TestExpiredOverrideIsNotServed(t *testing.T) {
	cfg := config.Default()
	cfg.Overrides = []config.Override{{Name: "example.com", Target: "127.0.0.1",
		ExpiresAt: time.Now().Add(-time.Minute), State: "active"}}
	// handler must NOT answer example.com; NXDOMAIN / no local answer
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/dnsserver -v`
Expected: FAIL.

- [ ] **Step 3: Implement** record lookup (exact FQDN match) before the zone catch-all, and override lookup for external names **only while `time.Now().Before(ExpiresAt)`**; otherwise treat as absent so the name falls through to NXDOMAIN (the system then resolves it externally).

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/dnsserver -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/dnsserver
git commit -m "feat(dnsserver): per-record targets and expiring overrides"
```

---

## Task 6: Resolver layer (macOS) with injectable system ops

**Files:**
- Create: `internal/resolver/resolver.go`
- Create: `internal/resolver/resolver_test.go`

**Interfaces:**
- Produces:
  - `type Manager interface { InstallZone(tld string) error; RemoveZone(tld string) error; SyncHosts(names []string, enabled bool) error; FlushCache() error }`
  - `type MacOS struct { ResolverDir, HostsPath string; Run func(name string, args ...string) error }`
  - `func NewMacOS() *MacOS`

- [ ] **Step 1: Write the failing test**

```go
func TestInstallZoneWritesResolverFile(t *testing.T) {
	dir := t.TempDir()
	m := &MacOS{ResolverDir: dir, HostsPath: filepath.Join(dir, "hosts"), Run: func(string, ...string) error { return nil }}
	if err := m.InstallZone("internal"); err != nil { t.Fatal(err) }
	b, _ := os.ReadFile(filepath.Join(dir, "internal"))
	if !strings.Contains(string(b), "nameserver 127.0.0.1") || !strings.Contains(string(b), "port 5300") { t.Fatalf("file=%q", b) }
}
func TestSyncHostsOnlyTouchesMarkedLines(t *testing.T) { /* preserve user lines, replace "# localdns" block */ }
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/resolver -v`
Expected: FAIL.

- [ ] **Step 3: Implement** `MacOS`: `InstallZone` writes `<resolverDir>/<tld>` with `nameserver 127.0.0.1` + `port 5300`; `RemoveZone` deletes it; `SyncHosts` rewrites only lines between `# BEGIN localdns` / `# END localdns` markers; `FlushCache` calls `Run("killall","-HUP","mDNSResponder")`. `NewMacOS` defaults to `/etc/resolver`, `/etc/hosts`, `exec.Command`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/resolver -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/resolver
git commit -m "feat(resolver): macOS resolver + hosts management behind injectable ops"
```

---

## Task 7: WebUI HTTP API

**Files:**
- Create: `internal/webui/api.go`
- Create: `internal/webui/api_test.go`

**Interfaces:**
- Consumes: `config`, `validate`.
- Produces: `func NewServer(cfgPath string) *Server` with `http.Handler`, routes:
  - `GET /api/config`, `PUT /api/config`
  - `GET/POST /api/records`, `PUT/DELETE /api/records/{id}`
  - `POST /api/validate` → `[]validate.Issue`
  - `GET /api/status`

- [ ] **Step 1: Write the failing tests** (httptest): `TestGetConfigReturnsJSON`, `TestAddRecordPersists`, `TestValidateEndpointReturnsBlockForReservedZone`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/webui -v`
Expected: FAIL.

- [ ] **Step 3: Implement** the handlers with `encoding/json`; `PUT /api/config` runs `validate.CheckConfig` and returns `422` with issues on any `SeverityBlock`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/webui -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/webui
git commit -m "feat(webui): config/records/validate JSON API"
```

---

## Task 8: WebUI frontend + i18n

**Files:**
- Create: `internal/webui/i18n.go`, `internal/webui/static/index.html`, `internal/webui/static/app.js`
- Create: `internal/webui/i18n_test.go`

**Interfaces:**
- Produces: `func T(locale, key string) string`; embedded static FS served at `/`.

- [ ] **Step 1: Write the failing test**

```go
func TestI18nDefaultsToEnglish(t *testing.T) {
	if got := T("", "nav.records"); got != "Records" { t.Fatalf("got %q", got) }
}
```

- [ ] **Step 2: Run to verify failure** — `go test ./internal/webui -v` → FAIL.

- [ ] **Step 3: Implement** a tiny map-based translator (English default, Russian keys stubbed), and a minimal single-page UI: status, LAN IP panel, records table (add/edit/delete), zones, settings, overrides list with “extend”.

- [ ] **Step 4: Run to verify pass** — PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/webui
git commit -m "feat(webui): embedded UI and i18n scaffold"
```

---

## Task 9: Launcher + install/uninstall CLI

**Files:**
- Create: `internal/launcher/plist.go`, `internal/launcher/plist_test.go`
- Create: `cmd/localdns/main.go`

**Interfaces:**
- Produces: `func Plist(binPath string, webPort int) []byte`; CLI subcommands `serve`, `install`, `uninstall`, `status`.

- [ ] **Step 1: Write the failing test**

```go
func TestPlistHasLabelAndProgram(t *testing.T) {
	p := string(Plist("/usr/local/bin/localdns", 8080))
	if !strings.Contains(p, "com.olshanskiyvv.localdns") || !strings.Contains(p, "/usr/local/bin/localdns") { t.Fatalf("%s", p) }
}
```

- [ ] **Step 2: Run to verify failure** — `go test ./internal/launcher -v` → FAIL.

- [ ] **Step 3: Implement** the plist template and the CLI. `install` prints the exact `sudo` commands (writes resolver files, installs plist, `launchctl bootstrap`); it must **first** run `validate` and abort on blocks. `serve` runs DNS + WebUI.

- [ ] **Step 4: Run to verify pass** — PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/launcher cmd
git commit -m "feat(cli): serve/install/uninstall and LaunchAgent plist"
```

---

## Task 10: End-to-end smoke and docs

**Files:**
- Create: `Makefile`
- Create: `docs/RUNNING.md`
- Modify: `README.md` (short “How to run” section)

- [ ] **Step 1:** `make build` produces `bin/localdns`; `make test` runs `go test ./...`.
- [ ] **Step 2:** Document the manual verification: `localdns serve` → `dig @127.0.0.1 -p 5300 anything.internal` → `127.0.0.1`; then one-time `sudo` install and `dscacheutil -q host -a name foo.internal`.
- [ ] **Step 3:** Commit.
