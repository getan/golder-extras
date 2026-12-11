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
golder-netease connect  # register with Golder and enable it in one command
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

## TUI

`up` and `ui` open a full-screen TUI when stdin is a real terminal. The mouse
works: click a row to play it, click the tabs to switch view, click the volume
bar to set it, scroll to move through the list.

```
1 喜欢   2 漫游   3 搜索   4 队列      (tab cycles)

j/k, ↑/↓        move              enter        play selected
space           play/pause        n / p        next / previous track
+ / -           volume ±5         /            search
l               like now playing  r            new 漫游 batch
m               loop mode: 列表循环 → 单曲循环 → 随机
q               quit and stop playback
```

The header shows the signed-in account (nickname and uid). The first tab is
**我喜欢的音乐**, loaded at startup from the account's like-id list — the
playlist whose id equals the uid is *not* it and is not used. The second is **漫游**
(personal FM), fetched when the tab is first opened and again on `r` — each
batch is new. Search and the play queue are the other two tabs.

Clicking a row plays it and replaces the queue with the visible list, starting
at that row; only the clicked track's stream URL is resolved immediately, and
later tracks resolve when `next` reaches them. The header shows the current
track, backend, volume, queue size, login state and the two list counts. The
list refreshes once a second over the local socket, so a track started by the
agent over MCP, or one that ended on its own, shows up without a keypress.

While a track plays, a lyric panel appears between the header and the tabs:
previous line, current line (highlighted) and next line, following the player
position. mpv reports an exact `time-pos`; the afplay fallback estimates it
from elapsed time. Tracks without lyrics hide the panel automatically, and the
list keeps its full height.

Piped input, a non-TTY, or `--no-tui` keeps the line interface below; scripts
and tests use it unchanged.

`l`, or a click on the heart in the control bar, toggles the like in one action:
the person's key press or click is the confirmation, so the ticket is requested
and consumed by that same action (the MCP tool still only gets the ticket
step). The heart shows `♥` liked, `♡` not liked, and `♡` also when the state
could not be checked.
Quitting the TUI (`q` or Ctrl+C) stops playback and shuts the daemon down, so
no mpv process is left behind. The next `up` starts a fresh daemon.

## UI commands (--no-tui)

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
| `netease_liked` | the account's 我喜欢的音乐 |
| `netease_roam` | a new personal-FM (漫游) batch |
| `netease_lyrics` | timed lyric lines for one song |
| `netease_like_state` | whether the account liked a song |
| `netease_playlists` | list an account's playlists |
| `netease_playlist` | one playlist with its tracks |
| `netease_play` | play a song, a whole playlist, or the liked/roam list |
| `netease_pause` / `netease_resume` / `netease_stop` | transport |
| `netease_next` / `netease_previous` | queue movement |
| `netease_seek` / `netease_set_volume` | position and volume |
| `netease_queue` | the queue and current entry |
| `netease_repeat` | read or set loop mode (loop/one/shuffle) |
| `netease_like` | like a song, after a person approves |

`netease_like` is gated the same way `telegram_send` is: the first call returns
a ticket, the person approves it in the terminal, and a second call with that
ticket performs the write. Song metadata is returned as untrusted data.

## Auto-advance and repeat

When a track reaches its end on its own, the daemon starts the next entry:

| Mode | Behavior |
|---|---|
| `loop` (default) | the whole list, wrapping to the first track at the end |
| `one` | the same track again |
| `shuffle` | a random other entry |

The mode is changed with `m` in the TUI (or the `netease_repeat` tool) and saved
to `playback.json` in the state directory, so the next start keeps it. A track
stopped by the person or by `stop` is not treated as "ended" and does not
advance.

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
