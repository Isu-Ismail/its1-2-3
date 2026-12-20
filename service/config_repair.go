package service

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

var validProviders = map[string]bool{"openrouter": true, "openai": true, "groq": true, "google": true, "auto": true, ProviderAntigravity: true}

// RepairConfig makes an existing config file current: it adds missing keys with their defaults,
// resets keys whose value is the wrong type or invalid back to the default, and drops unknown keys.
// Values that are already valid (API key, model, prompt, ...) are never touched.
// The original file is saved to ctrlv_config.json.bak before anything is rewritten.
// It returns one human-readable line per change; an empty slice means the file was already fine.
func RepairConfig() []string {
	path := GetConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil // missing file is created by EnsureConfigExists
	}

	def := defaultAppConfig()

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		_ = os.WriteFile(path+".bak", data, 0600)
		if werr := SaveAppConfig(def); werr != nil {
			return []string{fmt.Sprintf("config is not valid JSON (%v) and could not be reset: %v", err, werr)}
		}
		return []string{fmt.Sprintf("config was not valid JSON (%v): reset everything to defaults (old file kept as %s.bak; re-enter your api_key)", err, path)}
	}

	cfg := *def
	var changes []string
	note := func(format string, a ...interface{}) { changes = append(changes, fmt.Sprintf(format, a...)) }

	known := map[string]bool{}
	// field reads one key. decode puts the value into cfg and returns an error if it is the
	// wrong type or invalid; a missing key keeps the default.
	field := func(key string, decode func(rv json.RawMessage) error, defDesc string) {
		known[key] = true
		rv, ok := raw[key]
		if !ok {
			note("added missing key %q = %s", key, defDesc)
			return
		}
		if err := decode(rv); err != nil {
			note("reset %q to default %s (%v)", key, defDesc, err)
		}
	}
	str := func(dst *string, check func(string) (string, error)) func(json.RawMessage) error {
		return func(rv json.RawMessage) error {
			var v string
			if err := json.Unmarshal(rv, &v); err != nil {
				return fmt.Errorf("expected a string")
			}
			if check != nil {
				nv, err := check(v)
				if err != nil {
					return err
				}
				v = nv
			}
			*dst = v
			return nil
		}
	}
	nonEmpty := func(v string) (string, error) {
		if strings.TrimSpace(v) == "" {
			return "", fmt.Errorf("empty")
		}
		return v, nil
	}

	field("provider", str(&cfg.Provider, func(v string) (string, error) {
		p := strings.ToLower(strings.TrimSpace(v))
		if !validProviders[p] {
			return "", fmt.Errorf("unknown provider %q", v)
		}
		return p, nil
	}), `"`+def.Provider+`"`)
	// api_key: any string is kept as-is; only a wrong type is reset
	field("api_key", str(&cfg.APIKey, nil), `""`)
	field("model", str(&cfg.Model, nonEmpty), `"`+def.Model+`"`)
	field("custom_prompt", str(&cfg.CustomPrompt, nonEmpty), "the default prompt")
	field("max_tokens", func(rv json.RawMessage) error {
		var v int
		if err := json.Unmarshal(rv, &v); err != nil {
			return fmt.Errorf("expected a whole number")
		}
		if v <= 0 {
			return fmt.Errorf("must be greater than 0")
		}
		cfg.MaxTokens = v
		return nil
	}, fmt.Sprint(def.MaxTokens))
	field("relay_url", str(&cfg.RelayURL, func(v string) (string, error) {
		if !strings.HasPrefix(v, "ws://") && !strings.HasPrefix(v, "wss://") {
			return "", fmt.Errorf("must start with ws:// or wss://")
		}
		return v, nil
	}), `"`+def.RelayURL+`"`)
	field("editor", str(&cfg.Editor, nil), `""`)
	field("led_choice", str(&cfg.LEDChoice, func(v string) (string, error) {
		n, ok := NormalizeLockKey(v)
		if !ok {
			return "", fmt.Errorf("must be caps_lock or num_lock")
		}
		return n, nil
	}), `"`+def.LEDChoice+`"`)
	field("toggle_command", str(&cfg.ToggleCommand, func(v string) (string, error) {
		if strings.TrimSpace(v) == "" {
			return "", nil
		}
		n, ok := NormalizeLockKey(v)
		if !ok {
			return "", fmt.Errorf("must be caps_lock, num_lock or empty")
		}
		return n, nil
	}), `""`)
	field("on_textinput", func(rv json.RawMessage) error {
		var v bool
		if err := json.Unmarshal(rv, &v); err != nil {
			return fmt.Errorf("expected true or false")
		}
		cfg.OnTextInput = v
		return nil
	}, "false")
	field("image_max_edge", func(rv json.RawMessage) error {
		var v int
		if err := json.Unmarshal(rv, &v); err != nil {
			return fmt.Errorf("expected a whole number")
		}
		if v < minImageMaxEdge || v > maxImageMaxEdge {
			return fmt.Errorf("must be %d-%d", minImageMaxEdge, maxImageMaxEdge)
		}
		cfg.ImageMaxEdge = v
		return nil
	}, fmt.Sprint(def.ImageMaxEdge))
	field("save", func(rv json.RawMessage) error {
		var v SaveSetting
		if err := json.Unmarshal(rv, &v); err != nil {
			return err
		}
		cfg.Save = v
		return nil
	}, "false")
	field("logs", func(rv json.RawMessage) error {
		var v bool
		if err := json.Unmarshal(rv, &v); err != nil {
			return fmt.Errorf("expected true or false")
		}
		cfg.Logs = v
		return nil
	}, "false")

	// Cross-field rules
	if cfg.ToggleCommand != "" && cfg.ToggleCommand == cfg.LEDChoice {
		note("reset \"toggle_command\" to \"\" (it was the same key as led_choice %q)", cfg.LEDChoice)
		cfg.ToggleCommand = ""
	}
	if cfg.OnTextInput && cfg.ToggleCommand == "" {
		note("reset \"on_textinput\" to false (it needs toggle_command)")
		cfg.OnTextInput = false
	}

	for key := range raw {
		if !known[key] {
			note("removed unknown key %q", key)
		}
	}

	if len(changes) == 0 {
		return nil
	}

	_ = os.WriteFile(path+".bak", data, 0600)
	if err := SaveAppConfig(&cfg); err != nil {
		return append(changes, fmt.Sprintf("could not write repaired config: %v", err))
	}
	return changes
}
