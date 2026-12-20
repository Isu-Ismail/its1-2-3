# Architecture

## Processes

`ctrlv` runs as a short-lived front process plus a detached background daemon.

- The front process (no `--daemon` flag) validates the config and the room ID, checks no service is already running (`checkServiceAlreadyRunning`), then re-executes itself with `--daemon` via `setDetachedSysProcAttr` and prints a banner.
- The daemon worker is `runDaemon` (relay mode) or `runStandaloneDaemonWorker` (standalone), both in `daemon.go`. Each builds a `session` (overlay, LED and clipboard options) and the callbacks `onScreenshot`, `onFetchText`, `onSendText`, then calls `session.run`. That starts the IPC server and hotkey handler (S and D handlers come from `stackHandlers`) and waits for a signal or a stop request. `session.deliver` is the single place that outputs text: clipboard or RAM-only with `-l`, LED blink, overlay. Start-up banners share `banner.print`, and the detached spawn is `launchDetached`.
- File split: `main.go` (flags, dispatch, usage), `daemon.go` (both modes), `cli_commands.go` (one-shot subcommands).
- Logs go to an in-memory hub (`service.GlobalLogHub`), never to disk. `ctrlv logs [-t]` reads them over IPC.
- Subcommands (`status`, `stop`, `snap`, `text`, `fetch`, `logs`, `config`, `setup`, `newroom`) run in the front process and talk to the daemon through `service/ipc.go` (local HTTP on 127.0.0.1 plus a state file read by `service.LoadState`).

## Data flow

Relay mode:
```
S -> CaptureScreenSilent -> RAM stack (service/shotstack.go)
X -> TakeShots -> StitchShots (one image) -> RelayService.UploadScreenshot -> relay -> web app
web text -> relay -> RelayService.ListenRoomUpdates -> clipboard (or RAM + LED with -l)
```

Standalone mode:
```
S -> RAM stack
X -> TakeShots (or one fresh capture) -> SolveScreenshotsDirect (one request, N images)
  -> clipboard (or RAM only with -l) -> optional LED blink -> optional overlay text
```

Capture always downscales to `image_max_edge` (default 1280) before JPEG encoding, because image tokens scale with pixel dimensions, not file size.

## Config

One file, `~/.ctrlv/ctrlv_config.json`, struct `AppConfig` in `service/app_config.go`. `main()` calls `service.RepairConfig()` on every command, then `EnsureConfigExists()`. `LoadAppConfig()` is strict (unknown keys are errors) and validates after repair as a safety net. `AIConfig` (ai_config.go) is a derived view produced by `ToAIConfig()`.

## Hotkeys

`service/hotkey.go` defines `HotkeyHandler` with callbacks set through `NewHotkeyHandler`, `SetStackHandlers` and `SetToggle`.

- Windows (`hotkey_windows.go`): `RegisterHotKey` with no modifier for S, X, D, Z, Q. When `toggle_command` is set, a 100 ms `WM_TIMER` polls the lock key with `GetKeyState` and registers or unregisters the keys.
- Linux (`hotkey_linux.go`): X11 `GrabKey` on the same keys, polled through `QueryPointer`. Needs an Xorg session, Wayland does not work.
- Other OS: a stub that only waits.

## Relay server

`relayserver/main.go`: `Hub` (rooms map) and `Room` (clients, latest text and image). Each WebSocket connection is a `Client` with a bounded send queue and a single `writePump` goroutine that does all writes and pings. A full queue drops the client. Limits: 2000 rooms, 10 clients per room, 20 MB read limit, room ID 16 to 64 chars of `[A-Za-z0-9_-]`. An idle room is cleared after 10 minutes and deleted after 30.

## Web app

`ctrlvweb/src`: stores in `lib/stores`, WebSocket client in `lib/services/wsService.ts`, browser-side AI in `aiService.ts`, pages in `pages/`. The room ID is generated with `crypto.getRandomValues` (`generateRoomId` in `wsStore.ts`). The web UI was deliberately not changed during the standalone work.

## Build and deploy

See README. The root module builds with `go build .`. GoReleaser (`.goreleaser.yaml`, `Dockerfile`) builds release archives locally into `release/`, which is committed so `release.yml` can publish it.
