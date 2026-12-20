# Running Wargo in Docker (container mode)

Wargo can run from a container image instead of a native install. This is
called container mode. You get the same features as a native install: system
stats, processes, terminal, files, OS updates, the Containers page and sign-in
with your server account. Wargo does this by looking at the server through a few deliberate
openings in the container.

The trade-off is simple: **this container is not a sandbox.** It runs
privileged, shares the server's processes, network and hostname, and mounts
the server's whole filesystem. It is effectively root on the server, so
anyone who controls Wargo controls the server. Choose container mode because
you like managing apps with Docker, not because you expect extra isolation.
Protect it exactly like a native install (see [SECURITY.md](SECURITY.md)):
strong sign-in, HTTPS in front, and ideally a login proxy.

## Quick start

Save this as `compose.yaml` in a new folder (it's a shorter copy of
[deploy/docker/compose.yaml](../deploy/docker/compose.yaml), which has comments
for every optional setting):

```yaml
services:
  wargo:
    image: ghcr.io/kushalpandya/wargo:${WARGO_TAG:-latest}
    container_name: wargo
    restart: unless-stopped
    privileged: true
    pid: host
    network_mode: host
    uts: host
    volumes:
      - /:/host
      - /var/run/docker.sock:/var/run/docker.sock
      - wargo-data:/data
    environment:
      WARGO_HOST_ROOT: /host
      WARGO_USER: ${WARGO_USER:-}
volumes:
  wargo-data:
```

Start it from that folder, naming the server account you want to sign in with:

```sh
WARGO_USER=$USER docker compose up -d
docker logs wargo    # shows the account in use and any setup problem
```

Open `http://<server-ip>:2207` and sign in with that account's password. Then
set up a two-factor code, just like a native install. You can add a passkey
later in **Settings > Security**.

The step-by-step install is in [INSTALL.md](INSTALL.md#docker-install).

**Port and HTTPS.** The container listens on port 2207 on every network
interface, over plain HTTP. That is fine on a trusted home network, but your
password travels unencrypted, and passkeys and terminal copy and paste need
HTTPS (or `localhost`). To reach Wargo from outside, put HTTPS in front as
described in [Access from anywhere](INSTALL.md#access-from-anywhere). You can
also keep Wargo on the server only with `WARGO_LISTEN=127.0.0.1:2207` and
reach it through a proxy, a tunnel or `ssh -L 2207:127.0.0.1:2207 <server>`.

**Image tags.** Each release has its own tag (for example `v1.4.0`). `latest`
is the newest stable release and `next` is the newest release including
pre-releases. To stay on one version, set `WARGO_TAG=v1.4.0`. Images are
built for amd64 and arm64.

## Settings

Environment variables are enough to run Wargo. If `/data/config.toml` exists
(same format as [config.example.toml](../config.example.toml)), Wargo reads it
too, and environment variables win over the file.

| Variable | What it does | Default |
|---|---|---|
| `WARGO_HOST_ROOT` | Where the server's `/` is mounted. Setting it turns on container mode. | `/host` (set in the image) |
| `WARGO_USER` | The server account that can sign in. Must be a regular admin account, not root. | first regular member of `wheel`, `sudo` or `admin` |
| `WARGO_LISTEN` | Address and port to listen on | `0.0.0.0:2207` |
| `WARGO_ORIGINS` | Your public addresses, comma-separated, for example `https://wargo.example.com`. Needed for every public hostname you use; Wargo refuses unknown hostnames to block DNS rebinding. IP addresses, `localhost`, the server's hostname and `.local` or `.lan` names work without it. | none |
| `WARGO_TRUSTED_PROXIES` | Address ranges (CIDRs) of proxies whose forwarded headers Wargo trusts, for example `127.0.0.1/32` | none |
| `WARGO_FILES_ROOTS` | Folders shown in Files, as `Name=/path,Other=/path` (paths on the server) | your home folder, plus `/DATA` if it exists |
| `WARGO_DATA_DIR` | Where the database and keys are kept | `/data` (set in the image) |
| `WARGO_CONFIG` | Path of the optional config file | `/data/config.toml` |

**Locked out?** Run `docker exec wargo wargo admin reset-auth`. It removes all
passkeys, two-factor codes and sessions, so you can sign in again with your
password.

### Changing the port

Wargo uses the host's network directly, so a `ports:` mapping in the compose
file has no effect. The port is part of `WARGO_LISTEN`, which defaults to
`0.0.0.0:2207`. To use another port, change the port number in that line of
the compose file, or set `WARGO_LISTEN` in a `.env` file next to it, then run
`docker compose up -d`. The health check follows the new port. A compose file
you downloaded before this line was added works the same way: add
`WARGO_LISTEN` under `environment:`.

## Why each run option is needed

| Option | Why Wargo needs it |
|---|---|
| `privileged: true` | To run commands on the server itself and to act as your account when it touches files. |
| `network_mode: host` | To show network stats and to listen on the server's own address. |
| `pid: host` | To see the server's processes and stop or signal them. |
| `uts: host` | To show the server's real hostname. |
| `/:/host` | To reach your files, the server's accounts (for sign-in), system stats, OS details and package databases. |
| `/var/run/docker.sock` | To power the Containers page, suggest apps for the launcher and detect integrations. |
| `wargo-data:/data` | To keep Wargo's database, keys and settings across container updates. |

Wargo checks these when it starts and stops with a clear message if one is
missing, for example "not in the host PID namespace: set pid: host".

## How it differs from a native install

Day to day, it looks and works the same. A few things happen differently
behind the scenes:

- **Sign-in** checks your password against the server's own accounts, not the
  container's.
- **Admin actions** (root shell, OS upgrades, changes outside your files) are
  approved with your account password or a passkey, since sudo can't help
  inside a container.
- **Files** are read and written as your account, so permissions match a
  native install and new files belong to you. The trash lives on the server
  in `~/.local/share/wargo/trash`.
- **Terminal** opens a real login shell on the server as your account. The
  root shell asks for your password through sudo, as it would natively.
- **OS upgrades** run on the server, so they keep going even if Wargo
  restarts in the middle.

The technical details are in [AGENTS.md](../AGENTS.md).

## Updating Wargo

When a new image is out, click **Update** on Wargo's own row in Containers or
Updates. Wargo pulls the new image and hands the update to a small helper
container named `wargo-self-update`. The helper recreates Wargo with the same
settings and waits for it to report healthy. If the new version fails to
start, the helper brings the old one back. Wargo is down for a short moment,
then the page reconnects and shows the result. "Update all" never includes
Wargo itself.

If the button isn't offered or something goes wrong, update from the server,
in the folder with your compose file:

```sh
docker compose pull && docker compose up -d
```

If Wargo doesn't come back at all, `docker logs wargo-self-update` shows what
happened.

## Limitations

- Accounts from LDAP, SSSD or systemd-homed (not in `/etc/passwd` and
  `/etc/shadow`) can't sign in. Use a local account.
- Stopping or restarting the container closes open terminal sessions,
  including tmux sessions Wargo started. Wargo asks you to confirm first.
- The server needs a modern Linux kernel. Account switching works best with
  util-linux `setpriv`, which Debian, Ubuntu, Arch, Fedora and openSUSE
  include; otherwise Wargo falls back to `su`.

## Building the image yourself

From a clone of the repository:

```sh
docker build -t wargo:local .
docker run --rm wargo:local version
```

Then set `image: wargo:local` in your compose file.
