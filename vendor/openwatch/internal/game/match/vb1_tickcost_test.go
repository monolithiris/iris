// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"testing"
	"time"

	"openwatch/internal/catalog"
)

// Catches: the vs-AI death spiral of 2026-10-30 10:43 (one player, six AI bots on Watchpoint: Gibraltar): a late server tick
// caught up the bots' missed frames in proportion to its lateness (their AI and body scripts ran every missed frame, up to
// 256), so a slow tick made the next one slower. Measured here: the steady cost of a tick with six walking bots, and the cost
// of the tick after a stall of 2 s (125 missed ticks, the live ticks' size): it stays a small multiple of a normal tick.
func TestVsAIBotsLateTickWorkStaysBounded(t *testing.T) {
	deps := testDeps(t)
	game := fillGame(t, deps, 1, []catalog.AITeam{{Team: 1, Level: 1}}, false)
	a := newBench(t, game)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	for j := 0; j < 90*62 && !p.hasBody; j++ {
		a.skipIdle(p, 1)
		a.step()
	}
	for j := 0; j < 124*62 && modeStage(a) != stageRound; j++ {
		a.skipIdle(p, 1, stageSetup)
		a.step()
	}
	a.run(2)
	if n := len(botsOf(a.m, 1)); n < 6 {
		t.Fatalf("%d bots in the AI's team, want 6", n)
	}
	steady := func(n int) (time.Duration, uint64) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		began := time.Now()
		for k := 0; k < n; k++ {
			a.step()
		}
		took := time.Since(began)
		runtime.ReadMemStats(&after)
		return took / time.Duration(n), (after.TotalAlloc - before.TotalAlloc) / uint64(n)
	}
	per, bytes := steady(3 * 62)
	t.Logf("steady: %v and %d KiB allocated per tick with %d bots", per, bytes/1024, len(botsOf(a.m, 1)))
	worst := time.Duration(0)
	for s := 0; s < 5; s++ {
		a.now += 2 // a 2 s stall: the server skips the 125 ticks it missed (nextTickAfter) and runs the next one
		a.tick += 125
		began := time.Now()
		a.step()
		worst = max(worst, time.Since(began))
		steady(31)
	}
	t.Logf("the tick after a 2 s stall: worst %v (%.1f normal ticks)", worst, float64(worst)/float64(per))
	if worst > 12*per+20*time.Millisecond {
		t.Errorf("the tick after a 2 s stall took %v, %.1f normal ticks (%v): its catch-up is not bounded", worst, float64(worst)/float64(per), per)
	}
}
