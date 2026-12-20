# Hotkeys and screenshot stack

| Key | Action |
|---|---|
| `S` | Capture and push to the RAM stack. Nothing is sent |
| `X` | Send the whole stack, or capture and send one screenshot if the stack is empty. Empties the stack |
| `D` | Delete the stack and call `debug.FreeOSMemory()` |
| `Z` | Replay the last LED sequence, or re-fetch the latest web text (relay mode) |
| `Q` | Toggle the stealth overlay (Windows) |

## Gotchas

- Keys are registered without a modifier, so while ctrlv is in command mode these letters do not type anywhere. `toggle_command` plus `on_textinput` exists to solve that.
- The stack is capped at 5 (`MaxStackedShots`) because Groq vision accepts at most 5 images per request.
- `X` empties the stack as soon as it takes the images. If the AI call fails the images are gone by design (memory is dropped immediately).
- Standalone mode sends all images in a single request (`SolveScreenshotsDirect`) with an extra sentence saying they are consecutive parts of one problem. Relay mode stitches them top to bottom into one image (`StitchShots`) because the web AI solver takes one image and the relay keeps only the latest image per room. Many stacked screenshots make a very tall stitched image, so small text may become hard to read.
- The old `Ctrl+Shift+S/F/T/H` combos and the send-text hotkey were removed. `ctrlv text` and the IPC trigger still work. `ctrlv snap` is a separate one-shot: it captures one screenshot and uploads it straight to the room (relay mode); it does not use the stack. `ctrlv fetch` copies the latest web text (same as Z).
- `ctrlv setup` on Linux no longer installs GNOME shortcuts. It silences the shutter sound, removes the old `ctrlv-*` shortcuts and warns on Wayland.
