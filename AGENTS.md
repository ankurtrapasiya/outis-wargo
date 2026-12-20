# AGENTS.md

Technical guide for coding agents and maintainers working on Wargo. Human-facing docs are
[README.md](README.md), [docs/INSTALL.md](docs/INSTALL.md), [docs/DOCKER.md](docs/DOCKER.md),
[docs/SECURITY.md](docs/SECURITY.md), [docs/MCP.md](docs/MCP.md) and
[CONTRIBUTING.md](CONTRIBUTING.md). Implementation detail lives here. Where this file and the code
disagree, the code wins: fix this file.

This file is about working on Wargo's code. Letting AI agents use a running Wargo (over MCP) is a
user feature, documented in [docs/MCP.md](docs/MCP.md).

## 1. What Wargo is

Wargo is a single-binary control panel for one homelab server: system monitor, containers, files,
terminal, updates, torrents, media activity, notifications and AI agents over MCP. A Go backend
serves a React single-page app embedded at build time; it runs natively (Linux systemd, macOS
LaunchAgent) or as a privileged Docker container ("container mode").

| Layer | Stack |
|---|---|
| Go | module `github.com/kushalpandya/wargo`, `go 1.26.0`, `toolchain go1.26.10` (`.tool-versions`: go 1.26.10) |
| Database | SQLite via `modernc.org/sqlite` (pure Go), WAL, one connection |
| Other Go deps | `coder/websocket`, `go-webauthn/webauthn`, `golang-jwt/jwt/v5`, `modelcontextprotocol/go-sdk`, `msteinert/pam/v2` (cgo), `pelletier/go-toml/v2`, `pquerna/otp`, `shirou/gopsutil/v4` |
| Node | `.tool-versions`: node 26.13.1 (CI `check` and `macos` read it; the AlmaLinux release build uses Node 24) |
| Web | React 19, react-router 7, TanStack Query 5, Tailwind CSS 4 (`@tailwindcss/vite`), Vite 8, TypeScript 7, Radix UI, lucide-react, xterm.js, CodeMirror 6, uPlot |

License: AGPL-3.0-only. Every source file starts with `SPDX-License-Identifier: AGPL-3.0-only`.

## 2. Repository map

| Path | Owns |
|---|---|
| `cmd/wargo` | Main binary: `serve`, `admin reset-auth`, `helper <op>`, `brew-askpass`, `version`, `health`, `self-update`. `feature_*.go` files register features in `init()` |
| `cmd/wargo-privd` | Optional root helper (Linux, static, `CGO_ENABLED=0`) |
| `internal/` | One package per concern (table below) |
| `web/` | React app (`web/src`), service worker (`web/sw`), `web/embed.go` (package `web`, `//go:embed all:dist`), `web/scripts` (`audit.mjs`, `shot.mjs`, `icons.mjs`) |
| `deploy/` | `systemd/` (`wargo@.service`, `wargo-privd.service`, `.socket`), `pam/` (`wargo`, `wargo-macos`), `docker/` (`compose.yaml`, `Dockerfile.release`), `launchd/`, `nginx/`, `caddy/`, `privd.toml` |
| `packaging/nfpm.yaml` | deb, rpm, apk, archlinux packages |
| `scripts/` | `dev.sh` (backend + Vite), `colima-dev.sh` (Linux tests and container on a Mac) |
| `Dockerfile` | Local three-stage image build (node, golang, `debian:bookworm-slim`) |
| `install.sh` | Native Linux installer (downloads release tarball, checks `SHA256SUMS`) |
| `config.example.toml` | Every config key with defaults |
| `docs/` | Human docs; `docs/images/hero.png`; `docs/superpowers/` is git-ignored |

