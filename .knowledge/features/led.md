# LED answer signalling (`-l`)

The answer is shown as blinks of Caps Lock or Num Lock (`led_choice`). The clipboard is bypassed, so the answer stays in RAM only.

- The AI reply must contain `blink:N` (N is 1 to 9, or A to D meaning 1 to 4). Several answers use `blink:2:3`, up to 10.
- Sequence per answer: one 2.5 s long ON, 0.5 s OFF, N blinks of 0.4 s ON and 0.4 s OFF, then a 0.4 s pause. The next long ON marks the next answer. The LED always ends OFF.
- A startup self-test blinks 5 times. `Z` replays the stored sequence (`lastCounts` in `service/led.go`).
- The LED key must differ from `toggle_command`, otherwise the blinking would flip the hotkey mode.
- Windows only (`led_windows.go` uses `keybd_event` and `GetKeyState`). Other OS files are no-op stubs.
