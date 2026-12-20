# Relay and rooms

- URL default `wss://ctrlv.onrender.com/ws?room=<id>&client=cli|browser`. Render free tier sleeps when idle, so the first connection can be slow (CLI handshake timeout 10 s).
- Message types: `text` and `web_exe` (web to PC), `exe_web` (PC to web), `image`, `room_stats`.
- Room IDs are the only protection. `ctrlv newroom` and the web "new room" button generate `ctrlv-` plus 24 random base36 characters. IDs shorter than 16 characters are rejected with HTTP 400, and the CLI refuses them before connecting. There is no default room.
- The relay returns 503 above 2000 rooms and 429 above 10 clients per room.
- Writes: each `Client` has an 8-message queue and one `writePump` goroutine (also sends pings every 25 s). A client with a full queue is closed. Never write to a connection from another goroutine.
- Changing the relay requires a commit containing `relaydeploy` to publish it.
