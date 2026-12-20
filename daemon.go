package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"ctrlv/service"

	"github.com/atotto/clipboard"
)

// ---------------------------------------------------------------------------
// Shared runtime pieces used by both daemon modes (relay and standalone)
// ---------------------------------------------------------------------------

// session holds the per-run options shared by every callback.
type session struct {
	wantScreen bool   // -s: stealth overlay window
	wantLED    bool   // -l: LED signalling, clipboard bypassed
	ledChoice  string // "caps_lock" or "num_lock"
}

// callbacks are the actions the hotkeys and the IPC server can trigger.
type callbacks struct {
	onScreenshot func() // X
	onFetchText  func() // Z
	onSendText   func() // IPC "text"
}

// outputMsgs describes how a piece of text is announced once it is delivered.
type outputMsgs struct {
	tag    string // log prefix
	ram    string // overlay status when stored in RAM only (-l)
	copied string // overlay status when copied to the clipboard
	led    bool   // also play the LED sequence (-l)
}

// status shows a message in the overlay (no-op without -s).
func (s *session) status(msg string) {
	if s.wantScreen {
		service.UpdateOverlayStatus(msg)
	}
}

// startUI launches the optional overlay and the LED self-test.
func (s *session) startUI(overlayName string) {
	if s.wantScreen {
		go service.LaunchStealthOverlay(overlayName)
	}
	if s.wantLED {
		go service.PlayLEDStartupSequence(s.ledChoice)
	}
}

// deliver outputs text produced by the AI or received from the web: clipboard (or RAM only with -l),
// optional LED blink, optional overlay text and status.
func (s *session) deliver(text string, m outputMsgs) {
	if !s.wantLED {
		if err := clipboard.WriteAll(text); err != nil {
			log.Printf("[%s] Clipboard error: %v", m.tag, err)
		} else {
			log.Printf("[%s] Copied to PC system clipboard (%d chars)", m.tag, len(text))
		}
	} else {
		log.Printf("[%s] Stealth mode (-l): text kept in RAM only, clipboard untouched", m.tag)
	}

	if s.wantLED && m.led {
		service.TriggerLEDIfEnabled(text, s.ledChoice)
	}

	if s.wantScreen {
		service.UpdateOverlayText(text)
		if s.wantLED {
			service.UpdateOverlayStatus(m.ram)
		} else {
			service.UpdateOverlayStatus(m.copied)
		}
	}
}

// readClipboardText reads the clipboard for a question; it reports problems to the log and overlay.
func (s *session) readClipboardText(tag string) (string, bool) {
	log.Printf("[%s] Reading PC clipboard question text...", tag)
	s.status("Reading Clipboard Text...")
	text, err := clipboard.ReadAll()
	if err != nil || text == "" {
		log.Printf("[%s] Clipboard is empty or unreadable: %v", tag, err)
		s.status("Clipboard is Empty!")
		return "", false
	}
	return text, true
}

// run starts the IPC server and the hotkeys, then blocks until a signal or `ctrlv stop`.
func (s *session) run(mode, roomID string, cb callbacks) {
	stopChan := make(chan struct{})

	ipcServer := service.NewIPCServer(mode, roomID, stopChan, cb.onScreenshot, cb.onFetchText, cb.onSendText)
	if err := ipcServer.Start(); err != nil {
		log.Printf("IPC Server warning: %v", err)
	}
	defer ipcServer.Stop()

	hotkeyHandler := service.NewHotkeyHandler(cb.onScreenshot, cb.onFetchText, service.ToggleOverlayVisibility)
	applyToggleConfig(hotkeyHandler)
	hotkeyHandler.SetStackHandlers(stackHandlers(s.wantScreen))
	go hotkeyHandler.Start()
	defer hotkeyHandler.Stop()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	select {
	case sig := <-sigChan:
		log.Printf("[Daemon] Received signal %v. Shutting down...", sig)
	case <-stopChan:
		log.Println("[Daemon] Shutdown request received. Exiting...")
	}
}

