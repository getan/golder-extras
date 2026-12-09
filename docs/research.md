# Library research

Checked 2026-12-10 against the upstream repositories. Star counts and push dates
are a snapshot, not a recommendation by themselves.

## Telegram

| Option | Shape | Notes |
|---|---|---|
| `gotd/td` | pure Go, MTProto | 2.4k stars, MIT, active (pushed 2026-12-08). Implements user accounts and bots; README calls itself low-level and points to `GoTGProto` for session storage and peer helpers. No C dependency. |
| `zelenin/go-tdlib` | cgo binding to TDLib | Full official feature surface, but requires building and pinning TDLib from source. Poor fit for a single static binary. |
| `Arman92/go-tdlib`, `KaoriEl/go-tdlib` | cgo/JSON bindings to TDLib | Same C dependency; several forks, slower to track upstream. |
| Bot API via HTTP | bot token | Cannot read a normal user's chats, so it does not satisfy "use my own Telegram in the terminal". |

There is no officially blessed Go client. TDLib is the official *library*; the
Go bindings around it are community cgo wrappers. For a pure-Go binary that can
log in as a **user**, `gotd/td` is the practical choice.

Decision: `gotd/td`, with its session storage and a thin repository layer over
the generated API. Keep the TDLib option documented for anyone who needs an API
surface `gotd` has not implemented.

## NetEase Cloud Music

| Option | Shape | Notes |
|---|---|---|
| `go-musicfox/netease-music` | Go API library (service/util) | 47 stars, MIT, active (pushed 2026-11-27). Extracted from the JS `NeteaseCloudMusicApi` port; covers 160+ endpoints. Library only, no player. |
| `chaunsin/netease-cloud-music` | Go API + `ncmctl` CLI | 431 stars, MIT, active. Broad endpoint coverage, QR/cookie login, download and daily-task automation. Heavier than a player needs, and its daily-task features are not wanted here. |
| `XiaoMengXinX/Music163Api-Go` | eapi-only client | 68 stars, **GPL-3.0**, active. GPL is a distribution constraint this project should avoid. |
| `Jackkakaya/NeteaseCloudMusicGoApi` | HTTP service port | Useful as reference for request signing; not a library. |

Decision: `go-musicfox/netease-music` for requests, behind our own small
interface so the signing/HTTP layer can be swapped. It is MIT, a library rather
than a CLI, and does not pull in daily-task automation. Playback uses `mpv` over
its JSON IPC socket rather than a Go audio backend: seeking, queues and codec
support are already solved there, and it can be replaced without touching the
API layer.

## Things to verify before relying on either

- `gotd/td` login flow on a clean machine (phone + code + optional 2FA), and how
  it stores the session.
- `go-musicfox/netease-music` request signing against the current server, and
  whether QR login is exposed.
- `mpv` availability on macOS and Linux, and its JSON IPC behavior when the
  player is paused or the track ends.
