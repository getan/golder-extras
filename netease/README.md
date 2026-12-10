# golder-netease

Terminal NetEase Cloud Music player. One daemon owns the login and the player;
a terminal UI and an MCP stdio adapter attach to it.

```sh
golder-netease login    # QR code, or -cookie to paste a browser cookie
golder-netease up       # start the daemon in the background, then the UI
golder-netease ui       # attach the UI to a running daemon
golder-netease daemon   # run the daemon in the foreground
golder-netease status   # player, login and queue state
golder-netease stop     # stop the daemon
golder-netease mcp      # MCP stdio adapter for Golder
golder-netease print-config  # print a [mcp.servers.netease] table
```

## Login

`login` prints a QR code and the URL behind it. Scan it in the NetEase app and
confirm on the phone; the session cookie is saved to
`~/.local/state/golder-netease/cookies.json` (mode `0600`) and reused on every
later start.

A phone/password login is deliberately not implemented: it would store a
password-shaped secret. If QR approval is not possible, `login -cookie` accepts
the cookie string copied from a signed-in browser session (it must contain
`MUSIC_U`).

## Playback backends

The player is chosen at startup:

| Backend | Used when | Pause | Seek | Track-end event |
|---|---|---|---|---|
| `mpv` | on `PATH` | yes, keeps position | yes | yes (`end-file`) |
| platform player | `mpv` missing, `afplay` present | no (stops) | no | no (process exit) |

`netease_status` returns a `caps` object, so a client can tell what the active
backend supports instead of assuming. A track that cannot be played (region,
VIP, withdrawn) comes back as `playing: false` with a reason, not as an error.

## UI commands

```
/search <kw>              search songs
/play <song-id>           play one song
/playlist <id>            show a playlist's tracks
/playlist-play <id>       replace the queue and start playing
/pause  /resume  /stop    playback control
/next  /prev              move in the queue
/seek <seconds>           absolute seek
/volume <0-100>           set volume
/queue                    show the queue and current entry
/like <song-id>           like a song (needs approval)
/pending                  list writes waiting for approval
/approve <id> | /deny <id>  approve or refuse one
/status  /quit
```

## MCP tools

| Tool | Effect |
|---|---|
| `netease_status` | backend, capabilities, current track, queue size, login |
| `netease_search` | search songs |
| `netease_playlists` | list an account's playlists |
| `netease_playlist` | one playlist with its tracks |
| `netease_play` | play a song, or a whole playlist |
| `netease_pause` / `netease_resume` / `netease_stop` | transport |
| `netease_next` / `netease_previous` | queue movement |
| `netease_seek` / `netease_set_volume` | position and volume |
| `netease_queue` | the queue and current entry |
| `netease_like` | like a song, after a person approves |

`netease_like` is gated the same way `telegram_send` is: the first call returns
a ticket, the person approves it in the terminal, and a second call with that
ticket performs the write. Song metadata is returned as untrusted data.

## State

`~/.local/state/golder-netease/` (override with `GOLDER_NETEASE_HOME` or
`--state`), mode `0700`:

| File | Contents |
|---|---|
| `cookies.json` | the login, mode `0600` |
| `daemon.sock` | local IPC socket, mode `0600` |
| `daemon.token` | random IPC token, mode `0600` |
| `daemon.pid` | background daemon pid |
| `daemon.log` | daemon log; no track history |

## Layout

```
netease/cmd/golder-netease   CLI entry
internal/necli              daemon, UI and MCP adapter
internal/api                request signing, cookie jar, response parsing
internal/player             mpv IPC and platform-player backends
internal/daemon             shared state, socket, lifecycle, confirmation gate
internal/mcpsrv             shared MCP plumbing
```

Library: `github.com/go-musicfox/netease-music` (see
[../docs/research.md](../docs/research.md)).
