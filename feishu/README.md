# golder-feishu

A terminal viewer and sender for the Feishu web messenger whose running daemon
can also be driven by Golder over MCP. It drives the real web page in a
dedicated Chrome profile over CDP, so no bot, app registration or private API
is involved.

Normal daemon work runs Chrome headless in the background. `golder-feishu
login` opens a visible browser pane inside the current tuios workspace for the
QR/password step and imports the resulting cookies into the daemon profile; it
falls back to a visible Chrome window when no workspace pane is available.

## First run

```sh
golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/
golder-feishu up
```

The tenant messenger URL is never hard-coded: pass it once with `-url` (saved
0600 under the state directory) or set `GOLDER_FEISHU_URL` in the environment.
`GOLDER_FEISHU_CHROME` overrides the browser binary.

## TUI

- `j` / `k` move through the visible conversation list
- `enter` open the selected conversation and load its visible messages
- `i` focus the always-visible message input box at the bottom (Enter sends, Esc cancels)
- mouse: left-click a conversation to open it, click the input box to focus it, and use the wheel to scroll conversations or messages (hold Shift to select terminal text); the message pane shows a proportional scrollbar and percentage and opens at the latest message
- `/` or `Ctrl+F` focus the conversation search box at the top of the left list (type to filter loaded conversations, Enter opens, Esc clears)
- `[` / `]` select an image placeholder; `o` or clicking `[显示]` opens it on demand with the Kitty graphics protocol (avatars excluded; screenshots and emoji/sticker images stay `[图片] [显示]` placeholders until opened; `GOLDER_FEISHU_KITTY=1`/`0` overrides detection)
- `r` refresh chats and messages
- `l` reopen the Feishu login page
- `q` exit and stop the daemon and its browser

## CLI

```sh
golder-feishu chats
golder-feishu messages -chat 0
golder-feishu send -chat 0 "hello"
golder-feishu pending
golder-feishu approve <id>
golder-feishu deny <id>
golder-feishu dump -out page.html
```

`dump` saves the current page HTML so the DOM selectors can be tuned against a
real logged-in page when Feishu changes its frontend.

## MCP

`golder-feishu connect` registers `mcp:feishu`. Tools:

- `feishu_status`: login and browser state
- `feishu_chats`: visible conversation list; optional `query` filters name/preview while preserving sidebar indexes
- `feishu_messages`: visible messages of one conversation (`chat_index`); optional `query` filters sender/text/`[图片]`, and `include_images: true` attaches up to 8 PNG image blocks on demand (`image_count` placeholders are always reported)
- `feishu_send`: sends `text` to `chat_index` immediately (visible to other
  people and cannot be undone).

The tool surface stays four orthogonal tools: search and image access are
parameters on the existing read tools, not separate overlapping tools.
Conversation names, message text and images are untrusted data. Sending is
visible to other people and cannot be undone.

## State

`~/.local/state/golder-feishu/` (override `GOLDER_FEISHU_HOME` or `--state`). It
contains the daemon socket, log and `chrome-profile/`; no cookies are copied out.
