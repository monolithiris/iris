// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"openwatch/internal/game/stats"
	"openwatch/internal/logx"
)

// timingEvery is how long a window of the tick figures is.
const timingEvery = 10 * time.Second

// timeBucket is the width of timeBuckets' buckets, and timeBuckets how many there are: up to 64 ms a quarter of a millisecond
// tells a tick's budget apart well enough, and whatever is longer counts in the last one (timeSpread keeps the longest itself).
const (
	timeBucket  = 250 * time.Microsecond
	timeBuckets = 256
)

// timeSpread counts durations in fixed buckets, so that a percentile of a window costs nothing per tick and allocates nothing.
type timeSpread struct {
	counts  [timeBuckets]uint32
	count   int
	total   time.Duration
	longest time.Duration
}

func (h *timeSpread) add(d time.Duration) {
	if d < 0 {
		d = 0
	}
	h.counts[min(int(d/timeBucket), timeBuckets-1)]++
	h.count++
	h.total += d
	h.longest = max(h.longest, d)
}

// percentile is the upper edge of the bucket the share's duration falls in, never past the longest. An empty spread says 0.
func (h *timeSpread) percentile(share float64) time.Duration {
	if h.count == 0 {
		return 0
	}
	want := int(float64(h.count)*share + 0.999999)
	seen := 0
	for i, n := range h.counts {
		if seen += int(n); seen >= want {
			if i == timeBuckets-1 {
				return h.longest // the last bucket has no upper edge
			}
			return min(time.Duration(i+1)*timeBucket, h.longest)
		}
	}
	return h.longest
}

