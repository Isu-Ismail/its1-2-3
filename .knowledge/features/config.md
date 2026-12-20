# Config (`~/.ctrlv/ctrlv_config.json`)

| Key | Type | Default | Notes |
|---|---|---|---|
| `provider` | string | `openrouter` | `openrouter`, `openai`, `groq`, `google`, `auto`, `antigravity` (see antigravity.md) |
| `api_key` | string | `""` | Never logged or copied by repair |
| `model` | string | `openrouter/auto` | for `antigravity` use e.g. `hydrogen:medium` |
| `custom_prompt` | string | solve-the-screenshot prompt | Should tell the model to answer `blink:N` or `blink:N:M` when using `-l` |
| `max_tokens` | int | 2048 | > 0 |
| `relay_url` | string | `wss://ctrlv.onrender.com/ws` | must start with `ws://` or `wss://` |
| `editor` | string | `""` | used by `ctrlv config` |
| `led_choice` | string | `caps_lock` | `caps_lock` or `num_lock` |
| `toggle_command` | string | `""` | lock key that switches the single-key hotkeys on or off. Must differ from `led_choice`. Empty = hotkeys always on |
| `on_textinput` | bool | `false` | false: toggle ON = commands. true: toggle ON = typing. Requires `toggle_command` |
| `image_max_edge` | int | 1280 | 256 to 4096, longest side after downscale |
| `save` | false or string | `false` | A folder path turns on saving, see "Saving" below. `false` or `""` = off. `true` is invalid and reset to `false` |
| `logs` | bool | `false` | `true` records daemon logs in RAM so `ctrlv logs` works. `false` discards them. Never written to disk. Read when the daemon starts, so restart after changing it |

## Example output

`ctrlv example` (and the end of `ctrlv -h`) prints an example config, an example prompt and a short how-it-works guide. It is built from `defaultAppConfig()` plus `ExamplePrompt` in `service/examples.go` and never reads the user's file, so it is identical on every run and always lists every current key. The prompt has two `[EDIT]` placeholders (subject, question type) and a fixed `[KEEP]` reply format (`blink:N`, `blink:N:M`) that `ParseBlinkCounts` in `led.go` depends on. If the blink format changes, update `ExamplePrompt` and the text in `examples.go` (root) too.

Config files are written with HTML escaping off (`marshalConfig`), so `<` and `>` in prompts stay readable.

## Saving (`save`)

`service/save.go`. With `"save": "C:/ctrlv_saves"` every send is saved under `<save>/session_N/`:

- `1.jpg`, `3.jpg` ... one screenshot sent as entry N. Several screenshots sent together go into a folder, `2/1.jpg`, `2/2.jpg` ...
- `conversation.md`: one section per entry (`## #N`) with the screenshots embedded, the question text for clipboard questions, and the reply (or the error).
- A new `session_N` folder is created every time the service starts (next free number).
- The path is created if missing and probed for write access when the service starts (`CheckSavePath`). If that fails the service prints a warning and runs with saving off; the config value is not changed (an unplugged drive must not wipe the setting).
- Relay mode saves the original screenshots (not the stitched image); web replies are filed under the last entry sent.
- The room ID is deliberately not written to disk. Screenshots are saved when X sends them; screenshots deleted with D are never saved.
- Saving contradicts the "RAM only" promise of `-l`; the start-up banner says so when saving is on.
- In Windows paths inside JSON use `/` (C:/ctrlv_saves) or a doubled backslash (C:\\ctrlv_saves). A single backslash makes the whole file invalid JSON and the repair resets everything (old file kept as `.bak`).

## Behavior

- `RepairConfig()` (`service/config_repair.go`) runs first on every command. It adds missing keys, resets invalid values to defaults, removes unknown keys, resolves the `toggle_command` equals `led_choice` conflict, saves the old file as `ctrlv_config.json.bak`, and prints one line per change. It never changes a valid value. A file that is not valid JSON is backed up and reset entirely (the API key is lost, the user must re-enter it).
- `LoadAppConfig()` then parses strictly (`DisallowUnknownFields`) and `validate()` returns named errors with the file path, for example `toggle_command and led_choice are both "caps_lock"`.
- The JSON tags have no `omitempty`. With it, an empty `editor` was re-added on every run.
- Adding a key: update the struct, `validConfigKeys`, `defaultAppConfig()`, `validate()` and `RepairConfig()`.