| Package | Owns |
|---|---|
| `about` | Facts about the running process (About page) |
| `appearance` | Accent colour setting shared across devices |
| `audit` | Audit log: `Event`, `Log.Write`, `WriteFolded`, redaction (`redact.go`), pruning |
| `auth` | PAM / shadow sign-in, TOTP, passkeys, recovery codes, sessions, CSRF, host check, throttle |
| `brew` | Homebrew checks and upgrades, askpass handoff for casks |
| `config` | TOML config plus `WARGO_*` env overrides |
| `dashicons` | dashboard-icons slugs and CDN for launcher and container icons |
| `docker` | Minimal Docker Engine API client (unix socket, no SDK) and the Containers feature, updates with rollback, self-update |
| `elevate` | Per-request admin approval (sudo, passkey via privd, password or passkey in container mode) |
| `events` | In-process pub/sub `Hub`, fanned out over `/ws/events` |
| `files`, `fsops` | File manager confined by `os.Root`; shared ops for the helper |
| `helper` | `wargo helper <op>`: the root half, fixed checked operations |
| `host` | Native vs container mode: path mapping, host users, `nsenter`, `AsUser`, pidfd |
| `httpx` | JSON helpers, `Error`, `ProxyTrust`, request IDs |
| `integrations` | Prowlarr, Transmission, Plex, Jellyfin settings, discovery, media provider layer, stream and download watchers; subpackages `plex`, `jellyfin`, `prowlarr`, `transmission`, `torrent` |
| `jobs` | Long-running task manager (`jobs`, `jobs.log` topics) |
| `journal` | journalctl JSON helpers and journal access check |
| `launcher` | Home app tiles, icon cache, health checks, container suggestions |
| `libproc`, `plist` | macOS process data; Apple plist decoding |
| `mcp` | Agents: tokens, settings, `/mcp` endpoint, tools, approvals |
| `metrics` | Sampler and in-memory history (`metrics` topic), public IP |
| `netx` | Outbound HTTP helpers: bounded reads, transports, `NoRedirects` |
| `notify` | Notification center, categories, Web Push (RFC 8291, VAPID) |
| `pkg` | OS package updates (pacman/pamac, apt, dnf, zypper, apk) |
| `privd`, `privproto` | wargo-privd service and its wire protocol |
| `procs` | Process list and signals (`procs` topic) |
| `schedule` | "Check every N hours" at fixed times, shared by update checks |
| `server` | Wires everything: `Deps`, `RegisterFeature`, routing, security headers, SPA |
| `services` | Read-only systemd units / launchd jobs (used by MCP service tools) |
| `store` | SQLite, migrations, settings KV, `Seal` / `Unseal` |
| `sysevents` | System Monitor Events: journal, Docker events, audit log |
| `term` | PTY terminals over WebSocket (host, root, container shells) |
| `weather` | Open-Meteo weather on Home |

`web/src` layout: `app/` (routes, `Layout`, session and capabilities, elevation dialog, `pageSlots`),
`components/ui/` (shared primitives: `button`, `card`, `dialog`, `form`, `menu`, `misc` with
`PageHeader`, `table`, `tabs`, `toast`, ...), `components/charts/`, `features/<area>/` (one folder per
page or area, usually with an `api.ts` holding query keys and hooks), `lib/` (`api.ts`, `ws.ts`,
`format.ts`, `prefs.ts`, `theme.ts`, `webauthn.ts`, ...), `styles/`.

## 3. Architecture

```mermaid
flowchart LR
  Browser["Browser SPA<br/>TanStack Query + useTopic"] -->|"/api/* JSON"| Root
  Browser -->|"/ws/events"| Root
  Agent["MCP client"] -->|"/mcp bearer token"| Root
  Root["root handler<br/>HostAllowed, securityHeaders, RequestIDs"] --> Public["public mux<br/>sign-in routes"]
  Root --> Require["auth.Require<br/>session, Origin, CSRF"] --> Private["private mux<br/>all features"]
  Root --> Mounts["Mounter paths (/mcp)"]
  Mounts -->|"SetAPI: in-process calls"| Private
  Private --> Feat["feature services"]
  Feat --> Deps["Deps: Store, Hub, Jobs, Audit,<br/>Elevate, Notify, Auth, Proxy"]
  Feat -->|"admin action"| Elevate["elevate"] --> Helper["sudo / wargo-privd / in-process<br/>wargo helper op"]
  Feat --> Host["internal/host<br/>native or WARGO_HOST_ROOT"]
```

**Wiring.** `server.New` opens the store, builds shared `Deps` (`Cfg`, `Store`, `Hub`, `Jobs`, `Audit`,
`Elevate`, `Proxy`, `Auth`, `Notify`) and core services (auth, jobs, audit, elevate, notify, metrics).
Each `cmd/wargo/feature_*.go` calls `server.RegisterFeature(func(d *server.Deps) (server.Registrar, error))`
in `init()`. A constructor returning `nil` skips the feature; an error aborts startup and is audited as
`wargo.feature_failed`. The returned service may also implement:

- `Registrar.Register(mux)`: routes on the private mux (always).
- `Runner.Run(ctx)`: background loop, started by `Server.Run`.
- `Capable.Capabilities(ctx) (key, value)`: merged into `GET /api/capabilities` under `key`
  (for example `docker`, `pkg`, `brew`); the UI shows or hides pages and actions from it
  (`useCapabilities()` in `web/src/app/session.ts`).
- `Mounter.Mount() (path, handler)`: an endpoint outside the session check that authenticates itself
  (only `/mcp`). Host check still applies; bodies capped at 1 MiB.
