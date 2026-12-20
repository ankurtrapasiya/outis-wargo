# Contributing to Wargo

Thanks for helping! Bug reports, ideas and pull requests are all welcome. For
security issues, please open a private
[security advisory](https://github.com/kushalpandya/wargo/security/advisories/new)
instead of a public issue.

## Development setup

You need:

- Go 1.26 or newer
- Node.js 22.18 or newer
- A C compiler and PAM headers: `pam` on Arch, `libpam0g-dev` on Debian and
  Ubuntu, `pam-devel` on Fedora. On macOS, install the Xcode Command Line
  Tools (`xcode-select --install`) instead.

`.tool-versions` pins the exact Go and Node.js versions (CI uses it too). With
mise, run `mise install` once and they apply inside the repo only.

Then start the dev server:

```sh
git clone https://github.com/kushalpandya/wargo && cd wargo
scripts/dev.sh    # or: make dev
```

This runs the backend on 127.0.0.1:2207 and the web app with live reload on
http://127.0.0.1:5173. Open the second address. Output is prefixed `[api]` and
`[web]`, and Ctrl+C stops both. Restart the script after changing Go code.

The first run installs the web dependencies and creates `dev.local.toml`
(git-ignored). It turns on a sign-in bypass so you land straight in the app.
Wargo only honours that bypass while it listens on 127.0.0.1.

To test from a phone or another computer, run `scripts/dev.sh --lan` (or
`make dev ARGS=--lan`). The app is then served on your local network and
everyone, including you, signs in with a real account password. On macOS
that needs the PAM file once:
`sudo install -m 0644 deploy/pam/wargo-macos /etc/pam.d/wargo`.

`make` builds the web app and the binaries into `bin/`.

## Running tests

```sh
go vet ./...
go test ./...
cd web && npm run typecheck && npm test
```

`make test` runs the Go and web tests together.

## Pull request checklist

- [ ] `go vet` and `go test` pass.
- [ ] `npm run typecheck` and `npm test` pass in `web/`.
- [ ] For UI changes, you checked the page on a phone-sized screen and in both
  light and dark themes. Two helpers use your installed Chrome (set `CHROME`
  to its path if it isn't `/usr/bin/google-chrome-stable`), run from `web/`:
  - `node scripts/shot.mjs <url> <out-prefix>` takes screenshots at phone,
    tablet and desktop sizes in both themes.
  - `node scripts/audit.mjs <url>` checks layout and accessibility.
- [ ] User-facing text and docs are updated if behaviour changed.
- [ ] Each commit does one thing and has a clear message (see below).

## Testing on Linux from a Mac

Wargo builds and runs on macOS, but container mode and several Linux features
are only exercised on Linux. Create a Colima profile that mounts only this
repo, then use the helper script:

```sh
colima start -p wargo --cpu 4 --memory 4 --disk 40 --mount "$PWD"
scripts/colima-dev.sh test      # go vet and go test -race on Linux
scripts/colima-dev.sh deploy    # rebuild and restart a wargo container
scripts/colima-dev.sh logs      # follow its output
```

Data is kept in the `wargo-data` volume, and your Mac's Docker context is
left untouched.

## Guidelines

- **Keep it light.** Wargo should stay a single small binary that uses little
  memory. Only add a dependency when it is clearly worth it.
- **Never keep root access.** Anything that needs root goes through the
  approval flow, which asks the user each time.
- **Be careful with files and commands.** File operations stay inside the
  allowed folders, and commands are built as lists of arguments, never as
  shell strings.
- **Reuse the UI kit.** Use the shared components and theme colours instead
  of fixed colours, and keep every page usable on a phone.
- **No em or en dashes** in user-facing text or docs. Use a comma, a colon,
  parentheses or two sentences instead.
- **Commit messages** start with a short title in sentence case that reads as
  a command, with no trailing period: "Add Jellyfin beside Plex behind a
  shared media API", "Show drive health and TRIM in the Storage card". Use
  the body to explain why.

## Project layout

```
cmd/wargo         the main binary (web server, helper, admin commands)
cmd/wargo-privd   optional root helper for passkey approvals
internal/         one package per feature (files, docker, term, pkg, ...)
web/              the React app, built into the binary
deploy/           systemd, launchd, PAM, Docker and proxy examples
docs/             guides for installing, Docker, security and agents
```

[AGENTS.md](AGENTS.md) describes the architecture in detail.

By contributing, you agree that your contributions are licensed under the
[AGPL-3.0](LICENSE).
