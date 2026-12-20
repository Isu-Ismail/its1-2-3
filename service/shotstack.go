package service

import (
	"fmt"
	"runtime/debug"
	"sync"
)

// MaxStackedShots caps how many screenshots can wait in RAM (~100 KB each; Groq vision also accepts at most 5 images per request).
const MaxStackedShots = 5

var shotStack struct {
	mu    sync.Mutex
	shots []string
}

// PushShot adds a base64 screenshot to the in-RAM stack and returns the new size.
func PushShot(b64 string) (int, error) {
	shotStack.mu.Lock()
	defer shotStack.mu.Unlock()
	if len(shotStack.shots) >= MaxStackedShots {
		return len(shotStack.shots), fmt.Errorf("screenshot stack is full (%d); send with X or clear with D", MaxStackedShots)
	}
	shotStack.shots = append(shotStack.shots, b64)
	return len(shotStack.shots), nil
}

// StackedShotCount returns the number of waiting screenshots.
func StackedShotCount() int {
	shotStack.mu.Lock()
	defer shotStack.mu.Unlock()
	return len(shotStack.shots)
}

// TakeShots returns all stacked screenshots (oldest first) and empties the stack.
func TakeShots() []string {
	shotStack.mu.Lock()
	shots := shotStack.shots
	shotStack.shots = nil
	shotStack.mu.Unlock()
	return shots
}

// ClearShots drops every stacked screenshot and asks the runtime to return the memory to the OS.
func ClearShots() int {
	n := len(TakeShots())
	debug.FreeOSMemory()
	return n
}

// ReleaseMemory asks the Go runtime to hand freed memory back to the OS.
func ReleaseMemory() {
	debug.FreeOSMemory()
}
