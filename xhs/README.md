# golder-xhs

A terminal Xiaohongshu (小红书) viewer and note publisher whose running daemon
can also be driven by Golder over MCP.

## First run

```sh
golder-xhs login   # opens a workspace browser pane; scan the QR code; pane closes
golder-xhs up
```

`login` opens a browser pane in the current tuios workspace. Pane mode requires
the external **`kitty-browse` binary on `PATH`** and the
`TUIOS_SOCKET`/`TUIOS_SESSION` environment from the surrounding tuios pane; if
the pane cannot be opened (for example `kitty-browse` is missing), `login`
falls back to a dedicated headed Chrome/Chromium window. The login pane uses a
persistent `chrome-login-profile/` under the state directory so device state
survives login retries. It waits for the `web_session` cookie (up to ten
minutes), imports the session into the daemon's headless browser profile, and
closes the pane automatically. The daemon runs headless Chrome and owns its
persistent `chrome-profile/` under the state directory (by default
`~/.local/state/golder-xhs/`; after `connect`,
`$GOLDER_HOME/extensions/mcp-xhs/home/.local/state/golder-xhs/`).
`GOLDER_XHS_CHROME` overrides the browser binary, and `KITTY_BROWSE_CHROME`
overrides the browser used by the pane.

## TUI

- `r` refresh the explore/homefeed timeline
- `/` search notes by keyword
- `l` reopen the login page
- `enter` open the selected note detail view in the TUI and fetch its full text (`Esc` back, `j`/`k` scroll, `o` open in browser)
- `o` open the selected note in the browser
- `j` / `k` move
- `q` exit and stop the daemon and its browser

## Reading

The daemon drives the real page over CDP and captures the `homefeed` and
`search/notes` API responses the page itself makes, so the obfuscated main-site
`x-s` signing stays in the browser. CLI:

```sh
golder-xhs home --limit 20
golder-xhs search 咖啡
golder-xhs open "https://www.xiaohongshu.com/explore/<id>?xsec_token=..."
```

## Posting

The creator platform uses a pure signature (`XYW_` prefix: MD5 + AES-128-CBC
with fixed key/iv) rather than the main-site JS signing, so posting is plain
HTTP: the browser only supplies the logged-in cookies, then Go signs and calls
the upload permit, PUT upload, and `/web_api/sns/v2/note` endpoints.

```sh
golder-xhs post -title "周末露营" -media a.jpg,b.png "正文描述"
golder-xhs post -title "视频标题" -media clip.mp4 "视频描述"
golder-xhs pending
golder-xhs approve <id>
golder-xhs deny <id>
```

Image notes accept jpg/png/gif (up to 18); video notes accept one mp4/mov and
use ffmpeg/ffprobe for the first-frame cover and metadata. The title is limited
to 20 characters.

## MCP

`golder-xhs connect` registers `mcp:xhs`. Tools:

- `xhs_status`: login and browser state
- `xhs_home`: the explore/homefeed timeline
- `xhs_search`: search notes by keyword
- `xhs_post`: takes `title`, `desc` and a `media` array, returns a confirmation
  ticket; the person approves it with `golder-xhs pending` / `approve <id>`, then
  the caller retries with `confirm_id`.

Note text is untrusted data; posting is public and cannot be undone.

## State

By default `~/.local/state/golder-xhs/`; after `connect` the shared extension
state `$GOLDER_HOME/extensions/mcp-xhs/home/.local/state/golder-xhs/` (override
`GOLDER_XHS_HOME` or `--state`). It contains the daemon socket, log,
`chrome-profile/` and `chrome-login-profile/`; no cookies are copied out.
