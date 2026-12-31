// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// dropReason is why the server did not take a datagram, or a reliable message in one.
type dropReason int

const (
	dropNotLink dropReason = iota
	dropTooLarge
	dropUnknown
	dropNotOpened
	dropOldElsewhere
	dropNotSYN
	dropReceiveFailed
	dropReliableAhead
	dropPongsFull
	dropQueueFull
	dropInboxFull
	dropReadPanicked
	dropOverBudget
	dropSendFull
	dropReasons
)

var dropText = [dropReasons]string{
	dropNotLink:       "not a game link datagram",
	dropTooLarge:      "larger than the link allows",
	dropUnknown:       "unknown connection",
	dropNotOpened:     "does not open with that connection's keys",
	dropOldElsewhere:  "an old datagram from another address (or the second copy of one a launcher sent on two routes)",
	dropNotSYN:        "not a SYN with the keys of its 20600",
	dropReceiveFailed: "receive failed",
	dropReliableAhead: "reliable message past what may wait for the ones before it",
	dropPongsFull:     "ping past the pongs that may wait for a game",
	dropQueueFull:     "game with more entity records waiting than a game may have",
	dropInboxFull:     "past the datagrams that may wait for a match",
	dropReadPanicked:  "panicked while being read",
	dropOverBudget:    "from an address past its packet budget",
	dropSendFull:      "sent past the datagrams that may wait for the send goroutine",
}

// drops counts what the server drops, per reason and for the whole server only: the address and the connection id
// of a datagram are what its sender writes, so nothing is kept per either. Every goroutine counts; one writes the summary.
type drops struct {
	count     [dropReasons]atomic.Uint64  // since the server was made
	lastErr   atomic.Pointer[string]      // the last receive error
	lastPanic atomic.Pointer[tasks.Panic] // the last panic of a read

	every    time.Duration
	since    time.Time
	reported [dropReasons]uint64 // the counts the last summary covered
}

func (d *drops) add(r dropReason) { d.count[r].Add(1) }

func (d *drops) receiveFailed(err error) {
	text := err.Error()
	d.lastErr.Store(&text)
	d.add(dropReceiveFailed)
}

// panicked counts a datagram whose reading panicked and keeps the panic for the summary.
func (d *drops) panicked(p *tasks.Panic) {
	d.lastPanic.Store(p)
	d.add(dropReadPanicked)
}

// flush writes one line with what was dropped since the last line, at most once every d.every.
func (d *drops) flush(now time.Time, log logx.Logger) {
	if d.since.IsZero() {
		d.since = now
	}
	if now.Sub(d.since) < d.every {
		return
	}
	var parts []string
	var stack string // of the last panic, when there was one
	for r := range d.count {
		n := d.count[r].Load()
		if fresh := n - d.reported[r]; fresh > 0 {
			part := fmt.Sprintf("%d %s", fresh, dropText[r])
			if last := d.lastErr.Load(); dropReason(r) == dropReceiveFailed && last != nil {
				part += " (the last: " + *last + ")"
			}
			if last := d.lastPanic.Load(); dropReason(r) == dropReadPanicked && last != nil {
				part += " (the last: " + last.Error() + ")"
				stack = "\n" + last.Stack
			}
			parts = append(parts, part)
		}
		d.reported[r] = n
	}
	if len(parts) > 0 {
		report := log.Infof
		if stack != "" {
			report = log.Warnf // a panic is a defect, not a refusal
		}
		report("[game] [!] dropped in the last %.0f s: %s%s", now.Sub(d.since).Seconds(), strings.Join(parts, ", "), stack)
	}
	d.since = now
}
