# Antigravity (ACP) provider

`provider: "antigravity"` makes standalone mode use the user's own Antigravity CLI (`agy`) instead of an API key. Code: `service/acp_antigravity.go`.

## Config

```json
"provider": "antigravity",
"model": "hydrogen:medium"
```

- `api_key` is not needed for this provider.
- `model` accepts a full ID (`gemini-4-hydrogen-medium`) or a shorthand (`hydrogen:medium`, case-insensitive). Every part must equal one dash-separated segment of exactly one model ID, so `hydrogen` alone is ambiguous and is rejected with the list of models. The list comes from the agent (`agy models`; at the time of writing: hydrogen low, medium, high, xhigh). `openrouter/auto` (the untouched default) or an empty model is an error for this provider.
- Requires `agy` in PATH and a one-time login (`agy acp --login`).

## How it works

- ctrlv is the ACP client. It starts `agy acp --disable-telemetry` in an empty temp directory, speaks newline-delimited JSON-RPC 2.0 over stdio, and keeps the process warm for the life of the daemon (`ShutdownAntigravity` on exit).
- Each request opens a fresh session (`session/new`, no history), selects the model with `session/set_model`, sends one `session/prompt` with the text and all stacked screenshots as image blocks, collects `agent_message_chunk` text until the reply, then `session/close`.
- No tools: the client declares no fs/terminal capability, rejects every `session/request_permission`, and the prompt tells the agent not to use tools.
- `ctrlv standalone` runs a preflight (`TestAntigravity`): agy installed, logged in, accepts images, model resolves.
- A request is serialised with a mutex, with a 3 minute timeout (then `session/cancel`).

## Gotchas

- The agent adds a large fixed system prompt: about 20,000 input tokens even for a tiny image, regardless of `--include-default-customizations`. Image downscaling still helps, but the baseline is high.
- Latency: roughly 4 s for a text question, about 12 s for 3 images (hydrogen low), plus about 4 s one-time start-up.
- Only Antigravity is implemented. Other ACP agents (Claude, Codex, Gemini CLI) would reuse this client with a different command, not yet done.
- `ResolveAntigravityModel` hard-codes nothing about "gemini-4"; it only matches segments.
