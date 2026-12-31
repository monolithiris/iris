// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"testing"
	"time"
)

// paceRun runs a sendPace tick by tick at the tick interval from tick 1, each tick costing cost(tick), and gives the ticks the
// rate changed at with the rate from them.
func paceRun(p *sendPace, value string, from, to int, cost func(tick int) time.Duration) (changes [][2]int) {
	start := time.Unix(1000, 0)
	for tick := from; tick <= to; tick++ {
		at := start.Add(time.Duration(tick) * tickInterval)
		if every, changed := p.next(value, 1, tick, at); changed {
			changes = append(changes, [2]int{tick, every})
		}
		p.note(cost(tick), at)
	}
	return changes
}

func ticksIn(d time.Duration) int { return int(d / tickInterval) }

// A fixed rate begins on a tick it aligns with, so no gap between two datagrams is longer than the longer rate.
func TestAFixedSendRateBeginsOnATickItAlignsWith(t *testing.T) {
	var p sendPace
	at := time.Unix(1000, 0)
	for _, c := range []struct {
		value       string
		tick, every int
		changed     bool
	}{
		{"", 7, 1, false},
		{"2", 7, 1, false}, // 7 sends at 1, not at 2
		{"2", 8, 2, true},
		{"2", 9, 2, false},
		{"3", 10, 2, false},
		{"3", 12, 3, true},
		{"1", 13, 1, true}, // every tick aligns with 1
		{"x", 14, 1, false},
	} {
		if every, changed := p.next(c.value, 1, c.tick, at); every != c.every || changed != c.changed {
			t.Errorf("%q at tick %d: every %d (changed %v), want %d (%v)", c.value, c.tick, every, changed, c.every, c.changed)
		}
	}
}

// auto sends every second tick once a second's ticks cost over 15 ms on the mean, and every tick again only under 12 ms: in
// between it keeps the rate it has (hysteresis), each rate is kept 3 s at least (also the first), and a change to every second
// tick falls on an even tick.
func TestAutoSendRateHasHysteresisAndHold(t *testing.T) {
	ms := func(n float64) func(int) time.Duration {
		return func(int) time.Duration { return time.Duration(n * float64(time.Millisecond)) }
	}
	t.Run("over budget", func(t *testing.T) {
		var p sendPace
		changes := paceRun(&p, "auto", 1, ticksIn(20*time.Second), ms(16))
		if len(changes) != 1 || changes[0][1] != 2 {
			t.Fatalf("changes %v, want one to 2", changes)
		}
		if tick := changes[0][0]; tick%2 != 0 || tick < ticksIn(paceHold) {
			t.Errorf("went to 2 at tick %d: not even, or within the first %v", tick, paceHold)
		}
	})
	t.Run("in the band", func(t *testing.T) {
		var p sendPace
		if changes := paceRun(&p, "auto", 1, ticksIn(20*time.Second), ms(13)); len(changes) != 0 {
			t.Fatalf("13 ms ticks changed the rate: %v", changes)
		}
		paceRun(&p, "auto", ticksIn(20*time.Second)+1, ticksIn(30*time.Second), ms(16))
		if p.every != 2 {
			t.Fatalf("16 ms ticks left the rate at %d", p.every)
		}
		if changes := paceRun(&p, "auto", ticksIn(30*time.Second)+1, ticksIn(50*time.Second), ms(13)); len(changes) != 0 {
			t.Fatalf("13 ms ticks at every second tick changed the rate: %v", changes)
		}
	})
	t.Run("hold", func(t *testing.T) {
		var p sendPace
		changes := paceRun(&p, "auto", 1, ticksIn(5*time.Second), ms(20))
		if len(changes) != 1 {
			t.Fatalf("changes %v, want one", changes)
		}
		went := changes[0][0]
		back := paceRun(&p, "auto", ticksIn(5*time.Second)+1, ticksIn(15*time.Second), ms(1))
		if len(back) != 1 || back[0][1] != 1 {
			t.Fatalf("changes back %v, want one to 1", back)
		}
		if held := time.Duration(back[0][0]-went) * tickInterval; held < paceHold {
			t.Errorf("every second tick held %v, under %v", held, paceHold)
		}
	})
	t.Run("the switch off", func(t *testing.T) {
		var p sendPace
		paceRun(&p, "auto", 1, ticksIn(10*time.Second), ms(20))
		if changes := paceRun(&p, "", ticksIn(10*time.Second)+1, ticksIn(10*time.Second)+2, ms(20)); len(changes) != 1 || changes[0][1] != 1 {
			t.Fatalf("not set again, the rate changed %v, want to 1 at once", changes)
		}
	})
}
