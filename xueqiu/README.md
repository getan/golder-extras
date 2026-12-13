# golder-xueqiu

Terminal Xueqiu (雪球) client. One daemon holds the session cookie and serves a
local socket; a full-screen TUI and an MCP stdio adapter attach to it.

Xueqiu has no public developer API. These are the endpoints its own web client
calls. Login uses the same QR code the web page shows: the 雪球 App confirms it,
and this program stores the resulting session cookie, never a password.

```sh
golder-xueqiu login      # scan a QR code with the 雪球 App
golder-xueqiu login --cookie   # fallback: paste xq_a_token=…; u=…
golder-xueqiu up         # start the daemon, then open the TUI
golder-xueqiu ui         # attach to a running daemon
golder-xueqiu daemon     # run the daemon in the foreground
golder-xueqiu quote 600000 00700    # print quotes and exit
golder-xueqiu status     # session state
golder-xueqiu stop       # stop the daemon
golder-xueqiu mcp        # MCP stdio adapter for Golder
golder-xueqiu connect    # register with Golder as mcp:xueqiu and enable it
golder-xueqiu print-config  # print a [mcp.servers.xueqiu] table
```

## Login

`golder-xueqiu login` draws the login QR code in the terminal, polls its state
once a second, and stores the cookie the server issues when the phone confirms:

```
雪球登录：用雪球 App 扫描下面的二维码，并在手机上确认。
等待扫码 → 已扫码，请在手机端确认 → 登录成功
```

Two implementation details, both found by probing, are in
`internal/xqapi/qrlogin.go`: the endpoint refuses requests without a
`device_id` cookie (the web page sets one silently), and the session arrives as
`Set-Cookie` on a *poll* response, so generation and polling must share one
cookie jar.

A code expires after a few minutes; rerun `login`. `--cookie` keeps the manual
path for terminals that cannot render a QR code.

## Connect to Golder

```sh
golder-xueqiu login
golder-xueqiu connect
```

`connect` runs `golder mcp remove/add/enable xueqiu`, then copies the saved
cookie into the extension's private HOME and starts the extension's daemon
from your shell.

Three constraints shape this, all discovered by testing against Golder 1.6:

1. Golder runs extensions inside a sandbox confined to
   `$GOLDER_HOME/extensions/mcp-xueqiu/home`. Pointing the adapter at your own
   state directory with `--state` is denied at startup, and the MCP handshake
   only sees EOF. The extension therefore keeps its own state directory.
2. Because that directory is a copy, `connect` seeds it with your session, and
   a fresh `login` should be followed by `connect` again.
3. The sandbox also denies network. A daemon started by the adapter would
   inherit that denial and every provider request would fail with "operation
   not permitted". `connect` starts the daemon outside the sandbox instead;
   the adapter only dials the local socket.

After upgrading the binary, Golder revokes the approval (its fingerprint
hashes the executable): run `golder mcp enable xueqiu --yes`, or just
`golder-xueqiu connect` again.

## What works without logging in

An anonymous session is created automatically (a request to `xueqiu.com/hq`
hands out `xq_a_token`). It is enough for:

- 行情快照 and 批量行情 (`/v5/stock/batch/quote.json`)
- F10 公司资料 and 财务

Everything else — K-line, search, 自选, 组合, the dynamic feed, and any write —
answers `400016` (`遇到错误，请刷新页面或者重新登录帐号后再试`) until a personal
cookie is stored.

## TUI

Five tabs, mouse and keyboard:

```
1 自选   2 详情   3 组合   4 动态   5 搜索

j/k, ↑/↓   move        enter   open the row
/          search      c       open a 组合 by ZH code
p          cycle the 组合广场 ranking window
r          refresh     R       restart the feed from the newest page
q          quit        esc     back out of a detail or reader
```

The 自选 tab lists the first watch group with batch quotes; 详情 shows the
snapshot plus a small close-price trend line (enough to see the shape, not a
candlestick terminal); 组合 opens 组合广场 — the hot 组合 ranking — and Enter
shows one 组合's net value and positions; 动态 has a second-level source bar
(关注 / 热门 / 7x24 / 资讯 / 视频 / 基金 / 达人 / ETF), switched with `s`/`S`,
and Enter opens the full post in a scrollable reader;
搜索 resolves names and codes.

The dynamic feed is cursor-paged (`next_max_id`). Moving the cursor to the last
row loads the next page automatically, and pages are de-duplicated by post id,
so scrolling keeps going until the server stops returning a cursor. `r`
re-reads the newest page and reports how many posts it has: an unchanged feed
is the normal answer when nobody has posted, and the message line now says so
instead of looking like a dead key.

Two CLI commands expose the same data without the TUI:

```sh
golder-xueqiu cubes --profit daily_gain --limit 10
golder-xueqiu feed --limit 20 --max-id 992767
golder-xueqiu show 1566609429/420845489     # full text of one post
```

Opening a post fetches its full body, because the feed does not carry it:
Xueqiu ships only a ~140-character `description` there (it ends with "…"), and
`/statuses/show.json` answers `400016` even with a valid session. The body is
server-rendered into the post page at `/{user_id}/{status_id}` as
`SNOWMAN_STATUS = {…}`, so the reader loads that page and extracts the embedded
JSON (brace-balanced: post text contains braces and quotes). `show` takes the
same path or a full post URL.

Piped input or `--no-tui` keeps a line interface (`/quote`, `/search`, `/kline`,
`/watch`, `/timeline`), which is what scripts and tests use.

## MCP tools

| tool | effect |
|---|---|
| `xueqiu_status` | session state; `logged_in` gates the personal features |
| `xueqiu_quote` / `xueqiu_quotes` | one snapshot, or a batch |
| `xueqiu_kline` | daily/weekly/monthly/60m/30m/1m bars |
| `xueqiu_search` | name or code to symbol |
| `xueqiu_watchlist` / `xueqiu_watch_items` | 自选 groups and their symbols |
| `xueqiu_cube` / `xueqiu_holdings` | one 组合's net value and positions |
| `xueqiu_timeline` | 关注动态, 热门, or one user's posts; `full_text` fetches every body |
| `xueqiu_post_text` | one 动态's full body by `user_id` + `id` |
| `xueqiu_post` / `xueqiu_comment` / `xueqiu_like` | gated writes |

The three writes are gated the same way as the NetEase like: the first call
returns a ticket and publishes nothing, the person approves it in the terminal,
and a second call with `confirm_id` performs exactly that action. Post text and
feed content are returned as untrusted data.

## State

`~/.local/state/golder-xueqiu/` (override with `GOLDER_XUEQIU_HOME` or
`--state`), mode `0700`:

| file | contents |
|---|---|
| `cookies.json` | the session cookie, mode `0600`; treat it as a credential |
| `daemon.sock` | local IPC, mode `0600` |
| `daemon.token` | random IPC token, mode `0600` |
| `daemon.pid` / `daemon.log` | background process and its log |

The cookie expires after days to weeks. When calls start answering 400016,
`golder-xueqiu login` again with a fresh one.

## Risks

The personal and write endpoints are the web client's, not a supported API:
they can change without notice, and automated posting can be flagged by the
provider. Reads with your own cookie are the low-risk part; the writes are
opt-in and always require a person at the terminal.
