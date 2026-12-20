<p align="center">
  <img src="web/public/favicon.svg" width="64" height="64" alt="">
</p>

<h1 align="center">Wargo</h1>

<p align="center">
  A fast, single-binary control panel for your homelab server.
</p>

<p align="center">
  <a href="https://kushalpandya.github.io/Wargo/">Demo</a> ·
  <a href="#quick-start">Install</a> ·
  <a href="#documentation">Docs</a> ·
  <a href="https://github.com/kushalpandya/wargo/releases">Releases</a>
</p>

<p align="center">
  <img src="docs/images/hero.png" width="900" alt="Wargo's Home page with apps, system tiles and recent activity">
  <br>
  <sub>Home, shown in the light and dark themes.</sub>
</p>

Wargo is a web control panel for the server in your homelab (Linux, or a
Mac). It is one program that runs as your own admin account, and it lets you
watch the server, manage containers, open a terminal, browse files and
install updates from any browser. It is made for people who run a home
server and would rather click than SSH in for everyday jobs.

Try it first in the [demo](https://kushalpandya.github.io/Wargo/): sign in
with `demo` / `demo`.

## Features

### See what's happening

- **Home:** your apps, CPU, memory, network and disks at a glance, plus
  recent activity such as installed updates, finished downloads and who is
  watching what.
- **System Monitor:** live charts per CPU core, sensors, drives with health
  checks, a process list, recent errors and warnings, and Wargo's audit log.
- **Notifications:** a bell with recent events, and optional push to your
  phone or browser, chosen per category.

### Manage the server

- **Containers:** status, logs and live usage. Start, stop or restart them,
  and update images in one click, rolled back if the update fails.
- **Updates:** container images, OS packages and Homebrew in one place,
  installed only when you choose, with progress shown on the page.
- **Files:** a full file manager with split view, bookmarks, uploads,
  previews and a code editor.
- **Terminal:** real shells in your browser, in tabs, including root and
  container shells.

### Your media and downloads

- **Plex and Jellyfin:** see what is playing right now on Home.
- **Prowlarr:** search all your indexers from one box.
- **Transmission:** add torrents, follow downloads and clear finished ones
  automatically.

Wargo finds these apps for you, whether they run in containers or natively.

### Apps and agents

- **Apps:** shortcuts to your other self-hosted services, as large or small
  tiles, with online checks.
- **AI agents:** let Claude Code and other MCP clients check on your server
  and do everyday tasks. Admin actions wait for your approval. Off by
  default.

Light and dark themes with a choice of accent colours. Works on phones and
installs as an app. Uses about 25 MB of memory.

## Quick start

On the server, as your normal user (one that can use sudo):

```sh
curl -fsSL https://raw.githubusercontent.com/kushalpandya/wargo/main/install.sh | sh
```

Then open **http://127.0.0.1:2207** on the server and sign in with your
usual Linux username and password. Wargo asks you to set up a two-factor code
on your first sign-in; you can add a passkey later in **Settings > Security**.

- **Docker:** run Wargo as a container instead. See
  [Docker install](docs/INSTALL.md#docker-install).
- **macOS:** build it locally and run it as a LaunchAgent. See
  [macOS](docs/INSTALL.md#macos).
- **From anywhere:** put Wargo behind HTTPS (Cloudflare Tunnel, Caddy or
  nginx) to use it from your phone or laptop. See
  [Access from anywhere](docs/INSTALL.md#access-from-anywhere).

## Architecture

```mermaid
flowchart LR
  B["Browser or phone<br>(web app, push)"]
  A["AI agents (MCP)"]
  P["HTTPS proxy<br>or tunnel"]
  subgraph W["Wargo (one program)"]
    UI["Web app, API<br>and live updates"]
    DB[("Settings store<br>(secrets encrypted)")]
  end
  subgraph H["Your server"]
    D["Docker"]
    F["Files and terminal"]
    U["System packages<br>and Homebrew"]
    S["Services and sensors"]
  end
  I["Prowlarr, Transmission,<br>Plex, Jellyfin"]
  R["Admin actions<br>(approved each time)"]

  B --> P
  A --> P
  P --> UI
  UI --- DB
  UI --> H
  UI --> I
  UI --> R --> H
```

Your browser talks to Wargo through an HTTPS proxy or tunnel. Wargo serves
the web app, answers its requests and streams live data (charts, logs,
terminals) back over a WebSocket. Everyday work runs as your own account,
and anything that needs root asks you to approve it with your sudo password
or a passkey, one action at a time.

**Tech stack**

| Part | Built with |
| --- | --- |
| Server | Go 1.26, a single binary with the web app built in |
| Storage | SQLite (pure Go driver), secrets sealed with AES-256-GCM |
| Live data | WebSockets for charts, logs, terminals and notifications |
| Web app | React 19, TypeScript, Vite, TanStack Query, Tailwind CSS, Radix UI |
| In the browser | xterm.js terminal, CodeMirror editor, uPlot charts, installable app with Web Push |
| Sign-in | The host's own accounts (PAM, or the shadow file in container mode), TOTP, passkeys (WebAuthn) |
| AI agents | Model Context Protocol (official Go SDK) |

## Security overview

- Sign in with your server account plus a two-factor code, or with a passkey.
- Wargo never keeps root access. Each admin action asks for your approval.
- Integration keys and other secrets are stored encrypted.
- Wrong passwords are slowed down, so they can't lock your account.
- Every admin action is recorded in the audit log.

Read more in [SECURITY.md](docs/SECURITY.md).

## Documentation

| Guide | What it covers |
| --- | --- |
| [Install](docs/INSTALL.md) | Native, Docker and macOS installs, HTTPS access, configuration |
| [Docker](docs/DOCKER.md) | Running Wargo as a container and what that gives it |
| [Security](docs/SECURITY.md) | How Wargo signs you in, handles root and protects your data |
| [AI agents](docs/MCP.md) | Connecting MCP clients, permission levels and approvals |
| [Contributing](CONTRIBUTING.md) | Building Wargo, running tests and sending changes |

## Status

Wargo is on the **1.4** release line and in daily use on the author's own
server. See what changed in [Releases](https://github.com/kushalpandya/wargo/releases),
and send feedback or bug reports to
[issues](https://github.com/kushalpandya/wargo/issues).

## License

[AGPL-3.0](LICENSE)
