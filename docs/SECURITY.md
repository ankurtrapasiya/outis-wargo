# Wargo security model

Wargo gives the person signed in a shell, the Docker socket and access to the
server's files. In practice that is root access. It is built so that putting
it on the internet behind an HTTPS proxy is reasonable, but treat it like
SSH: use strong sign-in methods, keep it up to date, and ideally add an extra
layer such as Cloudflare Access.

Please report vulnerabilities privately through a
[GitHub security advisory](https://github.com/kushalpandya/wargo/security/advisories/new),
not in public issues.

## How Wargo runs

This section describes the native install. See
[Container mode](#container-mode) for the Docker image.

- Wargo runs as **the admin account that signs in**, not as root and not as a
  separate service account. PAM (`pam_unix`) can only check the password of
  the account the process runs as, and running as you means files created in
  the terminal and file manager belong to you.
- Native installs listen on `127.0.0.1:2207` by default. Publish them through
  nginx, Caddy or cloudflared (see [REVERSE_PROXY.md](REVERSE_PROXY.md)). The
  Docker image listens on every interface (see
  [Container mode](#container-mode)).
- **Known hostnames only (DNS rebinding protection).** Every request must use
  a known hostname: an IP address, `localhost`, a single-word or private name
  (`.local`, `.lan`, `.home.arpa`, `.internal` and so on), the server's
  hostname, or one listed in `auth.origins`. Anything else gets HTTP 421, so
  a malicious web page that points its own domain at your server can't talk
  to Wargo.
- Forwarded headers are trusted **only** from `auth.trusted_proxies`. The
  visitor's address is the right-most `X-Forwarded-For` entry that isn't a
  trusted proxy.
- Strict headers on every response: CSP (`default-src 'self'`, no inline
  scripts), `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`,
  `Permissions-Policy`, COOP, and HSTS over HTTPS.
- **Requests to the internet** are limited to the following, each of which
  can be turned off or simply not used:
  - the public IP on Home and System → Network (`api.ipify.org`, falling
    back to `ipv4.icanhazip.com`), looked up while one of them is open and
    cached for 30 minutes;
  - the weather on Home (`api.open-meteo.com`, plus Open-Meteo's geocoding
    to find a place from the server's timezone or your search), looked up
    while Home is open and cached for 15 minutes. Turn it off in
    Settings → Appearance;
  - icon downloads from dashboard-icons;
  - container update checks against image registries, in the background
    every 6 hours by default. Change or turn them off in Settings → General;
  - OS update checks, which contact your distro's package mirrors in the
    background, daily by default. Change or turn them off in
    Settings → General;
  - launcher health checks and the integrations you set up (Prowlarr,
    Transmission, Plex and Jellyfin). Plex and Jellyfin are only contacted at
    the address you configure, read only: a health check about every 30
    seconds while Wargo is open in a browser, activity while Home's Activity
    card is open (at most every 10 seconds, failures included), and posters
    (cached in the browser for a day).
- **System Monitor → Events** reads the systemd journal on the server (as your
  account natively, as root in container mode), Docker's recent event
  history, and Wargo's own audit log. Nothing is sent anywhere.
- The systemd unit deliberately doesn't use filesystem sandboxing
  (`ProtectSystem`, `PrivateTmp` and similar), because it would also apply to
  every shell opened in the web terminal. It also leaves `NoNewPrivileges`
  off so sudo works when you approve an action.
- **Service worker.** Over HTTPS (or on `localhost`), the browser keeps a
  copy of Wargo's own app files (the HTML, scripts, styles, fonts and icons
  the sign-in page already loads without signing in) so the installed Home
  Screen app opens without waiting on the network. It never stores or answers
  anything under `/api/` or `/ws/`: data, downloads, logos and the terminal
  and event sockets always come from the server, so signing out leaves
  nothing private on the device. A new Wargo version replaces the stored copy
  the next time the app is opened or brought back to the foreground.
- **Notifications and push.** Wargo keeps a list of notifications (downloads,
  streams, container health, updates and full disks), and each
  category can be set to Off, In app, or In app and push. A push carries only
  a short title and text, which can include names such as torrent names,
  stream titles, container names and host names. It is encrypted for your
  device (RFC 8291), so the push service (Apple, Google or Mozilla) that
  delivers it cannot read it, and it is signed with a VAPID key (RFC 8292)
  that Wargo keeps sealed in its database. Only a fully signed-in session can
  register a device. A registration stops receiving pushes as soon as that
  session ends, whether you signed out, it went idle, expired, was revoked or
  was replaced. A sign-in with **Keep me signed in** keeps push working while
  you are away; any other sign-in, and its push, ends after the idle timeout
  (`auth.session_idle`, 30 minutes by default). Registrations the push
  service reports as gone (404 or 410) are deleted. Wargo sends only to the
  endpoint address the browser gave it, and does not follow redirects.

## Signing in

- Exactly one account can sign in (`auth.user`), and it must be in the admin
  group (`wheel` or `sudo`, detected automatically).
- Ways to sign in:
  1. **Passkey** (WebAuthn, with user verification). This counts as two
     factors on its own. Sign-in challenges are sealed tokens bound to the
     visitor's address and the running Wargo process, and each works only
     once. Nothing is kept per attempt, so a flood of sign-in attempts can't
     push out the owner's.
  2. **Server password plus a two-factor code (TOTP).** Setting up the code
     is required on first sign-in when `auth.require_totp = true` (the
     default); until then, the session can only reach the setup pages. Each
     code works only once.
  3. **Server password plus a recovery code.** There are ten single-use
     codes, stored hashed.
- Passwords are checked with Wargo's own `/etc/pam.d/wargo` service, which
  uses only `pam_unix` and **not** `pam_faillock`. Linux distributions
  usually lock an account after three wrong passwords; using that same setup
  would let anyone on the internet lock you out of SSH and sudo. Instead,
  Wargo slows down attempts before PAM is involved:
  - after three wrong passwords from one IPv4 address (or IPv6 /64), each
    further attempt waits longer, up to 15 minutes, counting attempts still in
    progress;
  - at most 30 failures per minute overall. Visitors who signed in
    successfully in the last 30 days, and passkey sign-ins, are exempt, so an
    attacker can't lock the owner out;
  - at most five second-factor guesses per password, and a correct password
    doesn't reset the wait until sign-in finishes;
  - every failed attempt gets the same generic error and takes at least
    3 seconds, whether or not the username was right, so timing doesn't reveal
    the admin's username. A correct password is not slowed down.
- Once you have a second factor, a password alone never signs you in.
- Sessions use 256-bit random tokens, stored only as SHA-256 hashes, in
  `HttpOnly; Secure; SameSite=Strict` cookies. They end after 30 minutes of
  inactivity or 12 hours in total (both adjustable). With **Keep me signed
  in** ticked at sign-in, a session instead ends after 30 days unused
  (`auth.session_remember`) or 90 days after sign-in
  (`auth.session_remember_max`), whichever comes first; admin actions still
  ask for approval every time. Its cookies are kept by the browser for up to
  400 days (the browsers' limit), but the server enforces the real expiry.
  **Keep me signed in** only applies over HTTPS or from the machine itself
  (`localhost`); on plain HTTP across a network the session ends as usual.
  A password-only session that still has to set up two-factor
  authentication is never remembered, and enabling two-factor
  authentication ends every other such session.
- Signing in again from the same browser replaces its earlier session,
  through a random device id in an `HttpOnly` cookie. Sessions from before
  device ids existed are cleaned up once, by matching browser and address.
  You can review and end sessions, one by one or all others, in Settings →
  Security.
- Cross-site request protection: every request that changes something must
  carry the session's token in `X-Wargo-CSRF` and, if present, an allowed
  `Origin`. WebSocket connections check `Origin` against the request's host
  and `auth.origins`.
- Passkeys are tied to the hostname you register them on, and need HTTPS (or
  `localhost`). List every public address in `auth.origins`.
- Locked out? On the server run `wargo admin reset-auth`. It removes
  passkeys, two-factor codes, recovery codes and sessions, so you can sign in
  with your password and set them up again.

## Admin actions: no permanent root

Wargo never keeps root access. Actions that need it (signalling another
user's process, editing files owned by root, installing updates, compose
updates, restarting the server) ask for approval every time:

- **sudo (default).** The browser asks for your password. It is sent once, in
  the `X-Wargo-Elevation` header of that one request, passed to
  `sudo -k -S` (so sudo never reuses an earlier approval) and then wiped. It
  is never written to disk or to logs. sudo's input carries only the
  password: payloads such as edited file content go to the root helper
  through a private temporary file in the data directory, readable only by
  Wargo's account. Attempts are slowed down, and sudo
  itself uses the normal `system-auth` rules, including `pam_faillock`.
- **Homebrew casks (macOS).** Homebrew runs as Wargo's own user, never as
  root. Some casks (`.pkg` installers, system services) make Homebrew call
  `sudo` itself, several times during one update, so for these the password
  is kept for the length of that update instead of one command. Wargo first
  checks it with `sudo -k -S`, then hands it to Homebrew's `sudo -A` through
  `SUDO_ASKPASS`: a small script in a private temporary folder that asks
  Wargo over a socket in the same folder. Wargo answers only processes
  started by that update, at most 64 times, and forgets the password and
  removes the folder when the update ends. Passkeys can't approve this,
  because Homebrew needs the password itself. Updates that need no password
  never ask for one.
- **Homebrew in container mode (Linux).** Wargo runs `brew` on the host
  through `nsenter` as the admin account, never as root, with a minimal
  environment (none of the container's variables). Linux has no casks, so
  no password is ever handed to it.
- **Passkey through `wargo-privd` (optional).** A small root service on a
  local socket. It keeps its own list of trusted passkeys (written once, with
  sudo approval), asks for a passkey confirmation tied to the exact action and
  target, checks it itself, and only then runs a command from a fixed list. So
  even a compromised Wargo web process can't get root without your
  authenticator. It checks the user of every connection, requires its program,
  settings and their parent folders to be owned by root, refuses package
  manager programs that root doesn't own, that others can change or that live
  in folders root doesn't own, and bare package manager names (it needs the
  full path), and opens upgrade log files itself so planted links can't
  redirect root's output. It only accepts upgrade logs directly in
  `/var/log/wargo`, `/var/lib/wargo` or `/run/wargo`. With a custom
  `data_dir` elsewhere, upgrades approved with a passkey can't write their
  log; approve upgrades with sudo there.
- Root work is done by `wargo helper <op>`, part of the same program, with a
  fixed set of strictly checked operations. It never runs a shell, keeps file
  operations inside their folder with `os.Root`, refuses symbolic links
  anywhere in a path, only reads regular files
  (without blocking), replaces files in one step without following links, and
  pins signals to the chosen process with a pidfd.
- The root terminal (`sudo -i`) asks for your password inside the terminal
  itself; Wargo never sees it.

## File manager

Every operation goes through Go's `os.Root` and stays inside the folders set
in `files.roots`; `..`, absolute paths and symlinks can't escape. Admin
actions on files refuse symbolic links anywhere in the path. Uploads are
sent in resumable pieces (so they fit Cloudflare's 100 MB limit), archive
extraction has size and file-count limits, previews are served with
`Content-Security-Policy: sandbox`, and HTML and SVG are never run as active
content. Named pipes and devices are never opened for reading, a rename never
replaces a file created in the meantime, and new names can't contain control
characters. You can browse mounted drives (including `/`), with normal Linux
permissions for your account.

## Container mode

When Wargo runs from the Docker image ([DOCKER.md](DOCKER.md)), it works
differently from a native install:

- **Wargo is root** inside a privileged container that shares the host's
  processes, network and hostname and mounts the host's whole filesystem.
  Nothing separates Wargo from the host: if the Wargo process is compromised,
  the host is compromised as root. "No permanent root" doesn't apply. What
  remains is the approval system below, plus the same sign-in, session,
  cross-site, header and audit protections as natively.
- **Startup check.** Wargo won't start unless it is root, the host's
  filesystem is mounted, it shares the host's process list (it compares
  `/proc/self/ns/pid` with the host's PID 1) and it can run commands in the
  host's environment with `nsenter`.
- **Signing in.** The container's PAM can't see the host's accounts, so the
  password is checked against the host's `/etc/shadow` with libxcrypt
  `crypt_r` (yescrypt, sha512crypt, bcrypt and others), using a constant-time
  comparison. Locked (`!` or `*`), password-less and expired accounts are
  refused; password ageing rules are not applied. The same slow-down, equal
  timing, two-factor codes, passkeys and recovery codes apply. Only a member
  of the admin group can sign in, never `root`. By default the account is the
  first regular (`uid >= 1000`) member of `wheel`, `sudo` or `admin`, and it
  is logged at startup.
- **Acting as you.** File manager requests and file jobs switch the
  thread's file access identity (fsuid, fsgid and groups) to your account,
  check the switch, and switch back afterwards. A thread that can't switch
  back is thrown away, never reused. So permissions match a native install.
  Update checks, `docker compose` and container shells run on the host as you,
  through `nsenter` with `setpriv` (or `su`). Host and root terminals use
  `su -l <user>` and the host's own `sudo -i`, which asks for your password in
  the terminal. The Root shell needs util-linux `setpriv` on the host:
  without it, it falls back to `su`, which drops the terminal sudo needs.
- **Approving admin actions.** sudo can't run inside the container, but every
  admin action (signalling another user's process, editing files you can't
  write, refreshing or installing updates, restarting the server, compose
  updates) still needs approval each time: either your account's password
  (sent once in the `X-Wargo-Elevation` header, checked against the host's
  shadow file, slowed down on failure, never stored) or a passkey
  confirmation tied to the action and target. The action then runs inside
  Wargo (the same strictly checked `wargo helper` operations) or on the host
  through `nsenter`. Every approval is logged with its method (`password` or
  `passkey`). `wargo-privd` isn't used: its promise (a compromised web
  process can't get root) can't hold when the process already is root.
- **Protecting itself.** Wargo recognises its own container. It asks you to
  confirm before stopping or restarting it, never recreates it directly,
  and never signals its own process or its init process.
- **Updating itself.** To update its own container, Wargo starts a helper
  container (`wargo-self-update`) that recreates it. The helper gets the same
  Docker socket access Wargo already has and nothing more: no network, no
  privileges and no other host files. It only ever runs from the image Wargo just
  pulled for its own image reference (the name and tag its container was
  created with), and only targets Wargo's own container.
- **Network.** The image listens on `0.0.0.0:2207` (on the host's network),
  so it is reachable on your local network right away. Over plain HTTP, your
  password and session are visible to others on that network. Put HTTPS in
  front, or set `WARGO_LISTEN=127.0.0.1:2207` to keep it on the server only.

## Integrations

API keys, passwords and tokens (Prowlarr, Transmission, Plex, Jellyfin) are
stored encrypted with AES-256-GCM, using a key unique to each install in
`<data_dir>/secret.key` (readable only by Wargo), and are never sent to the
browser or written to the audit log. Prowlarr download links contain the API
key, so Wargo keeps them on the server and gives the browser only anonymous
result IDs. A saved secret is only sent to the server it was saved for
(same scheme, host and port): testing another address needs the secret
entered again, and saving another address without one clears it.

"Import" reads a secret from a container's config folder only for a
container Wargo detected itself (Prowlarr's `config.xml`, Plex's
`Preferences.xml` from its `/config` mount), as your account. Nothing below
the mount's folder is followed if it is a symbolic link, neither the file
nor any folder on the way (each is opened relative to the previous one, so
it can't be swapped for a link in between). Jellyfin has nothing to import:
Wargo never reads a Jellyfin config file or database, and you paste its API
key. The key travels only in the `Authorization: MediaBrowser Token="..."`
header to the address you configured. Posters for Plex and Jellyfin are
fetched by Wargo through `/api/media/thumb`, only for an allowlist of image
paths, so the browser never needs either secret.

## macOS

- **Runs as you.** Wargo is a LaunchAgent in your login session, so it only
  runs while you are logged in. There is no system-wide service.
- **Passwords.** Sign-in is checked by `pam_opendirectory`. Directory Services
  may slow down repeated failures, and Wargo's own throttling still comes
  first. `/etc/pam.d/wargo` leaves out Touch ID and smart cards on purpose.
- **Signals.** macOS has no pidfd, so Wargo checks the process start time and
  then calls `kill(2)`. That leaves a microsecond window in which a pid could
  be reused.
- **Privacy permissions (TCC).** A shell or the file manager started from a
  terminal inherits that terminal's permissions. Under launchd Wargo has only
  its own, so Desktop, Documents, Downloads, iCloud Drive and external drives
  need Full Disk Access for `/usr/local/bin/wargo`. This is optional, and your
  organisation's device management may not allow it. The grant is tied to the
  binary, so it has to be given again after every rebuild or upgrade.
- **Paths.** `/etc`, `/tmp` and `/var` are links into `/private`, so admin
  file actions there need the `/private/...` path.
- **sudo and Touch ID.** If `pam_tid.so` is enabled in
  `/etc/pam.d/sudo_local`, sudo shows a Touch ID prompt on the Mac first. A
  remote admin approval waits for that prompt to time out before your password
  is used.
- **Not available:** OS updates, System Events, sensors and `wargo-privd`.

## Agents (MCP)

Wargo can let AI agents use a small set of tools over MCP. It is **off by
default**. See [MCP.md](MCP.md) for how to use it. The model, in short: an
agent can look at the server, do a few everyday things, and ask for admin
actions that only you can approve.

- **Tokens** are 256-bit random values, stored only as SHA-256 hashes and
  shown once when the agent is created. Each belongs to one agent with an
  access level (read, operate or admin), and revoking it takes effect on the
  next request. A token is accepted **only on `/mcp`**: it can't sign in to
  the web app or reach any other route, and a signed-in session can't be
  made from one.
- **Throttling.** Wrong tokens are slowed down per client address like wrong
  passwords, using the same style of failure budget (and while an address is
  blocked even the right token waits). Tokens never appear in logs or in
  errors. Behind a proxy, set `auth.trusted_proxies` so each client is seen by
  its own address.
- **Network rule.** By default only the local network (loopback, private and
  link-local addresses, plus `mcp.allowed_networks`) can connect. A request
  that carries any forwarding header from a peer that isn't a trusted proxy
  is not treated as local. A proxy on the same machine that adds no
  forwarding headers still looks local; the setting **Anywhere** removes the
  rule altogether and leaves the token as the only gate. Known-hostname and
  `Origin` checks apply as everywhere else.
- **Tools only reach the private API through a fixed list.** Each tool names
  the few routes it may call, and nothing else is reachable. Every call
  checks the agent's level again, so a lowered level or a revoked agent stops
  working at once.
- **Approvals.** Admin actions (OS updates, Homebrew updates, container
  updates) never run when the agent asks. Wargo stores the exact request and
  waits for you in the web app, which replays that stored request only when
  you approve it. A request can't be changed after it is made, expires after
  the time limit (15 minutes by default), and is dropped if Wargo restarts
  (its notification is then marked as dealt with). Revoking an agent denies
  its waiting requests. It is checked again when you approve: if the agent
  was revoked, MCP turned off or the agent's level lowered meanwhile, nothing
  runs. An agent asking again for the same action while it waits gets the
  same request back, and each agent may have at most 10 requests waiting (50
  for all agents), so a looping agent can't flood your phone. Approving counts
  as you doing the action, so the usual approval applies, a sudo password or a
  passkey, and a plain click only where the web app asks for nothing. **Your
  credentials never pass through the agent**: the password or passkey goes
  from your browser to Wargo, and the approval endpoints refuse a request made
  with an agent token.
- **Text from tools is untrusted.** Container names, log lines, process
  command lines, torrent names and notification text can be written by
  someone else. Tools trim and cap them, mask secrets in logs, command
  lines, events and job text (including `--token value` style flags and
  `wargo_` tokens), and label them as data in their descriptions, but an agent that follows instructions
  hidden in them can still be misled. That is why the actions an agent can
  start are few, reversible where possible, and the dangerous ones wait for
  you, with one exception: an operate agent can delete a torrent's files
  without approval, as you can from the web app.
- **Deleting torrent files.** Removing a torrent with its data deletes every
  file its metadata names in Transmission's download directory, whether
  Transmission downloaded it or it was already there. Since an operate agent
  can also add torrents, a misled agent could add a crafted torrent that
  names existing files and then delete them. Transmission keeps this inside
  the download directory, so keep that directory for downloads only. The
  tool takes the torrent's info hash, never its numeric id, because
  Transmission renumbers torrents when it restarts.
- **Never exposed:** the terminal, the file manager, power actions, removing
  conflicting packages during an OS upgrade, updating or stopping Wargo's own
  container, and Wargo's own settings, accounts and passkeys.
- **Audit.** Every tool call is logged with the agent and tool as source
  **agent**. Read calls are folded into one entry with a count. Refused calls
  (a wrong or revoked token, with the client address and never the token; a
  tool the agent's level or the host does not allow) are logged as
  `mcp.refused`, folded the same way. An admin request is linked to its
  action and to your approval or denial.

## Audit log

Sign-ins and sign-outs, account changes, every approved admin action and every
change Wargo makes (process signals, container actions, file changes, terminal
sessions, torrent actions, setting changes, upgrades) are logged with the time,
visitor IP, browser, result and approval method. See System Monitor → Audit.

To help diagnose problems later, each entry also keeps:

- **Who or what did it:** you (a request from a browser), Wargo itself
  (background checks, push delivery, start and stop), or the end of a job you
  started earlier. A job's end entry links to the request that started it,
  even when Wargo restarted in between.
- **Context:** a short tag for the session, the request's route and ID (also
  sent as the `X-Request-ID` response header and written to Wargo's own log),
  Wargo's version and how long the action took.
- **Why it failed:** a stable error code, and for failed commands, upgrades
  and crashes the last lines of their output (at most 80 lines or 8 KB). The
  full log of an upgrade can be opened from its entry while Wargo still keeps
  the file.

Background checks and push delivery are logged when they start failing, when
the reason changes and when they work again, not on every run. Before anything
is stored, known patterns of passwords, tokens and API keys (in URLs, headers,
command-line options, details and output) are replaced with `[redacted]`. This
is a safety net, not a guarantee, so features also keep secrets out of what
they log. A failed admin file operation never keeps its output, since for a
read that would be the file's content.

## Recommendations

- Put Cloudflare Access (or another login proxy) in front.
- Register a passkey, and keep your recovery codes somewhere offline.
- Keep `dev.auth_bypass` off. Wargo ignores it unless it listens only on
  `127.0.0.1`, but never turn it on for a server you expose.

## Security review (alpha)

Before the first public alpha, the whole code base was reviewed with these
attackers in mind:

- anyone on the internet without a session;
- someone who knows the password but not a second factor;
- a hostile web page open in the admin's browser (cross-site requests,
  cross-site WebSockets, DNS rebinding);
- a malicious container image, registry, indexer, file name, archive or
  torrent;
- another user without admin rights on the same server.

Highlights of what was fixed:

- DNS rebinding protection (known hostnames only) and `Origin` checks on
  every request that changes something and every WebSocket connection.
- No session from a password alone once a second factor exists, and stricter
  throttling that can't be used to lock the owner out (see
  [Signing in](#signing-in)).
- Root helper: strict PID parsing (a wrapped value could have meant "every
  process"), signals pinned with pidfds, non-blocking file reads, link-safe
  writes in one step, and checked compose arguments.
- wargo-privd: ownership checks on the whole folder chain, and upgrade logs
  opened by the service itself.
- Requests made by the server: icon URLs from container labels can only reach
  public addresses (checked when connecting); the Prowlarr API key is never
  sent along a redirect to another host; compose labels inherited from an
  image are ignored for updates.
- Files: hangs on pipes and devices, rename races, trash loops with long
  names, upload and zip limits; config imports don't follow symlinks anywhere
  below the container's config folder.
- Limited growth: the audit log keeps 180 days or 50,000 entries at most, and
  about 32 MB of command output in total (checked at start and every 500
  entries; the oldest output goes first), and fields, event and job buffers
  have size limits.
- Builds: release binaries need only glibc 2.28 and libpam; CI actions are
  pinned to exact commits with minimal permissions; releases include
  `SHA256SUMS`; `govulncheck` reports nothing with Go 1.26.10.

**Remaining risks** we accept for now:

- wargo-privd promises "no root without a passkey confirmation for each
  action". A compromised web process controls what you see, though, so it
  could turn one approval into any operation on the helper's fixed list.
- In container mode nothing separates Wargo from the host.
- Correct throttling and audit IPs behind a proxy depend on the proxy setting
  `X-Forwarded-For`.
- On a native install, any program on the server can connect to Wargo's
  loopback port and send its own `X-Forwarded-For`, because loopback is a
  trusted proxy by default. Another local account can therefore make its
  sign-in attempts look like they come from another address. Remove loopback
  from `auth.trusted_proxies` if nothing on the server proxies Wargo.
- Signed-in users may see internal error text in API errors.
- PDF previews are served without the `sandbox` CSP rule, because browsers'
  PDF viewers refuse to run in a sandbox.
- Container base images are pinned to a Debian release, not an exact image
  digest, so rebuild them regularly.
