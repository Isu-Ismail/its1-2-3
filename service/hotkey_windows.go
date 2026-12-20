//go:build windows

package service

import (
	"log"
	"runtime"
	"syscall"
	"unsafe"
)

// Win32 Hotkey Constants
const (
	MOD_ALT      = 0x0001
	MOD_CONTROL  = 0x0002
	MOD_SHIFT    = 0x0004
	MOD_WIN      = 0x0008
	MOD_NOREPEAT = 0x4000

	WM_HOTKEY = 0x0312
	WM_QUIT   = 0x0012
	WM_TIMER  = 0x0113

	VK_X = 0x58 // 'X' key
	VK_Z = 0x5A // 'Z' key
	VK_Q = 0x51 // 'Q' key
	VK_S = 0x53 // 'S' key
	VK_D = 0x44 // 'D' key

	HOTKEY_KEY_X_ID = 1001
	HOTKEY_KEY_Z_ID = 1002
	HOTKEY_KEY_Q_ID = 1003
	HOTKEY_KEY_S_ID = 1004
	HOTKEY_KEY_D_ID = 1005
)

type MSG struct {
	HWnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// Start registers Windows global hotkeys and listens in a dedicated event loop
func (h *HotkeyHandler) Start() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	user32 := syscall.NewLazyDLL("user32.dll")
	kernel32 := syscall.NewLazyDLL("kernel32.dll")

	procRegisterHotKey := user32.NewProc("RegisterHotKey")
	procUnregisterHotKey := user32.NewProc("UnregisterHotKey")
	procGetMessage := user32.NewProc("GetMessageW")
	procGetCurrentThreadId := kernel32.NewProc("GetCurrentThreadId")

	threadID, _, _ := procGetCurrentThreadId.Call()
	h.threadID = uint32(threadID)

	keys := []struct {
		id   int
		vk   uintptr
		name string
	}{
		{HOTKEY_KEY_X_ID, VK_X, "X (Send Screenshots)"},
		{HOTKEY_KEY_S_ID, VK_S, "S (Stack Screenshot)"},
		{HOTKEY_KEY_D_ID, VK_D, "D (Delete Stack)"},
		{HOTKEY_KEY_Z_ID, VK_Z, "Z (Replay / Fetch Text)"},
		{HOTKEY_KEY_Q_ID, VK_Q, "Q (Toggle Overlay)"},
	}

	var pollToggle func()
	registered := false
	setActive := func(active bool) {
		if active == registered {
			return
		}
		for _, k := range keys {
			if active {
				r, _, err := procRegisterHotKey.Call(0, uintptr(k.id), uintptr(MOD_NOREPEAT), k.vk)
				if r == 0 {
					log.Printf("[Hotkey] Warning: Failed to register %s: %v", k.name, err)
				}
			} else {
				procUnregisterHotKey.Call(0, uintptr(k.id))
			}
		}
		registered = active
		if active {
			log.Println("[Hotkey] Command mode: S / X / D / Z / Q are captured by ctrlv")
		} else {
			log.Println("[Hotkey] Typing mode: S / X / D / Z / Q pass through as normal keys")
		}
	}

	if h.toggleKey == "" {
		setActive(true)
	} else {
		toggleVK := resolveVKCode(h.toggleKey)
		log.Printf("[Hotkey] Toggle key: %s (on_textinput=%v)", h.toggleKey, h.textWhenOn)
		setActive(h.commandsActive(isHardwareLEDOn(toggleVK)))
		procSetTimer := user32.NewProc("SetTimer")
		procSetTimer.Call(0, 0, 100, 0) // WM_TIMER every 100ms to poll the toggle key
		pollToggle = func() { setActive(h.commandsActive(isHardwareLEDOn(toggleVK))) }
	}

	defer func() {
		setActive(false)
	}()

	var msg MSG
	for {
		ret, _, _ := procGetMessage.Call(
			uintptr(unsafe.Pointer(&msg)),
			0,
			0,
			0,
		)

		if int32(ret) <= 0 || msg.Message == WM_QUIT {
			log.Println("[Hotkey] Event loop terminated.")
			return
		}

		if msg.Message == WM_TIMER && pollToggle != nil {
			pollToggle()
		}

		if msg.Message == WM_HOTKEY {
			switch msg.WParam {
			case HOTKEY_KEY_X_ID:
				log.Println("[Hotkey] Pressed: X -> Sending Screenshots...")
				if h.onScreenshot != nil {
					go h.onScreenshot()
				}
			case HOTKEY_KEY_S_ID:
				log.Println("[Hotkey] Pressed: S -> Stacking Screenshot...")
				if h.onStack != nil {
					go h.onStack()
				}
			case HOTKEY_KEY_D_ID:
				log.Println("[Hotkey] Pressed: D -> Deleting Stacked Screenshots...")
				if h.onClear != nil {
					go h.onClear()
				}
			case HOTKEY_KEY_Z_ID:
				log.Println("[Hotkey] Pressed: Z -> Replay / Fetch Text...")
				if h.onFetchText != nil {
					go h.onFetchText()
				}
			case HOTKEY_KEY_Q_ID:
				log.Println("[Hotkey] Pressed: Q -> Toggling Overlay Visibility...")
				if h.onToggleOverlay != nil {
					go h.onToggleOverlay()
				}
			}
		}
	}
}

// Stop posts WM_QUIT to terminate GetMessage loop on Windows
func (h *HotkeyHandler) Stop() {
	if h.threadID == 0 {
		return
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	procPostThreadMessage := user32.NewProc("PostThreadMessageW")
	procPostThreadMessage.Call(uintptr(h.threadID), uintptr(WM_QUIT), 0, 0)
}