- `APIUser.SetAPI(handler)`: receives the private mux to call routes in process (MCP).

Unsupported features on a platform register `server.Unsupported("pkg")` and similar
(`feature_unsupported_other.go`, `//go:build !linux`).

**Routing.** Root handler order: `HostAllowed` (else 421), mounted paths, public sign-in routes
(`isPublic`: 64 KiB bodies, 30 s read deadline), `/api/` and `/ws/` through `auth.Require`, everything
else to the SPA. Unknown `/api/` paths return `not_found` JSON.

**Events.** `events.Hub.Publish(topic, v)` JSON-encodes `{topic, data}` to subscribers. One WebSocket
per browser at `/ws/events?topics=a,b`; the client resends `{"topics":[...]}` as listeners mount and
unmount (max 64 topics). `Hub.Sticky` replays the last message to new subscribers. `Hub.Subscribers`
lets pollers work only while someone watches. Topics: `metrics`, `procs`, `containers`,
`containers.stats`, `jobs`, `jobs.log`, `notifications`, `transmission`, `pkg`, `brew`.

**Store and secrets.** `<data_dir>/wargo.db` (WAL, `foreign_keys`, `busy_timeout`, max one open
connection); migrations are an append-only slice applied by `PRAGMA user_version`: add a new entry,
never edit an old one. Tables: `settings` (KV via `Store.Get/Set/Delete`), `sessions`,
`webauthn_credentials`, `recovery_codes`, `audit_log`, `jobs`, `launcher_tiles`, `notify_items`,
`notify_subs`, `mcp_agents`. `Store.Seal/Unseal` use AES-256-GCM with `<data_dir>/secret.key`
(created atomically, never silently replaced). The data dir is created `0700` and stripped of
group and other bits at startup.

**Jobs.** `jobs.Manager` tracks copies, archives, upgrades and container updates (`Snapshot`: id, kind,
state, stage, progress 0..1 or -1, log lines capped at 2000). Progress streams on `jobs` and `jobs.log`;
a job's end is audited and linked to the request that started it.

**Notifications.** `notify.Center` holds Active and Recent items and per-category modes (Off, In app,
In app and push). Features report through `Raise`, `Resolve`, `Reconcile`, `SetDownloads`, `SetStreams`,
`ReportUpdates`, `ReportDisks`. Categories: `download.started`, `download.finished`, `download.error`,
`stream.started`, `container.unhealthy`, `container.failed`, `updates.found`, `disk.full`,
`agent.approval`. Push is Web Push with RFC 8291 encryption and a sealed VAPID key.

**Elevation.** A route needing root returns `Elevate.ErrRequired(action, target)` (403
`elevation_required` with methods); `web/src/lib/api.ts` prompts and retries once with the
`X-Wargo-Elevation` header (base64 JSON `Credential`). `Elevate.Run` then executes `wargo helper <op>`
through `sudo -k -S` (native), wargo-privd after a passkey assertion (native, optional), or in process /
via `nsenter` after verifying the host password or a passkey (container mode). Approval method is
recorded in the audit log.

**Container mode.** Enabled when `WARGO_HOST_ROOT` (`host.EnvRoot`) names an absolute path other
than `/`. All container awareness lives in `internal/host`: `host.Path` maps host paths below the
root with symlinks resolved inside it, users come from the host's `passwd`/`group`/`shadow`,
`host.Command` (root) and `host.UserCommand` (admin user via `setpriv`, else `su`) run through
`nsenter -t 1`,
`host.AsUser` switches the locked thread's fsuid/fsgid/groups for file work. Preflight
(`host/check.go`) refuses to start unless root, host fs mounted, `/proc/self/ns/pid` equals host PID 1's,
and `nsenter` works. The container binary is built with `-tags wargo_container` (adds libxcrypt for
shadow checks). Self-update uses a `wargo-self-update` helper container (label
`io.wargo.self-update=1`, Docker socket only, no network) that runs `wargo self-update --target ID`.

**Media providers.** `internal/integrations/media.go` defines `mediaProvider` (`ID`, `Name`,
`Configured`, `CacheKey`, `Available`, `ErrString`, `Fetch(ctx, mediaWindow)`, `Photo`, `ValidThumb`).
`plexProvider` and `jellyfinProvider` embed `serverProvider` over a `mediaServer` descriptor
(`mediaserver.go`: id, name, store key, secret regexp, health check). `/api/media/activity` merges all
configured providers (a failing one adds `errors` without blanking the others); `/api/media/thumb`
proxies posters through each provider's `ValidThumb` allowlist. Stream notifications merge both.

