package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type AppConfig struct {
	Provider     string `json:"provider"` // "google", "openrouter", "openai", "groq"
	APIKey       string `json:"api_key"`  // Your AI Provider API Key
	Model        string `json:"model"`    // Model name (e.g. "openrouter/auto", "gemini-2.0-flash", "gpt-4o-mini", "llama-3.2-11b-vision-preview")
	CustomPrompt string `json:"custom_prompt"`
	MaxTokens    int    `json:"max_tokens"`
	RelayURL     string `json:"relay_url"`
	Editor       string `json:"editor"`
	LEDChoice    string `json:"led_choice"` // "caps_lock" (default) or "num_lock"

	// ToggleCommand is a lock key ("caps_lock" or "num_lock") whose state switches the
	// X / Z / Q hotkeys between command mode and plain typing. Empty = hotkeys always active.
	// Must differ from LEDChoice.
	ToggleCommand string `json:"toggle_command"`
	// OnTextInput picks which toggle state means typing:
	//   false (default): toggle key ON = commands active, OFF = typing
	//   true:            toggle key ON = typing,          OFF = commands active
	OnTextInput bool `json:"on_textinput"`

	// ImageMaxEdge is the longest side (pixels) screenshots are scaled down to before sending.
	// Smaller = fewer image tokens. 0 / unset = 1280. Allowed: 256-4096.
	ImageMaxEdge int `json:"image_max_edge"`

	// Logs turns on the in-memory daemon log (`ctrlv logs`). Default false: nothing is recorded.
	Logs bool `json:"logs"`

	// Save is false (default) or a folder path. With a path, every screenshot and reply is saved
	// there in session_N folders (see save.go). The path is checked when the service starts.
	Save SaveSetting `json:"save"`
}

const (
	DefaultImageMaxEdge = 1280
	minImageMaxEdge     = 256
	maxImageMaxEdge     = 4096
)

const defaultPrompt = "Solve the problem shown in this screenshot. Output ONLY clean, working code without explanations or markdown formatting."

var validConfigKeys = []string{"provider", "api_key", "model", "custom_prompt", "max_tokens", "relay_url", "editor", "led_choice", "toggle_command", "on_textinput", "image_max_edge", "logs", "save"}

func defaultAppConfig() *AppConfig {
	return &AppConfig{
		Provider:      "openrouter",
		APIKey:        "",
		Model:         "openrouter/auto",
		CustomPrompt:  defaultPrompt,
		MaxTokens:     2048,
		RelayURL:      "wss://ctrlv.onrender.com/ws",
		Editor:        "",
		LEDChoice:     "caps_lock",
		ToggleCommand: "",
		OnTextInput:   false,
		ImageMaxEdge:  DefaultImageMaxEdge,
		Logs:          false,
	}
}

// NormalizeLockKey maps accepted spellings to "caps_lock" or "num_lock".
func NormalizeLockKey(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "caps_lock", "capslock", "caps":
		return "caps_lock", true
	case "num_lock", "numlock", "num":
		return "num_lock", true
	}
	return "", false
}

// validate checks lock-key settings and normalizes them in place.
func (c *AppConfig) validate(configPath string) error {
	prefix := fmt.Sprintf("config error in %s: ", configPath)

	led, ok := NormalizeLockKey(c.LEDChoice)
	if !ok {
		return fmt.Errorf("%sled_choice has invalid value %q (allowed: \"caps_lock\" or \"num_lock\")", prefix, c.LEDChoice)
	}
	c.LEDChoice = led

	if c.ImageMaxEdge == 0 {
		c.ImageMaxEdge = DefaultImageMaxEdge
	}
	if c.ImageMaxEdge < minImageMaxEdge || c.ImageMaxEdge > maxImageMaxEdge {
		return fmt.Errorf("%simage_max_edge has invalid value %d (allowed: %d-%d pixels; unset or 0 = %d)", prefix, c.ImageMaxEdge, minImageMaxEdge, maxImageMaxEdge, DefaultImageMaxEdge)
	}

	if strings.TrimSpace(c.ToggleCommand) == "" {
		c.ToggleCommand = ""
		if c.OnTextInput {
			return fmt.Errorf("%son_textinput is true but toggle_command is empty (set toggle_command to \"caps_lock\" or \"num_lock\", or set on_textinput to false)", prefix)
		}
		return nil
	}

	tog, ok := NormalizeLockKey(c.ToggleCommand)
	if !ok {
		return fmt.Errorf("%stoggle_command has invalid value %q (allowed: \"caps_lock\", \"num_lock\", or \"\" to disable)", prefix, c.ToggleCommand)
	}
	c.ToggleCommand = tog

	if tog == c.LEDChoice {
		return fmt.Errorf("%stoggle_command and led_choice are both %q; they must use different keys (change one of them to %q; note led_choice defaults to \"caps_lock\" when unset)", prefix, tog, otherLockKey(tog))
	}
	return nil
}

