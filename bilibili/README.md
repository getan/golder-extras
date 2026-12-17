# golder-bili

Terminal Bilibili (哔哩哔哩) viewer. One daemon holds the session and the
player; the TUI and the MCP adapter are clients of it.

Two tabs — **热门** (popular) and **搜索** — plus playback inside the terminal.
A visitor session is enough: 480P, search, and the popular list all work
without an account. Logging in only raises the quality ceiling.

```sh
golder-bili up                 # start the daemon, then open the TUI
golder-bili popular            # print 综合热门
golder-bili search 原神         # search
golder-bili play BV1GJ411x7h7  # resolve and play one video
golder-bili login              # optional: scan a QR code
golder-bili login -cookie      # optional: paste a browser cookie
golder-bili connect            # register with Golder as mcp:bilibili
golder-bili post "hello"       # publish a text dynamic
golder-bili post "hello" -media a.jpg,b.png  # image dynamic (jpg/png/gif)
golder-bili pending            # pending post confirmations
golder-bili approve <id>       # approve a ticket returned by MCP bili_post
golder-bili deny <id>          # deny it
```

## Posting

Text dynamics use `dynamic_svr/create` (`type=4`). Image dynamics upload each
file to `x/dynamic/feed/draw/upload_bfs`, then publish through
`x/dynamic/feed/create/dyn` with `scene=2` and up to nine `pics`. Bilibili
video is a separate 投稿 upload/submission flow, not a dynamic attachment, so
`-media` accepts jpg/jpeg/png/gif and rejects video with a clear error.

`p` in the TUI opens a text composer. The CLI `post` is a direct human action,
so it requests and consumes the confirmation ticket itself. MCP `bili_post`
returns the ticket first; list it with `pending` and approve with
`approve <id>`, then call again with `confirm_id`.

## Playback

mpv draws video with `--vo=tct`, true-colour ANSI blocks. This is not a
preference: measured on this machine, TUIOS answers the kitty graphics
protocol's query with `OK` but never paints a pixel — `--vo=kitty` leaves the
pane blank. `tct` renders everywhere.

**Who runs mpv matters.** The daemon is started detached (`Setsid`) and its
stdout is a log file, so an mpv child rendering ANSI blocks there can only lose
its frames — in the first implementation they went into `daemon.log`, which
produced sound with no picture. Two paths exist now:

- terminal rendering (`tct`/`kitty`) belongs to the process that owns the
  terminal: the TUI hands the pane to mpv with `tea.ExecProcess`, and the CLI
  runs it attached to the caller's tty;
- the daemon-owned player (started lazily on the first `play`) opens mpv's own
  `--vo=gpu` window instead, keeping it on top so a detached window does not
  hide behind the terminal. This is the path the MCP tools drive.

DASH serves video and audio as two URLs. The player side-loads the audio track
(`audio-files`) before `loadfile`, so both streams start together and no
muxing step is involved.

## Quality

| Session | Ceiling |
|---|---|
| visitor | 480P (`qn=32`) |
| logged in | 720P/1080P, whatever the account allows |
| 大会员 | 1080P+/HDR/4K |

Asking `playurl` for a higher `qn` without a session is **silently
downgraded**, so the UI reports the height that was actually delivered rather
than the one requested.

## WBI signing

Search and `playurl` need a signature:

1. `nav` returns `wbi_img.img_url` and `sub_url`;
2. their file names are concatenated (64 chars);
3. the fixed permutation table picks 32 characters into a mixin key;
4. params are sorted, `wts` added, and `w_rid = md5(sorted_query + mixin)`.

The keys rotate daily and are cached for an hour. `search/type` additionally
requires `search_type=video`; without it the API answers `-400`.

## Login

The QR flow is passport's documented one: `qrcode/generate` returns a
`qrcode_key`, `qrcode/poll` answers `86101` (waiting), `86090` (scanned), `0`
(confirmed) or `86038` (expired). A confirmed poll is only reported as success
once the jar actually holds `SESSDATA` — the session arrives on a cross-domain
URL, and claiming success without it is the mistake the Weibo client made.

## MCP tools

| tool | effect |
|---|---|
| `bili_status` | session + what is playing |
| `bili_popular` | 综合热门 |
| `bili_search` | keyword search |
| `bili_info` | resolve one bvid without playing |
| `bili_post` | publish a text/image dynamic (confirmation ticket) |
| `bili_play` | resolve and play one bvid (optionally one part) |
| `bili_pause` / `bili_resume` / `bili_stop` | transport |
| `bili_seek` / `bili_set_volume` | position and volume |

## State

`~/.local/state/golder-bilibili/` (override with `GOLDER_BILIBILI_HOME` or
`--state`), mode `0700`; `cookies.json` is `0600`.

## Risks

The web endpoints are unofficial. `-352` and `-412` mean risk control and rate
limiting; the client throttles requests and reports both in plain language.
