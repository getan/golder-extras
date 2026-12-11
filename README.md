# golder-extras

Optional, third-party extensions for [Golder](https://github.com/getan/golder).
Nothing here ships with Golder, appears in its first-party extension list, or is
installed by Golder itself.

Each program is a **normal terminal application first**. You can start it, log
in, and use it without Golder. Golder is one client among others: it talks to
the same running instance through its MCP subcommand, so an agent and the person
never fight over state or start duplicate sessions.

| Program | What it is | Golder controls it through |
|---|---|---|
| `golder-telegram` | Telegram client with a terminal UI | MCP stdio bridge to the running instance |
| `golder-netease` | NetEase Cloud Music player with a terminal UI | MCP stdio bridge to the running instance |

Both programs are implemented. `golder-telegram` covers text, photos, voice
notes, audio and files; `golder-netease` covers search, playlists, playback and
queue control. They share the daemon plumbing described in
[docs/architecture.md](docs/architecture.md) and nothing else.

## Why not part of Golder

These are messaging and entertainment clients with their own accounts, network
traffic and long-lived sessions. Most Golder users do not want them, and a
first-party extension is bundled, checksum-verified and released with every
Golder build. Keeping them here means:

- Golder's repository, release archives and GUI extension list stay small;
- each program versions and ships on its own schedule;
- installing one requires the same explicit third-party MCP approval as any
  other external server.

## Shared runtime design

```
                    ┌──────────────────────────────┐
   terminal user ──▶│  instance daemon             │
                    │  (login, state, playback)    │
                    │  local socket, user-only     │
                    └──────────▲───────────────────┘
                               │ local RPC
                    ┌──────────┴───────────────────┐
   Golder ─────────▶│  <program> mcp               │
                    │  thin MCP stdio adapter      │
                    └──────────────────────────────┘
```

- The daemon owns credentials, sessions and playback. It is the only process
  that talks to the provider.
- `mcp` is a thin adapter: it exposes semantic tools and never holds a second
  login or a second player.
- The adapter is started by Golder as an ordinary MCP stdio server, so Golder's
  existing approval, fingerprint and timeout rules apply unchanged.

The terminal UI is a client of the same daemon. Quitting the NetEase TUI stops
playback (the daemon keeps running); closing the Telegram UI does not drop its
session. The daemon keeps running until you stop it, and starting the program
again attaches to the running instance.

## Install

### Download a release

The two programs are versioned **independently**. Each has its own tag prefix,
its own goreleaser config and its own release page, so a NetEase release never
republishes a Telegram binary that did not change, and the two version numbers
do not have to move together.

| Program | Tag prefix | Example | Archive |
|---|---|---|---|
| `golder-telegram` | `telegram-v*` | `telegram-v0.2.1` | `golder-telegram_0.2.1_<os>_<arch>.tar.gz` |
| `golder-netease` | `netease-v*` | `netease-v0.2.1` | `golder-netease_0.2.1_<os>_<arch>.tar.gz` |

Both programs continue from **0.2.0**, the last joint release, which is why
their first independent versions are `0.2.1` rather than a new `0.1.0`: their
numbers must not move backwards.

Archives cover `darwin` and `linux` on `amd64` and `arm64`. Every program is
pure Go (`CGO_ENABLED=0`), so the archive you download is the same code that
runs on the build machine.

```sh
# pick the archive for this machine
tar -xzf golder-telegram_0.2.1_darwin_arm64.tar.gz
install -m 0755 golder-telegram ~/.local/bin/
golder-telegram --version
```

`--version` reports the tag that produced the archive, so a stale binary is easy
to spot.

### Build from source

```sh
git clone https://github.com/getan/golder-extras
cd golder-extras
go build -o ~/.local/bin/golder-telegram ./telegram/cmd/golder-telegram
go build -o ~/.local/bin/golder-netease  ./netease/cmd/golder-netease
```

### First run

Each program has a one-command first run. They install side by side and share no
state.

**Telegram**

```sh
golder-telegram login
```

It asks for two things once, then never again:

1. **An application id and hash.** Telegram requires every client application to
   have a pair; this is the protocol, not a choice made here. Get one free at
   <https://my.telegram.org> → API development tools. It identifies the client
   application, not your account.
2. **The QR code.** Scan it from an already signed-in Telegram: Settings →
   Devices → Link Desktop Device. If the account has 2FA, the password prompt
   appears after the scan and is read without echo.

The pair is saved to `~/.local/state/golder-telegram/api.json` (mode `0600`) and
read on every later start, so the commands after this one need no setup at all.
Nothing is baked into the release archive.

Two environment variables still win over the saved file, for a systemd unit, a
CI job, or a second account with a different application:

```sh
export GOLDER_TELEGRAM_API_ID=1234567
export GOLDER_TELEGRAM_API_HASH=0123456789abcdef0123456789abcdef
```

Then start the daemon and attach the terminal UI:

```sh
golder-telegram up      # starts the daemon in the background, then the UI
```

`up` is a convenience: `golder-telegram daemon` runs the same thing in the
foreground (useful under a service manager), and `golder-telegram ui` attaches
to a daemon that is already running. Stop it with `golder-telegram stop`.

`login` refuses to run while the daemon is up: two clients writing one session
file corrupt it. Stop the daemon, log in, start it again.

**NetEase**

```sh
golder-netease login    # QR code; -cookie pastes a browser cookie instead
golder-netease up
```

The NetEase login needs nothing else: no application registration, no
environment variables. Playback uses `mpv` when it is installed (pause, seek,
track-end events) and falls back to the system player otherwise; `status` reports
which backend is active and what it supports.

### Terminal commands

```
/chats                       list the newest chats
/contacts [limit]            list saved contacts
/findcontact <query>         search contacts, groups and channels
/user <@username>            resolve a username to a chat
/info <chat-id>              title, about and members
/read <chat-id> [limit] [before-id]   read messages, page backwards
/send <chat-id|@user> <text> send one message
/reply <chat-id> <msg-id> <text>      reply to one message
/search <query>              search every chat
/find <chat-id> <query>      search one chat
/markread <chat-id> [msg-id] mark a chat read
/open <chat-id> <msg-id>     download a photo, voice note, audio or file
/play <chat-id> <msg-id>     play a voice note or audio file
/pending                     list sends waiting for your approval
/approve <id> | /deny <id>   approve or refuse a pending send
/status  /quit
```

Photos render inline on Kitty, Ghostty and iTerm2; other terminals get the
cached path. Voice notes and audio go to `mpv`, falling back to macOS
`afplay`. Video is deliberately not played: it is downloaded as a file.

### Install into Golder (MCP)

The MCP adapter is a thin stdio bridge to the running daemon. Add it to
`$GOLDER_HOME/config.toml` and approve the source:

```toml
[mcp.servers.telegram]
enabled = false
transport = "stdio"
command = "/absolute/path/golder-telegram"
args = ["mcp"]
allowed_tools = [
  "telegram_status",
  "telegram_list_chats",
  "telegram_list_contacts",
  "telegram_search_contacts",
  "telegram_resolve_username",
  "telegram_chat_info",
  "telegram_read",
  "telegram_search",
  "telegram_mark_read",
  "telegram_send",
]
call_timeout = "60s"
network = false
state_dir = true
```

```sh
golder mcp inspect telegram
golder mcp enable telegram --yes
```

`golder-telegram print-config` prints the same table with the binary's path
already filled in.

`network = false` is deliberate: the adapter only reaches the local daemon
socket. The daemon, started by you, is what uses the network. Do not put
credentials in this table; logging in happens in the terminal.

### What the agent can do

| Tool | Effect |
|---|---|
| `telegram_status` | daemon state and the signed-in account |
| `telegram_list_chats` | newest chats, unread counts, previews |
| `telegram_list_contacts` | saved contacts, sorted by name |
| `telegram_search_contacts` | people, groups and channels by name or username |
| `telegram_resolve_username` | @username to a chat id and title |
| `telegram_chat_info` | title, about, member count; members for small groups |
| `telegram_read` | messages of one chat, newest page or older via `before_id` |
| `telegram_search` | search one chat or every chat |
| `telegram_mark_read` | clear a chat's unread badge |
| `telegram_send` | send text or reply, after a person approves it |

Message and chat content is returned as untrusted data. `telegram_send` is
gated: the first call transmits nothing and returns a ticket, the person
approves it in the terminal (`/pending`, `/approve`), and a second call with
that ticket sends the approved text. Tickets expire after two minutes and work
once.

### State and privacy

Everything lives in `~/.local/state/golder-telegram/` (override with
`GOLDER_TELEGRAM_HOME` or `--state`), mode `0700`:

| File | Contents |
|---|---|
| `session.json` | the account credential; never commit it |
| `daemon.sock` | local IPC socket, mode `0600` |
| `daemon.token` | random IPC token, mode `0600` |
| `daemon.pid` | background daemon pid |
| `daemon.log` | daemon log; no message contents |
| `media/` | downloaded attachments, owner-only |

There is no push subscription: the daemon reads Telegram on demand when a tool
or command asks, so the unread counts you see are from the moment of the call.
Running it does not make it a always-on client.

## Layout

```text
telegram/   Telegram daemon, terminal UI and MCP adapter
netease/    NetEase Cloud Music daemon, terminal UI and MCP adapter
internal/   packages both programs share
docs/       architecture, research notes and the adapter contract
```

`internal/daemon` holds the parts that must not diverge: the private state
directory, the authenticated local socket, process lifecycle, and the
confirmation gate for outbound writes. `internal/mcpsrv` holds the MCP ceremony
(tool annotations, text plus structured results). Provider logic stays in each
program — see [docs/architecture.md](docs/architecture.md) for what is shared
and, just as importantly, what is deliberately not.

## Status

Both programs are implemented. See [docs/architecture.md](docs/architecture.md)
for the shared structure, [docs/research.md](docs/research.md) for the library
choices and what was verified against the live services, and
[docs/contract.md](docs/contract.md) for the adapter contract.

## License

MIT. Third-party dependencies keep their own licenses; see each program's
README.
