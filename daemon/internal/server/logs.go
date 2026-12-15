package server

import (
	"bytes"
	"sync"
)

const keepLines = 1000

// LogBuffer keeps the latest log lines in memory.
type LogBuffer struct {
	mu    sync.Mutex
	lines [][]byte
}

// Write stores one line. slog writes one line per call.
func (b *LogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.lines) >= keepLines {
		b.lines = append(b.lines[:0], b.lines[1:]...)
	}
	b.lines = append(b.lines, bytes.Clone(p))
	return len(p), nil
}

func (b *LogBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Join(b.lines, nil)
}
