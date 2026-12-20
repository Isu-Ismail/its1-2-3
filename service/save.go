package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SaveSetting is the "save" config value: false (or "") disables saving, a string is the folder to save into.
type SaveSetting struct{ Path string }

func (s SaveSetting) Enabled() bool { return s.Path != "" }

func (s SaveSetting) MarshalJSON() ([]byte, error) {
	if s.Path == "" {
		return []byte("false"), nil
	}
	return json.Marshal(s.Path)
}

func (s *SaveSetting) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	switch raw {
	case "false", "null", `""`:
		s.Path = ""
		return nil
	case "true":
		return fmt.Errorf(`"save" must be false or a folder path, not true`)
	}
	var p string
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf(`"save" must be false or a folder path as a string`)
	}
	s.Path = strings.TrimSpace(p)
	return nil
}

// ExpandSavePath turns the configured value into an absolute path ("~" is the home directory).
func ExpandSavePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	return filepath.Abs(p)
}

// CheckSavePath creates the folder if needed and proves it is writable.
func CheckSavePath(p string) error {
	root, err := ExpandSavePath(p)
	if err != nil {
		return fmt.Errorf("invalid path %q: %w", p, err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("cannot create folder %s: %w", root, err)
	}
	probe := filepath.Join(root, ".ctrlv_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("folder %s is not writable: %w", root, err)
	}
	_ = os.Remove(probe)
	return nil
}

// Recorder writes one session folder: numbered screenshots plus conversation.md.
//
//	<save>/session_1/1.jpg            one screenshot sent as entry 1
//	<save>/session_1/2/1.jpg, 2.jpg   several screenshots sent together as entry 2
//	<save>/session_1/conversation.md  every entry with its screenshots, question and reply
//
// A new session folder (session_2, ...) is created each time the service starts.
type Recorder struct {
	mu       sync.Mutex
	dir      string
	convPath string
	n        int
}

// Rec is the active recorder, or nil when saving is off. All methods are no-ops on a nil receiver.
var Rec *Recorder

var sessionDirRe = regexp.MustCompile(`^session_(\d+)$`)

// StartRecording begins a new session under path. An empty path leaves saving off.
// meta is a short description (provider, model, ...) written into conversation.md.
func StartRecording(path string, meta string) error {
	Rec = nil
	if path == "" {
		return nil
	}
	if err := CheckSavePath(path); err != nil {
		return err
	}
	root, _ := ExpandSavePath(path)

	next := 1
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if m := sessionDirRe.FindStringSubmatch(e.Name()); m != nil && e.IsDir() {
				if n, _ := strconv.Atoi(m[1]); n >= next {
					next = n + 1
				}
			}
		}
	}
	dir := filepath.Join(root, fmt.Sprintf("session_%d", next))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}

	r := &Recorder{dir: dir, convPath: filepath.Join(dir, "conversation.md")}
	header := fmt.Sprintf("# ctrlv session %d\n\nStarted: %s\n", next, time.Now().Format("2006-01-02 15:04:05"))
	if meta != "" {
		header += meta + "\n"
	}
	if err := os.WriteFile(r.convPath, []byte(header), 0o600); err != nil {
		return fmt.Errorf("cannot write %s: %w", r.convPath, err)
	}
	Rec = r
	log.Printf("[Save] Recording session %d to %s", next, dir)
	return nil
}

// SessionDir returns the active session folder ("" when saving is off).
func (r *Recorder) SessionDir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// Entry is one request (screenshots and/or a question) and the place its reply is written.
type Entry struct {
	r *Recorder
	n int
}

// BeginEntry saves the screenshots (1.jpg, or folder 2/ with 1.jpg, 2.jpg for several) and opens a
// numbered section in conversation.md. Returns nil when saving is off.
func (r *Recorder) BeginEntry(shots []string, question string) *Entry {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	n := r.n

	var rels []string
	for i, shot := range shots {
		ext, data, err := decodeShot(shot)
		if err != nil {
			log.Printf("[Save] Skipping screenshot %d of entry %d: %v", i+1, n, err)
			continue
		}
		rel := fmt.Sprintf("%d.%s", n, ext)
		if len(shots) > 1 {
			rel = fmt.Sprintf("%d/%d.%s", n, i+1, ext)
			if err := os.MkdirAll(filepath.Join(r.dir, fmt.Sprint(n)), 0o700); err != nil {
				log.Printf("[Save] %v", err)
				continue
			}
		}
		if err := os.WriteFile(filepath.Join(r.dir, filepath.FromSlash(rel)), data, 0o600); err != nil {
			log.Printf("[Save] Could not write %s: %v", rel, err)
			continue
		}
		rels = append(rels, rel)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "\n## #%d · %s\n\n", n, time.Now().Format("15:04:05"))
	for _, rel := range rels {
		fmt.Fprintf(&sb, "![%s](%s)\n\n", rel, rel)
	}
	if question != "" {
		sb.WriteString("**Question**\n\n" + fenced(question) + "\n")
	}
	r.appendLocked(sb.String())
	return &Entry{r: r, n: n}
}

// Reply notes a reply under the entry. Safe on a nil Entry.
func (e *Entry) Reply(text string) {
	if e == nil {
		return
	}
	e.r.mu.Lock()
	defer e.r.mu.Unlock()
	e.r.appendLocked(fmt.Sprintf("\n**Reply to #%d** (%s)\n\n%s\n", e.n, time.Now().Format("15:04:05"), fenced(text)))
}

// Fail notes an error under the entry. Safe on a nil Entry.
func (e *Entry) Fail(err error) {
	if e == nil {
		return
	}
	e.r.mu.Lock()
	defer e.r.mu.Unlock()
	e.r.appendLocked(fmt.Sprintf("\n**Error for #%d** (%s): %v\n", e.n, time.Now().Format("15:04:05"), err))
}

func (r *Recorder) appendLocked(s string) {
	f, err := os.OpenFile(r.convPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("[Save] Could not open %s: %v", r.convPath, err)
		return
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		log.Printf("[Save] Could not write %s: %v", r.convPath, err)
	}
}

// decodeShot returns the file extension and bytes of a base64 screenshot (data URL or raw JPEG base64).
func decodeShot(b64 string) (string, []byte, error) {
	ext, raw := "jpg", b64
	if strings.HasPrefix(b64, "data:") {
		if i := strings.Index(b64, ";base64,"); i > 0 {
			if strings.Contains(b64[:i], "png") {
				ext = "png"
			}
			raw = b64[i+len(";base64,"):]
		}
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", nil, err
	}
	return ext, data, nil
}

// fenced wraps text in a Markdown code fence longer than any backtick run inside it.
func fenced(text string) string {
	longest, run := 0, 0
	for _, c := range text {
		if c == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "\n" + strings.TrimRight(text, "\n") + "\n" + fence
}
