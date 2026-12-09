package applog

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxFileBytes = 2 << 20 // 2 MiB before rotating to .1
	maxRingLines = 500
)

type rotatingLogger struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	size    int64
	stderr  io.Writer
	ring    []string
	pending string
}

var (
	globalMu sync.RWMutex
	global   *rotatingLogger
)

// Init configures Go's standard logger to write to both stderr and a rotating file at path.
// It returns a close function safe to defer in main().
func Init(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return func() {}, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return func() {}, err
	}
	var curSize int64
	if st, err := f.Stat(); err == nil {
		curSize = st.Size()
	}

	rl := &rotatingLogger{
		path:   path,
		file:   f,
		size:   curSize,
		stderr: os.Stderr,
		ring:   loadTailLines(path, 200),
	}

	globalMu.Lock()
	if global != nil {
		global.closeFile()
	}
	global = rl
	globalMu.Unlock()

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetOutput(rl)

	return func() {
		globalMu.Lock()
		if global == rl {
			log.SetOutput(os.Stderr)
			global = nil
		}
		globalMu.Unlock()
		rl.closeFile()
	}, nil
}

func (r *rotatingLogger) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.stderr != nil {
		_, _ = r.stderr.Write(p)
	}
	if r.file != nil {
		if r.size+int64(len(p)) > maxFileBytes {
			r.rotateLocked()
		}
		if r.file != nil {
			n, _ := r.file.Write(p)
			r.size += int64(n)
		}
	}
	r.appendRingLocked(string(p))
	return len(p), nil
}

func (r *rotatingLogger) rotateLocked() {
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
	backup := r.path + ".1"
	_ = os.Remove(backup)
	_ = os.Rename(r.path, backup)
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		r.file = f
		r.size = 0
	}
}

func (r *rotatingLogger) appendRingLocked(chunk string) {
	combined := r.pending + chunk
	parts := strings.Split(combined, "\n")
	if len(parts) == 1 {
		r.pending = combined
		return
	}
	r.pending = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		r.ring = append(r.ring, line)
	}
	if len(r.ring) > maxRingLines {
		r.ring = append([]string(nil), r.ring[len(r.ring)-maxRingLines:]...)
	}
}

func (r *rotatingLogger) closeFile() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
}

func loadTailLines(path string, maxLines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= 0 {
		return nil
	}
	const tailBytes = 64 << 10
	start := st.Size() - tailBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, tailBytes))
	if err != nil || len(raw) == 0 {
		return nil
	}
	if start > 0 {
		if idx := bytes.IndexByte(raw, '\n'); idx >= 0 && idx+1 < len(raw) {
			raw = raw[idx+1:]
		}
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimRight(l, "\r")
		if l != "" {
			out = append(out, l)
		}
	}
	if len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out
}

// Snapshot represents the log file path and most recent lines for diagnostics UI.
type Snapshot struct {
	Path  string   `json:"path"`
	Lines []string `json:"lines"`
}

// GetSnapshot returns the log path and up to limit recent log lines (default 200).
func GetSnapshot(limit int) Snapshot {
	if limit <= 0 || limit > maxRingLines {
		limit = 200
	}
	globalMu.RLock()
	rl := global
	globalMu.RUnlock()
	if rl == nil {
		return Snapshot{Lines: []string{}}
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	n := len(rl.ring)
	start := 0
	if n > limit {
		start = n - limit
	}
	lines := make([]string, n-start)
	copy(lines, rl.ring[start:])
	return Snapshot{
		Path:  rl.path,
		Lines: lines,
	}
}

// LogFrontend writes a sanitized frontend runtime/React error into the standard log stream.
func LogFrontend(source, message, stack string) {
	source = trimClip(source, 64)
	if source == "" {
		source = "window"
	}
	message = trimClip(message, 600)
	stack = trimClip(strings.ReplaceAll(stack, "\n", " | "), 900)
	if stack != "" {
		log.Printf("[frontend:%s] %s :: %s", source, message, stack)
	} else {
		log.Printf("[frontend:%s] %s", source, message)
	}
}

func trimClip(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
