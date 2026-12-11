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

Contacts work as addresses: a saved contact that has never been a dialog can
still be read from or sent to, because its access hash comes from the address
book. `@username` covers people who are neither, through the official
username-resolution call. `/read ... [before-id]` walks a long conversation
backwards; `/reply` answers one message instead of posting a new one.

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
| `telegram_list_contacts` | saved contacts, sorted by name |
| `telegram_search_contacts` | people, groups and channels by name or username |
| `telegram_resolve_username` | @username to a chat id and title |
| `telegram_chat_info` | title, about, member count; members for small groups |
| `telegram_read` | one chat's messages, or older pages via `before_id` |
| `telegram_search` | search one chat or every chat |
| `telegram_mark_read` | clear a chat's unread badge |
| `telegram_send` | send text or reply, after a person approves it |

Message and chat content is returned as data. The tools describe it as
untrusted, and `telegram_send` is annotated destructive and non-idempotent so a
caller does not retry an uncertain send. A send is approved once in the
terminal: the first call returns a ticket and transmits nothing, the person
approves it with `/approve`, and a second call with that ticket sends exactly
the approved text (and reply target).

Library: `github.com/gotd/td` (see [../docs/research.md](../docs/research.md)).
