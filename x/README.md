# golder-x

A terminal X (Twitter) home-timeline viewer whose running daemon can also be
driven by Golder over MCP.

## First run

```sh
golder-x login   # opens a dedicated headed Chrome/Chromium profile; finish login and 2FA
golder-x up
```

`login` waits for the `auth_token` cookie (up to ten minutes). The daemon owns
`chrome-profile/` under `~/.local/state/golder-x/`; `GOLDER_X_CHROME` overrides
the browser binary.

## TUI

- `r` refresh the For You timeline
- `l` reopen the login page
- `p` compose a text post (Enter posts, Esc cancels)
- `enter` / `o` open the selected post in the browser
- `j` / `k` move
- `q` exit and stop the daemon and its browser

Posting from the CLI:

```sh
golder-x post "hello"
golder-x post "with media" -media photo.jpg,clip.mp4
golder-x pending
golder-x approve <id>
golder-x deny <id>
```

## MCP

`golder-x connect` registers `mcp:x`. Tools:

- `x_status`: login and browser state
- `x_home`: the For You timeline
- `x_post`: takes `text` and/or a `media` array (local image/video paths) and
  returns a confirmation ticket; the person approves it with `golder-x pending`
  / `approve <id>`, then the caller retries with `confirm_id`.

Post text is untrusted data and is sent exactly as approved by the person.

## State

`~/.local/state/golder-x/` (override `GOLDER_X_HOME` or `--state`). It contains
the daemon socket, log and `chrome-profile/`; no cookies are copied out.
