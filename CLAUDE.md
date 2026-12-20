# CLAUDE.md

Instructions for any agent working in this repository.

## Read first

1. `README.md` for what the project is and how it is laid out.
2. `.knowledge/session_handoff.md` for the current state and what the last session left open.
3. `.knowledge/architecture.md` and the relevant `.knowledge/features/*.md` before structural changes.

## Project rules

- Two Go modules: the CLI at the repo root (`module ctrlv`) and `relayserver/` (its own `go.mod`). Run Go commands in the right directory. The relay cannot import `service/`, so the room-ID rules are duplicated in `service/room.go` and `relayserver/main.go`. Change both together.
- There are no tests. After a change, verify with `go build ./...`, `go vet . ./service`, `GOOS=linux go build ./...` and `GOOS=darwin go build ./...`. For relay changes also `cd relayserver && go vet ./...`. Hotkeys, LED, overlay and capture need a manual run on the target OS.
- Config changes: when adding or renaming a key in `AppConfig`, update `validate()` in `service/app_config.go`, `validConfigKeys`, `defaultAppConfig()` and `RepairConfig()` in `service/config_repair.go`, and `.knowledge/features/config.md`.
- ACP/Antigravity: `service/acp_antigravity.go` is a hand-written JSON-RPC client (no SDK). Keep it tool-free (no fs/terminal capability, reject permissions). Details in `.knowledge/features/antigravity.md`.
- gorilla/websocket allows one concurrent writer per connection. In the relay, every write goes through `Client.writePump`. Never call `conn.WriteJSON` from other goroutines.
- Never commit `serviceAccountKey.json` or any API key. `~/.ctrlv/ctrlv_config.json` holds the user's real key and lives outside the repo.
- `release/release-<tag>/` must stay committed because `release.yml` publishes it. `ctrlvweb/dist/` is also committed and must be rebuilt before a `buildweb` commit.
- Deploy is driven by commit message keywords (`buildweb`, `relaydeploy`, `forcepub`). Do not put those words in a commit message unless a deploy is intended.
- Editing Go files through Python or shell heredocs has corrupted `\n` inside string literals more than once. Prefer the Edit/Write tools and re-check string literals after any scripted edit. Working-tree files use LF (git `core.autocrlf=true` may print CRLF warnings on Windows).
- Scope note: the stealth features (invisible overlay, LED signalling, RAM-only mode) exist in the code. Do not extend them for use on proctored exams or interviews.

## Handoff rule (mandatory)

**After every edit you make to this project, update `.knowledge/session_handoff.md` before ending your turn.** Do this without being asked. Write what you changed, why, what is still in progress, and what the next agent should know. Keep it current, not a log: overwrite stale "in progress" items once they are done. There is one `session_handoff.md`. Overwrite it, do not create a new file per session.

If your edit changes a feature's behavior, architecture or file layout, also update the relevant file in `.knowledge/` in the same turn.
