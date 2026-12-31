// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"io"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/stats"
	"openwatch/internal/logx"
)

func TestTimeSpreadPercentiles(t *testing.T) {
	var h timeSpread
	if h.percentile(0.99) != 0 || h.mean() != 0 {
		t.Fatal("an empty spread must say 0")
	}
	for i := 1; i <= 1000; i++ {
		h.add(time.Duration(i) * 10 * time.Microsecond) // 0.01 .. 10 ms, evenly
	}
	for _, c := range []struct {
		share float64
		want  time.Duration
	}{{0.5, 5 * time.Millisecond}, {0.99, 10 * time.Millisecond}, {1, 10 * time.Millisecond}} {
		if got := h.percentile(c.share); got < c.want-timeBucket || got > c.want+timeBucket {
			t.Errorf("p%v = %v, want %v within a bucket", c.share, got, c.want)
		}
	}
	if h.longest != 10*time.Millisecond {
		t.Errorf("longest %v", h.longest)
	}
}

// One long tick among many shows in the percentile that covers it and in the longest, also past the last bucket; a negative
// duration (a clock that steps) counts as none.
func TestTimeSpreadKeepsTheWorstTick(t *testing.T) {
	var h timeSpread
	for i := 0; i < 999; i++ {
		h.add(time.Millisecond)
	}
	h.add(2 * time.Second)
	h.add(-time.Second)
	if got := h.percentile(0.5); got > time.Millisecond+timeBucket {
		t.Errorf("p50 %v", got)
	}
	if got := h.percentile(1); got != 2*time.Second {
		t.Errorf("p100 %v, want the longest", got)
	}
	if h.longest != 2*time.Second {
		t.Errorf("longest %v", h.longest)
	}
}

// The figures of a tick allocate nothing outside the end of a window: they run at every tick of every match.
func TestTickTimingAllocatesNothingPerTick(t *testing.T) {
	var timing tickTiming
	var m Match = &labelled{}
	at := time.Unix(1000, 0)
	log := logx.New(io.Discard)
	timing.note(time.Millisecond, at, log)
	timing.spent(m, time.Millisecond)
	if allocs := testing.AllocsPerRun(1000, func() {
		timing.spent(m, time.Millisecond)
		timing.late.add(time.Millisecond)
		timing.waited.add(time.Millisecond)
		timing.note(time.Millisecond, at, log)
	}); allocs != 0 {
		t.Errorf("%v allocations per tick", allocs)
	}
}

// A window with a match says how its ticks went even when none was slow, with the match's own figures.
func TestTheWindowIsLoggedWhileAMatchRuns(t *testing.T) {
	var timing tickTiming
	m := &labelled{}
	at := time.Unix(1000, 0)
	var lines []string
	log := recordLog{&lines}
	for i := 0; i <= 625; i++ {
		timing.spent(m, 3*time.Millisecond)
		timing.note(4*time.Millisecond, at.Add(time.Duration(i)*16*time.Millisecond), log)
	}
	if len(lines) != 1 {
		t.Fatalf("%d lines: %q", len(lines), lines)
	}
	for _, want := range []string{"626 ticks", "p99 4.00", "0 took longer", "m1 3.00 ms each with its datagrams"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("no %q in %q", want, lines[0])
		}
	}
}

// With no match and no slow tick there is nothing to say: an idle server writes no line every ten seconds.
func TestAnIdleWindowIsNotLogged(t *testing.T) {
	var timing tickTiming
	at := time.Unix(1000, 0)
	var lines []string
	log := recordLog{&lines}
	for i := 0; i <= 700; i++ {
		timing.note(time.Millisecond, at.Add(time.Duration(i)*16*time.Millisecond), log)
	}
	if len(lines) != 0 {
		t.Fatalf("lines: %q", lines)
	}
}

type labelled struct{ Match }

func (*labelled) Label() string { return "m1" }

type recordLog struct{ lines *[]string }

func (l recordLog) Infof(format string, args ...any) {
	*l.lines = append(*l.lines, fmt.Sprintf(format, args...))
}
func (l recordLog) Warnf(format string, args ...any) {}

// agreeingMatch is a match that counts where its client and the server can come apart.
type agreeingMatch struct {
	Match
	counts stats.Agreement
}

func (m *agreeingMatch) TakeAgreement() stats.Agreement {
	counts := m.counts
	m.counts = stats.Agreement{}
	return counts
}

func (m *agreeingMatch) Label() string { return "counting" }

func TestTheWindowGivesAgreementPerPlayerMinute(t *testing.T) {
	m := &agreeingMatch{counts: stats.Agreement{Shots: 120, Hits: 60, Corrections: 3}}
	timing := tickTiming{clients: int(2 * time.Minute / tickInterval)} // two player-minutes
	timing.spent(m, time.Millisecond)
	line := timing.line(time.Now(), debug.GCStats{})
	for _, want := range []string{"over 2.0 player-minutes", "60 shots", "30 hits", "1.5 correction records"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q not in %q", want, line)
		}
	}
	if m.counts != (stats.Agreement{}) {
		t.Errorf("the counts were not taken: %+v", m.counts)
	}
}
