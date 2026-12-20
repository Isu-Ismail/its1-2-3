package main

import (
	"flag"
	"fmt"
	"os"

	"ctrlv/service"
)

const Version = "v1.0.0"

func printVersion() {
	fmt.Printf("ctrlv %s (Realtime Cross-Device Screenshot & Clipboard Sync CLI)\n", Version)
}

// subcommands are the first positional words ctrlv understands; any other first word is a room ID.
var subcommands = map[string]bool{
	"config": true, "setup": true, "newroom": true, "status": true, "stop": true,
	"standalone": true, "example": true, "snap": true, "text": true, "fetch": true, "logs": true,
}

func main() {
	// Custom usage output (prevents Go standard flag library from dumping auto-generated flags)
	flag.Usage = printUsage

	// Check raw command line args for version or help flags BEFORE flag.Parse()
	for _, arg := range os.Args[1:] {
		if arg == "-v" || arg == "--version" || arg == "version" {
			printVersion()
			return
		}
		if arg == "-h" || arg == "--help" || arg == "help" || arg == "-help" {
			printUsage()
			return
		}
	}

	isDaemonWorker := flag.Bool("daemon", false, "Internal worker daemon flag")
	roomFlag := flag.String("r", "", "Room ID to connect")
	screenFlagShort := flag.Bool("s", false, "Launch stealth screen-share invisible overlay window")
	screenFlagLong := flag.Bool("screen", false, "Launch stealth screen-share invisible overlay window")
	ledFlagShort := flag.Bool("l", false, "Enable hardware keyboard LED indicator (Caps Lock / Num Lock)")
	ledFlagLong := flag.Bool("led", false, "Enable hardware keyboard LED indicator (Caps Lock / Num Lock)")
	flag.Parse()

	args := flag.Args()

	// Go's flag package stops at the first positional word, so "ctrlv standalone -s -l" leaves -s and -l
	// in args. Scan the raw arguments too.
	wantScreen := *screenFlagShort || *screenFlagLong || hasAnyFlag(os.Args[1:], "-s", "--screen")
	wantLED := *ledFlagShort || *ledFlagLong || hasAnyFlag(os.Args[1:], "-l", "--led")

	// Upgrade an older config in place (add missing keys, reset invalid ones) and create it if absent
	if changes := service.RepairConfig(); len(changes) > 0 {
		fmt.Printf("[Config] Updated %s (backup: ctrlv_config.json.bak):\n", service.GetConfigPath())
		for _, c := range changes {
			fmt.Printf("  - %s\n", c)
		}
	}
	_, _, _ = service.EnsureConfigExists()

	if len(args) > 0 && subcommands[args[0]] {
		rest := args[1:]
		switch args[0] {
		case "config":
			cmdConfig(rest)
		case "setup":
			service.RunSetup()
		case "newroom":
			cmdNewRoom()
		case "example":
			printExamples()
		case "status":
			service.QueryStatus()
		case "stop":
			service.RequestStop()
		case "standalone":
			if *isDaemonWorker {
				runStandaloneDaemonWorker(wantScreen, wantLED)
			} else {
				spawnBackgroundStandalone(wantScreen, wantLED)
			}
		case "snap":
			cmdSnap(rest, *roomFlag)
		case "text":
			cmdText(rest, *roomFlag)
		case "fetch":
			cmdFetch(rest, *roomFlag)
		case "logs":
			cmdLogs(rest)
		}
		return
	}

	roomID := *roomFlag
	if roomID == "" && len(args) > 0 {
		roomID = args[0]
	}
	if roomID == "" {
		printUsage()
		return
	}

	// Interactive run: verify the relay first, then spawn the background worker
	if !*isDaemonWorker {
		spawnBackgroundDaemon(roomID, wantScreen, wantLED)
		return
	}
	runDaemon(roomID, wantScreen, wantLED)
}

// hasAnyFlag reports whether any of names appears in args.
func hasAnyFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n {
				return true
			}
		}
	}
	return false
}

