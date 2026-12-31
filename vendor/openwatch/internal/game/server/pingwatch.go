// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// pingJump is how far over a link's usual round trip a sample has to be, and at least twice it, to be told as a jump: less is what any
// network does, and a game's ack waits up to a frame for its next datagram.
// HYPOTHESIS: a rise this far over the usual is a real change, not jitter — refuted by ordinary jitter reported as jumps, or a real
// spike missed. Task: measure a live link's round-trip jitter and set from it.
const pingJump = 50 * time.Millisecond

// pingWatch is what a link's round trips and datagrams did over a window of the log.
type pingWatch struct {
	samples int
	total   time.Duration
	most    time.Duration
	jumps   int
	sent    int
	lost    int
}

// add takes a sample, with what the link's round trip usually is (0: not known yet), and reports whether it is the window's first jump: one
// line a window says when it began, however long it lasts.
func (w *pingWatch) add(trip, usual time.Duration) bool {
	w.samples++
	w.total += trip
	w.most = max(w.most, trip)
	if usual <= 0 || trip <= usual+pingJump || trip <= 2*usual {
		return false
	}
	w.jumps++
	return w.jumps == 1
}

// tellJump says that the link's round trip jumped, with what the server was doing then: a jump with a late tick or a long wait for the
// datagram is the server's own, one without is the network's, or the game's machine.
func (c *Client) tellJump(trip, usual time.Duration) {
	r := c.runner
	c.warnf("[!] the round trip jumped to %.0f ms from about %.0f: this datagram waited %.1f ms for the server, whose last tick began %.1f ms late and took %.1f ms",
		ms(trip), ms(usual), ms(r.datagramWait), ms(r.lastLate), ms(r.lastTook))
}

// tellPings says each link's round trips over the window that ended and starts the next, every timingEvery. Offline, the times are a
// recording's and say nothing.
func (r *runner) tellPings(at time.Time) {
	if r.server.detached || at.Before(r.pingsDue) {
		return
	}
	first := r.pingsDue.IsZero()
	r.pingsDue = at.Add(timingEvery)
	if first {
		return
	}
	if line := pingLine(r.clients, timingEvery); line != "" {
		r.server.cfg.Log.Infof("%s", line)
	}
	for _, c := range r.clients {
		c.ping = pingWatch{}
	}
}

// pingLine is the window's figures of the links with a sample, by name; "" when none has any.
func pingLine(clients map[uint64]*Client, window time.Duration) string {
	var rows []string
	for _, c := range clients {
		w := &c.ping
		if w.samples == 0 {
			continue
		}
		row := fmt.Sprintf("%s %.0f/%.0f", c.player.Name(), ms(w.total/time.Duration(w.samples)), ms(w.most))
		if w.lost > 0 {
			row += fmt.Sprintf(", %d of %d lost", w.lost, w.sent)
		}
		if w.jumps > 0 {
			row += fmt.Sprintf(", %d jumps", w.jumps)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return ""
	}
	slices.Sort(rows)
	return fmt.Sprintf("[game] round trips over %.0f s, mean/most ms: %s", window.Seconds(), strings.Join(rows, "; "))
}
