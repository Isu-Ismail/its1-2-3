package main

import (
	"fmt"
	"os"
	"strings"

	"ctrlv/service"

	"github.com/atotto/clipboard"
)

// reporter prints CLI results unless -q / --quiet was passed.
type reporter struct{ quiet bool }

func (r reporter) say(format string, a ...interface{}) {
	if !r.quiet {
		fmt.Printf(format+"\n", a...)
	}
}

func cmdConfig(args []string) {
	editorFlag := ""
	for i, a := range args {
		switch {
		case (a == "-e" || a == "--editor") && i+1 < len(args):
			editorFlag = args[i+1]
		case strings.HasPrefix(a, "-e="):
			editorFlag = strings.TrimPrefix(a, "-e=")
		case strings.HasPrefix(a, "--editor="):
			editorFlag = strings.TrimPrefix(a, "--editor=")
		}
	}
	if err := service.OpenConfigInEditor(editorFlag); err != nil {
		fmt.Printf("[Error] Failed to open config editor: %v\n", err)
	}
}

func cmdNewRoom() {
	id, err := service.GenerateRoomID()
	if err != nil {
		fmt.Printf("[Error] Could not generate room ID: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(id)
}

func cmdSnap(args []string, roomFlag string) {
	out := reporter{quiet: hasAnyFlag(args, "-q", "--quiet", "-silent")}
	roomID := resolveActiveRoomID(args, roomFlag)
	relayService := service.NewRelayService("")
	b64Img, err := service.CaptureScreenSilent()
	if err != nil {
		out.say("[Error] Screen capture failed: %v", err)
		return
	}
	if err := relayService.UploadScreenshot(roomID, b64Img); err != nil {
		out.say("[Error] Snap upload failed: %v", err)
		return
	}
	out.say("[SUCCESS] Screenshot uploaded to room '%s' via Relay!", roomID)
}

func cmdText(args []string, roomFlag string) {
	out := reporter{quiet: hasAnyFlag(args, "-q", "--quiet", "-silent")}
	roomID := resolveActiveRoomID(args, roomFlag)
	relayService := service.NewRelayService("")
	clipText, err := clipboard.ReadAll()
	if err != nil || clipText == "" {
		out.say("[Error] Clipboard is empty or unreadable!")
		return
	}
	if err := relayService.UploadQuestionText(roomID, clipText); err != nil {
		out.say("[Error] Text upload failed: %v", err)
		return
	}
	out.say("[SUCCESS] Clipboard text uploaded to room '%s' via Relay!", roomID)
}

func cmdFetch(args []string, roomFlag string) {
	out := reporter{quiet: hasAnyFlag(args, "-q", "--quiet", "-silent")}
	if err := service.TriggerFetchIPC(); err == nil {
		out.say("[SUCCESS] Triggered fetch & updated PC system clipboard with Text!")
		return
	}
	// Daemon not running: fetch directly from the relay server
	roomID := resolveActiveRoomID(args, roomFlag)
	relayService := service.NewRelayService("")
	text, err := relayService.FetchLatestWebText(roomID)
	if err == nil && text != "" {
		_ = clipboard.WriteAll(text)
		out.say("[SUCCESS] Fetched Text and updated PC clipboard: \"%s\"", text)
		return
	}
	out.say("[Error] Could not fetch Text from relay server!")
}

func cmdLogs(args []string) {
	if cfg, err := service.LoadAppConfig(); err == nil && !cfg.Logs {
		fmt.Println("[Notice] Logging is off, so there is nothing to show. Set \"logs\": true in the config (ctrlv config), then restart the service.")
	}
	service.StreamLogs(hasAnyFlag(args, "-t", "--tail", "-f"))
}