// setupLogging sends daemon logs to the in-memory hub (never to disk) only when "logs" is true in the
// config. Otherwise log output is discarded and nothing is recorded.
func setupLogging() {
	if cfg, err := service.LoadAppConfig(); err == nil && cfg.Logs {
		log.SetOutput(service.GlobalLogHub)
		return
	}
	log.SetOutput(io.Discard)
}

// checkedSaveRoot returns the resolved "save" folder if saving is enabled and the folder is usable.
// Otherwise it prints why saving is off for this run and returns "".
func checkedSaveRoot() string {
	cfg, err := service.LoadAppConfig()
	if err != nil || !cfg.Save.Enabled() {
		return ""
	}
	if err := service.CheckSavePath(cfg.Save.Path); err != nil {
		fmt.Printf("[Warning] save: %v\n          Saving is disabled for this run (the config value is kept).\n", err)
		return ""
	}
	root, _ := service.ExpandSavePath(cfg.Save.Path)
	return root
}

// startSaving begins a new session folder when "save" is set. Problems are logged and saving stays off.
func startSaving(meta string) {
	cfg, err := service.LoadAppConfig()
	if err != nil || !cfg.Save.Enabled() {
		return
	}
	if err := service.StartRecording(cfg.Save.Path, meta); err != nil {
		log.Printf("[Save] %v (saving disabled for this run)", err)
	}
}

// applyToggleConfig gates the hotkeys on toggle_command / on_textinput from the config file.
func applyToggleConfig(h *service.HotkeyHandler) {
	cfg, err := service.LoadAppConfig()
	if err != nil {
		log.Printf("[Config] %v (hotkeys stay always-on)", err)
		return
	}
	h.SetToggle(cfg.ToggleCommand, cfg.OnTextInput)
}

// mustLoadValidConfig prints the config error and exits so a bad config never starts the daemon.
func mustLoadValidConfig() *service.AppConfig {
	cfg, err := service.LoadAppConfig()
	if err != nil {
		fmt.Printf("[Error] %v\n-> Run 'ctrlv config' to fix it.\n", err)
		os.Exit(1)
	}
	return cfg
}

// collectShots returns the stacked screenshots (emptying the stack), or one fresh capture if none are stacked.
func collectShots() ([]string, error) {
	if shots := service.TakeShots(); len(shots) > 0 {
		return shots, nil
	}
	b64, err := service.CaptureScreenSilent()
	if err != nil {
		return nil, err
	}
	return []string{b64}, nil
}

// stackHandlers builds the S (capture & stack) and D (delete stack) callbacks.
func stackHandlers(wantScreen bool) (onStack func(), onClear func()) {
	status := func(msg string) {
		if wantScreen {
			service.UpdateOverlayStatus(msg)
		}
	}
	onStack = func() {
		b64, err := service.CaptureScreenSilent()
		if err != nil {
			log.Printf("[Capture Error] %v", err)
			status("Capture Error!")
			return
		}
		n, err := service.PushShot(b64)
		if err != nil {
			log.Printf("[Stack] %v", err)
			status("Stack Full! Press X to send or D to clear")
			return
		}
		log.Printf("[Stack] Screenshot stacked in RAM (%d waiting)", n)
		status(fmt.Sprintf("Stacked %d Screenshot(s). X = send, D = delete", n))
	}
	onClear = func() {
		n := service.ClearShots()
		log.Printf("[Stack] Cleared %d stacked screenshot(s) from RAM", n)
		status(fmt.Sprintf("Deleted %d Stacked Screenshot(s)", n))
	}
	return
}

// ---------------------------------------------------------------------------
// Start-up (front process): validate, spawn the detached worker, print the banner
// ---------------------------------------------------------------------------

