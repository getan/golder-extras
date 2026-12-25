# golder-x

A terminal X (Twitter) home-timeline viewer whose running daemon can also be
driven by Golder over MCP.

## First run

```sh
golder-x login   # opens a workspace browser pane; finish login and 2FA; pane closes
golder-x up
```

`login` opens a disposable browser pane in the current tuios workspace. Pane
mode requires the external **`kitty-browse` binary on `PATH`** and the
`TUIOS_SOCKET`/`TUIOS_SESSION` environment from the surrounding tuios pane; if
the pane cannot be opened (for example `kitty-browse` is missing), `login`
falls back to a dedicated headed Chrome/Chromium window. It waits for the
`auth_token` cookie (up to ten minutes), imports the session into the daemon's
headless browser profile, and closes the pane automatically. The daemon runs
headless Chrome and owns `chrome-profile/` under `~/.local/state/golder-x/`;
`GOLDER_X_CHROME` overrides the browser binary, and `KITTY_BROWSE_CHROME`
overrides the browser used by the pane. X prefers an installed Brave for its
daemon browser and login pane, falling back to Chrome/Chromium; other tools
keep their own browser preference. The persistent `chrome-profile/` session is
restored automatically after a daemon/TUI restart, so signing in again is not
required.

Chromium ignores `HTTP(S)_PROXY` environment variables on macOS, so the
daemon passes an explicit `--proxy-server` flag. It reads `GOLDER_X_PROXY`,
falling back to `GOLDER_PROXY`, then `HTTPS_PROXY`/`HTTP_PROXY`/`ALL_PROXY`.
The browser pane login flow applies the same proxy through a small wrapper
around `kitty-browse`'s Chromium binary.

Pane login reuses a persistent Chromium profile under the state directory
(`chrome-login-profile/`) so the same device identity and cookies survive
login retries; it lives outside any checkout and is ignored by git. Chromium
runs with WebRTC non-proxied UDP disabled so the real IP cannot leak around
the proxy. Repeated login attempts inside a short cooldown window are refused;
override `GOLDER_X_LOGIN_COOLDOWN` (for example `0` to disable) if needed.

## TUI

- `r` refresh the For You timeline
- `l` reopen the login page
- `p` compose a text post (Enter posts, Esc cancels)
- `c` reply to the selected post (Enter sends, Esc cancels)
- `enter` open the selected post detail view in the TUI (`Esc` back, `c` reply, `j`/`k` scroll, `o` open in browser)
- `o` open the selected post in the browser
- `j` / `k` move
- `q` exit and stop the daemon and its browser

Posting from the CLI:

```sh
golder-x post "hello"
golder-x post "with media" -media photo.jpg,clip.mp4
golder-x reply <post-url> "nice post"
golder-x pending
golder-x approve <id>
golder-x deny <id>
```

## MCP

`golder-x connect` registers `mcp:x`. Tools:

- `x_status`: login and browser state
- `x_home`: the For You timeline
- `x_replies`: reads replies under any X post `url` (your own or someone
  else's), with optional `limit` (1-100, default 20); returns each reply's
  author, handle, text, time_text and own `url`, ready to pass to `x_reply`.
- `x_post`: takes `text` and/or a `media` array (local image/video paths). When
  the MCP client supports elicitation (e.g. the Golder TUI), the call asks the
  person to approve the post in a confirmation dialog and publishes on approval.
  Otherwise it returns a confirmation ticket; the person approves it with
  `golder-x pending` / `approve <id>`, then the caller retries with `confirm_id`.
- `x_reply`: takes the target post `url`, plus `text` and/or `media`, with the
  same elicitation / confirmation ticket flow as `x_post`.

Post and reply text is untrusted data and is sent exactly as approved by the person.
An elicitation answer only approves that one request; it grants no other host permissions.

## State

`~/.local/state/golder-x/` (override `GOLDER_X_HOME` or `--state`). It contains
the daemon socket, log, `chrome-profile/` and `chrome-login-profile/`; no
cookies are copied out.
