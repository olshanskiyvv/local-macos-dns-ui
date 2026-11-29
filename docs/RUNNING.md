# Running localdns

## Requirements

- Go 1.22+ (pure-Go; no cgo dependencies).
- macOS (first version). Linux/Windows resolver layers are planned.

## Build

```bash
make build        # -> bin/localdns
make test         # go test ./...
```

## Run

```bash
./bin/localdns serve
```

This starts:

- DNS on `127.0.0.1:5300`
- Web UI on `http://127.0.0.1:8080`

Config lives at `~/Library/Application Support/localdns/config.json`
(override with `LOCALDNS_CONFIG=/path/to/config.json`).

## One-time install (writes the resolver file)

```bash
sudo ./bin/localdns install
```

`install` first validates the config (port free, no foreign `/etc/resolver/<zone>`,
no reserved zones) and aborts on blocking issues. As root it writes
`/etc/resolver/<zone>` and flushes the DNS cache.

## Verify

```bash
dig @127.0.0.1 -p 5300 anything.internal A     # -> 127.0.0.1
dscacheutil -q host -a name foo.internal       # after install -> 127.0.0.1
```

## Notes

- **Port 5353 is taken** by `mDNSResponder` on macOS; the DNS server uses `5300`.
- **`CGO_ENABLED=0`**: on macOS 27 with Go 1.22.4, cgo-linked test binaries fail with
  `dyld: missing LC_UUID load command`. The Makefile exports `CGO_ENABLED=0`
  (pure-Go resolver) — keep it for tests and builds.
- In a restricted shell (e.g. sandbox) set writable caches:
  `GOCACHE=/tmp/gocache GOMODCACHE=/tmp/gomodcache`.

## Temporary overrides (public domains)

To make a public domain resolve locally, add an override in the Web UI
(name, target, ≤24h TTL, accept-risk checkbox), then apply it:

```bash
sudo ./bin/localdns install
```

`install` writes `/etc/resolver/<domain>` for active overrides. While the
override is active the DNS server answers locally; after it expires the
query is forwarded to upstream resolvers (`dns.upstream`, default from
`/etc/resolv.conf`), so the name returns to its real address instead of
being black-holed. Extend an override from the UI (same risk confirmation)
and re-run `sudo ./bin/localdns install` to re-arm it.

## Port mapping (name → backend port)

Add a record with a **port** (e.g. `myapp.internal` → `127.0.0.1:3000`). The
reverse proxy routes by `Host` header:

`serve` runs DNS + Web UI only; the proxy is separate. For local testing run the
standalone proxy (default `127.0.0.1:8081`):

```bash
./bin/localdns proxy
curl -H 'Host: myapp.internal' http://127.0.0.1:8081/

# production: bind 80 via the root proxy daemon installed by
sudo ./bin/localdns install
# then: curl http://myapp.internal/  (DNS -> 127.0.0.1, proxy :80 -> :3000)
```

Only records with a port are proxied; targets must be loopback (SSRF guard).
HTTP on 80 only in v3; HTTPS/443 and TLS are a later iteration.

### If you already installed an older build

The first root proxy daemon bound 8080 instead of 80 and read root's config.
Re-install to repair:

```bash
make build
sudo ./bin/localdns install          # bootouts + re-bootstraps the proxy on :80
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/ru.olshanskiyvv.localdns.plist 2>/dev/null || true
```

## HTTPS (local CA)

```bash
./bin/localdns certs        # generates CA + leaf with exact SANs for records/webui
sudo ./bin/localdns install # trusts the CA in the system keychain + runs `proxy --port 80 --tls`
```

The leaf covers every **exact** record name (not `*.internal` — a wildcard over a
single-label suffix is rejected by browsers as a hostname mismatch). When you add
or rename a record, re-run `sudo ./bin/localdns install` to re-issue the leaf;
plain HTTP keeps working meanwhile. Then open `https://myapp.internal/`.

The CA lives at `~/Library/Application Support/localdns/certs/ca.crt`. To remove
trust later: `sudo security remove-trusted-cert -d <ca.crt>`.

### Toggles

HTTPS and the HTTP→HTTPS redirect are checkboxes in the Web UI **Settings** card.
Click **Save settings**, then **Apply**: Apply asks for your macOS admin password
(`osascript ... with administrator privileges`) and runs `install` without a
terminal. `install` restarts the proxy daemon and only passes `--tls` when HTTPS
is enabled.

`install` now copies the binary to `/usr/local/bin/localdns` and points both
launchd jobs there, so the system daemon does not depend on a path inside your
home directory. It prints the `launchctl bootstrap` error if loading fails.

## Verifying split-DNS names

`dig <name>.internal` can return nothing even when everything works: on macOS
`dig` queries the default nameserver directly and bypasses mDNSResponder's
split-DNS routing. Verify with `dscacheutil -q host -a name <name>` or
`ping <name>`, or query the local server explicitly:
`dig @127.0.0.1 -p 5300 <name> A`.

## Diagnostics

```bash
./bin/localdns doctor
```

Checks: the installed binary executes (catches code-signing kills), the DNS
server answers, the system resolver routes the zone, resolver files, web UI,
proxy on :80/:443, CA trust, and both launchd jobs.

`install` now waits up to 8 seconds for DNS / Web UI / proxy to come up and
exits non-zero (with the proxy log tail) if they do not.

## Settings from the UI

The **Settings** card edits zones (add/remove), the default zone, single-word
names, HTTPS and the HTTP→HTTPS redirect. **Save settings** writes the JSON;
**Apply** runs `install --keep-agent` (system daemon only) with the macOS admin
prompt. Removing a zone also removes its `/etc/resolver/<zone>` on the next Apply.
DNS/WebUI ports stay in the JSON file (changing them needs a full restart).