func checkServiceAlreadyRunning() {
	if state, err := service.LoadState(); err == nil && state.PID > 0 {
		client := http.Client{Timeout: 1 * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s/status", state.Port))
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			modeName := state.Mode
			if modeName == "" {
				modeName = "relay"
			}
			fmt.Printf("[Error] A ctrlv service is ALREADY running (PID: %d, Mode: %s)!\n-> Run 'ctrlv stop' first to stop active service before starting another mode.\n", state.PID, modeName)
			os.Exit(1)
		}
	}
}

// launchDetached re-executes ctrlv as a background worker with --daemon plus the mode flags.
func launchDetached(args []string, wantScreen, wantLED bool) *exec.Cmd {
	execPath, err := os.Executable()
	if err != nil {
		log.Fatalf("Failed to resolve executable path: %v", err)
	}
	if wantScreen {
		args = append(args, "-s")
	}
	if wantLED {
		args = append(args, "-l")
	}
	cmd := exec.Command(execPath, args...)
	setDetachedSysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		log.Fatalf("Failed to start background process: %v", err)
	}
	return cmd
}

func printToggleInfo() {
	cfg, err := service.LoadAppConfig()
	if err != nil || cfg.ToggleCommand == "" {
		return
	}
	cmdState, textState := "ON", "OFF"
	if cfg.OnTextInput {
		cmdState, textState = "OFF", "ON"
	}
	fmt.Printf(" Toggle Key            : %s (%s = S/X/D/Z/Q commands, %s = normal typing)\n", cfg.ToggleCommand, cmdState, textState)
}

// banner describes the "service started" box; the mode-specific lines differ, the rest is shared.
type banner struct {
	title       string
	before      []string // lines printed before the PID (e.g. room, relay URL)
	afterStatus []string // lines printed right after the Status line
	xDesc       string   // what X does in this mode
	zDesc       string   // what Z does in this mode
	saveRoot    string   // resolved "save" folder, "" when saving is off
}

func (b banner) print(pid int, wantScreen, wantLED bool, ledChoice string) {
	const rule = "=================================================="
	fmt.Println(rule)
	fmt.Printf("%s\n", b.title)
	fmt.Println(rule)
	for _, l := range b.before {
		fmt.Println(l)
	}
	fmt.Printf(" Background Process PID: %d\n", pid)
	fmt.Println(" Status                : Active (Running in background)")
	for _, l := range b.afterStatus {
		fmt.Println(l)
	}
	fmt.Println(" Hotkeys Active        : S (Stack Screenshot)")
	fmt.Printf("                       : X (%s)\n", b.xDesc)
	fmt.Println("                       : D (Delete Stack)")
	fmt.Printf("                       : Z (%s)\n", b.zDesc)
	fmt.Println("                       : Q (Toggle Overlay)")
	if wantLED {
		fmt.Printf(" LED Indicator         : ON (%s - 5-blink startup self-test running)\n", ledChoice)
		if b.saveRoot == "" {
			fmt.Println(" Stealth Mode          : Active (RAM Only - Zero Clipboard / Zero Disk Footprint)")
		} else {
			fmt.Println(" Stealth Mode          : Active (answers not copied to the clipboard; screenshots and replies ARE saved to disk)")
		}
	}
	if b.saveRoot != "" {
		fmt.Printf(" Saving                : %s%csession_N (screenshots + conversation.md)\n", b.saveRoot, os.PathSeparator)
	}
	if wantScreen {
		fmt.Println(" Stealth Protection    : ON (Screen-Share Invisible Overlay Active!)")
	}
	printToggleInfo()
	fmt.Println(" CLI Triggers          : ctrlv snap | ctrlv text | ctrlv fetch")
	fmt.Println(" Run 'ctrlv status' to view status")
	fmt.Println(" Run 'ctrlv logs -t' to stream live logs in real time")
	fmt.Println(" Run 'ctrlv stop' to stop background service")
	fmt.Println(rule)
}