func otherLockKey(k string) string {
	if k == "caps_lock" {
		return "num_lock"
	}
	return "caps_lock"
}

// describeJSONError turns encoding/json errors into messages that name the problem.
func describeJSONError(configPath string, data []byte, err error) error {
	prefix := fmt.Sprintf("config error in %s: ", configPath)

	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		line, col := 1, 1
		for i := 0; i < int(syn.Offset) && i < len(data); i++ {
			if data[i] == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		return fmt.Errorf("%sinvalid JSON at line %d, column %d: %v", prefix, line, col, syn)
	}

	var typ *json.UnmarshalTypeError
	if errors.As(err, &typ) {
		return fmt.Errorf("%s%q must be %s but got a %s value", prefix, typ.Field, typ.Type, typ.Value)
	}

	if msg := err.Error(); strings.HasPrefix(msg, "json: unknown field ") {
		name := strings.TrimPrefix(msg, "json: unknown field ")
		return fmt.Errorf("%sunknown key %s (valid keys: %s)", prefix, name, strings.Join(validConfigKeys, ", "))
	}

	return fmt.Errorf("%s%v", prefix, err)
}

func GetConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	ctrlvDir := filepath.Join(home, ".ctrlv")
	_ = os.MkdirAll(ctrlvDir, 0755)
	return filepath.Join(ctrlvDir, "ctrlv_config.json")
}

func EnsureConfigExists() (string, *AppConfig, error) {
	configPath := GetConfigPath()
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		defaultCfg := defaultAppConfig()
		if err := SaveAppConfig(defaultCfg); err != nil {
			return configPath, defaultCfg, fmt.Errorf("failed to create default config at %s: %w", configPath, err)
		}
		return configPath, defaultCfg, nil
	}

	cfg, err := LoadAppConfig()
	if err != nil {
		return configPath, nil, err
	}
	return configPath, cfg, nil
}

func LoadAppConfig() (*AppConfig, error) {
	configPath := GetConfigPath()
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file at %s: %w", configPath, err)
	}

	var cfg AppConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, describeJSONError(configPath, data, err)
	}

	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "openrouter"
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "openrouter/auto"
	}
	if strings.TrimSpace(cfg.CustomPrompt) == "" {
		cfg.CustomPrompt = "Solve the problem shown in this screenshot. Output ONLY clean, working code without explanations or markdown formatting."
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 2048
	}
	if strings.TrimSpace(cfg.LEDChoice) == "" {
		cfg.LEDChoice = "caps_lock"
	}

	if err := cfg.validate(configPath); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func SaveAppConfig(cfg *AppConfig) error {
	configPath := GetConfigPath()
	data, err := marshalConfig(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, data, 0644)
}

