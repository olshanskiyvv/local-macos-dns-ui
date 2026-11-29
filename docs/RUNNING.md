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
