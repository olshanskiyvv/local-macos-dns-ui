# Iteration 3 — Port Mapping: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Route `name.internal` → `127.0.0.1:<backend-port>` through an HTTP reverse proxy so local services are reachable by name with no port in the URL.

**Architecture:** Each record may carry a `port`. A Go `httputil` reverse proxy matches the request `Host` against records with a port and forwards to `127.0.0.1:<port>`. It runs unprivileged on `proxy.port` (default 8080) for dev, and as a separate root LaunchDaemon on port 80 (installed by `sudo localdns install`) for the real thing.

**Tech Stack:** Go 1.22, `net/http/httputil`, `embed`. Tests: `httptest`.

**Spec:** `docs/superpowers/specs/2026-11-29-local-dns-ui-design.md`

## Global Constraints

- `CGO_ENABLED=0`; Go 1.22.
- Proxy listens on `proxy.listen:proxy.port` (default `127.0.0.1:8080`); the root daemon uses `:80`.
- Only records with `port > 0` are proxied; DNS still answers `127.0.0.1` for every zone name.
- Unknown `Host` → `404`, not a crash.
- Never proxy to non-loopback targets in v3 (SSRF guard).

## Review Focus

- **Unknown Host** must 404, not hang or panic.
- **Backend down** must return `502`, not kill the proxy.
- **Host with port** (`myapp.internal:8080`) must still match the record.
- **Case/IDN**: `Host` comparison is case-insensitive; trailing dot tolerated.
- **Non-loopback target** must be rejected.

---

## Task 1: Record port + proxy config

**Files:** `internal/config/config.go`, `internal/config/config_test.go`

**Interfaces:**
- `config.Record` gains `Port int` (`json:"port,omitempty"`).
- New `config.ProxyConfig{ Listen string; Port int }` and `Config.Proxy ProxyConfig`.
- `Default()` → `Proxy{Listen:"127.0.0.1", Port:8080}`.

- [ ] **Step 1: failing test** `TestDefaultProxyPort8080` and round-trip of `Record.Port`.
- [ ] **Step 2: run** `go test ./internal/config` → FAIL.
- [ ] **Step 3: implement.**
- [ ] **Step 4: run** → PASS. **Step 5: commit.**

---

## Task 2: Reverse proxy routing

**Files:** Create `internal/proxy/proxy.go`, `internal/proxy/proxy_test.go`.

**Interfaces:**
- `func New(cfg config.Config) *Server`
- `func (s *Server) Handler() http.Handler`
- `func (s *Server) ListenAndServe() error`

- [ ] **Step 1: failing tests** — start two `httptest` backends; config with `myapp.internal:3000`, `api.internal:4000`; assert `Host: myapp.internal` → backend A body, `api.internal` → backend B, `unknown.internal` → 404, `Host: myapp.internal:8080` → backend A, backend down → 502.
- [ ] **Step 2: run** → FAIL.
- [ ] **Step 3: implement** `Host`→record lookup (strip port, lowercase, trim dot), `httputil.NewSingleHostReverseProxy(url)`, `ErrorHandler` → 502, unknown → 404; reject non-loopback targets.
- [ ] **Step 4: run** → PASS.
- [ ] **Step 5: commit** `feat(proxy): host-based reverse proxy to record ports`.

---

## Task 3: `proxy` subcommand + serve wiring

**Files:** `cmd/localdns/main.go`

- [ ] **Step 1:** add `proxy` subcommand (loads config, runs `proxy.New(cfg).ListenAndServe()`); `serve` also starts the proxy on `cfg.Proxy.Port` (unprivileged dev).
- [ ] **Step 2:** build + smoke: `curl -H 'Host: myapp.internal' http://127.0.0.1:8080/` → backend.
- [ ] **Step 3: commit.**

---

## Task 4: Root proxy LaunchDaemon

**Files:** `internal/launcher/plist.go`, `cmd/localdns/main.go`, `docs/RUNNING.md`

**Interfaces:**
- `func ProxyPlist(binPath string) []byte` — runs `localdns proxy`, `RunAtLoad`, `KeepAlive`.
- `install` (as root) writes `/Library/LaunchDaemons/com.olshanskiyvv.localdns.proxy.plist` and `launchctl bootstrap system`.

- [ ] **Step 1: failing test** `TestProxyPlistHasLabel` (label `com.olshanskiyvv.localdns.proxy`, args contain `proxy`).
- [ ] **Step 2: run** → FAIL. **Step 3: implement.** **Step 4: run** → PASS.
- [ ] **Step 5:** document the 80-binding flow and that it is applied by `sudo localdns install`.
- [ ] **Step 6: commit.**

---

## Task 5: UI port field + merge

**Files:** `internal/webui/static/index.html`, `static/app.js`, `docs/RUNNING.md`

- [ ] **Step 1:** add a `port` input to the record form; show `name → 127.0.0.1:port` in the table.
- [ ] **Step 2:** `go test ./...` + live smoke (proxy 8080 → backend).
- [ ] **Step 3:** commit; merge to `main` with `--no-ff`; push.
