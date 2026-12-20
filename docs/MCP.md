# Wargo for AI agents (MCP)

Wargo can let an AI agent look at your server and, if you allow it, do a few
things on it. The agent talks to Wargo over
[MCP](https://modelcontextprotocol.io) (the Model Context Protocol), the
common way coding assistants and agent tools use outside tools. You decide
which agents exist and what each may do, and you approve anything that needs
admin rights yourself, every time.

This is off until you turn it on. Nothing here changes how you use Wargo
yourself.

This page is about agents using Wargo. For agents working on Wargo's own
code, see [AGENTS.md](../AGENTS.md).

## Turn it on

1. Open **Settings > General** and turn on the switch in the header of the
   **Agents (MCP)** card.
2. Note the **URL** the card shows. It is your Wargo address followed by
   `/mcp`, for example `https://wargo.example.com/mcp`.
3. Under **Access**, choose where agents can connect from:
   - **Local network only** (default): this machine and private addresses
     (`127.0.0.1`, `10.x`, `172.16-31.x`, `192.168.x`, IPv6 local addresses).
   - **Anywhere**: any address that can reach Wargo, as long as it has a
     valid token. Use this when agents reach Wargo through your tunnel or
     proxy.
4. Optionally change the **approval timeout** (1 to 60 minutes, 15 by
   default): how long an admin request waits for you.

Turning the switch off refuses the next request from every agent, even on
open connections. Your settings and agents are kept for next time.

Good to know:

- If your private network uses other ranges (a VPN such as Tailscale, for
  example), add them to the config file so they count as local:

  ```toml
  [mcp]
  allowed_networks = ["100.64.0.0/10"]
  ```

- With **Anywhere** behind a tunnel or proxy, set `auth.trusted_proxies`
  (see [INSTALL.md](INSTALL.md#access-from-anywhere)) so Wargo sees each
  client's real address. Otherwise every request seems to come from the
  proxy, which weakens the slowdown of wrong tokens.
- A proxy on the same machine that adds no forwarding headers looks like a
  local client, so **Local network only** lets it through.
- If Cloudflare Access or another login proxy protects Wargo, agents can't
  pass its login page. Let them through for the `/mcp` path (for example
  with an Access service token), or keep them on your local network.

## Connect an agent

Choose **Connect an agent** under **Authorized agents** in Settings > General,
and fill in:

- **A name**, such as "Claude Code on my laptop". It appears in the audit log.
- **An access level** (see [Access levels](#access-levels)).

Wargo then shows the agent's **token** once. Copy it now: it can't be shown
again, because Wargo keeps only a hash of it. If you lose it, revoke the
agent and connect it again.

You can rename an agent, change its level or revoke it in the same list. A
revoked token stops working on the next request. A changed level applies to
the next tool call (an agent that is already connected may still list its
old tools until it reconnects, but it can't call anything its new level
doesn't allow).

### Claude Code

Run this where the agent runs, with your address and token:

```sh
claude mcp add --transport http wargo https://wargo.example.com/mcp --header "Authorization: Bearer <token>"
```

### Other agents

Most MCP clients accept a JSON list of servers. Adjust the address and token:

```json
{
  "mcpServers": {
    "wargo": {
      "type": "http",
      "url": "https://wargo.example.com/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Other agent tools (OpenCode, Pi, Hermes, OpenClaw and so on) use the same
address and the same `Authorization: Bearer <token>` header. Check their
documentation for where the setting goes.

### Tell the agent to use it

Agents pick tools more reliably when their standing instructions mention
them. Add a line like this to the agent's instructions (for Claude Code, its
`CLAUDE.md`):

```
For anything about <hostname>, use the Wargo tools first.
```

The dialog that shows the token includes this line with your server's name
filled in.

## Access levels

Each agent has one level. A higher level includes everything below it.

| Level | What the agent can do |
| --- | --- |
| **Read only** | Look at the system, containers, services, updates, torrents, media and notifications. Changes nothing. |
| **Everyday actions** | Also start, stop or restart containers; add, start, stop or remove torrents (and delete their files); check for updates; ask a process to stop. None of these need admin rights. |
| **Admin requests** | Also ask to install OS or Homebrew updates and to update a container. Each request waits for your approval. |

Tools for Docker, Transmission, Prowlarr, Plex, Jellyfin, services, package
updates or Homebrew only appear when that feature is available on your
server.

## Approvals

Admin tools (`apply_os_updates`, `upgrade_homebrew`, `update_container`)
never run when the agent calls them. The agent gets a pending request, and
you are told in three ways:

- a notification in the bell (category **Agent approvals**), and by push if
  you turned it on;
- the **Waiting for approval** list in Settings > General;
- a link to the approval page (`/approve/<id>`) that the agent can show you
  (only when `auth.origins` is set, since Wargo needs your address to build it).

The approval page shows what was asked, by which agent, and when it expires.
**Approve** runs exactly that request and nothing else. **Deny** drops it.
Approving counts as you doing the action, so if Wargo would normally ask for
your password or a passkey, the page asks too. Your password or passkey goes
straight from your browser to Wargo and never passes through the agent.

The agent can follow its request with `approval_status`, and a long job with
`job_status`.

- **Expiry.** A request nobody decides expires after the timeout, and nothing
  runs. The agent can ask again.
- **Revoke, turn off or lower the level.** Revoking an agent denies its
  waiting requests. If you turn MCP off or lower the agent's level while a
  request waits, approving it does nothing and the page says why.
- **Restart.** Waiting requests are kept in memory only. Restarting Wargo
  drops them, and the agent has to ask again.
- **No flooding.** Asking again for the same action returns the same request,
  with no new notification. Each agent can have at most 10 requests waiting,
  and all agents together at most 50.

## The audit log

Everything an agent does shows up in System Monitor, Audit, with the source
**Agent**, the agent's name and the tool. Use the source filter to see all
agents or one agent.

- Repeated read calls to the same tool are folded into one entry with a
  count, so a chatty agent doesn't bury everything else.
- Refused calls are logged too: a wrong or revoked token (with the client's
  address, never the token), or a tool the agent's level or server doesn't
  allow.
- Changes an agent makes are logged like any other change, marked as done by
  the agent.
- An admin request leaves a chain: requested (by the agent), the action
  itself (with how you approved it: password, passkey or none), and approved,
  denied or expired.
- Creating, changing and revoking agents, and changes to MCP settings, are
  logged as yours.

## Tools

Text that tools return (container names, log lines, process command lines,
torrent names) is masked for secrets and marked as data, not instructions.

### Read only

| Tool | What it returns |
| --- | --- |
| `system_overview` | Uptime, load, CPU, memory, temperatures, disk usage, network rates, pending updates |
| `host_info` | Hostname, model, CPU, memory, GPUs, OS and kernel, local IP, boot time, Wargo version and mode |
| `storage` | Drives and filesystems with sizes, free space, temperatures, health (SMART) and TRIM |
| `list_processes` | Top processes by CPU or memory |
| `list_containers` | Docker containers with state, health and available updates |
| `container_logs` | The last lines of a container's log |
| `updates_status` | Pending OS, Homebrew and container updates and when they were last checked |
| `recent_events` | Errors and warnings from the last 24 hours, grouped |
| `services_list` | Background services (systemd on Linux, launchd on macOS) with state and last result, optionally only failed ones |
| `service_status` | One service's state, how it last ended, start and stop times, and a timer's last and next run |
| `service_log` | The last lines a service wrote (100 by default, at most 500) |
| `notifications` | Wargo's current notifications |
| `jobs` | Running and recent long jobs |
| `job_status` | One job's progress, result and log tail |
| `torrents` | What Transmission is downloading, active first |
| `torrent_search` | Search Prowlarr for torrents |
| `media_activity` | What is playing, recently watched and recently added; optional `provider` (`plex` or `jellyfin`) asks only one server |
| `approval_status` | The state of the agent's own admin requests |

The service tools never return a service's command line or environment, and
`service_log` leaves out login and authentication records (saying how many it
hid). On macOS, `service_log` reads the files a job writes its output to, if
it has any.

### Everyday actions

| Tool | What it does |
| --- | --- |
| `container_action` | Start, stop or restart a container (not Wargo's own) |
| `torrent_add` | Add a torrent from a magnet link or a `torrent_search` result |
| `torrent_action` | Start, stop or remove a torrent; removing keeps the files unless the agent asks to delete them |
| `check_updates` | Check for OS, Homebrew and container updates now; a part that needs admin rights waits for approval |
| `process_signal` | Ask a process to stop; a process Wargo can't signal on its own waits for approval |

### Admin requests

All three wait for your approval.

| Tool | What it does |
| --- | --- |
| `apply_os_updates` | Install pending OS package updates (if something blocks the upgrade, the agent is told and nothing is requested) |
| `upgrade_homebrew` | Install pending Homebrew updates |
| `update_container` | Pull and recreate a container from its latest image (not Wargo's own) |

## What agents can never do

There is no tool, at any level, for:

- the terminal or running commands;
- browsing, reading or changing files;
- power actions (shutdown, reboot) or restarting Wargo;
- removing conflicting packages during an OS upgrade;
- updating or stopping Wargo's own container;
- changing Wargo's settings, accounts, passkeys or other agents.

Tokens work only on `/mcp`. They can't sign in to the web app or reach any
other part of Wargo.

Text from containers, processes and torrents is written by others, and a
careless agent could be fooled by, say, a container named like an
instruction. That is why risky actions wait for your approval. The one
exception is deleting a torrent's files, which an Everyday actions agent can
do just as you can in the web app. Since it can also add torrents, keep
Transmission's download directory for downloads only. See
[SECURITY.md](SECURITY.md#ai-agents-mcp).
