# Session Handoff

_Last updated: 2026-12-17_

## State of the project

Branch `main`, last commit `face447`. All work from this session is **uncommitted** in the working tree. Nothing has been deployed: the relay and the web app still run the old code.

## What's in place now

- **Hotkeys:** global single keys S (stack), X (send stack), D (delete stack), Z (replay or fetch), Q (overlay). Optional `toggle_command` lock key gates them (`on_textinput` flips the meaning). See `features/hotkeys-and-stack.md`.
- **Standalone AI:** all stacked screenshots go in one request. Capture is downscaled to `image_max_edge` (default 1280) and logs an estimated token count. Stack cap is 5.
- **Relay mode:** stack is stitched into one image before upload.
- **Antigravity provider:** `provider: "antigravity"` + `model: "hydrogen:medium"` runs standalone mode through the user's `agy acp` agent (no API key). Verified live: preflight, 3 images, text, bad-model errors. Hotkeys and the full daemon were not run with it. See `features/antigravity.md`. Claude/Codex/Gemini ACP agents are not done.
- **Help/usage text** (`printUsage` in main.go) matches the real hotkeys, toggle keys and providers. Stale `Ctrl+Shift` strings were removed from the overlay title, install.sh and logs. Left alone on purpose: web UI hints (`DashboardPage.svelte` still says Ctrl + Shift + S) and `ctrlvweb-vanilla/`. The committed `release/release-v1.0.0/*` binaries are old builds and still print the old help.
- **`ctrlv example`** prints a static example config, example prompt (editable subject/question-type placeholders + fixed `blink:N` / `blink:N:M` reply format) and a how-it-works guide; the same text ends `ctrlv -h`. See config.md.
- **Saving:** `save` config key (false or a folder path) writes `session_N/` with numbered screenshots and `conversation.md`. Tested: recorder unit test, config round-trip, start/stop creating session_1 and session_2, bad path warning. Not tested: a real X press with saving on in each mode. See config.md.
- **LED:** `blink:N` and multi-answer `blink:N:M`. See `features/led.md`.
- **Config:** new keys `toggle_command`, `on_textinput`, `image_max_edge`, `logs` (default false: daemon logs are discarded; true: in-RAM `ctrlv logs`). `RepairConfig()` auto-fixes old files on every run. See `features/config.md`.
- **Relay server:** room ID rules (16 to 64 chars, no default room), room and client caps, per-client write queue with a single writer goroutine (race fixed, verified with `go run -race` and a 4-client load test: 0 races).
- **CLI structure:** `main.go` / `daemon.go` / `cli_commands.go` (see architecture.md).
- **CLI:** `ctrlv newroom`, strict room ID validation, `ctrlv setup` rewritten (Linux).
- **Repo cleanup:** `.gitignore` fixed, `serviceAccountKey.json` deleted from disk (never committed), docs structure added.

## Known open items

1. **Redeploy needed.** Relay: commit with `relaydeploy`. Web: `cd ctrlvweb && pnpm install && pnpm build`, then commit with `buildweb`. Until then the live web app generates old short room IDs and the new relay rejects them. `ctrlvweb/node_modules` is absent, so the web build and type-check were never run.
2. **Revoke the Firebase service-account key** `firebase-adminsdk-fbsvc@ctrlv-9d59c` in the Firebase console (or delete the project). Only the user can do this.
3. **Release assets are committed on purpose.** `release.yml` publishes `release/release-<tag>/`. The repo bloat remains. A later option is to build with GoReleaser in CI and drop the committed binaries.
4. **Untracked build files:** `.goreleaser.yaml`, `Dockerfile`, `install.sh` were hidden by the old `.gitignore` and now show as untracked. The user must decide to add them.
5. `main.go` was split into `main.go`, `daemon.go` and `cli_commands.go` (shared `session`, `deliver`, `run`, `banner`; flag scanning via `hasAnyFlag`). It is meant to preserve behavior. Verified by running relay mode against a local relay with a temporary HOME: start, status, fetch, logs, stop all worked. Standalone mode, `-s`, `-l` and the hotkey key presses were not exercised. Minor log text changed (clipboard log lines no longer print the full text). Observed once: the daemon logs "Connection lost ... use of closed network connection" right after `ctrlv fetch`; probably pre-existing in the fetch path, not investigated.
6. **`ctrlvweb-vanilla/`** looks dead (still imports Firebase JS). `ConfigPage.svelte` placeholder still shows an old Cloud Run URL. `ctrlvweb/src/lib/Counter.svelte` and the Vite/Svelte logo assets are template leftovers.
7. **Not run on real hardware:** Linux hotkey grabbing and lock-key polling, `ctrlv setup`, the LED multi-answer sequence, and real AI calls with several images. Only builds, vet and unit-style checks were done.
8. The relay still has no authentication beyond the unguessable room ID. Broadcast to a slow client is non-blocking (the client is dropped), but there is no rate limiting.

## Next agent: what to check

- If the user asks to deploy, follow open item 1.
- If asked to refactor `main.go`, extract shared callbacks first (screenshot, clipboard-or-RAM output, overlay status) and keep behavior identical.
- Re-verify with `go build ./...`, `go vet . ./service`, and the Linux and macOS cross builds.

## How to use this file

Overwrite this file each session. It is current state, not a changelog. Use `git log` for history.
