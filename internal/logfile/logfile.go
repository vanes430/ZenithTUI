// Package logfile writes backend log lines to a persistent .log file.
// The TUI stream remains the filtered, human-readable view; every raw or
// suppressed line still lands here so nothing is lost when it is not shown.
package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultPath is the backend log file path used by the dual-process runner.
const DefaultPath = "data/zenith.log"

// OpenFile opens path in append/create mode, creating its parent directory.
func OpenFile(path string) (*os.File, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("logfile: create dir: %w", err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("logfile: open %s: %w", path, err)
	}
	return file, nil
}

// Writer is a concurrency-safe line writer backed by an append-only file.
type Writer struct {
	mu   sync.Mutex
	file *os.File
}

// Open opens path for line-oriented backend logging.
func Open(path string) (*Writer, error) {
	file, err := OpenFile(path)
	if err != nil {
		return nil, err
	}
	return &Writer{file: file}, nil
}

// WriteLine appends one timestamped log line. Newlines inside message are
// flattened so one event stays one file line.
func (writer *Writer) WriteLine(level, message string, at time.Time) {
	if writer == nil || writer.file == nil {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	level = strings.ToUpper(strings.TrimSpace(level))
	if level == "" {
		level = "INFO"
	}
	message = strings.ReplaceAll(message, "\r\n", "\n")
	message = strings.ReplaceAll(message, "\r", "\n")
	message = strings.ReplaceAll(message, "\n", " ")
	line := fmt.Sprintf("%s [%s] %s\n", at.Format("2006-01-02 15:04:05.000"), level, message)
	writer.mu.Lock()
	_, _ = writer.file.WriteString(line)
	writer.mu.Unlock()
}

// Close closes the underlying log file. It is safe on a nil Writer.
func (writer *Writer) Close() error {
	if writer == nil || writer.file == nil {
		return nil
	}
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.file.Close()
}