**MCP.** `internal/mcp`, registered by `feature_mcp.go`, off by default (`Settings{Enabled: false,
Network: "local", ApprovalMinutes: 15}`). Tokens use prefix `wargo_`, stored as SHA-256 in
`mcp_agents`, with level `read`, `operate` or `admin`. Tools are added in `addReadTools` and
`addActTools` with `addTool(s, ToolSpec, handler)`; each `ToolSpec` lists the only private routes it may
call (exact `"METHOD /api/..."` patterns, validated at registration) and a `Needs` capability. Handlers
call the private mux in process. `Admin` tools (`apply_os_updates`, `upgrade_homebrew`,
`update_container`) store the exact request and replay it only when the owner approves in the web app
(`/approve/:id`); at most 10 pending per agent, 50 total.

## 4. Conventions

**API.** JSON in and out. Write with `httpx.OK(w, v)` / `httpx.JSON`; fail with `httpx.Fail(w, r, err)`
or wrap handlers in `httpx.Handler(func(w, r) error)`. Errors are `*httpx.Error{Status, Code,
Message, Data}`: use `httpx.Errorf(status, "snake_code", "Readable message")`, `httpx.BadRequest`,
`ErrNotFound`, `ErrForbidden`, `ErrUnavailable`, `.With(data)`. Any other error becomes 500 `internal`
and is logged. Read bodies with `httpx.Decode` (1 MiB cap). Routes use Go 1.22+ patterns
(`"POST /api/containers/{id}/{action}"`). Responses are `Cache-Control: no-store`.

**Auth.** Everything under `/api/` and `/ws/` except the public sign-in routes needs a session.
Non-GET requests need `X-Wargo-CSRF` equal to the session's token (double-submit, cookie
`wargo_csrf`; `lib/api.ts` adds it) and an allowed `Origin`; WebSocket upgrades check `Origin` too.

**Audit.** Every state change, approval and sign-in event calls `d.Audit.Write(r, audit.Event{Action:
"area.verb", Target, Err, Details, Output, Duration})`. Names are dotted lowercase
(`containers.update`, `pkg.upgrade`, `term.open`, `mcp.refused`). Use `WriteFolded` for repetitive
reads. Background failures are logged on change, not every run. Use `audit.WithCode` for stable codes.

**Secrets.** Store secrets only sealed (`Store.Seal`). Never return them in responses (return
presence flags), never put them in logs, audit details or errors. `audit.Redact` is a safety net, not
a substitute. A saved secret is only sent to the scheme+host+port it was saved for.

**Integrations are read-only** toward third-party servers except explicit user actions (Transmission
add/start/stop/remove, Prowlarr queue). Plex and Jellyfin are strictly read-only.

**Adding a feature.** Create `internal/<pkg>` with a `Service` implementing `Register(mux)` (plus
`Run`, `Capabilities` as needed), add `cmd/wargo/feature_<name>.go` calling `server.RegisterFeature`,
audit every action, add a frontend folder `web/src/features/<name>` and a route in
`web/src/app/routes.tsx`, then update the demo (section 6).

**Adding a media provider.** Write a read-only client subpackage under `internal/integrations/`,
a `mediaServer` descriptor and a provider embedding `serverProvider` that implements `Fetch`,
`Photo`, `ValidThumb`, `ErrString`; add it to `Service.mediaProviders()` (display order), add discovery
rules (`discover.go`, `native.go`), settings routes, a settings card in
`web/src/features/settings/Integrations.tsx`, and provider labels in `web/src/features/media/labels.ts`.

**Adding an MCP tool.** Define a `ToolSpec` (use `readSpec(name, desc, needs, patterns...)` for
read tools), set `Level`, annotations, `Needs` and the exact `Routes`, register it with `addTool` in
`addReadTools` or `addActTools`, wrap third-party text with `untrusted(...)`, and add tests next to
`tools_read_test.go` / `tools_act_test.go`. Document it in `docs/MCP.md`.

**Adding a settings card.** Settings sections are `General`, `Appearance`, `Integrations`, `Security`
in `web/src/features/settings/`. Build cards from `Card`, `CardHeader`, `CardBody`
(`components/ui/card`) and rows from `SettingRow` / `SettingsStack` (`settings/shared.tsx`). Save with
`useSettingsSave({queryKey, scope, put, onSaved})` (`settings/save.ts`; optimistic, serialized per
scope) and `enabledToggle` for a header switch.

**Frontend patterns.**
- Pages render `PageHeader` (`components/ui/misc.tsx`) with `title`, `description`, `actions` and
  `tools`; it portals into the top bar via `PageSlotsContext` (`app/pageSlots.tsx`). `tools` are icon
  buttons beside the bell kept on every width (the Home Apps icon); `actions` move into the page on
  phones.
