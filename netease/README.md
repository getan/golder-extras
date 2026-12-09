# golder-netease

Terminal NetEase Cloud Music player. Runs as a daemon with a terminal UI, and
exposes an MCP stdio adapter for Golder.

Planned commands:

```sh
golder-netease           # attach the terminal UI to the daemon (start it if needed)
golder-netease mcp       # MCP stdio adapter for Golder
golder-netease login     # QR or cookie, only ever in the terminal
golder-netease stop      # stop playback and the daemon
```

Library: `github.com/go-musicfox/netease-music` for requests, `mpv` for playback
(see [../docs/research.md](../docs/research.md)).

Status: not implemented yet.