func spawnBackgroundStandalone(wantScreen bool, wantLED bool) {
	checkServiceAlreadyRunning()

	fmt.Println("==================================================")
	fmt.Println("       ctrlv Standalone Direct AI Service         ")
	fmt.Println("==================================================")
	fmt.Printf(" Loading AI Configuration (%s)...\n", service.GetConfigPath())

	cfg, err := service.LoadAIConfig()
	if err != nil {
		fmt.Printf("[Error] %v\n", err)
		fmt.Printf("Please edit your credentials in %s and run 'ctrlv standalone' again.\n", service.GetConfigPath())
		os.Exit(1)
	}

	fmt.Printf(" AI Provider : %s\n", cfg.Provider)
	fmt.Printf(" Model       : %s\n", cfg.Model)
	fmt.Println(" Testing API Ping connection to AI Provider...")

	if err := service.TestAICredentials(cfg); err != nil {
		fmt.Printf("[Error] AI API Ping test failed: %v\n", err)
		fmt.Printf("Please check your API key in %s\n", service.GetConfigPath())
		os.Exit(1)
	}

	fmt.Println("[SUCCESS] AI Credentials Verified! (1-Second API Ping Passed)")

	cmd := launchDetached([]string{"--daemon", "standalone"}, wantScreen, wantLED)

	banner{
		title:    "           ctrlv Standalone Started               ",
		xDesc:    "Send Stack to AI / Capture & Solve if empty",
		zDesc:    "Replay Last Answer",
		saveRoot: checkedSaveRoot(),
	}.print(cmd.Process.Pid, wantScreen, wantLED, cfg.LEDChoice)
}

func spawnBackgroundDaemon(roomID string, wantScreen bool, wantLED bool) {
	checkServiceAlreadyRunning()
	if err := service.ValidateRoomID(roomID); err != nil {
		fmt.Printf("[Error] %v\n", err)
		os.Exit(1)
	}
	appCfg := mustLoadValidConfig()

	fmt.Println("Verifying WebSocket Relay Server connection...")
	relayService := service.NewRelayService("")

	if err := relayService.VerifyConnection(roomID); err != nil {
		fmt.Printf("[Error] Relay Server connection verification failed: %v\nExiting without starting background process.\n", err)
		relayService.Close()
		os.Exit(1)
	}
	relayService.Close()
	fmt.Println("[Relay] WebSocket Connection verified successfully!")

	cmd := launchDetached([]string{"--daemon", "-r", roomID}, wantScreen, wantLED)

	banner{
		title: "           ctrlv Service Started (Relay Mode)     ",
		before: []string{
			fmt.Sprintf(" Connecting to Room ID : %s", roomID),
			fmt.Sprintf(" Relay Server          : %s", service.GetRelayURL()),
		},
		afterStatus: []string{" Realtime Auto-Push    : Active (Text automatically copied to PC clipboard)"},
		xDesc:       "Send Stack / Screenshot",
		zDesc:       "Re-Copy Text / Replay LED",
		saveRoot:    checkedSaveRoot(),
	}.print(cmd.Process.Pid, wantScreen, wantLED, appCfg.LEDChoice)
}

// ---------------------------------------------------------------------------
// Background workers
// ---------------------------------------------------------------------------

