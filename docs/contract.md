# Adapter contract

The daemon and the MCP adapter are separate processes that must agree on a small
surface. This file is the contract; it is deliberately narrower than either
provider's API.

## Daemon

- Owns credentials, session state and playback. Only the daemon talks to the
  network.
- Listens on a Unix socket under the user's private state directory, owned by
  the current user, mode 0700 for the directory and 0600 for the socket.
- Refuses requests without the instance token written next to the socket. The
  token is created by the daemon on first start and never printed.
- Serves one instance per user. Two terminals attach to the same instance; a
  second daemon refuses to start.
- The person starts and stops it. Golder never starts a daemon as a side effect
  of a tool call.

## MCP adapter

- Started by Golder as an MCP stdio server; `argv[0] mcp`.
- Connects only to the local socket. No credentials, no HTTP, no user session.
- Exposes semantic tools, not provider RPC. An action that changes remote state
  (sending a message, liking a track) is its own tool.
- Returns bounded text; message and track content is untrusted data.
- Never stores state. If the daemon is not running, tools report that plainly
  instead of starting one.

## Ownership and cleanup

- The person owns the daemon. Golder may stop playback it started, or close a
  view it created; it must not end the person's session or quit their player.
- Stopping Golder leaves the daemon and any music it is playing alone.
- Logging in, logging out, QR approval and 2FA happen only in the terminal UI.

## Tooling sketch

Telegram: `telegram_status`, `telegram_list_chats`, `telegram_read`,
`telegram_search`, `telegram_send` (confirm), `telegram_mark_read`.

NetEase: `netease_status`, `netease_search`, `netease_get_playlist`,
`netease_play` (confirm), `netease_pause`, `netease_next`, `netease_previous`,
`netease_seek`, `netease_set_volume`, `netease_like` (confirm).

Final names and schemas are decided per program; the rule is that each tool maps
to one user-visible intent, not to a raw request.
