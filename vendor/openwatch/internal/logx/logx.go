// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package logx is the servers' logging: one plain, timestamped line per event, on the console and in a
// rotating file. Warnings and errors start with "! ".
package logx

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const (
	// FileBytes is how large the log file grows before it is rotated.
	FileBytes = 2_000_000
	// FileBackups is how many rotated files stay beside the current one by default, with the suffixes .1 and .2.
	FileBackups = 2
	// MaxTotalMB is the most OpenBudget takes. It bounds the number of files, because each rotation renames all of them.
	MaxTotalMB = 1000
)

// Logger is what a package needs to report. *Log satisfies it, and so do the recording fakes in tests.
// A package that only warns declares its own one-method interface instead.
type Logger interface {
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
}

// Log writes lines to one or more writers. It is safe for concurrent use.
type Log struct {
	mu      sync.Mutex // guards out: a line is written whole
	out     io.Writer
	now     func() time.Time
	closers []io.Closer
}

// New returns a Log writing to out. Pass the console and, if wanted, the file from Open.
func New(out io.Writer) *Log {
	return &Log{out: out, now: time.Now}
}

// Open returns a Log that writes to console and, when file is not empty, to a rotating file. A console that is a file of
// the system, a console window or a pipe, and the rotating file get their lines through a lineQueue each, so that a line never
// waits for them; a writer in memory takes each line at once. Both see the lines in the Log's order, but neither waits for the other:
// the console may show a line the file does not hold yet, and one may drop a line the other has. A process that dies without Close
// (a fatal error of the runtime) loses the lines that wait. Close the Log to let the file and the console take what waits and to
// release the file.
func Open(console io.Writer, file string) (*Log, error) {
	return openKeeping(console, file, FileBackups, false)
}

// OpenBudget is Open for a server's log: the players' addresses are hidden in it (hideAddresses), and the log files are allowed totalMB megabytes in all: the file and as many rotated ones as fit, at
// FileBytes each. totalMB goes from one file's megabytes to MaxTotalMB; Open keeps 6. A debugging session with every trace on
// needs more, or its start is gone before anyone reads it.
func OpenBudget(console io.Writer, file string, totalMB int) (*Log, error) {
	const fileMB = FileBytes / 1_000_000
	if totalMB < fileMB || totalMB > MaxTotalMB {
		return nil, fmt.Errorf("the log cannot take %d MB: give it %d to %d", totalMB, fileMB, MaxTotalMB)
	}
	return openKeeping(console, file, totalMB/fileMB-1, true)
}

func openKeeping(console io.Writer, file string, backups int, hide bool) (*Log, error) {
	var closers []io.Closer
	if f, ok := console.(*os.File); ok {
		queue := newConsoleQueue(f, hide)
		console, closers = queue, append(closers, queue)
	}
	if file == "" {
		l := New(console)
		l.closers = closers
		return l, nil
	}
	rotating, err := openRotating(file, FileBytes, backups)
	if err != nil {
		for _, c := range closers {
			c.Close()
		}
		return nil, err
	}
	queue := newFileQueue(rotating, hide)
	l := New(io.MultiWriter(console, queue))
	l.closers = append(closers, queue)
	return l, nil
}

// Close lets the console and the log file, if there is one, take the lines that wait for them, for a moment at most, and releases
// the file.
func (l *Log) Close() error {
	var first error
	for _, c := range l.closers {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Infof logs an event.
func (l *Log) Infof(format string, args ...any) { l.line("", format, args) }

// Warnf logs something that went wrong but did not stop the server.
func (l *Log) Warnf(format string, args ...any) { l.line("! ", format, args) }

func (l *Log) line(marker, format string, args []any) {
	text := l.now().Format("15:04:05.000") + " " + marker + fmt.Sprintf(format, args...) + "\n"
	l.mu.Lock()
	defer l.mu.Unlock()
	// A log write that fails has nowhere better to be reported.
	_, _ = io.WriteString(l.out, text)
}