- Data via TanStack Query with array keys exported from each feature's `api.ts`
  (`containersKey = ["containers"]`, `mediaActivityKey = ["media", "activity"]`,
  `torrentsKey = ["transmission", "torrents"]`, capabilities under `["capabilities"]`).
- Live data via `useTopic(topic | null, handler)` or `useTopicValue` (`lib/ws.ts`); pass `null` to
  unsubscribe when hidden. Typical: `useTopic("containers", (d) => qc.setQueryData(containersKey, d))`.
- HTTP via `api.get/post/put/patch/del` from `lib/api.ts` (CSRF, elevation retry, 421 handling).
- Use theme colours and shared UI components, never fixed colours; check light and dark and phone
  widths.

## 5. Security invariants

Requests and sessions:
1. Unknown `Host` gets 421 (`auth.HostAllowed`): IPs, `localhost`, single-label and private suffixes,
   the server's hostname, or `auth.origins`.
2. Forwarded headers are trusted only from `auth.trusted_proxies`; client IP is the right-most
   `X-Forwarded-For` entry that is not a trusted proxy (`httpx.ProxyTrust.ClientIP`).
3. Every response carries CSP `default-src 'self'` (no inline scripts), `X-Frame-Options: DENY`,
   `nosniff`, `Referrer-Policy: same-origin`, `Cross-Origin-Opener-Policy: same-origin`,
   `Permissions-Policy` denying camera, microphone, geolocation and payment, and HSTS over HTTPS.
4. Unsafe methods need CSRF token and allowed Origin; WebSockets need allowed Origin.
5. Session tokens are 256-bit, stored as SHA-256, in `HttpOnly; SameSite=Strict` cookies (`Secure`
   over HTTPS; remembered sessions' cookies last 400 days, `cookieLife`, while the server enforces
   idle and max expiry). A device-id cookie (`wargo_device`) makes a new sign-in replace the same
   browser's old session.
6. Once a second factor exists, a password alone never creates a session. Password-only sessions
   that still need TOTP setup reach only setup routes (`totp_setup_required`).
7. Password throttle buckets per IPv4 address or IPv6 /64 and counts in-flight attempts; failures take
   at least 3 s (`failFloor`) with one generic error; at most 5 second-factor failures per password
   (`maxSecondFactorFails`). `deploy/pam/wargo` uses `pam_unix` only, never `pam_faillock`.
8. Passkey login challenges are sealed, single-use tokens (`sealLoginCeremony`), not server state.
9. `dev.auth_bypass` works only when listening on loopback and only for direct, non-forwarded
   requests.

Root and files:
10. Wargo never holds root natively. Each admin action needs a fresh approval; sudo passwords travel
    once in `X-Wargo-Elevation`, go to `sudo -k -S`, and are never stored. Helper payloads go through a
    private temp file in `<data_dir>/tmp`, never sudo's stdin.
11. `wargo helper` runs no shell, uses `os.Root`, refuses symlinks anywhere in a path, reads only
    regular files non-blocking, replaces files atomically without following links, and pins signals
    with a pidfd (macOS: start-time check then `kill(2)`).
12. wargo-privd checks the peer user, root ownership of its binary, config and parent folders, requires
    full package manager paths, opens upgrade logs itself, and only under `/var/log/wargo/`,
    `/var/lib/wargo/`, `/run/wargo/`.
13. Commands are argv lists, never shell strings (except fixed, quoted `host.ShellQuote` cases).
14. File manager ops go through `os.Root` within `files.roots`; previews get
    `Content-Security-Policy: sandbox` (PDF excepted); pipes and devices are never read; renames never
    overwrite; names reject control characters; archive extraction has size and count limits.
15. Homebrew never runs as root. Cask passwords go through `SUDO_ASKPASS` (`brew-askpass`) over a
    private socket, answered at most 64 times (`askpassMaxServes`), only for that update's processes.

Container mode:
16. Startup preflight must pass (root, host mount, host PID namespace, `nsenter`).
17. Passwords are checked against host `/etc/shadow` with libxcrypt `crypt_r` and constant-time
    compare; locked, empty and expired accounts and `root` are refused.
18. File work runs under `host.AsUser` on a locked thread; a thread that cannot switch back is
    discarded. wargo-privd is not used.
19. Wargo never recreates, signals or silently stops its own container; self-update runs only the image
    just pulled for its own image reference.

Integrations, push, MCP, audit:
20. Secrets are sealed (AES-256-GCM, `secret.key`), never sent to the browser or audited. Prowlarr
    results reach the browser as anonymous IDs (download links contain the key). Config imports
    (Prowlarr `config.xml`, Plex `Preferences.xml`) only for containers Wargo detected, opening each
    path step relative to the last without following symlinks. Jellyfin's key travels only in
    `Authorization: MediaBrowser Token="..."`, Plex's only in `X-Plex-Token`.
