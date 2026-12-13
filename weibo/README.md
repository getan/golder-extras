# golder-weibo

Terminal Weibo (微博) client. One daemon holds the session and serves a local
socket; a full-screen TUI and an MCP stdio adapter attach to it.

Two tabs, both read-only: **推荐** (the home feed) and **热搜**. Reads use the
same endpoints weibo.com calls, with the visitor session the site hands out. No
developer application, no review, no fee.

```sh
golder-weibo up          # start the daemon, then open the TUI
golder-weibo hot         # one page of 推荐, plus its cursor
golder-weibo search 科技  # 热搜, optionally filtered
golder-weibo status
golder-weibo login       # optional: scan a QR code for a personal session
golder-weibo connect     # register with Golder as mcp:weibo
```

## Why no official API

Weibo's open platform needs developer verification and app review, caps reads
at 100 per authorised user per day, and its ordinary endpoints only serve the
authorised user's own data. For a personal terminal reader that is the wrong
trade. The web endpoints need none of it: 热搜 answers anonymously, and 推荐
answers once the visitor handshake has been performed.

## The visitor handshake

weibo.com does not serve its ajax endpoints to a bare request: they answer 302
to a "Sina Visitor System" page. The page's own handshake is:

1. `POST passport.weibo.com/visitor/genvisitor` → a `tid`;
2. `GET passport.weibo.com/visitor/visitor?a=incarnate&t=<tid>` → `SUBP`;
3. `GET weibo.com/` → `XSRF-TOKEN`.

The client does this once and keeps the cookie jar. That session reads 推荐 and
热搜; it is not a personal login.

## Paging

推荐 is page-numbered: `page=1`, `page=2`, … each answer a different slice
(verified), while `max_id` stays 0. An empty page ends the feed, so the cursor
advances until then.

## QR login

`golder-weibo login` draws the same 扫码登录 the web page uses:
`/sso/v2/qrcode/image` returns a `qrid`, the code encodes
`passport.weibo.cn/signin/qrcode/scan?qr=<qrid>`, and `/sso/v2/qrcode/check`
polls it (`50114001` waiting, `50114002` scanned, confirmed/expired after).
The confirmation lands in the same cookie jar.

A personal session is optional here: the current tabs work as a visitor. It
exists for future personal endpoints (timeline, posting) that need `SUB`.

## MCP tools

| tool | effect |
|---|---|
| `weibo_status` | session state; `visitor` means reads still work |
| `weibo_hot` | one page of 推荐, with the next cursor |
| `weibo_hot_search` | 热搜 ranking |

## State

`~/.local/state/golder-weibo/` (override with `GOLDER_WEIBO_HOME` or
`--state`), mode `0700`; `cookies.json` is `0600`. Treat it as a credential.

## Risks

The web endpoints are unofficial: they can change without notice, and heavy
automated reading can trip Weibo's risk control. The client throttles requests
and refreshes on demand rather than polling hard.