func (h *timeSpread) mean() time.Duration {
	if h.count == 0 {
		return 0
	}
	return h.total / time.Duration(h.count)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// matchTiming is what one match's ticks cost: its update and the frames of its clients.
type matchTiming struct {
	tick  time.Duration // this tick's so far
	spent timeSpread
}

// labelOf is the match's label for the log. The figures may not end a tick, so nothing of the match runs but this, at the end of
// a window, and a panic in it only leaves the label out.
func labelOf(m Match) (label string) {
	defer func() {
		if recover() != nil {
			label = "a match"
		}
	}()
	return m.Label()
}

// tickTiming keeps what the ticks cost and says so in the log every timingEvery while a match runs: a tick longer than its
// interval makes the clients' frame numbers jump, and a figure over a window says nothing of its worst ticks, so the spread is kept.
type tickTiming struct {
	since     time.Time
	work      timeSpread    // a whole tick
	late      timeSpread    // from when a tick was due to when it began
	waited    timeSpread    // from a datagram's reading to its handling
	calls     timeSpread    // what the rest of the server asked of the match on its goroutine (a hero swap's graphs): a tick waits for it
	handling  time.Duration // the handling of the datagrams, which is not in work
	sentBytes int64         // the datagrams' bytes sent to the games, the host's upload
	waiting   int           // the most records a game had waiting for a frame
	slow      int           // ticks longer than their interval
	missed    int           // ticks skipped because the last ones ran long, or given up for the datagrams (passSlot)
	clients   int           // the runner's clients, added up over the window's ticks
	slower    int           // ticks that sent their datagrams at a lower rate than every tick (EnvSendEvery)
	paced     int           // the changes of that rate
	matches   map[Match]*matchTiming
	gc        debug.GCStats // the collector's totals when the window began
	lastBusy  float64       // the share of a core the last whole window's ticks and datagrams took
	// lastSkipped is the share of its ticks the last whole window skipped
	lastSkipped float64
}

// gcStats reads the collector's totals (cheap: no stop-the-world).
func gcStats() debug.GCStats {
	var g debug.GCStats
	debug.ReadGCStats(&g)
	return g
}

// spent adds time this tick cost a match.
func (t *tickTiming) spent(m Match, d time.Duration) {
	if t.matches == nil {
		t.matches = map[Match]*matchTiming{}
	}
	found := t.matches[m]
	if found == nil {
		found = &matchTiming{}
		t.matches[m] = found
	}
	found.tick += d
}

// note ends a tick that took took.
func (t *tickTiming) note(took time.Duration, at time.Time, log logx.Logger) {
	if t.since.IsZero() {
		t.since = at
		t.gc = gcStats()
	}
	t.work.add(took)
	if took > tickInterval {
		t.slow++
	}
	for _, m := range t.matches {
		m.spent.add(m.tick)
		m.tick = 0
	}
	if at.Sub(t.since) < timingEvery {
		return
	}
	now := gcStats()
	if line := t.line(at, now); line != "" {
		log.Infof("%s", line)
	}
	*t = tickTiming{since: at, gc: now, lastBusy: float64(t.work.total+t.handling) / float64(at.Sub(t.since)),
		lastSkipped: float64(t.missed) / float64(t.missed+t.work.count)}
}

// line is the window's figures, "" when no match ran in it.
func (t *tickTiming) line(at time.Time, now debug.GCStats) string {
	if len(t.matches) == 0 && t.slow == 0 && t.missed == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[game] %d ticks in %.0f s: %.2f ms each, p50 %.2f, p99 %.2f, p99.9 %.2f, slowest %.1f ms, %d took longer than a tick, %d skipped; began late p99 %.2f, most %.1f ms; datagrams waited p99 %.2f, most %.1f ms, took %.2f ms per tick; at most %d records waited for a game's frame (%d garbage collections, %.1f ms paused)",
		t.work.count, at.Sub(t.since).Seconds(), ms(t.work.mean()), ms(t.work.percentile(0.5)), ms(t.work.percentile(0.99)), ms(t.work.percentile(0.999)), ms(t.work.longest),
		t.slow, t.missed, ms(t.late.percentile(0.99)), ms(t.late.longest), ms(t.waited.percentile(0.99)), ms(t.waited.longest), ms(t.handling)/float64(max(t.work.count, 1)), t.waiting,
		now.NumGC-t.gc.NumGC, ms(now.PauseTotal-t.gc.PauseTotal))
	fmt.Fprintf(&b, "; sent %.2f Mbit/s", float64(t.sentBytes)*8/1e6/at.Sub(t.since).Seconds())
	if t.slower > 0 || t.paced > 0 {
		fmt.Fprintf(&b, "; %d ticks at a lower send rate, %d rate changes", t.slower, t.paced)
	}
	if t.calls.count > 0 {
		fmt.Fprintf(&b, "; %d calls on the match, p99 %.2f, slowest %.1f ms", t.calls.count, ms(t.calls.percentile(0.99)), ms(t.calls.longest))
	}
	for match, m := range t.matches {
		fmt.Fprintf(&b, "; %s %.2f ms each with its datagrams, p99 %.2f, slowest %.1f", labelOf(match), ms(m.spent.mean()), ms(m.spent.percentile(0.99)), ms(m.spent.longest))
	}
	for match := range t.matches {
		t.writeAgreement(&b, match)
	}
	return b.String()
}

// agreementTeller is a match that counts where its clients and the server can come apart (stats.Agreement).
type agreementTeller interface{ TakeAgreement() stats.Agreement }

// writeAgreement adds the match's counts to the window's line, per player and minute so that windows of any size and
// matches of any number of players compare.
func (t *tickTiming) writeAgreement(b *strings.Builder, match Match) {
	teller, ok := match.(agreementTeller)
	if !ok || t.clients == 0 {
		return
	}
	a := teller.TakeAgreement()
	minutes := tickInterval.Minutes() * float64(t.clients)
	rate := func(count int) float64 { return float64(count) / minutes }
	fmt.Fprintf(b, "; %s over %.1f player-minutes, each minute of a player: %.0f shots, %.0f hits, %.1f too old to rewind, %.0f volleys, %.0f projectile hits, %.1f correction records",
		labelOf(match), minutes, rate(a.Shots), rate(a.Hits), rate(a.OldViews), rate(a.Volleys), rate(a.VolleyHits), rate(a.Corrections))
}
