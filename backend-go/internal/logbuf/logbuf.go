// Package logbuf keeps the most recent log lines in memory so the admin
// console can display them without shell access to the server.
package logbuf

import (
	"strings"
	"sync"
)

// Buffer is a fixed size ring of log lines.
type Buffer struct {
	mu    sync.RWMutex
	lines []string
	size  int
	next  int
	full  bool
}

// New creates a buffer holding at most size lines.
func New(size int) *Buffer {
	if size <= 0 {
		size = 500
	}
	return &Buffer{lines: make([]string, size), size: size}
}

// Write implements io.Writer for zerolog's console/file tee.
func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	line := strings.TrimRight(string(p), "\n")
	b.lines[b.next] = line
	b.next = (b.next + 1) % b.size
	if b.next == 0 {
		b.full = true
	}
	return len(p), nil
}

// Tail returns up to n lines, newest last.
func (b *Buffer) Tail(n int) []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if n <= 0 || n > b.size {
		n = b.size
	}
	count := b.next
	if b.full {
		count = b.size
	}
	if count < n {
		n = count
	}
	out := make([]string, 0, n)
	for i := n; i > 0; i-- {
		idx := (b.next - i + b.size) % b.size
		if b.lines[idx] == "" {
			continue
		}
		out = append(out, b.lines[idx])
	}
	return out
}
