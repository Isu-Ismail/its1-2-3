//go:build linux

package service

import (
	"log"
	"sync"
	"time"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// Start implementation for Linux (Pure Go X11 global single-key listener: X, Z, Q)
func (h *HotkeyHandler) Start() {
	X, err := xgb.NewConn()
	if err != nil {
		log.Printf("[Hotkey Error] Linux X11 connection failed: %v. (Hotkeys available via CLI triggers)", err)
		<-h.stopChan
		return
	}
	defer X.Close()

	setup := xproto.Setup(X)
	root := setup.DefaultScreen(X).Root

	minKC := setup.MinKeycode
	maxKC := setup.MaxKeycode
	mapping, err := xproto.GetKeyboardMapping(X, minKC, byte(maxKC-minKC+1)).Reply()
	if err != nil {
		log.Printf("[Hotkey Error] Failed to get X11 keyboard mapping: %v", err)
		<-h.stopChan
		return
	}

	var keycodeX, keycodeZ, keycodeQ, keycodeS, keycodeD xproto.Keycode
	keysymsPerKeycode := int(mapping.KeysymsPerKeycode)
	for i := 0; i < int(maxKC-minKC+1); i++ {
		kc := minKC + xproto.Keycode(i)
		for j := 0; j < keysymsPerKeycode; j++ {
			sym := mapping.Keysyms[i*keysymsPerKeycode+j]
			if (sym == 0x0078 || sym == 0x0058) && keycodeX == 0 {
				keycodeX = kc
			}
			if (sym == 0x007a || sym == 0x005a) && keycodeZ == 0 {
				keycodeZ = kc
			}
			if (sym == 0x0071 || sym == 0x0051) && keycodeQ == 0 {
				keycodeQ = kc
			}
			if (sym == 0x0073 || sym == 0x0053) && keycodeS == 0 {
				keycodeS = kc
			}
			if (sym == 0x0064 || sym == 0x0044) && keycodeD == 0 {
				keycodeD = kc
			}
		}
	}

	// Fallback keycodes (standard US QWERTY: X=53, Z=52, Q=24)
	if keycodeX == 0 {
		keycodeX = 53
	}
	if keycodeZ == 0 {
		keycodeZ = 52
	}
	if keycodeQ == 0 {
		keycodeQ = 24
	}
	if keycodeS == 0 {
		keycodeS = 39
	}
	if keycodeD == 0 {
		keycodeD = 40
	}

	// No modifier, plus NumLock / CapsLock variants
	masks := []uint16{
		0,
		uint16(xproto.ModMask2),
		uint16(xproto.ModMaskLock),
		uint16(xproto.ModMask2) | uint16(xproto.ModMaskLock),
	}
	hotkeyCodes := []xproto.Keycode{keycodeX, keycodeZ, keycodeQ, keycodeS, keycodeD}

	var stateMu sync.Mutex
	grabbed := false
	setActive := func(active bool) {
		stateMu.Lock()
		defer stateMu.Unlock()
		if active == grabbed {
			return
		}
		for _, m := range masks {
			for _, kc := range hotkeyCodes {
				if active {
					_ = xproto.GrabKey(X, true, root, m, kc, xproto.GrabModeAsync, xproto.GrabModeAsync)
				} else {
					_ = xproto.UngrabKey(X, kc, root, m)
				}
			}
		}
		grabbed = active
		if active {
			log.Println("[Hotkey] Command mode: S / X / D / Z / Q are captured by ctrlv")
		} else {
			log.Println("[Hotkey] Typing mode: S / X / D / Z / Q pass through as normal keys")
		}
	}

	if h.toggleKey == "" {
		setActive(true)
	} else {
		// Modifier mask bits: Lock = Caps Lock, Mod2 = Num Lock (standard X11 mapping)
		toggleMask := uint16(xproto.ModMaskLock)
		if h.toggleKey == "num_lock" {
			toggleMask = uint16(xproto.ModMask2)
		}
		toggleOn := func() bool {
			reply, err := xproto.QueryPointer(X, root).Reply()
			if err != nil {
				return false
			}
			return reply.Mask&toggleMask != 0
		}
		log.Printf("[Hotkey] Toggle key: %s (on_textinput=%v)", h.toggleKey, h.textWhenOn)
		setActive(h.commandsActive(toggleOn()))
		go func() {
			t := time.NewTicker(100 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-h.stopChan:
					return
				case <-t.C:
					setActive(h.commandsActive(toggleOn()))
				}
			}
		}()
	}

	log.Printf("[Hotkey] Linux X11 global keys: X (Send Screenshots) | S (Stack) | D (Delete Stack) | Z (Replay / Fetch Text) | Q (Toggle Overlay)")

	errChan := make(chan error, 1)
	go func() {
		for {
			ev, err := X.WaitForEvent()
			if err != nil {
				errChan <- err
				return
			}
			if ev == nil {
				continue
			}
			if kp, ok := ev.(xproto.KeyPressEvent); ok {
				switch kp.Detail {
				case keycodeX:
					log.Println("[Hotkey] Pressed: X (Send Screenshots)")
					if h.onScreenshot != nil {
						go h.onScreenshot()
					}
				case keycodeS:
					log.Println("[Hotkey] Pressed: S (Stack Screenshot)")
					if h.onStack != nil {
						go h.onStack()
					}
				case keycodeD:
					log.Println("[Hotkey] Pressed: D (Delete Stack)")
					if h.onClear != nil {
						go h.onClear()
					}
				case keycodeZ:
					log.Println("[Hotkey] Pressed: Z (Replay / Fetch Text)")
					if h.onFetchText != nil {
						go h.onFetchText()
					}
				case keycodeQ:
					log.Println("[Hotkey] Pressed: Q (Toggle Overlay)")
					if h.onToggleOverlay != nil {
						go h.onToggleOverlay()
					}
				}
			}
		}
	}()

	select {
	case <-h.stopChan:
		return
	case err := <-errChan:
		log.Printf("[Hotkey Warning] X11 event loop stopped: %v", err)
	}
}

// Stop implementation for Linux
func (h *HotkeyHandler) Stop() {
	select {
	case h.stopChan <- struct{}{}:
	default:
	}
}
