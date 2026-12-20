# ctrlv

Realtime cross-device screenshot and clipboard sync CLI, with an optional direct-to-AI "standalone" mode.

Three parts live in this repository:

| Part | Path | Stack |
|---|---|---|
| CLI daemon | `main.go`, `service/` | Go (module `ctrlv`) |
| Relay server | `relayserver/` | Go (separate module, own `go.mod`) |
| Web app | `ctrlvweb/` (current), `ctrlvweb-vanilla/` (legacy) | Svelte 5 + Vite + TypeScript, pnpm |

## What it does

- **Relay mode** (`ctrlv -r <roomid>`): the CLI and the web app join the same room on a WebSocket relay. Screenshots go PC to web, text goes both ways.
- **Standalone mode** (`ctrlv standalone`): the CLI captures the screen and sends it straight to an AI provider (OpenRouter, OpenAI, Groq or Gemini) or to your own Antigravity CLI over ACP (`provider: "antigravity"`, no API key), then copies the answer to the clipboard or signals it with a keyboard LED.
- **Global single-key hotkeys** (no modifier): `S` stack a screenshot, `X` send the stack, `D` delete the stack, `Z` replay or re-fetch, `Q` toggle the overlay. A lock key (`toggle_command`) can switch these on and off so normal typing still works.
- **Flags**: `-s` screen-share-invisible overlay window (Windows), `-l` keyboard LED answer signalling.

## Layout

```
main.go                 CLI entry: flags and subcommand dispatch, usage text
daemon.go               Both daemon modes: shared session/deliver/run helpers, banners, relay and standalone workers
cli_commands.go         One-shot subcommands: config, newroom, snap, text, fetch, logs
detach_*.go             Detached background process helpers
service/
  app_config.go         Config struct, defaults, validation (ctrlv_config.json)
  config_repair.go      Auto-repair of old/invalid config files
  ai_solver.go          AI provider REST calls (single and multi image)
  acp_antigravity.go    Antigravity (agy) ACP client: no API key, model like "hydrogen:medium"
  capture.go            Screen capture, downscale to image_max_edge, stitch
  shotstack.go          In-RAM screenshot stack (S / X / D)
  hotkey*.go            Global hotkeys per OS (Windows RegisterHotKey, Linux X11)
  led*.go               Caps/Num Lock LED blink signalling (blink:N or blink:N:M)
  overlay_*.go          Stealth overlay window (Windows)
  relay_client.go       WebSocket client for the relay
  ipc.go                Local IPC server + state file (status, stop, snap, fetch, logs)
  room.go               Room ID validation and generation
  examples.go           Example config and example prompt text (ExamplePrompt, ExampleConfigJSON)
  setup_linux.go        `ctrlv setup` (Linux)
relayserver/main.go     In-memory WebSocket relay
ctrlvweb/               Svelte web app (dist/ is committed and deployed)
release/                Pre-built release assets used by the release workflow
.github/workflows/      deploy.yml (web + relay), release.yml
```

## Getting started

```
# CLI (Windows, from the repo root)
go build -o ctrlv.exe .
ctrlv config                 # opens ~/.ctrlv/ctrlv_config.json
ctrlv standalone -s -l       # direct AI mode with overlay and LED
ctrlv example                # example config, example prompt and how it works (static, same every time)
ctrlv newroom                # print a fresh unguessable room ID
ctrlv -r <roomid>            # relay mode

# Relay server
cd relayserver && PORT=8080 go run .

# Web app
cd ctrlvweb && pnpm install && pnpm dev     # pnpm build writes dist/
```

Cross-compile checks used during development: `GOOS=linux go build ./...` and `GOOS=darwin go build ./...`.

## Configuration

`~/.ctrlv/ctrlv_config.json`. Missing keys are added and invalid values are reset to defaults on every run (the old file is kept as `ctrlv_config.json.bak`). See `.knowledge/features/config.md` for every key.

## Deploy

Deploys are triggered by commit message keywords on `main`:

- `buildweb` publishes `ctrlvweb/dist` to the `deploy` branch (GitHub Pages).
- `relaydeploy` publishes `relayserver/` to the `relayserver` branch (hosted on Render at `wss://ctrlv.onrender.com/ws`).
- `forcepub` or `[publish]`, or a `v*` tag, makes `release.yml` upload `release/release-<tag>/*` to a GitHub Release. The directory must be committed.

## Known quirks

- `ctrlvweb/dist` is committed. Always rebuild it before a `buildweb` commit.
- Message types `web_exe` (web to PC) and `exe_web` (PC to web) are historical names, not typos.
- The relay has no accounts. The room ID is the only secret, so IDs must be 16 to 64 characters.
- Single-key hotkeys swallow those letters system-wide while ctrlv is in command mode.
- No automated test suite. Verify by building (`go build ./...`, `go vet`) and running the daemon.
