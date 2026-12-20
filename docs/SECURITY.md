# Wargo security model

Wargo gives whoever signs in a terminal, the Docker socket and access to the
server's files. In practice that is root access, so treat Wargo like SSH: use
strong sign-in methods, keep it up to date, and ideally put an extra login
layer such as Cloudflare Access in front of it. This page explains what
protects you and what you should set up yourself.

## How to report a vulnerability

Please report vulnerabilities privately through a
[GitHub security advisory](https://github.com/kushalpandya/wargo/security/advisories/new),
not in public issues.

## At a glance

- Wargo runs as your admin account, never as a permanent root process (except
  in [container mode](#container-mode)).
- A native install listens only on `127.0.0.1:2207`. You publish it through
  an HTTPS proxy or tunnel.
- Requests must use a hostname Wargo knows, which blocks DNS rebinding
  attacks from malicious web pages.
- Exactly one admin account can sign in, with a passkey or with its password
  plus a second factor.
- Wrong passwords are slowed down by Wargo itself, without locking your
  account out of SSH or sudo.
- Every admin action asks for approval each time: your sudo password or a
  passkey.
- The file manager stays inside the folders you allow.
- Integration secrets are encrypted at rest and never sent to the browser.
- AI agents are off by default, and anything risky they ask for waits for
  your approval.
- Every change, sign-in and approval is written to the audit log.

## How Wargo runs

This section describes the native install. The Docker image works
differently, see [Container mode](#container-mode).

- **As your admin account.** Wargo runs as the admin account that signs in,
  not as root and not as a separate service user. That way the system can
  check your password, and files you create in the terminal or file manager
  belong to you.
- **On loopback only.** It listens on `127.0.0.1:2207` by default, so only
  the server itself can reach it. Put nginx, Caddy or cloudflared in front to
  use it from elsewhere (see
  [INSTALL.md](INSTALL.md#access-from-anywhere)).
- **Known hostnames only.** Every request must use an IP address,
  `localhost`, a private name (such as `.local`, `.lan` or `.home.arpa`), the
  server's own hostname, or a name listed in `auth.origins`. Anything else is
  refused, so a web page that points its own domain at your server can't
  talk to Wargo.
- **Proxies.** Forwarded client addresses are trusted only from the proxies
  listed in `auth.trusted_proxies`.
- **Strict browser headers.** Every response carries a content security
  policy without inline scripts, refuses to be framed, and turns on HSTS over
  HTTPS.
- **Few outside requests.** Wargo contacts the internet only for things you
  can see or switch off: your public IP, the weather on Home, app icons,
  container and OS update checks, and the integrations and app health checks
  you set up. Update checks and the weather can be turned off in Settings.
- **Installable app.** The browser keeps a copy of Wargo's own app files so
  the installed app opens quickly. It never stores your data: everything
  private always comes from the server, so signing out leaves nothing behind
  on the device.
- **Push notifications** are encrypted for your device, so the push service
  that delivers them can't read them. They contain only a short title and
  text (which can include names such as a container or torrent). A device
  stops receiving them as soon as the session that registered it ends.

## Signing in

Exactly one account can sign in (`auth.user`), and it must be in an admin
group (`wheel`, `sudo` or `admin`, detected automatically). There are three
ways in:

1. **A passkey.** It counts as two factors on its own. Passkeys are tied to
   the hostname you register them on and need HTTPS (or `localhost`), so list
   every public address in `auth.origins`.
2. **Your server password plus a two-factor code (TOTP).** Setting up a code
   is required on first sign-in while `auth.require_totp = true` (the
   default). Each code works only once.
3. **Your server password plus a recovery code.** You get ten single-use
   codes.

Once you have a second factor, a password alone never signs you in.

**Rate limiting.** Wargo checks passwords with its own minimal system login
rule, which deliberately leaves out the usual "lock the account after three
failures" behaviour. Otherwise anyone on the internet could lock you out of
SSH and sudo. Instead, Wargo slows attackers down itself:

- After three wrong passwords from one address, each further attempt waits
  longer, up to 15 minutes.
- At most 30 failures per minute are allowed across all visitors. Addresses
  that signed in successfully in the last 30 days, and passkey sign-ins, are
  exempt, so an attacker can't lock you out.
- Every failed attempt gets the same error and takes at least 3 seconds, so
  the response doesn't reveal whether the username was right.

**Sessions.** A session ends after 30 minutes of inactivity
(`auth.session_idle`) or 12 hours in total (`auth.session_max`). Tick **Keep
me signed in** to stay signed in for up to 30 days unused
(`auth.session_remember`) and 90 days in total
(`auth.session_remember_max`). This works only over HTTPS or on `localhost`,
and admin actions still ask for approval every time. Signing in again from
the same browser replaces its earlier session. You can review and end
sessions in Settings > Security.

**Locked out?** Run `wargo admin reset-auth` on the server. It removes
passkeys, two-factor codes, recovery codes and sessions, so you can sign in
with your password and set them up again.

## Admin actions without permanent root

Wargo never keeps root access. Actions that need it (stopping another user's
process, editing files owned by root, installing updates, compose updates,
restarting the server) ask for approval every time, in one of two ways:

- **Your sudo password (default).** The browser asks for it, sends it with
  that one request, and Wargo passes it to sudo and forgets it. It is never
  written to disk or to logs, and sudo never reuses an earlier approval.
- **A passkey, through the privileged helper (optional).** `wargo-privd` is a
  small root service you can install. It keeps its own list of trusted
  passkeys, asks for a passkey confirmation tied to the exact action, checks
  it itself, and then runs only commands from a fixed list. Even a
  compromised Wargo web process can't get root without your authenticator.

The work itself is done by a small part of Wargo that offers only a fixed set
of strictly checked operations. It never runs a shell and refuses symbolic
links in file paths. The root terminal (`sudo -i`) asks for your password
inside the terminal; Wargo never sees it.

## Files

The file manager only works inside the folders listed in `files.roots`.
Paths with `..`, absolute paths and symbolic links can't escape them, and
normal Linux permissions for your account still apply. Previews of uploaded
content are sandboxed, and HTML and SVG files are never run. Archive
extraction has size and file-count limits.

## Container mode

When Wargo runs from the Docker image ([DOCKER.md](DOCKER.md)), the model is
different:

- **Wargo is root** inside a privileged container that shares the host's
  processes, network and filesystem. Nothing separates Wargo from the host:
  if Wargo is compromised, the host is compromised as root. "No permanent
  root" does not apply. Sign-in, sessions, cross-site protection, headers,
  approvals and the audit log work as on a native install.
- **Startup check.** Wargo refuses to start unless it really is in that
  setup (root, host filesystem mounted, host process list shared).
- **Signing in.** The password is checked against the host's own account
  database. Only an admin group member can sign in, never `root`. By default
  that is the first regular member of `wheel`, `sudo` or `admin`, and Wargo
  logs which account it picked at startup.
- **Acting as you.** File actions, update checks, `docker compose` and
  terminals run with your account's permissions on the host, so they behave
  like a native install.
- **Approvals.** Every admin action still needs your account's password or a
  passkey, each time. `wargo-privd` is not used, because its promise can't
  hold when Wargo already is root.
- **Protecting itself.** Wargo asks before stopping or restarting its own
  container. To update itself, it starts a short-lived helper container with
  no network and no extra privileges that only recreates Wargo's container.
- **Network.** The image listens on `0.0.0.0:2207`, so it is reachable on
  your local network right away. Over plain HTTP your password and session
  can be seen by others on that network. Put HTTPS in front, or set
  `WARGO_LISTEN=127.0.0.1:2207` to keep it on the server only.

## Integrations

- **Encrypted secrets.** API keys, passwords and tokens for Prowlarr,
  Transmission, Plex and Jellyfin are encrypted with a key unique to your
  install. They are never sent to the browser or written to the audit log.
- **Secrets stay with their server.** A saved secret is only ever sent to the
  address it was saved for. To test or save a different address, you enter
  the secret again.
- **Import.** Wargo can read a key from a container's config folder (such as
  Prowlarr's or Plex's), but only for containers it detected itself, with
  your permissions, and without following symbolic links.
- **Jellyfin.** Wargo never reads Jellyfin's files. You paste its API key,
  and Wargo sends it only in a request header to the address you configured.
- **Posters and downloads.** Wargo fetches Plex and Jellyfin posters and
  Prowlarr download links itself, so the browser never needs those secrets.

## macOS

- Wargo runs as a LaunchAgent in your login session, so it only runs while
  you are logged in.
- Passwords are checked by macOS. Touch ID and smart cards are left out of
  Wargo's sign-in on purpose.
- To reach Desktop, Documents, Downloads, iCloud Drive or external drives,
  give `/usr/local/bin/wargo` Full Disk Access. You have to grant it again
  after every upgrade or rebuild.
- If Touch ID is enabled for sudo, an approval from another device waits for
  the Touch ID prompt on the Mac to time out before your password is used.
- Not available on macOS: OS updates, System Events, sensors and
  `wargo-privd`.

## AI agents (MCP)

AI agents can use a small set of Wargo tools over MCP. It is **off by
default**. An agent can look at the server, do a few everyday things, and ask
for admin actions that only you can approve. Its token works only for agent
tools, never for the web app. Agents get no terminal, no files, no power
actions and no access to Wargo's own settings. By default only clients on
your local network can connect. See [MCP.md](MCP.md) for details.

## Audit log

Sign-ins and sign-outs, account changes, every approved admin action and every
change Wargo makes (process signals, container actions, file changes,
terminal sessions, torrent actions, settings, upgrades) are logged with the
time, address, browser, result and approval method. Agent actions are marked
with the agent's name. Open it in System Monitor, Audit.

Known patterns of passwords, tokens and API keys are replaced with
`[redacted]` before anything is stored. Entries are kept for 180 days (at
most 50,000).

## Post-quantum cryptography

The connection that matters most is HTTPS between your browser and your
proxy. With a current proxy it already uses post-quantum key exchange, so a
recording of your traffic can't be decrypted later by a quantum computer (see
[INSTALL.md](INSTALL.md#access-from-anywhere)). In Wargo itself:

- Its own outgoing HTTPS requests use the hybrid post-quantum key exchange
  (`X25519MLKEM768`) whenever the other side supports it.
- Saved secrets use AES-256 encryption and tokens are stored as SHA-256
  hashes. These stay strong against quantum computers.
- Passkeys and push notifications use classical cryptography, as their
  standards require. Signatures are only at risk once a quantum computer
  exists, not from recordings made today. A recorded push could be decrypted
  later, but it holds only a title and a short line, never a secret.
  Post-quantum passkeys are not offered yet, because few authenticators
  support them.

## Known limitations

- `wargo-privd` asks for a passkey for each action, but a compromised web
  process controls what you see, so it could turn one approval into another
  operation from the helper's fixed list.
- In container mode nothing separates Wargo from the host.
- Correct rate limiting and audit addresses behind a proxy depend on the
  proxy sending `X-Forwarded-For` and on `auth.trusted_proxies`.
- Loopback is a trusted proxy by default, so another account on the same
  server could make its sign-in attempts look like they come from elsewhere.
  Remove loopback from `auth.trusted_proxies` if nothing on the server
  proxies Wargo.
- PDF previews are not sandboxed, because browsers' PDF viewers refuse to run
  in a sandbox.

## Recommendations

1. Put HTTPS in front of Wargo, and ideally Cloudflare Access or another
   login proxy.
2. Register a passkey, and keep your recovery codes somewhere offline.
3. Keep Wargo up to date.
4. Set `auth.trusted_proxies` to match your proxy setup.
5. Keep Transmission's download directory for downloads only if you let
   agents manage torrents.
6. Never turn on `dev.auth_bypass` on a server you expose. Wargo ignores it
   unless it listens only on `127.0.0.1`.
