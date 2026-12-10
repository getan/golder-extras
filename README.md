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

`golder-telegram` is implemented. `golder-netease` is **not started**: the
directory holds only a README, and [docs/research.md](docs/research.md) lists the
three things that must be verified before any of it is written.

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

The terminal UI is a client of the same daemon. Closing the UI does not stop
playback or drop the Telegram session; the daemon keeps running until you stop
it. Starting the program again attaches to the running instance.

## Install into Golder

Build or download a program, then add it to `$GOLDER_HOME/config.toml` and
approve the source:

```toml
[mcp.servers.telegram]
enabled = false
transport = "stdio"
command = "/absolute/path/golder-telegram"
args = ["mcp"]
allowed_tools = ["telegram_status", "telegram_list_chats", "telegram_read", "telegram_send"]
call_timeout = "60s"
network = false
state_dir = true
```

```sh
golder mcp inspect telegram
golder mcp enable telegram --yes
```

`network = false` is deliberate: the MCP adapter only reaches the local daemon
socket. The daemon, started by you, is what uses the network. Do not add
credentials to this table; logging in happens in the terminal UI.

## Layout

```text
telegram/   Telegram daemon, terminal UI and MCP adapter
netease/    NetEase Cloud Music daemon, terminal UI and MCP adapter
docs/       research notes and the adapter contract
```

Each program carries its own local-RPC envelope today. There is no shared
`internal/` package: the envelope is a line-delimited JSON request/response over
a Unix socket, and `telegram/internal/tgcli/ipc.go` is the only implementation.
When NetEase work begins and a second copy exists, the two should be extracted
into a shared package then — shaped by two real call sites instead of guessed at
now. They share no provider logic either way: mixing a messaging session and a
music session would only couple their release cycles.

## Status

`golder-telegram` is implemented here. `golder-netease` is research only. See
[docs/research.md](docs/research.md) for the library choices and
[docs/contract.md](docs/contract.md) for the adapter contract.

## License

MIT. Third-party dependencies keep their own licenses; see each program's
README.
