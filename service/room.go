package service

import (
	"crypto/rand"
	"fmt"
	"regexp"
)

// Room IDs act as the shared secret for the relay (it has no accounts), so they must be
// long and unguessable. Keep these rules in sync with relayserver/main.go.
const (
	MinRoomIDLen = 16
	MaxRoomIDLen = 64
)

var roomIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidateRoomID returns a descriptive error if id is not an acceptable room ID.
func ValidateRoomID(id string) error {
	if len(id) < MinRoomIDLen || len(id) > MaxRoomIDLen {
		return fmt.Errorf("room ID %q must be %d-%d characters (got %d); short IDs are guessable. Generate one with 'ctrlv newroom' or in the web app", id, MinRoomIDLen, MaxRoomIDLen, len(id))
	}
	if !roomIDRegex.MatchString(id) {
		return fmt.Errorf("room ID %q may only contain letters, digits, '-' and '_'", id)
	}
	return nil
}

// GenerateRoomID returns "ctrlv-" plus 24 random base36 characters (~124 bits).
func GenerateRoomID() (string, error) {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, len(buf))
	for i, b := range buf {
		out[i] = chars[int(b)%len(chars)]
	}
	return "ctrlv-" + string(out), nil
}
