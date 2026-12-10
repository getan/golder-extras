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

## Verification status

Checked 2026-12-10 on macOS/arm64 (Go 1.27). "Verified" below means a real
request or a real binary was exercised, not that the documentation was read.

| Item | Result | Evidence |
|---|---|---|
| `go-musicfox/netease-music` request signing | **works** | `SearchService{S:"周杰伦",Limit:"3"}.Search()` against the live server returned `code=200` with real song data (5118 bytes). The weapi signature the library builds is still accepted. |
| QR login exposure | **works** | `LoginQRService.GetKey()` returned `code=200`, a `unikey`, and a `music.163.com/login?codekey=…&chainId=…` URL; `CheckQR()` returned `{"code":801,"message":"等待扫码"}` — the expected waiting-for-scan state. Both halves of the flow exist and the params the current server wants (`noCheckToken`, `chainId`) are already built in. |
| `mpv` on this machine | **not installed** | `command -v mpv` finds nothing. `ffmpeg` is present via Homebrew, and macOS ships `/usr/bin/afplay`. Playback must not assume `mpv` exists. |
| `mpv` JSON IPC on pause/track end | **unverified** | Requires an installed `mpv`; there is none to exercise. Do not design against the IPC protocol's exact events until a player is available. |
| `gotd/td` session storage | **works** | The Telegram program stores and reloads `session.json` across daemon restarts; login itself (phone/QR on a clean account) has not been exercised end to end here. |

### What this changes for the NetEase program

- The API layer is viable as designed: signing and QR login both work against
  the current server, so `netease/` can be written against v1.7.0 rather than
  re-researching the library.
- Backend choice cannot be "mpv" alone. The player is the one unverified piece:
  - prefer `mpv` when it is on `PATH` (JSON IPC, seeking, queue);
  - fall back to the platform player (`afplay` on macOS) for plain playback,
    which loses seek/queue but plays;
  - treat "no player found" as a clear error, not a silent no-op.
- Track-end and pause must be observed through a mechanism that exists in both
  paths: polling player state (or the IPC idle event when `mpv` is present), not
  assuming a JSON event that only one backend emits.

### Still open

- `mpv` JSON IPC behavior when paused and at track end (needs `mpv` installed).
- Whether `go-musicfox` v1.7.0 is the right pin: it drags in
  `cnsilvan/UnblockNeteaseMusic` and a chain of indirect dependencies, which is
  heavier than a player needs. Worth checking a narrower API surface before
  writing `netease/`.
