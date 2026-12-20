package service

import (
	"context"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxBlinkAnswers limits how many answers one response can signal (e.g. blink:2:3:1).
const maxBlinkAnswers = 10

var (
	// "blink:2" or "blink:2:3:1" (digits 1-9 or letters A-D, colon separated)
	blinkRegex  = regexp.MustCompile(`(?i)blink\s*:\s*([1-9a-d](?:\s*:\s*[1-9a-d])*)`)
	optionRegex = regexp.MustCompile(`(?i)^(?:option|choice|answer)?\s*[\(\[]?([1-9]|[a-dA-D])[\)\]]?\.?$`)
)

// ParseBlinkCounts extracts one blink count per answer from a text response.
//  1. "blink:N" or "blink:N:M:..." anywhere in the text (case-insensitive); N may be 1-9 or A-D.
//  2. Fallback: the whole trimmed text is a single digit (1-9) or option letter (A-D), e.g. "3", "(C)".
func ParseBlinkCounts(text string) ([]int, bool) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil, false
	}

	if m := blinkRegex.FindStringSubmatch(clean); len(m) > 1 {
		var counts []int
		for _, tok := range strings.Split(m[1], ":") {
			count, ok := mapOptionToCount(tok)
			if !ok {
				return nil, false
			}
			counts = append(counts, count)
		}
		if len(counts) > maxBlinkAnswers {
			counts = counts[:maxBlinkAnswers]
		}
		return counts, true
	}

	if len(clean) == 1 {
		if count, ok := mapOptionToCount(clean); ok {
			return []int{count}, true
		}
	}

	if m := optionRegex.FindStringSubmatch(clean); len(m) > 1 {
		if count, ok := mapOptionToCount(m[1]); ok {
			return []int{count}, true
		}
	}

	return nil, false
}

func mapOptionToCount(token string) (int, bool) {
	t := strings.TrimSpace(token)
	if len(t) != 1 {
		return 0, false
	}
	ch := t[0]
	if ch >= '1' && ch <= '9' {
		n, err := strconv.Atoi(t)
		if err == nil {
			return n, true
		}
	}
	switch strings.ToUpper(t) {
	case "A":
		return 1, true
	case "B":
		return 2, true
	case "C":
		return 3, true
	case "D":
		return 4, true
	}
	return 0, false
}

// Global LED Manager
type ledManager struct {
	mu             sync.Mutex
	cancel         context.CancelFunc
	lastCounts     []int
	lastAnswerText string
}

var globalLEDMgr = &ledManager{}

// TriggerLEDIfEnabled parses the text and executes the LED alert and blink sequence if an answer is detected.
func TriggerLEDIfEnabled(text string, choice string) {
	counts, found := ParseBlinkCounts(text)
	if !found || len(counts) == 0 {
		return
	}

	globalLEDMgr.mu.Lock()
	globalLEDMgr.lastCounts = counts
	globalLEDMgr.lastAnswerText = text
	// Cancel any currently running sequence
	if globalLEDMgr.cancel != nil {
		globalLEDMgr.cancel()
		globalLEDMgr.cancel = nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	globalLEDMgr.cancel = cancel
	globalLEDMgr.mu.Unlock()

	log.Printf("[LED] Answer detected: blinks %v (Indicator: %s, Stored in RAM)", counts, choice)
	go executeLEDSequence(ctx, choice, counts)
}

// GetLastAnswerRAM retrieves the last stored answer directly from RAM without touching the clipboard.
func GetLastAnswerRAM() string {
	globalLEDMgr.mu.Lock()
	defer globalLEDMgr.mu.Unlock()
	return globalLEDMgr.lastAnswerText
}

// ReplayLEDIfEnabled replays the most recent LED answer sequence (e.g. on Z).
func ReplayLEDIfEnabled(choice string) {
	globalLEDMgr.mu.Lock()
	counts := globalLEDMgr.lastCounts
	if len(counts) == 0 {
		globalLEDMgr.mu.Unlock()
		log.Println("[LED] No previous answer sequence to replay.")
		return
	}

	if globalLEDMgr.cancel != nil {
		globalLEDMgr.cancel()
		globalLEDMgr.cancel = nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	globalLEDMgr.cancel = cancel
	globalLEDMgr.mu.Unlock()

	log.Printf("[LED] Replaying previous answer sequence: blinks %v (Indicator: %s)", counts, choice)
	go executeLEDSequence(ctx, choice, counts)
}

// executeLEDSequence performs the hardware LED sequence:
//  1. Initial State: force OFF.
//  2. For each answer: one long ON (2.5s, "answer follows"), OFF for 500ms,
//     then 'count' blinks (ON 400ms / OFF 400ms).
//  3. Final State: always finish OFF.
//
// With several answers (blink:2:3) the next long ON marks the start of the next answer.
func executeLEDSequence(ctx context.Context, choice string, counts []int) {
	vk := resolveVKCode(choice)

	sleepOrCancel := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			forceHardwareLEDState(vk, false)
			return false
		case <-time.After(d):
			return true
		}
	}

	forceHardwareLEDState(vk, false)
	if !sleepOrCancel(200 * time.Millisecond) {
		return
	}

	for _, count := range counts {
		// Long blink: an answer is about to be shown
		forceHardwareLEDState(vk, true)
		if !sleepOrCancel(2500 * time.Millisecond) {
			return
		}
		forceHardwareLEDState(vk, false)
		if !sleepOrCancel(500 * time.Millisecond) {
			return
		}

		for i := 1; i <= count; i++ {
			forceHardwareLEDState(vk, true)
			if !sleepOrCancel(400 * time.Millisecond) {
				return
			}
			forceHardwareLEDState(vk, false)
			if !sleepOrCancel(400 * time.Millisecond) {
				return
			}
		}

		// Pause so the last blink is clearly separated from the next long blink
		if !sleepOrCancel(400 * time.Millisecond) {
			return
		}
	}

	forceHardwareLEDState(vk, false)
	log.Printf("[LED] Sequence complete: blinks %v finished. LED reset to OFF.", counts)
}

// PlayLEDStartupSequence runs a fast 5-blink self-test sequence to confirm hardware LED functionality on launch.
func PlayLEDStartupSequence(choice string) {
	vk := resolveVKCode(choice)
	log.Printf("[LED] Running startup self-test (5 quick blinks on %s)...", choice)

	// Ensure initially OFF
	forceHardwareLEDState(vk, false)
	time.Sleep(100 * time.Millisecond)

	for i := 1; i <= 5; i++ {
		forceHardwareLEDState(vk, true)
		time.Sleep(180 * time.Millisecond)
		forceHardwareLEDState(vk, false)
		time.Sleep(180 * time.Millisecond)
	}

	// Guarantee final state is OFF
	forceHardwareLEDState(vk, false)
	log.Printf("[LED] Startup self-test complete. LED indicator ready and set to OFF.")
}