// marshalConfig renders the config as indented JSON without escaping <, > and & (so prompts stay readable).
func marshalConfig(cfg *AppConfig) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func (c *AppConfig) ToAIConfig() *AIConfig {
	prompt := strings.TrimSpace(c.CustomPrompt)
	if prompt == "" {
		prompt = "Solve the problem shown in this screenshot. Output ONLY clean, working code without explanations or markdown formatting."
	}
	maxTok := c.MaxTokens
	if maxTok <= 0 {
		maxTok = 2048
	}

	ledChoice := strings.TrimSpace(c.LEDChoice)
	if ledChoice == "" {
		ledChoice = "caps_lock"
	}

	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	apiKey := strings.TrimSpace(c.APIKey)

	// Auto-detect provider if missing or set to "auto"
	if provider == "" || provider == "auto" {
		if strings.HasPrefix(apiKey, "gsk_") {
			provider = "groq"
		} else if strings.HasPrefix(apiKey, "AIza") {
			provider = "google"
		} else if strings.HasPrefix(apiKey, "sk-proj-") || (strings.HasPrefix(apiKey, "sk-") && !strings.HasPrefix(apiKey, "sk-or-")) {
			provider = "openai"
		} else {
			provider = "openrouter"
		}
	}

	model := strings.TrimSpace(c.Model)
	if model == "" {
		switch provider {
		case "google":
			model = "gemini-2.0-flash"
		case "openai":
			model = "gpt-4o-mini"
		case "groq":
			model = "llama-3.2-11b-vision-preview"
		default:
			model = "openrouter/auto"
		}
	}

	return &AIConfig{
		Provider:     provider,
		APIKey:       c.APIKey,
		Model:        model,
		CustomPrompt: prompt,
		MaxTokens:    maxTok,
		CodeOnly:     true,
		LEDChoice:    ledChoice,
	}
}

func OpenConfigInEditor(editorOverride string) error {
	configPath := GetConfigPath()

	// Ensure directory & file exist on disk even if corrupted
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		defaultCfg := defaultAppConfig()
		_ = SaveAppConfig(defaultCfg)
	}

	cfg, parseErr := LoadAppConfig()
	if parseErr != nil {
		fmt.Printf("[Notice] Config file has formatting issues (%v).\n[Notice] Opening %s in editor so you can fix it...\n", parseErr, configPath)
	}

	if editorOverride != "" {
		if cfg != nil {
			cfg.Editor = strings.TrimSpace(editorOverride)
			_ = SaveAppConfig(cfg)
			fmt.Printf("[Config] Saved preferred editor: '%s'\n", cfg.Editor)
		}
	}

	var editorToUse string
	if cfg != nil && strings.TrimSpace(cfg.Editor) != "" {
		editorToUse = strings.TrimSpace(cfg.Editor)
	} else if editorOverride != "" {
		editorToUse = strings.TrimSpace(editorOverride)
	}

	if editorToUse != "" {
		err := runEditorCommand(editorToUse, configPath)
		if err == nil {
			return nil
		}
		fmt.Printf("[Notice] Configured editor '%s' was not found or failed to start: %v\nFalling back to default system editor...\n", editorToUse, err)
	}

	return runDefaultSystemEditor(configPath)
}

func runEditorCommand(editorName string, filePath string) error {
	execPath, err := exec.LookPath(editorName)
	if err != nil {
		return err
	}

	cmd := exec.Command(execPath, filePath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if runtime.GOOS == "windows" {
		return cmd.Start()
	}
	return cmd.Run()
}

func runDefaultSystemEditor(filePath string) error {
	var fallbackCmd string
	if runtime.GOOS == "windows" {
		fallbackCmd = "notepad"
	} else {
		fallbackCmd = os.Getenv("EDITOR")
		if fallbackCmd == "" {
			fallbackCmd = "nano"
		}
	}

	execPath, err := exec.LookPath(fallbackCmd)
	if err != nil {
		if runtime.GOOS != "windows" {
			for _, alt := range []string{"vim", "vi", "xdg-open"} {
				if altPath, errAlt := exec.LookPath(alt); errAlt == nil {
					execPath = altPath
					fallbackCmd = alt
					break
				}
			}
		}
		if execPath == "" {
			return fmt.Errorf("no default text editor found to open %s. Please edit file manually at: %s", filePath, filePath)
		}
	}

	fmt.Printf("[Config] Opening %s in %s...\n", filePath, fallbackCmd)
	cmd := exec.Command(execPath, filePath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if runtime.GOOS == "windows" {
		return cmd.Start()
	}
	return cmd.Run()
}