21. Push sends only to the browser-given endpoint, never follows redirects (`netx.NoRedirects`),
    deletes subscriptions on 404/410, and stops when the registering session ends.
22. MCP tokens work only on `/mcp`, never create sessions; failures are throttled per IP; the agent's
    level is rechecked on every call; tools reach only their listed routes; approval endpoints refuse
    agent tokens; credentials never pass through the agent. Never expose terminal, files, power,
    Wargo's own container or settings to MCP.
23. Audit output is redacted (`audit.Redact`: passwords, tokens, `--token value`, `wargo_` tokens), tails
    capped at 80 lines / 8 KB (`maxOutputLines`, `maxOutputBytes`), about 32 MB total
    (`maxOutputTotal`); a failed admin file read keeps no output. Each request has `X-Request-ID`.
24. Outbound TLS uses Go defaults (no `CurvePreferences` anywhere), so `X25519MLKEM768` is negotiated
    when the peer supports it. Do not pin curves.

## 6. Build, test and run

```sh
make                 # make web + build (+ privd on Linux) into bin/
make web             # cd web && npm ci && npm run build   (needed before go build: go:embed web/dist)
make build           # CGO_ENABLED=1 go build -o bin/wargo ./cmd/wargo  (Version via -ldflags)
make privd           # CGO_ENABLED=0 static bin/wargo-privd (Linux only)
make test            # go test ./... && cd web && npm test
make lint            # go vet ./...
make dev             # scripts/dev.sh; ARGS=--lan for LAN (sign-in required)
make install-macos   # LaunchAgent via deploy/launchd/install.sh
make clean
```

- Go: `go vet ./...`, `go test ./...` (CI uses `-race`), `gofmt -l .` must print nothing. CI also runs
  `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet ./...`; on a Mac run
  `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./...` (syscall constants differ by arch).
- Web: `cd web && npx tsc -b` (or `npm run typecheck`), `npm test` (`node --test` over
  `src/**/*.test.ts` and `sw/**/*.test.ts`), `node scripts/audit.mjs http://127.0.0.1:5173/<page>`
  (no sideways scroll, 24 px touch targets, axe-core WCAG 2.1 AA), `node scripts/shot.mjs` for
  screenshots in both themes.
- `scripts/dev.sh`: backend on `127.0.0.1:2207` from `dev.local.toml` (created on first run with
  `dev.auth_bypass`), Vite on `127.0.0.1:5173`, `[api]`/`[web]` prefixes; restart after Go changes.
  `--lan` marks proxied requests forwarded, so everyone signs in (macOS needs
  `deploy/pam/wargo-macos` at `/etc/pam.d/wargo`). Env: `WARGO_DEV_CONFIG`, `GO`.
- macOS Linux testing: `scripts/colima-dev.sh test|deploy|logs` against a dedicated Colima profile
  (see CONTRIBUTING.md).
- Image: `docker build -t wargo:local .` then `docker run --rm wargo:local version`. Release images use
  `deploy/docker/Dockerfile.release` with prebuilt binaries.