// resolveActiveRoomID picks the room from -r, a positional argument, or the running daemon's state.
func resolveActiveRoomID(subArgs []string, flagRoom string) string {
	roomID := flagRoom
	if roomID == "" {
		for _, a := range subArgs {
			if a != "-q" && a != "--quiet" && a != "-silent" {
				roomID = a
				break
			}
		}
	}
	// Fall back to the active daemon state file
	if roomID == "" {
		if state, err := service.LoadState(); err == nil {
			roomID = state.RoomID
		}
	}
	if roomID == "" {
		fmt.Println("[Error] No room ID. Pass one with -r <roomid> or start the service first.")
		os.Exit(1)
	}
	if err := service.ValidateRoomID(roomID); err != nil {
		fmt.Printf("[Error] %v\n", err)
		os.Exit(1)
	}
	return roomID
}

func printUsage() {
	fmt.Println("ctrlv - Realtime Cross-Device Screenshot & Clipboard Sync CLI")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  ctrlv config             Open ctrlv_config.json in text editor (notepad/nano/saved editor)")
	fmt.Println("  ctrlv config -e <editor>  Set preferred editor (e.g. code, notepad, nano) & open config")
	fmt.Println("  ctrlv standalone        Run Direct AI mode (Direct AI solve)")
	fmt.Println("  ctrlv standalone -l     Run Direct AI mode + Hardware Keyboard LED Indicator")
	fmt.Println("  ctrlv standalone -s     Run Direct AI mode + Screen-Share Invisible Overlay Notepad")
	fmt.Println("  ctrlv standalone -s -l  Run Direct AI mode + Overlay + LED Indicator")
	fmt.Println("  ctrlv -r <roomid>       Start Room sync background service (Zero-Config Relay)")
	fmt.Println("  ctrlv -r <roomid> -l    Start Room sync + Hardware Keyboard LED Indicator")
	fmt.Println("  ctrlv -r <roomid> -s    Start Room sync + Stealth Overlay Notepad")
	fmt.Println("  ctrlv -r <roomid> -s -l Start Room sync + Stealth Overlay + LED Indicator")
	fmt.Println("  ctrlv example           Print an example config, an example prompt and how it works")
	fmt.Println("  ctrlv newroom           Print a new random, unguessable room ID")
	fmt.Println("  ctrlv setup             Linux: silence shutter sound & remove old GNOME shortcuts (needs Xorg session)")
	fmt.Println("  ctrlv status            Check if ctrlv service is currently running")
	fmt.Println("  ctrlv snap              Capture one screenshot and upload it to the room (relay mode, ignores the stack)")
	fmt.Println("  ctrlv text              Trigger sending clipboard question text to room")
	fmt.Println("  ctrlv fetch             Copy the latest web text to the clipboard (same as Z)")
	fmt.Println("  ctrlv logs              View current in-memory daemon logs")
	fmt.Println("  ctrlv logs -t           Stream live in-memory logs in real time")
	fmt.Println("  ctrlv stop              Stop the running ctrlv background service")
	fmt.Println("  ctrlv -v, --version     Print version information")
	fmt.Println("  ctrlv -h, --help        Show this help screen")
	fmt.Println()
	fmt.Println("Hotkeys when running (global, no modifier - S/X/D/Z/Q are captured system-wide):")
	fmt.Println("  S                       Capture a screenshot and stack it in RAM (nothing is sent)")
	fmt.Println("  X                       Send all stacked screenshots (or capture+send one if none stacked); clears the stack")
	fmt.Println("  D                       Delete all stacked screenshots from RAM")
	fmt.Println("  Z                       Re-sync text on clipboard / Replay LED blink")
	fmt.Println("  Q                       Toggle stealth overlay notepad show/hide")
	fmt.Println()
	fmt.Println("Typing vs commands (optional, in the config file):")
	fmt.Println("  toggle_command          \"caps_lock\" or \"num_lock\": that lock key switches S/X/D/Z/Q between commands and normal typing")
	fmt.Println("  on_textinput            false: lock key ON = commands (default). true: lock key ON = typing")
	fmt.Println("  led_choice              Lock key used for LED answers (-l); must differ from toggle_command")
	fmt.Println()
	fmt.Println("AI provider (standalone mode, in the config file):")
	fmt.Println("  provider                openrouter, openai, groq, google, or antigravity")
	fmt.Println("  antigravity             Use your own 'agy' CLI over ACP, no API key. model example: \"hydrogen:medium\"")
	fmt.Println("  save                    false (default) or a folder path: saves screenshots (1.jpg, or folder 2/ for several) and replies (conversation.md) in session_N folders")
	fmt.Println("  image_max_edge          Longest screenshot side in pixels (256-4096, default 1280); smaller = fewer tokens")
	fmt.Println()
	printExamples()
}
