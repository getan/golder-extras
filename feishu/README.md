# golder-feishu

A terminal viewer and sender for the Feishu web messenger whose running daemon
can also be driven by Golder over MCP. It drives the real web page in a
dedicated Chrome profile over CDP, so no bot, app registration or private API
is involved.

Normal daemon work runs Chrome headless in the background. `golder-feishu
login` opens a visible browser pane inside the current tuios workspace for the
QR/password step. Pane mode requires the external **`kitty-browse` binary on
`PATH`** and the `TUIOS_SOCKET`/`TUIOS_SESSION` environment from the surrounding
tuios pane; it imports the resulting cookies into the daemon profile and closes
the pane automatically, falling back to a visible Chrome window when the pane
cannot be opened (for example when `kitty-browse` is missing).

## First run

```sh
golder-feishu login -url https://<tenant>.feishu.cn/next/messenger/
golder-feishu up
```

The tenant messenger URL is never hard-coded: pass it once with `-url` (saved
0600 under the state directory) or set `GOLDER_FEISHU_URL` in the environment.
`GOLDER_FEISHU_CHROME` overrides the browser binary, and `KITTY_BROWSE_CHROME`
overrides the browser used by the pane.

## TUI

- `j` / `k` move through the visible conversation list
- `enter` open the selected conversation and load its latest messages; scrolling up lazily loads older history (one page is prefetched for the active conversation); `u` loads an older page upward, `d` refreshes the latest messages downward, and `End` (or `e`) jumps directly to the latest loaded page; the active chat refreshes automatically when its preview changes and new messages scroll to the bottom
- the 3-second conversation refresh sends an OSC 777 notification to tuios-mini when a non-muted chat has new unread messages or when the latest message @s you (including in muted chats); repeated snapshots are suppressed
- `i` focus the always-visible message input box at the bottom (Enter sends, Esc cancels)
- mouse: left-click a conversation to open it, click the input box to focus it, and use the wheel to scroll conversations or messages (message line rendering is cached for smoother wheel scrolling; hold Shift to select terminal text); the message pane and an overflowing conversation list show proportional scrollbars and percentages, and the message pane opens at the latest message
- messages with links (including Feishu cloud documents) show the URL on its own line as a clickable OSC 8 hyperlink (wrapped segments stay clickable)
- `/` or `Ctrl+F` focus the conversation search box at the top of the left list (type to filter loaded conversations, Enter opens, Esc clears)
- the conversation list reads the main scrollable feeds sidebar (not the top quick-switch strip) and pages in older chats in the background; it refreshes every few seconds, caches the list as `chats-cache.json` (0600) under the state directory, marks normal unread conversations with a red `[N]` badge and bold name and muted conversations with a dim gray `[N]` badge without bold naming, shows a proportional scrollbar/percentage when overflowing, and follows stable ids instead of list position
- `[` / `]` select an image placeholder; `o` or clicking the placeholder/`[显示]` fetches and caches the PNG and opens it in the system image viewer on demand (avatars excluded; screenshots and emoji/sticker images stay `[图片] [显示]` placeholders until opened; the TUI stays responsive)
- `u` refresh upward (load older history and show it), `d` refresh downward (refresh chats and latest messages, jump to newest), `End` / `e` jump to the latest loaded page; `r` remains an alias for `d`
- `l` reopen the Feishu login page
- `q` exit and stop the daemon and its browser

## CLI

```sh
golder-feishu chats
golder-feishu messages -name "RAG产研群"
golder-feishu send -name "RAG产研群" "hello"
golder-feishu pending
golder-feishu approve <id>
golder-feishu deny <id>
golder-feishu dump -out page.html
```

`-chat N` still works as a legacy alias for the current sidebar position, but
that position can shift when the list changes; prefer `-name` or `-chat-id`
(ids come from MCP `feishu_chats` or the MCP result payload).

`dump` saves the current page HTML so the DOM selectors can be tuned against a
real logged-in page when Feishu changes its frontend.

## MCP

`golder-feishu connect` registers `mcp:feishu`. Tools:

- `feishu_status`: login and browser state
- `feishu_chats`: main-list conversation snapshot (background-paged and cached); returns stable `id`, current `index`, name/preview/unread/muted; optional `query` filters name/preview
- `feishu_messages`: messages of one conversation; scrolls the virtualized message list to load older history (default 200 messages, max 1000; optional `limit`); target by `chat_id` or `name` (either is enough; legacy `chat_index` is positional and can shift); optional `query` filters sender/text/`[图片]`, and `include_images: true` attaches up to 8 PNG image blocks on demand (`image_count` placeholders are always reported)
- `feishu_send`: target by `chat_id` or `name` and send `text` immediately; the selected conversation title is verified before typing/sending (visible to other people and cannot be undone).

The tool surface stays four orthogonal tools: search and image access are
parameters on the existing read tools, not separate overlapping tools.
Conversation names, message text and images are untrusted data. Sending is
visible to other people and cannot be undone.

## State

`~/.local/state/golder-feishu/` (override `GOLDER_FEISHU_HOME` or `--state`). It
contains the daemon socket, log, `chrome-profile/` and the 0600
`chats-cache.json` conversation snapshot used to keep the full list responsive;
no cookies are copied out.
