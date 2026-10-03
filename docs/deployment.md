# Deployment

This repository builds one static Go server binary. PostgreSQL remains an
external durable service, and a TLS reverse proxy exposes `/ws`, `/api/*`, and
`/healthz` on the same origin as the browser client.

## Build

Run tests and build for Linux:

```sh
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -o new-yokosuka-server ./cmd/server
```

If Yarn scripting is enabled, publish `tools/yarn-compiler` for the deployment
target and set `YARN_COMPILER_PATH` to its executable.

## Host layout

The provided systemd example expects:

```text
/opt/new-yokosuka-server/
├── activity/
├── server.env
├── new-yokosuka-server
└── yarn-compiler/              # optional
```

Create a dedicated unprivileged user and writable activity directory, install
the binary and private environment file, then adapt and install
`deploy/new-yokosuka-server.service`.

The service's `DATABASE_URL` account must be able to apply the embedded baseline
and later forward migrations. Back up PostgreSQL before replacing a production
binary whose migration set is newer than the deployed version.

An existing database with the original eleven migrations must first use the
[explicit, data-preserving legacy upgrade](../deploy/legacy-upgrade/README.md).
Do not run the fresh-install baseline over existing player tables or merely
mark it applied. Rehearse the upgrade on a restored backup, stop the old server,
take a final backup, then upgrade before starting the new binary.

## Reverse proxy

Use `deploy/Caddyfile.server.example` inside the site's HTTPS block or
configure equivalent WebSocket-aware proxy rules. Preserve the browser's
original `Origin` header; the server validates it against `ALLOWED_ORIGINS`.
Keep `/api/admin/*` out of the public proxy. The operations dashboard connects
to the server over loopback and supplies New Yokosuka's unique backend-only
administrator key.

### Cloudflare visitor addresses

For `visitor -> Cloudflare -> local Caddy -> server`, keep Caddy's default
forwarding behavior: **do not enable `trusted_proxies` on these routes**.
Caddy overwrites `X-Forwarded-For` with its immediate peer's address and passes
Cloudflare's `CF-Connecting-IP` header through. The server can then safely
resolve the visitor without reloading a shared Caddy instance.

Set `CLOUDFLARE_PROXY_CIDRS` in the server environment to the comma-separated
contents of both official lists:

- <https://www.cloudflare.com/ips-v4/>
- <https://www.cloudflare.com/ips-v6/>

Review and update these ranges during infrastructure maintenance; the server
does not fetch them at runtime. Empty/unset disables Cloudflare resolution.
Invalid CIDRs prevent startup. Do not use universal ranges or visitor IPs.

The resolver requires a loopback connection from Caddy and exactly one valid
forwarded address in a configured Cloudflare range before trusting the visitor
header. It ignores that header for direct-origin visitors. Malformed trusted
proxy headers return HTTP 400 instead of assigning a shared edge IP to a player.
Cloudflare Pseudo IPv4 overwrite mode uses the original `CF-Connecting-IPv6`.
Connection rules, chat/activity logging, and authentication throttling all use
the same validated address. Keep the backend bound to loopback.

Do not combine this mode with Caddy's multi-hop `trusted_proxies` forwarding.
If moving resolution into Caddy later, disable this setting and have Caddy
send one validated visitor address in `X-Forwarded-For`. The server rejects
ambiguous forwarding lists rather than trusting a user-supplied first entry.

A Caddy reload can close existing WebSockets by default. On a shared host,
deploy this server-side mode by restarting only New Yokosuka, leaving Caddy
and other game services untouched. Check existing manual and automatic IP
rules against the official ranges and remove confirmed edge-address mistakes
after a private backup; never ban an entire Cloudflare range.

## Verification

Stored dialogue snapshots from the original repository use v1–v4 labels;
the standalone repository reused v1 for its current layout. `DecodeStored`
converts these at the storage boundary, preserving progress and revisions.
Missing historical fields receive their original defaults. Wire validation
remains strict. Conversion does not rewrite database rows during login.
`go run ./cmd/dialogue-state-audit` accepts newline-delimited snapshot JSON
on stdin for a read-only compatibility check and prints counts only.

After every release:

1. confirm the systemd service is active;
2. request `/healthz` and require HTTP 200 with database status true;
3. inspect startup logs for migration, manifest, compiler, and configuration
   failures;
4. verify login, character selection, and a WebSocket connection from the live
   browser origin; and
5. verify current PostgreSQL migration state and the activity-log write path.

Do not commit `server.env`, database credentials, Discord bridge secrets,
admin keys, activity logs, or built binaries.