func runStandaloneDaemonWorker(wantScreen bool, wantLED bool) {
	setupLogging()

	cfg, err := service.LoadAIConfig()
	if err != nil {
		log.Fatalf("Error loading AI config: %v", err)
	}

	log.Printf("[Daemon] Standalone AI worker started (PID: %d, Provider: %s, Model: %s, LED: %v)", os.Getpid(), cfg.Provider, cfg.Model, wantLED)

	startSaving(fmt.Sprintf("Mode: standalone, provider %s, model %s", cfg.Provider, cfg.Model))

	s := &session{wantScreen: wantScreen, wantLED: wantLED, ledChoice: cfg.LEDChoice}
	s.startUI("Standalone AI")
	defer service.ShutdownAntigravity() // stops the agy process if provider is "antigravity"

	const tag = "Standalone AI"
	screenshotMsgs := outputMsgs{tag: tag, led: true,
		ram:    "AI Solved & Stored in RAM (Stealth Mode)!",
		copied: "AI Solved & Copied to Clipboard!"}
	textMsgs := outputMsgs{tag: tag, led: true,
		ram:    "AI Solved Text & Stored in RAM (Stealth Mode)!",
		copied: "AI Solved Text & Copied!"}

	// X: send the stacked screenshots (or one fresh capture) to the AI in a single request
	onScreenshot := func() {
		shots, err := collectShots()
		if err != nil {
			log.Printf("[Capture Error] %v", err)
			s.status("Capture Error!")
			return
		}

		log.Printf("[%s] Solving %d screenshot(s) with AI Vision REST API...", tag, len(shots))
		s.status(fmt.Sprintf("AI Analyzing %d Screenshot(s)...", len(shots)))

		entry := service.Rec.BeginEntry(shots, "") // saves the screenshots when "save" is set
		solution, err := service.SolveScreenshotsDirect(cfg, shots)
		shots = nil
		service.ReleaseMemory() // screenshots are no longer needed; drop them from RAM
		if err != nil {
			log.Printf("[AI Error] %v", err)
			s.status("AI Error: " + err.Error())
			entry.Fail(err)
			return
		}
		entry.Reply(solution)
		s.deliver(solution, screenshotMsgs)
	}

	// Clipboard text question -> AI
	onSendText := func() {
		question, ok := s.readClipboardText(tag)
		if !ok {
			return
		}
		log.Printf("[%s] Solving text question (%d chars)", tag, len(question))
		s.status("AI Solving Text Question...")

		entry := service.Rec.BeginEntry(nil, question)
		solution, err := service.SolveTextDirect(cfg, question)
		if err != nil {
			log.Printf("[AI Error] %v", err)
			s.status("AI Error: " + err.Error())
			entry.Fail(err)
			return
		}
		entry.Reply(solution)
		s.deliver(solution, textMsgs)
	}

	// Z: replay the last LED answer
	onFetchText := func() {
		if wantLED {
			log.Printf("[%s] Z pressed: Replaying last LED answer sequence...", tag)
			service.ReplayLEDIfEnabled(cfg.LEDChoice)
		}
	}

	s.run("standalone", "standalone", callbacks{onScreenshot: onScreenshot, onFetchText: onFetchText, onSendText: onSendText})
}