- Demo (GitHub Pages, https://kushalpandya.github.io/Wargo/, sign in `demo`/`demo`): the real web
  app plus an MSW fake backend from the `gh-pages` branch (`src/worker.ts`, `src/features/*`). Build:
  `sh <gh-pages checkout>/build.sh <throwaway Wargo checkout> <out-dir>` (modifies the checkout in
  place; use `git archive`). It runs `tsc -b` against the app, so API or type changes must be mirrored
  on `gh-pages` before release or the Pages deploy fails.
- CI (`.github/workflows/ci.yml`): `check` on pushes to main and PRs (amd64: `make web`, vet, darwin
  vet, `go test -race`, `make build privd`); skipped for `**.md`, `docs/**`, `LICENSE`, `.gitignore`. `build` (amd64
  and arm64 in `almalinux:8`, glibc 2.28 limit, tests as an unprivileged user, packages via nfpm) and
  `macos` (macos-15, vet, test, arm64 and amd64 builds, nothing published) run only on `v*` tags and
  `workflow_dispatch`. `release` and `docker` (ghcr.io multi-arch, tags: version, `next`, `latest` for
  stable) run on tag pushes.

## 7. Release process

1. Make sure main's CI is green. Run `gh workflow run ci.yml --ref main` to exercise the macOS job
   (Linux CI never runs it; GitHub's macOS VMs differ from real Macs).
2. If APIs or shared types changed, update the demo on `gh-pages` and build it against main first.
3. Tag on main: `git tag -a vX.Y.Z -m "Wargo vX.Y.Z"` and push the tag. A `-` suffix makes a
   pre-release (and no `latest` image).
4. The `release` job publishes tarballs (`wargo_<version>_linux_<arch>.tar.gz`, names relied on by
   `install.sh`), packages and `SHA256SUMS` with generated notes. Replace them right away with
   `gh release edit vX.Y.Z --notes-file <file>`: an intro sentence, then Features, Enhancements,
   Fixes, Install or upgrade.
5. The release job dispatches `pages.yml` (releases made with `GITHUB_TOKEN` trigger nothing), which
   rebuilds the demo from the tag.

## 8. Testing environments and status

| Area | Tested against |
|---|---|
| Home, System Monitor (metrics, sensors, drives, partitions), processes | Author's server (Manjaro, container mode daily); signals only on test processes |
| System Events | Real journal natively and from the container; Docker events with a fake Docker |
| Containers list, logs, update check | Real Docker read-only; actions and update with rollback on a fake Docker API and a real Transmission-behind-Gluetun update |
| Wargo self-update | Real Docker with a local registry: update, forced rollback, browser flow |
| Terminal | Host shell; root and container shells (tmux included) in container mode |
| Files | Test folder; home browsed read-only |
| OS updates | Real `pamac checkupdates`; upgrades only with a simulated script. dnf, zypper, apk only with sample output |
| Homebrew | Real `brew outdated` on macOS; upgrades simulated (`WARGO_BREW_FAKE`); askpass in unit tests; Linuxbrew native and container mode |
| Service worker | Chromium on `127.0.0.1`; iPhone over HTTPS not tried |
| Notifications and push | Unit tests (RFC 8291 vector, test receiver), browser UI; iPhone push not tried |
| Prowlarr / Transmission | Real Prowlarr search and magnet (read-only); queue and Transmission with fakes |
| Plex / Jellyfin | Real Plex Media Server and Jellyfin 12.4, read-only |
| Sign-in | Unit tests, virtual authenticator, passkey on the main install, container-mode shadow sign-in; native PAM sign-in not tried |
| sudo approval, wargo-privd | Prompt tested, sudo never run; privd as a normal user on a test socket, root path not tried |
| macOS | Native dev builds (`scripts/dev.sh`) and LaunchAgent on Apple Silicon; Linux tests in a Colima arm64 VM |

Rows record manual testing as last noted (from the 1.0 status notes, plus Jellyfin); areas without a
row (MCP, services, Apps) rest on unit and e2e tests (`internal/mcp/e2e_test.go`). Pages were checked
with `web/scripts/audit.mjs` at desktop, tablet and phone sizes in both themes. At 1.0, memory was
about 23 MB idle and 42 MB with several live pages (README says about 25 MB), and the main JS
bundle about 110 KB compressed; terminal, editor and charts are lazy.

Known gaps: compose updates need the `docker compose` plugin, and root-only CasaOS compose files make
"auto" recreate through the Docker API; private registry images unsupported; running upgrades can't
be cancelled (on purpose); no server-side thumbnails; recursive chmod/chown and trash don't elevate;
listings stop at 20,000 entries; System Events needs systemd and journal group membership natively;
Wargo's own "Not responding" health changes aren't recorded as events; terminal tab names are per
browser; some indexers' .torrent links redirect to magnets; socket-activated privd needs
`SocketGroup` set by hand; launcher health checks accept self-signed certs; the AUR PKGBUILD is
unpublished; macOS has no OS updates, System Events, sensors or privd.

## 9. Gotchas

- `go build` needs `web/dist` (go:embed `all:dist`; `.gitkeep` keeps it present). Without `make web`
  the binary builds but serves no UI.
- CONTRIBUTING's PAM headers are needed for cgo on Linux; release builds link only libpam and libc
  (CI enforces the shared library list and glibc 2.28).
- Release tests run as an unprivileged user on purpose: privd checks behave differently as root.
- Docs-only commits skip CI (`paths-ignore`).
- GitHub Pages has no SPA fallback: `build.sh` copies `index.html` to `404.html` so demo deep links
  (`/Wargo/system/events`) open, with HTTP status 404. The manifest is rewritten for `/Wargo/`.
- Linked anchors that must not change: `docs/INSTALL.md#macos` (install.sh),
  `docs/INSTALL.md#access-from-anywhere` (install.sh; also holds proxy and post-quantum guidance),
  `docs/INSTALL.md#docker-install`, `docs/SECURITY.md#container-mode` (Dockerfile), `docs/DOCKER.md`
  (image label `org.opencontainers.image.documentation`, install.sh, `cmd/wargo/main.go`,
  `internal/host/check.go`, compose file). SECURITY.md's agents section is `## AI agents (MCP)`.
- Tarballs ship `docs/`, `README.md`, `config.example.toml`, `deploy/`; nfpm packages ship `docs/`,
  `config.example.toml` and the PAM and systemd files. AGENTS.md is not shipped.
- On a native install loopback is a trusted proxy by default, so local programs can spoof
  `X-Forwarded-For`. The MCP `torrent_action` tool takes the info hash, not Transmission's numeric id
  (renumbered on restart).
- macOS: Full Disk Access is tied to the binary and must be re-granted after each rebuild; `/etc`,
  `/tmp`, `/var` need `/private/...` paths for admin file actions; `pam_tid` in `sudo_local` delays
  remote approvals until Touch ID times out.
- Container base images are pinned to a Debian release, not a digest: rebuild regularly.

## 10. Writing rules for this repo

- No em dashes or en dashes used as punctuation anywhere: code comments, UI copy, docs, commit
  messages, release notes. Use commas, colons, parentheses or two sentences. Hyphens in compounds and
  ranges are fine.
- No AI attribution in commits, PRs or release notes (no `Co-Authored-By` trailers, no "Generated
  with" lines).
- Commits: short imperative subject in sentence case ("Add Jellyfin beside Plex behind a shared media
  API"), then a body explaining why, with bullets for the notable parts.
- `docs/superpowers/` (specs and plans) is git-ignored and must never be committed or force-added.
- Human docs: plain second person, task first, no package or function names. Technical detail goes
  here.
- Keep it light: few dependencies, small memory footprint, shared UI components, theme colours.

## 11. Installing Wargo for a user

For an agent asked to install or set up Wargo on someone's server (not to change its code). The
human guide is [docs/INSTALL.md](docs/INSTALL.md); follow it for details and keep this section as
the agent-specific layer on top.

**Pick the path from the host, then confirm it with the user:**

| Host | Path | Command |
| --- | --- | --- |
| Linux with systemd and glibc | Native (preferred) | `curl -fsSL https://raw.githubusercontent.com/kushalpandya/wargo/main/install.sh \| sh`, run as the account that will sign in (in `wheel`, `sudo` or `admin`), not root |
| macOS | Native, built from source | `make install-macos` from a clone ([docs/INSTALL.md#macos](docs/INSTALL.md#macos)) |
| Anything else (no systemd, musl, NAS) | Docker (container mode) | `deploy/docker/compose.yaml` ([docs/INSTALL.md#docker-install](docs/INSTALL.md#docker-install)) |

Check before choosing: `systemctl --version` (systemd), `ldd --version` (glibc), `uname -m`
(amd64 or arm64), and `id -nG` (admin group).

**Ask the user first, and explain the trade-off, before you:**

- choose container mode: it runs privileged with the host's root filesystem and Docker socket, so
  it is effectively root on the host ([docs/DOCKER.md](docs/DOCKER.md));
- make Wargo reachable beyond the machine (a tunnel, a proxy, `listen` on a LAN address, opening a
  firewall port), or edit an existing proxy or tunnel configuration;
- set `auth.origins` or `trusted_proxies` (they decide which hostnames and proxies Wargo trusts).

**Never:**

- enable `dev.auth_bypass`, turn off two-factor, or weaken `auth` settings to make setup easier;
- publish Wargo over plain HTTP to the internet (HTTPS is required; passkeys need it too);
- ask the user to paste their password, a sudo password or a token into the conversation, or store
  any of them. The installer asks for sudo itself: if you can't answer that prompt, ask the user to
  run the command in their own terminal.

**Leave to the person:** the first sign-in at `http://127.0.0.1:2207` and its two-factor setup,
adding passkeys (Settings > Security), and approving admin actions. An agent cannot and must not do
these.

**Verify before handing over:**

- native Linux: `systemctl status wargo@<user>` is active, and `wargo health` (or
  `curl -fsS http://127.0.0.1:2207/`) succeeds; logs with `journalctl -u wargo@<user>`;
- macOS: `launchctl print gui/$(id -u)/io.github.kushalpandya.wargo | grep state`;
- Docker: the container's health status is healthy (`docker ps`; the image's health check runs
  `wargo health`).

Then give the user the URL, tell them what to do on first sign-in, and link
[docs/INSTALL.md#access-from-anywhere](docs/INSTALL.md#access-from-anywhere) for using Wargo from
other devices. If they want you to keep helping after that, they can connect you to Wargo over MCP
(the Agents (MCP) card in Settings > General; see [docs/MCP.md](docs/MCP.md)).
