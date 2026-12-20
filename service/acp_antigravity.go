package service

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Antigravity (the `agy` CLI) speaks the Agent Client Protocol (ACP): JSON-RPC 2.0, one message per
// line, over the stdin/stdout of `agy acp`. ctrlv acts as the ACP client. The agent answers with its
// own login, so no API key is needed. Tools are never offered: ctrlv declares no fs/terminal
// capability and rejects every permission request, so the agent can only reply with text.

const ProviderAntigravity = "antigravity"

type acpModel struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (code %d)", e.Message, e.Code) }

type rpcMsg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

// acpAgent is one running `agy acp` process.
type acpAgent struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	workDir string

	wmu sync.Mutex // serialises writes to stdin

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan rpcMsg
	sinks   map[string]*strings.Builder // sessionId -> collected agent_message_chunk text
	dead    chan struct{}
	deadErr error
}

var (
	agyMu    sync.Mutex // one request at a time; also guards agyAgent
	agyAgent *acpAgent
)

func startAntigravityAgent() (*acpAgent, error) {
	path, err := exec.LookPath("agy")
	if err != nil {
		return nil, fmt.Errorf("the 'agy' command (Antigravity CLI) was not found in PATH; install it and run 'agy acp --login' once")
	}
	workDir, err := os.MkdirTemp("", "ctrlv-agy-")
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(path, "acp", "--disable-telemetry")
	cmd.Dir = workDir // empty directory: the agent sees no project files
	stdin, err := cmd.StdinPipe()
	if err != nil {
		os.RemoveAll(workDir)
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		os.RemoveAll(workDir)
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		os.RemoveAll(workDir)
		return nil, fmt.Errorf("failed to start 'agy acp': %w", err)
	}

	a := &acpAgent{
		cmd:     cmd,
		stdin:   stdin,
		workDir: workDir,
		pending: map[int64]chan rpcMsg{},
		sinks:   map[string]*strings.Builder{},
		dead:    make(chan struct{}),
	}
	go a.readLoop(stdout)

	raw, err := a.call("initialize", map[string]interface{}{
		"protocolVersion":    1,
		"clientCapabilities": map[string]interface{}{}, // no fs, no terminal
	}, 30*time.Second)
	if err != nil {
		a.kill()
		return nil, fmt.Errorf("agy acp initialize failed: %w", err)
	}
	var init struct {
		AgentCapabilities struct {
			PromptCapabilities struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
	}
	_ = json.Unmarshal(raw, &init)
	if !init.AgentCapabilities.PromptCapabilities.Image {
		a.kill()
		return nil, fmt.Errorf("this Antigravity version does not accept images in prompts")
	}
	return a, nil
}

func (a *acpAgent) readLoop(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		var m rpcMsg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue // not JSON (banner, log line)
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			a.handleAgentRequest(m)
		case m.Method == "session/update":
			a.handleUpdate(m.Params)
		case m.Method == "":
			var id int64
			if json.Unmarshal(m.ID, &id) == nil {
				a.mu.Lock()
				ch := a.pending[id]
				delete(a.pending, id)
				a.mu.Unlock()
				if ch != nil {
					ch <- m
				}
			}
		}
	}
	a.mu.Lock()
	a.deadErr = fmt.Errorf("agy acp exited")
	a.mu.Unlock()
	close(a.dead)
}

func (a *acpAgent) handleUpdate(params json.RawMessage) {
	var p struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			Kind    string `json:"sessionUpdate"`
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &p) != nil || p.Update.Kind != "agent_message_chunk" {
		return
	}
	a.mu.Lock()
	if sb := a.sinks[p.SessionID]; sb != nil {
		sb.WriteString(p.Update.Content.Text)
	}
	a.mu.Unlock()
}

// handleAgentRequest answers requests the agent sends to the client. Permission requests are rejected
// and everything else (file system, terminal) is reported as unsupported.
func (a *acpAgent) handleAgentRequest(m rpcMsg) {
	if m.Method == "session/request_permission" {
		var p struct {
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
			} `json:"options"`
		}
		_ = json.Unmarshal(m.Params, &p)
		for _, o := range p.Options {
			if strings.HasPrefix(o.Kind, "reject") {
				a.reply(m.ID, map[string]interface{}{"outcome": map[string]interface{}{"outcome": "selected", "optionId": o.OptionID}}, nil)
				return
			}
		}
		a.reply(m.ID, map[string]interface{}{"outcome": map[string]interface{}{"outcome": "cancelled"}}, nil)
		return
	}
	a.reply(m.ID, nil, &rpcError{Code: -32601, Message: "method not supported by ctrlv"})
}

