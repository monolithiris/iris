// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package telemetry keeps what the clients report about themselves: one JSON object per line, in a rotating file.
package telemetry

import (
	"encoding/json"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
)

const (
	fileBytes   = 32 << 20
	fileBackups = 3
	// waiting is how many reports may wait for the disk; one more is dropped.
	waiting = 4096
)

// Report is one line of the file.
type Report struct {
	Time    time.Time `json:"time"`
	Source  string    `json:"source"`          // "lobby", "game" or "ingest"
	Account string    `json:"account"`         // "": the sender has not logged in
	Group   string    `json:"group,omitempty"` // the game link's protocol
	Name    string    `json:"name,omitempty"`  // what the lobby's report is, where the client shows it
	ID      uint32    `json:"id,omitempty"`    // the message id
	Value   any       `json:"value"`
	// Detection marks a report that says something was found (an OpenKept log keeps a reserve for these); not written.
	Detection bool `json:"-"`
}

// line is a report as JSON, with its Detection mark.
type line struct {
	b         []byte
	detection bool
}

// detectionWriter is a file that writes detections apart (daily); the others get Write for both.
type detectionWriter interface {
	WriteDetection(p []byte) (int, error)
}

// Log writes reports from a goroutine of its own, so that the disk holds no caller. A nil Log keeps nothing.
type Log struct {
	mu      sync.RWMutex // guards closed and the close of lines
	closed  bool
	lines   chan line
	done    chan struct{}
	dropped atomic.Uint64
}

// Open starts a Log that appends to path.
func Open(path string) (*Log, error) {
	file, err := logx.OpenRotating(path, fileBytes, fileBackups)
	if err != nil {
		return nil, err
	}
	return start(file), nil
}

func start(file io.WriteCloser) *Log {
	l := &Log{lines: make(chan line, waiting), done: make(chan struct{})}
	dw, apart := file.(detectionWriter)
	go func() {
		defer close(l.done)
		for ln := range l.lines {
			if ln.detection && apart {
				_, _ = dw.WriteDetection(ln.b)
			} else {
				_, _ = file.Write(ln.b)
			}
		}
		_ = file.Close()
	}()
	return l
}

// Add queues a report and returns at once. A report that cannot be written as JSON, or that finds the queue full, is dropped.
func (l *Log) Add(r Report) {
	if l == nil {
		return
	}
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	r.Time = r.Time.UTC()
	b, err := json.Marshal(r)
	if err != nil {
		l.dropped.Add(1)
		return
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return
	}
	select {
	case l.lines <- line{b: append(b, '\n'), detection: r.Detection}:
	default:
		l.dropped.Add(1)
	}
}

// Dropped is how many reports were not kept.
func (l *Log) Dropped() uint64 {
	if l == nil {
		return 0
	}
	return l.dropped.Load()
}

// Close writes the reports that wait and releases the file.
func (l *Log) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		close(l.lines)
	}
	l.mu.Unlock()
	<-l.done
}
