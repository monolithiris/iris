// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A rename that fails must not end file logging: the lines go on to the same file, which says why, and a later rotation works.
func TestAFailedRotationKeepsTheFileLogging(t *testing.T) {
	name := filepath.Join(t.TempDir(), "x.log")
	// A folder that holds a file cannot be renamed over, on any system.
	if err := os.MkdirAll(filepath.Join(name+".1", "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := openRotating(name, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	line := strings.Repeat("x", 39) + "\n"
	write := func(n int) {
		t.Helper()
		for range n {
			if _, err := r.Write([]byte(line)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(5)
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), line) != 5 || !strings.Contains(string(raw), "did not rotate") {
		t.Fatalf("the file after the failed rotation holds %q", raw)
	}
	if err := os.RemoveAll(name + ".1"); err != nil {
		t.Fatal(err)
	}
	write(1)
	aside, err := os.ReadFile(name + ".1")
	if err != nil {
		t.Fatalf("no rotation once the rename works: %v", err)
	}
	if !bytes.Equal(aside, raw) {
		t.Errorf("the rotated file holds %q, not what the file held", aside)
	}
	if now, err := os.ReadFile(name); err != nil || string(now) != line {
		t.Errorf("the file after the rotation holds %q, %v", now, err)
	}
}

// heldWriter takes no line until it is let go.
type heldWriter struct {
	release chan struct{}
	mu      sync.Mutex
	out     bytes.Buffer
	closed  bool
}

func (w *heldWriter) Write(p []byte) (int, error) {
	<-w.release
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.out.Write(p)
}

func (w *heldWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	return nil
}

// A file that takes no lines holds no caller, and Close gets every line out in order and then closes the file.
func TestAHeldFileHoldsNoCallerAndKeepsItsLastLines(t *testing.T) {
	w := &heldWriter{release: make(chan struct{})}
	queue := newFileQueue(w, false)
	l := New(queue)
	began := time.Now()
	const n = 2000
	for i := range n {
		l.Infof("line %d", i)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("%d lines took %v with the file held", n, took)
	}
	close(w.release)
	if err := queue.Close(); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		t.Error("the file was not closed")
	}
	lines := strings.Split(strings.TrimSpace(w.out.String()), "\n")
	if len(lines) != n {
		t.Fatalf("%d lines reached the file", len(lines))
	}
	for i, got := range lines {
		if !strings.HasSuffix(got, fmt.Sprintf("line %d", i)) {
			t.Fatalf("line %d is %q", i, got)
		}
	}
}

func (c *lineQueue) waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.queue)
}

// Past its bounds a queue drops lines and the file says how many, and the lines it kept stay whole and in order.
func TestAFullQueueDropsAndTellsTheFile(t *testing.T) {
	w := &heldWriter{release: make(chan struct{})}
	queue := newLineQueue(w, w, false, 3, 1<<20, time.Minute, "lost here")
	for i := range 10 {
		fmt.Fprintf(queue, "%d\n", i)
		for i == 0 && queue.waiting() > 0 { // the writer holds the first line: what waits is the ones after it
			time.Sleep(time.Millisecond)
		}
	}
	close(w.release)
	if err := queue.Close(); err != nil {
		t.Fatal(err)
	}
	got := w.out.String()
	if !strings.Contains(got, " lost here\n") {
		t.Fatalf("no line tells of the drop: %q", got)
	}
	if !strings.HasPrefix(got, "0\n1\n2\n3\n") {
		t.Errorf("the lines it kept: %q", got)
	}
}

// Open's file holds a Log's last lines once Close returns, past a rotation too.
func TestCloseLeavesEveryLineInTheFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "x.log")
	l, err := Open(&bytes.Buffer{}, name)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("y", 200)
	const n = 15000 // past FileBytes: one rotation at least
	for i := range n {
		l.Infof("%s %d", long, i)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, file := range []string{name + ".1", name} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text.Write(raw)
	}
	lines := strings.Split(strings.TrimSpace(text.String()), "\n")
	if len(lines) != n {
		t.Fatalf("%d lines in the files", len(lines))
	}
	if !strings.HasSuffix(lines[n-1], fmt.Sprintf(" %d", n-1)) {
		t.Errorf("the last line is %q", lines[n-1])
	}
}