func (a *acpAgent) write(v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	a.wmu.Lock()
	defer a.wmu.Unlock()
	_, err = a.stdin.Write(append(data, '\n'))
	return err
}

func (a *acpAgent) reply(id json.RawMessage, result interface{}, rerr *rpcError) {
	msg := map[string]interface{}{"jsonrpc": "2.0", "id": id}
	if rerr != nil {
		msg["error"] = rerr
	} else {
		if result == nil {
			result = map[string]interface{}{}
		}
		msg["result"] = result
	}
	_ = a.write(msg)
}

func (a *acpAgent) notify(method string, params interface{}) {
	_ = a.write(map[string]interface{}{"jsonrpc": "2.0", "method": method, "params": params})
}

// call sends a request and waits for its response, the process dying, or the timeout.
func (a *acpAgent) call(method string, params interface{}, timeout time.Duration) (json.RawMessage, error) {
	a.mu.Lock()
	a.nextID++
	id := a.nextID
	ch := make(chan rpcMsg, 1)
	a.pending[id] = ch
	a.mu.Unlock()

	if err := a.write(map[string]interface{}{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, fmt.Errorf("write to agy acp failed: %w", err)
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	case <-a.dead:
		return nil, fmt.Errorf("agy acp exited while handling %s", method)
	case <-time.After(timeout):
		a.mu.Lock()
		delete(a.pending, id)
		a.mu.Unlock()
		return nil, fmt.Errorf("agy acp did not answer %s within %s", method, timeout)
	}
}

func (a *acpAgent) alive() bool {
	select {
	case <-a.dead:
		return false
	default:
		return true
	}
}

func (a *acpAgent) kill() {
	_ = a.stdin.Close()
	if a.cmd.Process != nil {
		_ = a.cmd.Process.Kill()
	}
	_ = a.cmd.Wait()
	os.RemoveAll(a.workDir)
}

// newSession opens a fresh session (no history) and returns its id, the available models and the default.
func (a *acpAgent) newSession() (sid string, models []acpModel, current string, err error) {
	raw, err := a.call("session/new", map[string]interface{}{"cwd": a.workDir, "mcpServers": []interface{}{}}, 60*time.Second)
	if err != nil {
		return "", nil, "", fmt.Errorf("session/new failed: %w (if you are not logged in, run 'agy acp --login')", err)
	}
	var res struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			Available []acpModel `json:"availableModels"`
			Current   string     `json:"currentModelId"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.SessionID == "" {
		return "", nil, "", fmt.Errorf("unexpected session/new reply: %s", string(raw))
	}
	return res.SessionID, res.Models.Available, res.Models.Current, nil
}

// ResolveAntigravityModel maps the configured model to an agent model ID.
// Accepts a full ID ("gemini-4-hydrogen-medium") or a shorthand ("hydrogen:medium"): every
// part must match one dash-separated segment of exactly one model ID. Empty = the agent's default.
func ResolveAntigravityModel(want string, avail []acpModel) (string, error) {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" || want == "openrouter/auto" { // "openrouter/auto" is the untouched default for API providers
		if len(avail) == 0 {
			return "", nil
		}
		return "", fmt.Errorf("model is not set for provider \"antigravity\"; set \"model\" in the config, for example \"hydrogen:medium\". Available: %s", listModelIDs(avail))
	}
	for _, m := range avail {
		if strings.ToLower(m.ModelID) == want {
			return m.ModelID, nil
		}
	}
	parts := strings.FieldsFunc(want, func(r rune) bool { return r == ':' || r == '-' || r == ' ' })
	var matches []string
	for _, m := range avail {
		segs := strings.Split(strings.ToLower(m.ModelID), "-")
		all := true
		for _, p := range parts {
			found := false
			for _, s := range segs {
				if s == p {
					found = true
				}
			}
			if !found {
				all = false
				break
			}
		}
		if all && len(parts) > 0 {
			matches = append(matches, m.ModelID)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("model %q matches nothing. Available: %s", want, listModelIDs(avail))
	default:
		return "", fmt.Errorf("model %q is ambiguous (matches %s); add the level, for example \"hydrogen:medium\"", want, strings.Join(matches, ", "))
	}
}

func listModelIDs(avail []acpModel) string {
	ids := make([]string, len(avail))
	for i, m := range avail {
		ids[i] = m.ModelID
	}
	return strings.Join(ids, ", ")
}

// ensureAgent returns the running agent, starting a new one if needed. Caller holds agyMu.
func ensureAgent() (*acpAgent, error) {
	if agyAgent != nil && agyAgent.alive() {
		return agyAgent, nil
	}
	if agyAgent != nil {
		agyAgent.kill()
		agyAgent = nil
	}
	a, err := startAntigravityAgent()
	if err != nil {
		return nil, err
	}
	agyAgent = a
	return a, nil
}

// ShutdownAntigravity stops the background agent process (called when the daemon exits).
func ShutdownAntigravity() {
	agyMu.Lock()
	defer agyMu.Unlock()
	if agyAgent != nil {
		agyAgent.kill()
		agyAgent = nil
	}
}

// TestAntigravity checks that agy is installed, logged in, accepts images and knows the model.
func TestAntigravity(cfg *AIConfig) error {
	a, err := startAntigravityAgent()
	if err != nil {
		return err
	}
	defer a.kill()
	sid, models, _, err := a.newSession()
	if err != nil {
		return err
	}
	defer a.call("session/close", map[string]interface{}{"sessionId": sid}, 5*time.Second)
	_, err = ResolveAntigravityModel(cfg.Model, models)
	return err
}

// antigravitySolve sends the prompt plus optional images (base64, data URL or raw) in a fresh session.
func antigravitySolve(cfg *AIConfig, prompt string, images []string) (string, error) {
	agyMu.Lock()
	defer agyMu.Unlock()

	a, err := ensureAgent()
	if err != nil {
		return "", err
	}
	text, err := a.ask(cfg, prompt, images)
	if err != nil && !a.alive() {
		a.kill()
		agyAgent = nil
	}
	return text, err
}

func (a *acpAgent) ask(cfg *AIConfig, prompt string, images []string) (string, error) {
	sid, models, current, err := a.newSession()
	if err != nil {
		return "", err
	}
	defer a.call("session/close", map[string]interface{}{"sessionId": sid}, 5*time.Second)

	modelID, err := ResolveAntigravityModel(cfg.Model, models)
	if err != nil {
		return "", err
	}
	if modelID != "" && modelID != current {
		if _, err := a.call("session/set_model", map[string]interface{}{"sessionId": sid, "modelId": modelID}, 15*time.Second); err != nil {
			return "", fmt.Errorf("could not select model %s: %w", modelID, err)
		}
	}

	blocks := []map[string]interface{}{{
		"type": "text",
		"text": "Answer directly from the provided content. Do not use any tools, do not read or write files and do not run commands.\n\n" + prompt,
	}}
	for _, img := range images {
		mime, data := "image/jpeg", img
		if strings.HasPrefix(img, "data:") {
			if i := strings.Index(img, ";base64,"); i > 0 {
				mime, data = strings.TrimPrefix(img[:i], "data:"), img[i+len(";base64,"):]
			}
		}
		blocks = append(blocks, map[string]interface{}{"type": "image", "mimeType": mime, "data": data})
	}

	sink := &strings.Builder{}
	a.mu.Lock()
	a.sinks[sid] = sink
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.sinks, sid)
		a.mu.Unlock()
	}()

	raw, err := a.call("session/prompt", map[string]interface{}{"sessionId": sid, "prompt": blocks}, 3*time.Minute)
	if err != nil {
		a.notify("session/cancel", map[string]interface{}{"sessionId": sid})
		return "", err
	}
	var res struct {
		StopReason string `json:"stopReason"`
	}
	_ = json.Unmarshal(raw, &res)

	a.mu.Lock()
	text := strings.TrimSpace(sink.String())
	a.mu.Unlock()

	if res.StopReason == "refusal" || res.StopReason == "cancelled" {
		return "", fmt.Errorf("Antigravity stopped without an answer (stopReason: %s)", res.StopReason)
	}
	if text == "" {
		return "", fmt.Errorf("Antigravity returned no text (stopReason: %s)", res.StopReason)
	}
	if cfg.CodeOnly {
		text = ParseCleanCodeOnly(text)
	}
	return text, nil
}
