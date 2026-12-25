# golder-extras

Optional extensions for [Golder](https://github.com/getan/golder). Golder's
plugin market discovers the signed catalog in this repository and can download,
verify, install, enable, update and completely uninstall these packages from
the TUI or GUI. Nothing executes merely because the catalog was refreshed.

Each program is a **normal terminal application first**. You can start it, log
in, and use it without Golder. Golder is one client among others: it talks to
the same running instance through its MCP subcommand, so an agent and the person
never fight over state or start duplicate sessions.

| Program | What it is | Golder controls it through |
|---|---|---|
| `golder-telegram` | Telegram client with a terminal UI | MCP `telegram_*` tools |
| `golder-netease` | NetEase Cloud Music player with a terminal UI | MCP `netease_*` tools |
| `golder-bilibili` | Bilibili viewer: 热门, 推荐, 搜索 and playback | MCP `bili_*` tools |
| `golder-x` | X (Twitter) home timeline, replies and posting via a logged-in browser | MCP `x_status`, `x_home`, `x_replies` |
| `golder-xhs` | Xiaohongshu (小红书) home feed, search and note publishing | MCP `xhs_*` tools |
| `golder-feishu` | Feishu web messenger reader and sender via a logged-in browser | MCP `feishu_*` tools |
| `golder-xueqiu` | Xueqiu client: quotes, watchlists, 组合, 动态 | MCP `xueqiu_*` tools |
| `golder-weibo` | Weibo reader: 推荐 and 热搜 | MCP `weibo_*` tools |
| `golder-lark` | Feishu/Lark documents, messages, Sheets, Base and Project work items | MCP `lark_*` tools |
| `golder-docx` | Workspace-confined Word document reader/writer | MCP `docx_*` tools |

All ten programs are implemented. `golder-telegram` covers text, photos,
voice notes, audio and files; `golder-netease` covers search, playlists,
playback, queue and lyrics; `golder-bilibili` covers the popular list, an
endless recommendation feed, search and video playback; `golder-x` reads the X
home recommendation timeline through a dedicated logged-in Chrome profile;
`golder-xhs` reads the Xiaohongshu explore feed and search results, and posts
image or video notes through the creator API;
`golder-feishu` reads the Feishu web messenger conversations and sends messages
by driving the real web page through a logged-in Chrome profile;
`golder-xueqiu` covers quotes, K-line, watchlists, 组合广场, holdings and 动态;
`golder-weibo` covers the 推荐 feed and 热搜; `golder-lark` and `golder-docx`
are direct MCP helpers. They share the daemon plumbing
described in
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

The terminal UI is a client of the same daemon. Quitting a playback TUI stops
playback; closing the Telegram UI does not drop its session. The daemon keeps
running until you stop it, and starting the program again attaches to the
running instance.

## Install

### Download a release

The programs are versioned **independently**. Each has its own tag prefix,
its own goreleaser config and its own release page, so a NetEase release never
republishes a Telegram binary that did not change, and the version numbers do
not have to move together.

| Program | Tag prefix | Example | Archive |
|---|---|---|---|
| `golder-telegram` | `telegram-v*` | `telegram-v0.3.0` | `golder-telegram_0.3.0_<os>_<arch>.tar.gz` |
| `golder-netease` | `netease-v*` | `netease-v0.3.12` | `golder-netease_0.3.12_<os>_<arch>.tar.gz` |
| `golder-bilibili` | `bilibili-v*` | `bilibili-v0.1.19` | `golder-bilibili_0.1.19_<os>_<arch>.tar.gz` |
| `golder-x` | `x-v*` | `x-v0.1.0` | `golder-x_0.1.0_<os>_<arch>.tar.gz` |
| `golder-xhs` | `xhs-v*` | `xhs-v0.1.0` | `golder-xhs_0.1.0_<os>_<arch>.tar.gz` |
| `golder-feishu` | `feishu-v*` | `feishu-v0.1.0` | `golder-feishu_0.1.0_<os>_<arch>.tar.gz` |
| `golder-xueqiu` | `xueqiu-v*` | `xueqiu-v0.1.11` | `golder-xueqiu_0.1.11_<os>_<arch>.tar.gz` |
| `golder-weibo` | `weibo-v*` | `weibo-v0.1.6` | `golder-weibo_0.1.6_<os>_<arch>.tar.gz` |

Telegram and NetEase continue from **0.2.0**, the last joint release, which is
why their first independent versions were `0.2.1` rather than a new `0.1.0`:
their numbers must not move backwards. Bilibili, X, Xueqiu and Weibo started their
own `0.1.x` lines.

Archives cover `darwin` and `linux` on `amd64` and `arm64`. Every program is
pure Go (`CGO_ENABLED=0`), so the archive you download is the same code that
runs on the build machine.

```sh
# pick the archive for this machine
tar -xzf golder-telegram_0.3.0_darwin_arm64.tar.gz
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
go build -o ~/.local/bin/golder-bilibili ./bilibili/cmd/golder-bili
go build -o ~/.local/bin/golder-x        ./x/cmd/golder-x
go build -o ~/.local/bin/golder-xhs      ./xhs/cmd/golder-xhs
go build -o ~/.local/bin/golder-feishu   ./feishu/cmd/golder-feishu
go build -o ~/.local/bin/golder-xueqiu  ./xueqiu/cmd/golder-xueqiu
go build -o ~/.local/bin/golder-weibo   ./weibo/cmd/golder-weibo
```

### Browser pane login dependency (`kitty-browse`)

`golder-x login`, `golder-xhs login` and `golder-feishu login` prefer a
disposable visible browser pane inside the current tuios workspace. This mode
requires the external **`kitty-browse` binary on `PATH`** (it is not built or
shipped by this repository) and a tuios workspace environment
(`TUIOS_SOCKET` and `TUIOS_SESSION` set by the surrounding pane). If
`kitty-browse` is missing or no workspace pane is available, login falls back to
a standalone headed Chrome/Chromium window. The daemon itself still runs
headless Chrome in the background after login. `KITTY_BROWSE_CHROME` can
override the browser binary used by the pane.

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

The queue starts in **列表循环** (list order, wrapping). `m` — or the repeat
control in the UI — cycles 列表循环 → 单曲循环 → 随机; the choice is saved in
`playback.json` next to the cookies. 漫游 is a separate endless personal-FM
queue, and `r` draws a new batch. In 随机, `n` picks another entry and `p`
walks back through playback history; the other modes keep list order.

**Bilibili**

```sh
golder-bilibili login   # QR code; -cookie pastes a browser cookie instead
golder-bilibili up
```

The TUI has three tabs: 热门, 推荐 (an endless home feed that appends the next
page when the cursor reaches the last row) and 搜索. `r` refreshes the current
list. Enter plays in the daemon-owned mpv window, kept above normal windows so
the launching pane stays usable; `GOLDER_BILI_VO=tct` or `kitty` plays inside
the terminal instead (the header shows 内嵌 tct/kitty). `halt` stops playback
and closes the player, and `doctor` reports the playback mode, mpv path, daemon
version and last play error. A visitor session plays 480P; logging in raises
the quality ceiling.

`p` opens a text 动态 composer in the TUI (Enter posts, Esc cancels);
`golder-bilibili post <text> [-media a.jpg,b.png]` does the same from the CLI,
attaching jpg/png/gif images (up to nine). MCP exposes `bili_post` with a
`media` array; it returns a confirmation ticket first. Approve it with
`golder-bilibili pending` / `approve <id>`, then call again with `confirm_id`.
Bilibili video is a separate 投稿 upload flow, not a dynamic attachment.

**X**

```sh
golder-x login   # opens a workspace browser pane; finish login and 2FA; pane closes
golder-x up
```

`golder-x login` opens a disposable browser pane in the current workspace
(requiring `kitty-browse` on `PATH`; it falls back to a headed Chrome/Chromium
window when the pane is unavailable); after you finish login and 2FA it imports
the session into the daemon's profile and closes the pane automatically. The
daemon runs headless Chrome with a dedicated browser profile (`chrome-profile/`
under the state directory), captures
`HomeTimeline` GraphQL responses while the real page scrolls, and renders the
For You feed in the TUI. `r` refreshes, `l` reopens the login page, `enter` opens
the selected post in the browser, and `j`/`k` move.
`p` opens a text composer in the TUI (Enter posts, Esc cancels);
`golder-x post <text> [-media a.jpg,b.mp4]` posts from the CLI with local images
or video. MCP exposes `x_post` with the same `media` array; in the Golder TUI it
asks for confirmation in a dialog and publishes on approval, while other clients
get a confirmation ticket (approve with `golder-x pending` / `approve <id>`, then
call again with `confirm_id`). `GOLDER_X_CHROME` overrides the browser
binary. MCP `x_replies` reads replies under any X post URL (yours or someone
else's) and returns each reply's own URL for `x_reply`.

**Xiaohongshu**

```sh
golder-xhs login   # opens a workspace browser pane; scan the QR code; pane closes
golder-xhs up
```

`golder-xhs login` opens a disposable browser pane in the current workspace
(requiring `kitty-browse` on `PATH`; it falls back to a headed Chrome/Chromium
window when the pane is unavailable); after you scan the QR code or finish
phone login it imports the session into the daemon's profile and closes the
pane automatically. The daemon runs headless Chrome with a dedicated browser
profile (`chrome-profile/` under the state directory) for the logged-in cookies,
captures the explore/homefeed and search
API responses while the real page scrolls, and renders the notes in the TUI.
`r` refreshes, `/` searches, `l` reopens the login page, `enter` opens the
selected note, and `j`/`k` move. `golder-xhs post -title <title> -media a.jpg,b.png [desc]`
publishes an image note (jpg/png/gif, up to 18) or one video (mp4/mov) through
the creator API, signed in Go with the plain `XYW_` creator signature (unlike
the main-site feed, which still relies on the browser's own signing). MCP
exposes `xhs_post` with the same parameters; it returns a confirmation ticket
first. Approve it with `golder-xhs pending` / `approve <id>`, then call again
with `confirm_id`. `GOLDER_XHS_CHROME` overrides the browser binary.

**Feishu**

```sh
golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/  # opens a workspace pane; finish login
golder-feishu up
```

The daemon runs headless Chrome in the background with a dedicated browser
profile (`chrome-profile/` under the state directory) and drives the real
Feishu web messenger over CDP. `login` opens a visible browser pane in the
current tuios workspace for the QR/password step (requiring `kitty-browse` on
`PATH`; falling back to a headed Chrome window when the pane is unavailable),
then imports the session cookies into the daemon profile. It reads the visible
conversation list and messages
from the page DOM and sends messages by typing into the composer and pressing
Enter, so the web client's own session and protocol do the work. `j`/`k` move
conversations, `enter` opens one, `i` focuses the always-visible message input
box (Enter sends, Esc cancels), `r` refreshes, `l` reopens the login page, `q`
exits. Mouse clicks open conversations and focus the input box; the wheel
scrolls conversations or messages (hold Shift to select terminal text).
Press `/` or `Ctrl+F` to focus the conversation search box above the list;
typing filters the loaded conversations, Enter opens the selection, and Esc
clears it. Opening a conversation shows the latest messages; the message pane
and an overflowing conversation list show proportional scrollbars and
percentages. The conversation list reads the main scrollable feeds sidebar
(not the top quick-switch strip), pages in older chats in the background, and
caches the full list in `chats-cache.json` under the state directory so
repeated calls stay stable while live metadata refreshes. Normal unread
conversations show a red `[N]` badge and bold name; muted conversations use a
dim gray `[N]` badge without bold naming. Selection and the active conversation
follow stable chat ids rather than list position.
Images are not painted inline by default: each non-avatar image (message
screenshots and emoji/sticker images) renders as a `[图片] [显示]` placeholder.
`[`/`]` select one; `o` or clicking the placeholder/`[显示]` fetches the image,
caches it as a PNG under the state directory, and opens it in the system image
viewer on demand. The TUI never hands over the terminal, so keys and mouse
stay responsive.
The tenant messenger URL is required and never hard-coded: pass it once with
`golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/` (saved
0600 in the state directory) or set `GOLDER_FEISHU_URL`. `GOLDER_FEISHU_CHROME`
overrides the browser binary. `golder-feishu dump` saves the page HTML for
selector tuning. MCP exposes four orthogonal tools: `feishu_status`,
`feishu_chats` (returns stable `id` plus optional `query`), `feishu_messages`
(target by `chat_id` or `name`, or legacy positional `chat_index`; optional
`query` and `include_images` to attach up to 8 PNG image blocks on demand;
`image_count` placeholders are always reported), and `feishu_send` (target by
`chat_id` or `name`; the page title is verified before sending, and sending is
visible to others and cannot be undone).

**Xueqiu**

```sh
golder-xueqiu login     # QR code; --cookie pastes xq_a_token=…; u=…
golder-xueqiu up
```

Tabs: 自选, 详情, 组合, 动态 and 搜索. It covers quotes, K-line, watchlists,
组合广场, holdings, timelines, posts, comments and likes. Quotes work
anonymously; personal data needs the cookie. Requests use a Chrome TLS
fingerprint over a direct connection (the system proxy's exit is what triggers
Xueqiu's WAF), and a homepage visit runs first to pick up `acw_tc` and the
rotated token, so no manual cookie paste is needed after login.

**Weibo**

```sh
golder-weibo login      # QR code; -cookie pastes a browser cookie instead
golder-weibo up
```

Two tabs: 推荐 (the home feed) and 热搜. Both work with a visitor session; the
QR login adds a personal session for future personal endpoints. The QR flow
exchanges the login ticket through Sina's SSO and keeps only the cookies
weibo.com itself would receive. `hot` prints one page with its cursor and
`search [kw]` prints 热搜.

### Telegram terminal commands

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

The MCP adapter is a thin stdio bridge to the running daemon. Seven programs
ship a `connect` command that registers the binary and enables the source, so
no config file has to be written by hand:

```sh
golder-netease connect
golder-bilibili connect
golder-x connect
golder-xhs connect
golder-feishu connect
golder-xueqiu connect
golder-weibo connect
```

Run it after the program is installed and the daemon has a session. It finds
its own executable and runs `golder mcp remove/add/enable` with the matching
source name; on Golder versions that support `--state-dir`, the extension runs
in its own sandboxed home and the current session cookie is copied there.
Re-run `connect` after upgrading or moving the binary. `--dry-run` prints the
commands instead of running them, and `golder` must be on `PATH`.

Telegram has no `connect` helper yet; add it manually (or start from its
`print-config` output):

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

`golder-telegram print-config` prints that table with the binary's path
already filled in. Every program has the same `print-config`, and the seven
with `connect` register themselves in one step.

| Program | Config table | MCP tools |
|---|---|---|
| `golder-telegram` | `[mcp.servers.telegram]` | `telegram_*` (10 tools) |
| `golder-netease` | `[mcp.servers.netease]` | `netease_*` (19 tools) |
| `golder-bilibili` | `[mcp.servers.bilibili]` | `bili_status`, `bili_popular`, `bili_search`, `bili_info`, `bili_post` |
| `golder-x` | `[mcp.servers.x]` | `x_status`, `x_home`, `x_post`, `x_replies`, `x_reply` |
| `golder-xhs` | `[mcp.servers.xhs]` | `xhs_status`, `xhs_home`, `xhs_search`, `xhs_post` |
| `golder-feishu` | `[mcp.servers.feishu]` | `feishu_status`, `feishu_chats`, `feishu_messages`, `feishu_send` |
| `golder-xueqiu` | `[mcp.servers.xueqiu]` | `xueqiu_*` (14 tools: quotes, K-line, watchlists, 组合, holdings, 动态, posts, comments, likes) |
| `golder-weibo` | `[mcp.servers.weibo]` | `weibo_status`, `weibo_hot`, `weibo_hot_search` |

Message, feed and post content is untrusted data in every program. Outbound
writes are gated the same way: Telegram send, Xueqiu post/comment/like, NetEase
like, Bilibili/X/Xiaohongshu posts and Feishu messages first return a ticket that
the person approves in the terminal. Weibo is read-only for the agent.

`network = false` is deliberate: the adapter only reaches the local daemon
socket. The daemon, started by you, is what uses the network. Do not put
credentials in this table; logging in happens in the terminal.

#### Start the daemon before using MCP

For adapters configured with `network = false` (the default above), a daemon
started by the MCP helper inherits Golder's extension sandbox and cannot reach
the provider API. Start the daemon from a normal terminal first: `login` (for
example `golder-bilibili login`) or `up` launches a network-capable daemon, and
MCP helpers then reuse that running daemon over the local socket. The daemon
stays up until you stop it, so later MCP calls do not need to start it again.

If no daemon is running and MCP starts one itself, local calls such as
`bili_status` still answer, but network calls fail with
`connect: operation not permitted`. A Bilibili login then reports
`bilibili: the cookie was not accepted` even though the cookie was saved:
the sandboxed daemon could not reach `nav` to verify it. This is not an
invalid cookie.

To recover:

1. Stop the sandboxed daemon with `<program> stop`.
2. In a normal terminal, run `<program> login` (or `<program> up`) to start a
   network-capable daemon and sign in.
3. Confirm `<program> status`, then use MCP. Do not call MCP between `stop` and
   `login`, or the helper may start a sandboxed daemon again.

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
that ticket sends the approved text. Tickets expire after ten minutes and work
once.

### State and privacy

Each program keeps its state under `~/.local/state/golder-<program>/`, mode
`0700`, and accepts `--state DIR` plus an environment override:

| Program | Default directory | Override |
|---|---|---|
| Telegram | `~/.local/state/golder-telegram/` | `GOLDER_TELEGRAM_HOME` |
| NetEase | `~/.local/state/golder-netease/` | `GOLDER_NETEASE_HOME` |
| Bilibili | `~/.local/state/golder-bilibili/` | `GOLDER_BILIBILI_HOME` |
| X | `~/.local/state/golder-x/` | `GOLDER_X_HOME` |
| Xiaohongshu | `~/.local/state/golder-xhs/` | `GOLDER_XHS_HOME` |
| Feishu | `~/.local/state/golder-feishu/` | `GOLDER_FEISHU_HOME` |
| Xueqiu | `~/.local/state/golder-xueqiu/` | `GOLDER_XUEQIU_HOME` |
| Weibo | `~/.local/state/golder-weibo/` | `GOLDER_WEIBO_HOME` |

The layout is the same in every directory: the session credential
(`session.json` for Telegram, `cookies.json` for the others), `daemon.sock`,
`daemon.token`, `daemon.pid` and `daemon.log`. Telegram also keeps downloaded
attachments in `media/`. X, Xiaohongshu and Feishu keep their logged-in session
in a persistent `chrome-profile/` instead of a session file; their daemons run
headless Chrome in the background.
Nothing is committed, and credentials stay owner-only.

For Telegram specifically there is no push subscription: the daemon reads
Telegram on demand when a tool or command asks, so the unread counts you see
are from the moment of the call. Running it does not make it an always-on
client.

## Layout

```text
bilibili/   Bilibili daemon, terminal UI and MCP adapter
netease/    NetEase Cloud Music daemon, terminal UI and MCP adapter
telegram/   Telegram daemon, terminal UI and MCP adapter
weibo/      Weibo daemon, terminal UI and MCP adapter
xhs/        Xiaohongshu daemon, terminal UI and MCP adapter
x/          X (Twitter) daemon, terminal UI and MCP adapter
feishu/     Feishu web messenger daemon, terminal UI and MCP adapter
xueqiu/     Xueqiu daemon, terminal UI and MCP adapter
internal/   packages the programs share
docs/       architecture, research notes and the adapter contract
```

`internal/daemon` holds the parts that must not diverge: the private state
directory, the authenticated local socket, process lifecycle, and the
confirmation gate for outbound writes. `internal/mcpsrv` holds the MCP ceremony
(tool annotations, text plus structured results). Provider logic stays in each
program — see [docs/architecture.md](docs/architecture.md) for what is shared
and, just as importantly, what is deliberately not.

## Status

All five programs are implemented. See [docs/architecture.md](docs/architecture.md)
for the shared structure, [docs/research.md](docs/research.md) for the library
choices and what was verified against the live services, and
[docs/contract.md](docs/contract.md) for the adapter contract.

## License

MIT. Third-party dependencies keep their own licenses; see each program's
README.
