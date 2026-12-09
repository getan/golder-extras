# golder-telegram

Terminal Telegram client. Runs as a daemon with a terminal UI, and exposes an
MCP stdio adapter for Golder.

Planned commands:

```sh
golder-telegram          # attach the terminal UI to the daemon (start it if needed)
golder-telegram mcp      # MCP stdio adapter for Golder
golder-telegram login    # phone/code/2FA, only ever in the terminal
golder-telegram stop     # stop the daemon
```

Library: `github.com/gotd/td` (see [../docs/research.md](../docs/research.md)).

Status: not implemented yet.