func runDaemon(roomID string, wantScreen bool, wantLED bool) {
	setupLogging()

	appCfg, _ := service.LoadAppConfig()
	ledChoice := "caps_lock"
	if appCfg != nil && appCfg.LEDChoice != "" {
		ledChoice = appCfg.LEDChoice
	}

	log.Printf("[Daemon] Relay worker started for Room ID: %s (PID: %d, LED: %v)", roomID, os.Getpid(), wantLED)

	startSaving("Mode: relay")

	s := &session{wantScreen: wantScreen, wantLED: wantLED, ledChoice: ledChoice}
	s.startUI(roomID)

	relayService := service.NewRelayService("")
	defer relayService.Close()

	ctx, cancelListener := context.WithCancel(context.Background())
	defer cancelListener()

	var latestWebText string
	var latestWebTextMu sync.RWMutex

	// The entry that web replies are filed under in conversation.md (nil when "save" is off)
	var lastEntry *service.Entry
	var lastEntryMu sync.Mutex
	setLastEntry := func(e *service.Entry) {
		lastEntryMu.Lock()
		lastEntry = e
		lastEntryMu.Unlock()
	}

	incomingMsgs := outputMsgs{tag: "Relay", led: true,
		ram:    "Text Received & Stored in RAM (Stealth Mode)!",
		copied: "Text Received & Copied to Clipboard!"}
	fetchMsgs := outputMsgs{tag: "Fetch Text", led: false,
		ram:    "Fetched Web Text (Stored in RAM)!",
		copied: "Fetched Web Text & Copied!"}

	// Web -> PC text arrives over the persistent socket
	go relayService.ListenRoomUpdates(ctx, roomID, func(msgType string, rawText string, senderID string) {
		// Ignore PC -> Web ("exe_web") text and messages sent by THIS CLI instance
		if msgType == "exe_web" || (senderID != "" && senderID == relayService.InstanceID) {
			return
		}
		if msgType != "web_exe" && msgType != "text" {
			return
		}

		cleanText := rawText
		if len(cleanText) > 6 && cleanText[len(cleanText)-6:] == "\n/---/" {
			cleanText = cleanText[:len(cleanText)-6]
		} else if len(cleanText) > 5 && cleanText[len(cleanText)-5:] == "/---/" {
			cleanText = cleanText[:len(cleanText)-5]
		}

		latestWebTextMu.Lock()
		latestWebText = cleanText
		latestWebTextMu.Unlock()

		lastEntryMu.Lock()
		e := lastEntry
		lastEntryMu.Unlock()
		if e == nil {
			e = service.Rec.BeginEntry(nil, "") // reply without a known screenshot
			setLastEntry(e)
		}
		e.Reply(cleanText)

		s.deliver(cleanText, incomingMsgs)
	})

	// X: stitch the stacked screenshots into one image and upload it
	onScreenshot := func() {
		s.status("Capturing & Sending Screenshot...")
		shots, err := collectShots()
		if err != nil {
			log.Printf("[Capture Error] %v", err)
			s.status("Capture Error!")
			return
		}
		total := len(shots)
		entry := service.Rec.BeginEntry(shots, "") // saves the screenshots when "save" is set
		// Join all stacked screenshots into one image so the web app solves them together
		// with a single image and the configured prompt.
		combined, err := service.StitchShots(shots)
		shots = nil
		if err != nil {
			log.Printf("[Capture Error] %v", err)
			service.ReleaseMemory()
			s.status("Stitch Error!")
			entry.Fail(err)
			return
		}
		err = relayService.UploadScreenshot(roomID, combined)
		combined = ""
		service.ReleaseMemory()
		if err != nil {
			log.Printf("[Upload Error] %v", err)
			s.status("Upload Error!")
			entry.Fail(err)
			return
		}
		setLastEntry(entry)
		s.status(fmt.Sprintf("%d Screenshot(s) Sent to Web as One Image!", total))
	}

	// Z: replay the LED sequence and re-copy the latest web text
	onFetchText := func() {
		if wantLED {
			log.Println("[Relay Mode] Z pressed: Replaying last LED answer sequence...")
			service.ReplayLEDIfEnabled(ledChoice)
		}

		latestWebTextMu.RLock()
		text := latestWebText
		latestWebTextMu.RUnlock()

		if text == "" {
			s.status("Querying Relay for Web Text...")
			fetched, err := relayService.FetchLatestWebText(roomID)
			if err == nil && fetched != "" {
				text = fetched
				latestWebTextMu.Lock()
				latestWebText = fetched
				latestWebTextMu.Unlock()
			}
		}

		if text == "" {
			s.status("No Web Text Available Yet!")
			return
		}
		s.deliver(text, fetchMsgs)
	}

	// Clipboard text question -> web
	onSendText := func() {
		question, ok := s.readClipboardText("Relay")
		if !ok {
			return
		}
		entry := service.Rec.BeginEntry(nil, question)
		if err := relayService.UploadQuestionText(roomID, question); err != nil {
			log.Printf("[Upload Error] Failed to upload text: %v", err)
			s.status("Failed to Upload Text!")
			entry.Fail(err)
			return
		}
		setLastEntry(entry)
		log.Printf("[Relay] Uploaded PC clipboard text (%d chars)", len(question))
		s.status("Sent Text to Web!")
	}

	s.run("relay", roomID, callbacks{onScreenshot: onScreenshot, onFetchText: onFetchText, onSendText: onSendText})
}
