//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

const (
	mediaKeysSchema   = "org.gnome.settings-daemon.plugins.media-keys"
	customKeybindPath = "/org/gnome/settings-daemon/plugins/media-keys/custom-keybindings/"
)

var legacyBindingNames = []string{"ctrlv-snap", "ctrlv-fetch", "ctrlv-text"}

// RunSetup prepares a Linux (GNOME) desktop for ctrlv.
// The daemon grabs S / X / D / Z / Q itself through X11, so no GNOME shortcuts are needed.
// Setup silences the capture feedback and removes the old Ctrl+Shift shortcuts earlier versions installed.
func RunSetup() {
	fmt.Println("==================================================")
	fmt.Println("        ctrlv Linux (GNOME) Setup                 ")
	fmt.Println("==================================================")
	fmt.Println()

	fmt.Print("[1/3] Disabling shutter sound & screen animations... ")
	_ = exec.Command("gsettings", "set", "org.gnome.desktop.sound", "event-sounds", "false").Run()
	_ = exec.Command("gsettings", "set", "org.gnome.desktop.interface", "enable-animations", "false").Run()
	fmt.Println("done")

	fmt.Print("[2/3] Removing old ctrlv Ctrl+Shift GNOME shortcuts... ")
	removed := removeLegacyBindings()
	fmt.Printf("done (%d removed)\n", removed)

	fmt.Print("[3/3] Checking session type... ")
	if strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") {
		fmt.Println("WAYLAND")
		fmt.Println()
		fmt.Println(" Warning: global keys (S / X / D / Z / Q) are grabbed through X11 and")
		fmt.Println(" will NOT work on a Wayland session. Log out and choose \"GNOME on Xorg\"")
		fmt.Println(" at the login screen.")
	} else {
		fmt.Println("ok")
	}

	fmt.Println()
	fmt.Println("==================================================")
	fmt.Println(" Setup complete.")
	fmt.Println(" Hotkeys are handled by the ctrlv daemon (no GNOME shortcuts needed):")
	fmt.Println("   S = stack screenshot   X = send stack   D = delete stack")
	fmt.Println("   Z = replay / fetch     Q = toggle overlay")
	fmt.Println(" While ctrlv runs these letters do not type; use toggle_command in")
	fmt.Println(" the config (ctrlv config) to switch typing on and off with a lock key.")
	fmt.Println("==================================================")
}

// removeLegacyBindings deletes the ctrlv-* custom keybindings but keeps any the user added themselves.
func removeLegacyBindings() int {
	out, err := exec.Command("gsettings", "get", mediaKeysSchema, "custom-keybindings").Output()
	if err != nil {
		return 0
	}
	paths := regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(string(out), -1)

	var keep []string
	removed := 0
	for _, m := range paths {
		path := m[1]
		legacy := false
		for _, name := range legacyBindingNames {
			if path == customKeybindPath+name+"/" {
				legacy = true
			}
		}
		if !legacy {
			keep = append(keep, "'"+path+"'")
			continue
		}
		schema := mediaKeysSchema + ".custom-keybinding:" + path
		for _, key := range []string{"name", "command", "binding"} {
			_ = exec.Command("gsettings", "reset", schema, key).Run()
		}
		removed++
	}
	if removed == 0 {
		return 0
	}

	value := "@as []"
	if len(keep) > 0 {
		value = "[" + strings.Join(keep, ", ") + "]"
	}
	_ = exec.Command("gsettings", "set", mediaKeysSchema, "custom-keybindings", value).Run()
	return removed
}
