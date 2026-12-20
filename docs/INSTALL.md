# Installing Wargo

This page covers everything you need to run Wargo: installing it, reaching it
safely from your phone or laptop, and changing its settings. Pick one way to
install, follow its steps, and you'll be signed in within a few minutes.

## Which install?

| Install | Runs on | Suits you if |
|---|---|---|
| [Native](#native-install) | 64-bit Linux (x86-64 or ARM64) with systemd and glibc 2.28 or newer: Debian 10+, Ubuntu 20.04+, RHEL/Rocky/Alma 8+, Fedora, Arch, openSUSE and others | You want the safest setup. Wargo runs as your own user, never as root, and admin actions ask for your sudo password or a passkey. |
| [Docker](#docker-install) | Any Linux server with Docker and Compose, including Alpine and other non-glibc systems | You already manage your server with Docker, or the native install doesn't support your system. |
| [macOS](#macos) | A Mac you are an administrator on | You want Wargo on your Mac. It's built from source and runs while you're logged in. |

Native and Docker give you every feature. The native install is a little safer
because Wargo itself never runs as root (see [SECURITY.md](SECURITY.md)).

## Native install

**You need:** a Linux server as described above, `curl`, and an account in
the `wheel`, `sudo` or `admin` group. Run the installer as that account (not
root), because that's the account you'll sign in with.

```sh
curl -fsSL https://raw.githubusercontent.com/kushalpandya/wargo/main/install.sh | sh
```

It asks for your sudo password once, then:

- downloads the latest stable release for your CPU and checks its checksum,
- installs `/usr/local/bin/wargo`, a systemd service called `wargo@<you>`, a
  small PAM file (`/etc/pam.d/wargo`) and `/etc/wargo/config.toml`,
- starts Wargo on `127.0.0.1:2207`, running as your user.

**First sign-in:** open `http://127.0.0.1:2207` on the server, sign in with
your usual username and password, and set up a two-factor code when asked.
You can add a passkey later in **Settings > Security**. To use Wargo from
other devices, see
[Access from anywhere](#access-from-anywhere).

Installer options go after `sh -s --`, for example
`curl -fsSL .../install.sh | sh -s -- --dry-run`:

| Option | What it does |
|---|---|
| `--version vX.Y.Z` | Install a specific release (also how you get pre-releases) |
| `--user NAME` | The account that signs in (default: you) |
| `--port N` | Listen port (default 2207) |
| `--archive FILE` | Install from a downloaded `wargo_<version>_linux_<arch>.tar.gz`, for servers without internet |
| `--dry-run` | Show every step without changing anything |
| `--no-start` | Install but don't start the service |
| `--uninstall` | Remove Wargo (add `--purge` to delete its config and data too) |

Want to read the script first? Download it, read it, then run it:

```sh
curl -fsSLO https://raw.githubusercontent.com/kushalpandya/wargo/main/install.sh
less install.sh
sh install.sh
```

Day-to-day commands:

```sh
systemctl status wargo@$USER        # is it running?
journalctl -u wargo@$USER -f        # follow the logs
sudo systemctl restart wargo@$USER  # after editing /etc/wargo/config.toml
```

## macOS

Wargo runs on macOS as a per-user LaunchAgent: it starts when you log in and
stops when you log out. It's built on your Mac rather than downloaded, because
a prebuilt binary isn't notarized and Gatekeeper would block it.

**You need:** an administrator account (the `admin` group), the Xcode Command
Line Tools (`xcode-select --install`), Go 1.26 or newer and Node.js 22.18 or
newer.

1. Build and install:

   ```sh
   git clone https://github.com/kushalpandya/wargo && cd wargo
   make install-macos
   ```

   It asks for your password to copy the binary to `/usr/local/bin/wargo` and
   to add `/etc/pam.d/wargo` if it's missing.
2. Open `http://127.0.0.1:2207` and sign in with your Mac username and
   password.

The installer writes your config to
`~/Library/Application Support/wargo/config.toml`, logs to
`~/Library/Logs/wargo/wargo.log`, and the agent to
`~/Library/LaunchAgents/io.github.kushalpandya.wargo.plist`. You can also run
it directly as `sh deploy/launchd/install.sh` with `--port N`, `--no-start`,
`--dry-run`, `--uninstall` or `--uninstall --purge`.

Check on it or restart it:

```sh
launchctl print gui/$(id -u)/io.github.kushalpandya.wargo | grep state
launchctl kickstart -k gui/$(id -u)/io.github.kushalpandya.wargo
```

**Full Disk Access (optional).** Without it, Wargo can't open Desktop,
Documents, Downloads, iCloud Drive or external drives. Add
`/usr/local/bin/wargo` under **System Settings > Privacy & Security > Full
Disk Access**, then restart Wargo. Every upgrade replaces the binary, so grant it
again afterwards. Your organisation's device management may not allow this.

Not available on macOS: OS updates, System Events, sensors, passkey approvals
and container mode.

## Docker install

```sh
mkdir wargo && cd wargo
curl -fsSLO https://raw.githubusercontent.com/kushalpandya/wargo/main/deploy/docker/compose.yaml
WARGO_USER=$USER docker compose up -d
docker logs wargo   # shows the account in use and any setup problem
```

Open `http://<server-ip>:2207` from any device on your network and sign in
with your **server** account's username and password, then set up a
two-factor code.
`WARGO_USER` is the server account that signs in; without it, Wargo picks the
first regular member of `wheel`, `sudo` or `admin`. Wargo listens on port
2207; to use another port, change it in `WARGO_LISTEN` in the compose file
(see [Changing the port](DOCKER.md#changing-the-port)).

The container has wide access to the server (privileged mode, the host's
processes and network, and the host's files at `/host`) so it can show
processes, open shells and install updates. It is not a sandbox: protect it
like a native install. [DOCKER.md](DOCKER.md) explains what each option does,
every setting, image tags and how updates work.

## Access from anywhere

The native install listens only on `127.0.0.1`, so it's never exposed by
accident. The Docker install listens on your local network over plain HTTP,
which sends your password unencrypted. To use Wargo from outside your home,
put it behind a proxy that handles HTTPS. HTTPS is also required for passkeys
and for copy and paste in the terminal.

**1. Tell Wargo its public address.** Edit `/etc/wargo/config.toml`:

```toml
[auth]
origins = ["https://wargo.example.com"]
trusted_proxies = ["127.0.0.1/32", "::1/128"]
```

For Docker, set `WARGO_ORIGINS=https://wargo.example.com` and
`WARGO_TRUSTED_PROXIES=127.0.0.1/32,::1/128` in `compose.yaml`. If the proxy
runs on the same server, you can also set `WARGO_LISTEN=127.0.0.1:2207` so
Wargo is no longer reachable on your network directly.

- `origins` is required. Wargo refuses hostnames it doesn't know (HTTP 421
  "Misdirected Request"), so a malicious website can't reach it through DNS
  rebinding. IP addresses, `localhost`, the server's own hostname and private
  names such as `.local`, `.lan`, `.home.arpa` and `.internal` always work.
- `trusted_proxies` lists the proxies whose forwarded headers Wargo believes.
  A proxy on the same server connects from loopback, as above.

**2. Set up a proxy** (one of the options below).

**3. Restart Wargo:** `sudo systemctl restart wargo@$USER`, or
`docker compose up -d` after editing `compose.yaml`.

### Cloudflare Tunnel

```yaml
# ~/.cloudflared/config.yml
tunnel: <tunnel-id>
credentials-file: /home/<you>/.cloudflared/<tunnel-id>.json
ingress:
  - hostname: wargo.example.com
    service: http://127.0.0.1:2207
  - service: http_status:404
```

WebSockets work without extra setup.

### Caddy

```caddyfile
wargo.example.com {
	reverse_proxy 127.0.0.1:2207
}
```

Caddy gets a certificate for you. A copy lives in
[`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile).

### nginx

Start from [`deploy/nginx/wargo.conf`](../deploy/nginx/wargo.conf) and add
your certificate paths. Keep its `Upgrade` and `Connection` headers
(WebSockets), the long `proxy_read_timeout` (terminals that stay open),
`proxy_buffering off` and `X-Forwarded-Proto`.

### What the proxy must pass on

Cloudflare Tunnel, Caddy and the nginx example already do all of this. If you
use something else, make sure it:

- passes on the original `Host` header,
- sets `X-Forwarded-For`, because Wargo slows down sign-in attempts per
  visitor address,
- sets `X-Forwarded-Proto: https`, so Wargo marks its cookies HTTPS-only and
  turns on HSTS,
- supports WebSockets (live charts, the terminal, container logs),
- streams responses without buffering (downloads and logs),
- accepts request bodies a bit larger than 8 MiB. Uploads are sent in 8 MiB
  pieces, so that's the only size limit that matters.

### Add a login in front (recommended)

Protect the hostname with **Cloudflare Access** (Zero Trust > Access >
Applications > Self-hosted), or a similar login proxy, so only you can even
reach Wargo's sign-in page.

### Serving Wargo on port 80

The usual setup keeps a proxy on ports 80 and 443 that sends `/` to Wargo, and
moves anything else already there (CasaOS, for example) to another port or
subdomain. If you really want Wargo itself on port 80 (native install only):

1. Set `listen = ":80"` in `/etc/wargo/config.toml`.
2. Uncomment `AmbientCapabilities=CAP_NET_BIND_SERVICE` in
   `/etc/systemd/system/wargo@.service`, then run
   `sudo systemctl daemon-reload && sudo systemctl restart wargo@$USER`.

Wargo still runs as your user, not root. Plain HTTP on your network works, but
passkeys and copy and paste need HTTPS (or `localhost`).

### Post-quantum encryption

Traffic encrypted today could be recorded and decrypted later by a quantum
computer. Modern proxies and browsers prevent this with a hybrid key exchange
called `X25519MLKEM768`. Wargo serves plain HTTP to a proxy on the same
machine, so the proxy's HTTPS connection is the one that matters:

- **Cloudflare Tunnel:** Cloudflare uses it with browsers, and `cloudflared`
  uses it for its own connection when that runs over QUIC (the default).
  Don't force `--protocol http2`. The `cloudflared` log shows `protocol=quic`
  for each connection.
- **Caddy:** on by default from version 2.10.
- **nginx:** on by default with OpenSSL 3.5 or later, as long as
  `ssl_ecdh_curve` is unset or lists `X25519MLKEM768` first. Some
  distributions ship an older OpenSSL (Ubuntu 24.04 has 3.0).

To check, open Wargo in Chrome and look at the connection details in DevTools
(the "Privacy and security" panel, called "Security" in older versions): the
key exchange should read `X25519MLKEM768`. Or, with OpenSSL 3.5 or later:

```sh
openssl s_client -connect wargo.example.com:443 -groups X25519MLKEM768 </dev/null 2>/dev/null | grep -i group
```

## Configuration

Most settings live in the app (Settings). The config file holds what Wargo
needs before anyone signs in. Wargo uses the first of these that applies:

1. the path in `WARGO_CONFIG`,
2. `/data/config.toml` in Docker,
3. `/etc/wargo/config.toml`, if it exists (the native install creates it),
4. your user config folder: `~/.config/wargo/config.toml` on Linux,
   `~/Library/Application Support/wargo/config.toml` on macOS.

Restart Wargo after editing it. [config.example.toml](../config.example.toml)
lists every option with comments. These are the ones people change:

| Key | Default | What it does |
|---|---|---|
| `listen` | `127.0.0.1:2207` (Docker: `0.0.0.0:2207`) | Address and port Wargo listens on |
| `data_dir` | `/var/lib/wargo` if writable, else `~/.local/state/wargo` (Docker: `/data`) | Where the database, keys and uploads in progress live |
| `auth.user` | the account Wargo runs as | The one server account allowed to sign in (must be in the admin group) |
| `auth.admin_group` | detected: `wheel`, `sudo` or `admin` | Group that account must belong to |
| `auth.origins` | none | Public addresses you reach Wargo from (see above) |
| `auth.trusted_proxies` | none (the installers set loopback) | Proxies whose forwarded headers are trusted |
| `auth.require_totp` | `true` | Require a second factor (code or passkey) |
| `auth.session_idle` | `"30m"` | Sign out after this long without activity |
| `auth.session_max` | `"12h"` | Longest a normal session lasts |
| `auth.session_remember` | `"720h"` (30 days) | How long "Keep me signed in" lasts since last use |
| `auth.session_remember_max` | `"2160h"` (90 days) | Longest a remembered session lasts after sign-in |
| `[[files.roots]]` | your home folder, plus `/DATA` if it exists | Folders the file manager can open, each with a `name` and `path` |
| `files.show_mounts` | `true` | Also list mounted drives under Drives |
| `files.max_edit_size` | `4194304` (4 MiB) | Larger files open read-only |
| `docker.socket` | `/var/run/docker.sock` | Docker socket to manage (macOS also finds Colima and Docker contexts) |
| `metrics.interval` / `metrics.history` | `"1s"` / `"10m"` | How often live charts update and how much they keep |

Integrations (Prowlarr, Transmission, Plex, Jellyfin) are easiest to set up in
**Settings > Integrations**, where secrets are stored encrypted. Agent settings are
described in [MCP.md](MCP.md).

**Environment variables** override the file. Docker uses them instead of a
file, but they work for native installs too:

| Variable | Same as |
|---|---|
| `WARGO_CONFIG` | Path of the config file |
| `WARGO_LISTEN` | `listen` |
| `WARGO_USER` | `auth.user` |
| `WARGO_ORIGINS` | `auth.origins`, comma-separated |
| `WARGO_TRUSTED_PROXIES` | `auth.trusted_proxies`, comma-separated |
| `WARGO_DATA_DIR` | `data_dir` |
| `WARGO_FILES_ROOTS` | `files.roots`, as `Name=/path,Other=/path` |

Docker also uses `WARGO_HOST_ROOT` (where the host's `/` is mounted), which
the image sets for you. See [DOCKER.md](DOCKER.md#settings).

## Updating Wargo

- **Native:** run the install command again. Your config is kept and Wargo
  restarts on the new version.
- **Docker:** click **Update** on Wargo's row in Containers or Updates, or run
  `docker compose pull && docker compose up -d`. See
  [DOCKER.md](DOCKER.md#updating-wargo).
- **macOS:** `git pull`, then `make install-macos` again.

## Uninstalling

- **Native:** `curl -fsSL https://raw.githubusercontent.com/kushalpandya/wargo/main/install.sh | sh -s -- --uninstall`.
  This keeps `/etc/wargo` and `/var/lib/wargo`; add `--purge` to delete them.
- **Docker:** `docker compose down` (add `-v` to delete the data volume).
- **macOS:** `sh deploy/launchd/install.sh --uninstall` from the source
  folder. Add `--purge` to delete its config, data and logs.

## Passkey approvals (native, optional)

By default, admin actions (installing updates, stopping another user's
process, restarting the server and so on) ask for your sudo password. To
approve them with a passkey instead, turn on the small root helper
`wargo-privd`, which the installer already put in place:

```sh
sudo install -m 0644 /dev/stdin /etc/wargo/privd.toml <<EOF
allowed_uid = $(id -u)
origins = ["https://wargo.example.com"]
EOF
sudo systemctl enable --now wargo-privd
```

Use the same HTTPS address as in `auth.origins`. Then choose which passkeys to
trust in **Settings > Security > Admin approvals** (this asks for your sudo
password once). [`deploy/privd.toml`](../deploy/privd.toml) documents the other options.

## Building from source

You need Go 1.26+, Node.js 22.18+, a C compiler and the PAM headers (`pam` on
Arch, `libpam0g-dev` on Debian/Ubuntu, `pam-devel` on Fedora).

```sh
git clone https://github.com/kushalpandya/wargo && cd wargo
make                                   # web UI, bin/wargo and bin/wargo-privd
tar -czf /tmp/wargo_dev_linux_amd64.tar.gz --transform 's#^bin/##' \
  bin/wargo bin/wargo-privd LICENSE README.md config.example.toml deploy docs
sh install.sh --archive /tmp/wargo_dev_linux_amd64.tar.gz
```

For development with live reload, see [CONTRIBUTING.md](../CONTRIBUTING.md).

## Troubleshooting

| Problem | Fix |
|---|---|
| "Invalid username or password" with the right password | Check that `/etc/pam.d/wargo` exists (the installer adds it) and that your account is in `wheel`, `sudo` or `admin`. |
| "421 Misdirected Request" or "This address isn't allowed" | Add the address you use to `auth.origins` (Docker: `WARGO_ORIGINS`) and restart. |
| Live charts, the terminal or logs don't load behind a proxy | Add the public address to `auth.origins` and make sure the proxy passes WebSockets through. |
| "Passkeys require HTTPS" | Use the HTTPS address, not `http://<ip>:2207`. |
| Locked out (lost your phone or passkey) | On the server run `wargo admin reset-auth` (Docker: `docker exec wargo wargo admin reset-auth`). It removes passkeys, two-factor codes and sessions; then sign in with your password and set them up again. |
| Admin approval says sudo is blocked | Don't add `NoNewPrivileges=yes` to the service. sudo needs it off. |
| The service won't start | `journalctl -u wargo@$USER -e` shows why, usually a typo in the config. On macOS, read `~/Library/Logs/wargo/wargo.log`. In Docker, run `docker logs wargo`. |
| The installer says glibc or systemd is missing | Use the [Docker install](#docker-install). |
