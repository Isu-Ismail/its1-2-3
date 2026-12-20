package service

// HotkeyHandler listens for global single-key triggers (S stack, X send, D delete, Z replay, Q overlay):
//
//	X = capture screenshot, Z = replay last answer / re-fetch text, Q = toggle overlay.
type HotkeyHandler struct {
	onScreenshot    func()
	onFetchText     func()
	onToggleOverlay func()
	onStack         func()
	onClear         func()
	threadID        uint32
	toggleKey       string // "", "caps_lock" or "num_lock"
	textWhenOn      bool   // true: toggle key ON = typing mode
	stopChan        chan struct{}
}

func NewHotkeyHandler(onScreenshot func(), onFetchText func(), onToggleOverlay func()) *HotkeyHandler {
	return &HotkeyHandler{
		onScreenshot:    onScreenshot,
		onFetchText:     onFetchText,
		onToggleOverlay: onToggleOverlay,
		stopChan:        make(chan struct{}),
	}
}

// SetStackHandlers registers the S (stack a screenshot) and D (delete stack) callbacks.
func (h *HotkeyHandler) SetStackHandlers(onStack func(), onClear func()) {
	h.onStack = onStack
	h.onClear = onClear
}

// SetToggle gates the hotkeys on a lock key's state. toggleKey is "caps_lock" or "num_lock"
// ("" = always active). textWhenOn=true means toggle ON is typing mode; false means toggle ON is command mode.
func (h *HotkeyHandler) SetToggle(toggleKey string, textWhenOn bool) {
	h.toggleKey = toggleKey
	h.textWhenOn = textWhenOn
}

// commandsActive reports whether X/Z/Q should be captured for the given toggle-key state.
func (h *HotkeyHandler) commandsActive(toggleOn bool) bool {
	return toggleOn != h.textWhenOn
}
