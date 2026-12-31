// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"bytes"
	"strings"
	"sync"
	"unicode"

	"openwatch/internal/logx"
)

const (
	maxLogLine   = 4096 // bytes of one line of a program that reach the log
	hookTail     = 4096 // bytes of a hook's output that are kept
	hookTailData = 1024 // of those, what the result of a data hook quotes of its standard error
)

// lineLog writes what a program prints to the log, one entry per line.
type lineLog struct {
	log    logx.Logger
	prefix string

	mu   sync.Mutex
	line []byte
	cut  bool
}

func (w *lineLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for rest := p; len(rest) > 0; {
		part, after, ended := bytes.Cut(rest, []byte("\n"))
		if room := maxLogLine - len(w.line); len(part) > room {
			part, w.cut = part[:room], true
		}
		w.line = append(w.line, part...)
		if ended {
			w.flushLocked()
		}
		rest = after
	}
	return len(p), nil
}

// flush logs a last line that has no line end.
func (w *lineLog) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
}

func (w *lineLog) flushLocked() {
	text := printable(w.line)
	if strings.TrimSpace(text) != "" {
		if w.cut {
			text += " ..."
		}
		w.log.Infof("%s%s", w.prefix, text)
	}
	w.line, w.cut = w.line[:0], false
}

// printable is the text without its control characters, tabs aside: a program must not control the terminal the log is
// shown on, nor write what looks like a line of the core. The bytes 0x80 to 0x9F are such characters to some terminals even
// where they are no valid UTF-8, so those go as well.
func printable(raw []byte) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(string(raw), "\uFFFD"))
}

// tail keeps the last hookTail bytes written to it.
type tail struct {
	mu   sync.Mutex
	kept []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kept = append(t.kept, p...)
	if over := len(t.kept) - hookTail; over > 0 {
		t.kept = append([]byte{}, t.kept[over:]...)
	}
	return len(p), nil
}

// text is what is kept, at most limit bytes of its end, with "..." in front when that leaves something out.
func (t *tail) text(limit int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	kept, cut := t.kept, ""
	if len(kept) > limit {
		kept, cut = kept[len(kept)-limit:], "..."
	}
	return cut + strings.TrimSpace(strings.ToValidUTF8(string(kept), ""))
}
