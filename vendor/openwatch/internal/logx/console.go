// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"bytes"
	"fmt"
	"io"
	"sync"
	"time"

	"openwatch/internal/game/guidname"
)

// What may wait for a console: a line past either bound is dropped and counted.
const (
	consoleLines = 4096
	consoleBytes = 1 << 20
)

// What may wait for the log file, the one place that keeps every line: more than a console, so that a burst of a debugging
// session's trace lines fits while a rotation renames hundreds of files, and no more, so that a disk that stops taking lines costs
// this much memory at most.
const (
	fileLines = 1 << 18
	fileBytes = 64 << 20
)

// consoleWait is how long Close waits for a console to take the lines that wait for it.
var consoleWait = 2 * time.Second

// fileWait is how long Close waits for the disk to take the lines that wait for the file: the last ones say why the server stopped.
var fileWait = 10 * time.Second

// lineQueue writes lines to a console or a file from a goroutine of its own, so that one that stops taking output (a window whose
// text is being selected, a pipe nobody reads, a slow disk) holds no caller. The lines wait in a queue and go out in the order they
// came; the ones past its bounds are dropped, and the output is told how many before the next line it gets.
type lineQueue struct {
	out      io.Writer
	closer   io.Closer // closed once the last line is out (nil: out is not the queue's to close)
	hide     bool      // hideAddresses on each line
	lines    int       // the most lines that wait
	bytes    int       // the most bytes that wait
	wait     time.Duration
	lost     string        // what the count of dropped lines is followed by, in the line that tells it
	done     chan struct{} // closed when the writer has returned
	closeErr error         // what closer returned; read after done

	mu      sync.Mutex // guards the fields below; never held while out is written
	more    *sync.Cond // signalled when a line is queued and when the queue closes
	queue   []queuedLine
	size    int  // bytes in queue
	dropped int  // lines dropped since the last one queued
	closed  bool // no line is taken any more
}

type queuedLine struct {
	text    []byte
	dropped int // lines dropped just before this one
}

func newConsoleQueue(out io.Writer, hide bool) *lineQueue {
	return newLineQueue(out, nil, hide, consoleLines, consoleBytes, consoleWait, "log lines were not shown here: the console did not take them in time; the log file has them")
}

func newFileQueue(file io.WriteCloser, hide bool) *lineQueue {
	return newLineQueue(file, file, hide, fileLines, fileBytes, fileWait, "log lines are missing here: the disk did not take them in time")
}

func newLineQueue(out io.Writer, closer io.Closer, hide bool, lines, size int, wait time.Duration, lost string) *lineQueue {
	c := &lineQueue{out: out, closer: closer, hide: hide, lines: lines, bytes: size, wait: wait, lost: lost, done: make(chan struct{})}
	c.more = sync.NewCond(&c.mu)
	go c.write()
	return c
}

// Write queues a copy of p and returns at once. A line that finds the queue full is dropped and counted (one that finds
// it empty is always taken); one that comes after Close is dropped.
func (c *lineQueue) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.closed:
	case len(c.queue) > 0 && (len(c.queue) >= c.lines || c.size+len(p) > c.bytes):
		c.dropped++
	default:
		c.queue = append(c.queue, queuedLine{bytes.Clone(p), c.dropped})
		c.size += len(p)
		c.dropped = 0
		c.more.Signal()
	}
	return len(p), nil
}

// write takes the lines in the order they came and writes them, until the queue is closed and empty.
func (c *lineQueue) write() {
	defer close(c.done)
	for {
		c.mu.Lock()
		for len(c.queue) == 0 && !c.closed {
			c.more.Wait()
		}
		if len(c.queue) == 0 {
			dropped := c.dropped
			c.mu.Unlock()
			c.tell(dropped)
			if c.closer != nil {
				c.closeErr = c.closer.Close()
			}
			return
		}
		next := c.queue[0]
		c.queue[0] = queuedLine{}
		c.queue = c.queue[1:]
		c.size -= len(next.text)
		c.mu.Unlock()
		c.tell(next.dropped)
		// A write that fails has nowhere better to be reported. Asset GUID names are annotated here, off the writer's goroutine.
		text := next.text
		if c.hide {
			text = hideAddresses(text)
		}
		_, _ = c.out.Write(guidname.Label(text))
	}
}

// tell writes how many lines were dropped, when some were.
func (c *lineQueue) tell(dropped int) {
	if dropped > 0 {
		_, _ = fmt.Fprintf(c.out, "%s ! %d %s\n", time.Now().Format("15:04:05.000"), dropped, c.lost)
	}
}

// Close takes no more lines and waits, for the queue's wait at most, for the output to take the ones that wait. An output that
// outlasts the wait keeps the writer until the process ends, as nothing can interrupt its write.
func (c *lineQueue) Close() error {
	c.mu.Lock()
	c.closed = true
	c.more.Broadcast()
	c.mu.Unlock()
	t := time.NewTimer(c.wait)
	defer t.Stop()
	select {
	case <-c.done:
		return c.closeErr
	case <-t.C:
		return nil
	}
}
