# Iteration 4 — HTTPS/443 with a local CA: Implementation Plan

**Goal:** Serve `https://<name>.<zone>` through the reverse proxy with a locally-trusted CA, so local services get clean HTTPS URLs.

**Architecture:** `internal/certs` generates a local root CA and a leaf certificate whose SANs are `*.<zone>` for every configured zone (one wildcard cert covers all zone names, so no SNI logic). The proxy serves TLS on `proxy.tls.port` (443) using that leaf. `install` writes the CA into the system keychain so browsers trust it.

**Tech Stack:** Go `crypto/x509`, `crypto/ecdsa`, `crypto/tls`, `net/http`.

**Spec:** `docs/superpowers/specs/2026-11-29-local-dns-ui-design.md`

## Global Constraints

- `CGO_ENABLED=0`, Go 1.22.
- CA: ECDSA P-256, IsCA, 10y. Leaf: ECDSA P-256, 1y, SANs `*.<zone>` per zone.
- Files in `<config-dir>/certs/`: `ca.crt`, `ca.key` (0600), `leaf.crt`, `leaf.key` (0600).
- TLS is opt-in (`proxy.tls.enabled`), default port 443; HTTP/80 keeps working.
- Privileged steps (keychain trust, binding 443) only in `install` (root); documented, not assumed.

## Review Focus

- **Cert chain**: leaf must verify against the generated CA; SANs must cover every zone.
- **Expired/rotated cert**: `install` regenerates when the leaf is missing or expiring.
- **Non-TLS clients on 443**: TLS handshake failure, not a hang.
- **HTTP still works** on 80 when TLS is enabled.
- **Missing certs** at proxy start must fail loudly, not silently serve HTTP.

---

## Task 1: Certificate generation

**Files:** `internal/certs/certs.go`, `internal/certs/certs_test.go`

**Interfaces:**
- `func Ensure(dir string, zones []string) error` — create CA + wildcard leaf if absent or leaf expires within 7 days.
- `func TLSConfig(dir string) (*tls.Config, error)`
- `func CAPath(dir string) string`

- [ ] **Step 1: failing test** `TestEnsureCreatesVerifiableChain`: `Ensure(tmp, []string{"internal","test"})`; load `leaf.crt`/`ca.crt`; assert `leaf.CheckSignatureFrom(ca) == nil` and `leaf.DNSNames` contains `*.internal` and `*.test`.
- [ ] **Step 2: run** `go test ./internal/certs` → FAIL.
- [ ] **Step 3: implement** CA + leaf generation, PEM writing with 0600 keys.
- [ ] **Step 4: run** → PASS.
- [ ] **Step 5: commit** `feat(certs): local CA and wildcard leaf`.

---

## Task 2: Config + TLS proxy

**Files:** `internal/config/config.go`, `internal/proxy/proxy.go`, tests.

**Interfaces:**
- `config.ProxyConfig` gains `TLS struct { Enabled bool; Port int }`; default `{false, 443}`.
- `proxy.NewFromPath(path string, portOverride int, tlsDir string)`; when `tlsDir != ""` and TLS enabled, `ListenAndServe` also serves HTTPS on `Proxy.TLS.Port`.

- [ ] **Step 1: failing test** `TestTLSServesRecord`: generate certs for `internal`; start backend; proxy with `tlsDir`; `tls.Dial` + handshake (verify with CA pool) then HTTP GET `Host: myapp.internal` → backend body.
- [ ] **Step 2: run** → FAIL.
- [ ] **Step 3: implement** TLS listener via `certs.TLSConfig`; keep HTTP listener.
- [ ] **Step 4: run** → PASS.
- [ ] **Step 5: commit** `feat(proxy): HTTPS listener with local CA`.

---

## Task 3: CLI certs + install trust + 443 daemon

**Files:** `cmd/localdns/main.go`, `internal/launcher/plist.go`, `docs/RUNNING.md`

- [ ] **Step 1:** `localdns certs` generates certs and prints the CA path + keychain command.
- [ ] **Step 2:** `install` calls `certs.Ensure`, then `security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain <ca>` (best-effort, print result), and the proxy daemon runs `proxy --port 80 --tls`.
- [ ] **Step 3:** document the flow; verify `go test ./...`.
- [ ] **Step 4:** commit; merge to `main`; push.
