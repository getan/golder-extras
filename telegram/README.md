# golder-telegram

Terminal Telegram client. One daemon owns the account session; a terminal UI
and an MCP stdio adapter attach to it. Text, photos, voice notes, audio and
files are supported. Video is intentionally not played: the client treats a
video as an opaque file, exactly like any other document.

```sh
export GOLDER_TELEGRAM_API_ID=...      # my.telegram.org
export GOLDER_TELEGRAM_API_HASH=...

golder-telegram login    # QR code; 2FA is asked only if enabled
golder-telegram up       # start the daemon in the background, then the UI
golder-telegram ui       # attach the UI to a running daemon
golder-telegram daemon   # run the daemon in the foreground
golder-telegram status   # print the signed-in account
golder-telegram stop     # stop the daemon
golder-telegram mcp      # MCP stdio adapter for Golder
golder-telegram print-config  # print a [mcp.servers.telegram] table
```

## UI commands

```
/chats                       list the newest chats
/read <chat-id> [limit]      read messages, oldest first
/send <chat-id> <text>       send one message
/open <chat-id> <msg-id>     download a photo, voice note, audio or file
/play <chat-id> <msg-id>     play a voice note or audio file
/status  /quit
```

Photos are shown inline when the terminal speaks the Kitty or iTerm2 inline
image protocol; otherwise the cached path is printed. Media is downloaded only
when asked for, into `<state>/media` (owner-only), capped at 200 MiB, and never
auto-played.

## State

`~/.local/state/golder-telegram/` (override with `GOLDER_TELEGRAM_HOME` or
`--state`), mode `0700`:

| file | contents |
|---|---|
| `session.json` | the account credential; never leave it in a checkout |
| `daemon.sock` | local IPC, mode `0600` |
| `daemon.token` | 32-byte random token, mode `0600` |
| `daemon.pid` | background daemon pid |
| `daemon.log` | daemon log; no message contents |
| `media/` | downloaded attachments, owner-only |

`login` refuses to run while the daemon owns the session: two clients on one
session file corrupt it. Stop the daemon, log in, start it again.

## MCP tools

| tool | effect |
|---|---|
| `telegram_status` | daemon state and the signed-in account |
| `telegram_list_chats` | newest chats, unread counts, previews |
| `telegram_read` | newest messages of one chat |
| `telegram_send` | send one text message |

Message and chat content is returned as data. The tools describe it as
untrusted, and `telegram_send` is annotated destructive and non-idempotent so a
caller does not retry an uncertain send.

Library: `github.com/gotd/td` (see [../docs/research.md](../docs/research.md)).
