// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
)

// Catches: a training bot's way search that holds its tick for the whole search again (live 2026-12-16, Practice Range match 7038:
// 44 ms ticks), or that ends in parts with another way than the whole search's; a search under way that loses the tick's turn to
// another bot, or that stays when its bot asks no more. The legs are the Practice Range's: the one that looked at 1006 voxels (25-30 ms
// on the bench, 2026-11-28) and one from the raised deck down to the floor that holds the whole limit, nav.ClearLimit.
func TestATrainingBotsWaySearchRunsAPartATick(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the Practice Range's collision")
	}
	t.Parallel()
	s := s115MapScene(t, guidname.MapPracticeRange, guidname.ModePracticeRange, "", sceneHero{"Alpha", guidname.HeroSoldier76, 0})
	s.a.run(2)
	m := s.a.m
	if len(m.bots) < 2 || !m.raysOnlyAnswer() {
		t.Fatalf("%d training bots, rays only answer %v", len(m.bots), m.raysOnlyAnswer())
	}
	pinned, kept := m.wayView()
	whole := floor{w: m.collisionWorld(), nav: m.navigation(), radius: m.botRadius(), made: m.madeWallRay, madeNear: m.madeNearBox,
		answersOnly: m.raysOnlyAnswer, freeze: m.freezeRays, pinned: pinned, kept: kept, limit: nav.ClearLimit} // as stepBots's
	paced := whole
	paced.spare, paced.part, paced.found = m.spareWay, m.wayPart, m.foundWay
	// and with rays that do more than answer (a made entity's script evaluates: Match.raysOnlyAnswer), as no search was frozen or kept
	wholeFull, pacedFull := whole, paced
	wholeFull.answersOnly, pacedFull.answersOnly = func() bool { return false }, func() bool { return false }
	m.botWays, m.botWay = nil, nil
	tick := m.tick
	next := func() {
		tick++
		m.tick = tick
		m.queueWays(tick)
	}
	a, b := m.bots[0], m.bots[1]
	deck := [3]float64{40.3167, 11, 4.4919}
	for _, leg := range []struct {
		to           [3]float64
		parts        int
		whole, paced floor
	}{
		{[3]float64{50.0853, 11, 11.3341}, 2, whole, paced}, // 1006 voxels to its goal
		{[3]float64{50, -2, 0}, nav.ClearLimit / botWayBudget, whole, paced},
		{[3]float64{50.0853, 11, 11.3341}, 8, wholeFull, pacedFull},
		{[3]float64{50, -2, 0}, nav.ClearLimit / botWayBudgetFull, wholeFull, pacedFull},
	} {
		whole, paced := leg.whole, leg.paced
		at := time.Now()
		want, wantOK := whole.Way(deck, leg.to)
		took := time.Since(at)
		parts := 0
		var most time.Duration
		for spared := false; !spared; parts++ {
			if parts > 2*leg.parts {
				t.Fatalf("to %v: not spared after %d ticks", leg.to, parts)
			}
			next()
			at := time.Now()
			spared = paced.Spare(a, deck, leg.to)
			most = max(most, time.Since(at))
		}
		got, gotOK := paced.Way(deck, leg.to)
		if gotOK != wantOK || !slices.Equal(got, want) {
			t.Fatalf("to %v: in parts %v %v, whole %v %v", leg.to, got, gotOK, want, wantOK)
		}
		if parts != leg.parts || m.botWay != nil || m.frozen != nil {
			t.Fatalf("to %v: spared after %d parts, not %d; search kept %v, rays frozen %v", leg.to, parts, leg.parts, m.botWay != nil, m.frozen != nil)
		}
		t.Logf("to %v (rays only answer %v): %d parts, the longest %v; the whole search %v, a way of %d points", leg.to, whole.answersOnly(), parts, most, took, len(want))
	}

	// a search under way keeps the turn from a bot that waited longer, and its bot then walks first
	far := [3]float64{50, -2, 0}
	near := [2][3]float64{deck, {deck[0] + 2, deck[1], deck[2]}}
	next()
	if paced.Spare(b, near[0], near[1]) != true {
		t.Fatal("the first to ask was not spared")
	}
	paced.Way(near[0], near[1])
	next()
	if paced.Spare(a, deck, far) || paced.Spare(b, near[1], near[0]) {
		t.Fatal("spared at the first part of a long search, or a second search at the same tick")
	}
	for i := 1; i < nav.ClearLimit/botWayBudget; i++ {
		next()
		if paced.Spare(b, near[1], near[0]) {
			t.Fatalf("part %d: the waiting bot took the turn of the search under way", i+1)
		}
		if spared := paced.Spare(a, deck, far); spared != (i == nav.ClearLimit/botWayBudget-1) {
			t.Fatalf("part %d: spared %v", i+1, spared)
		}
	}
	paced.Way(deck, far)
	next()
	if !paced.Spare(b, near[1], near[0]) {
		t.Fatal("the waiting bot was not spared once the search ended")
	}
	paced.Way(near[1], near[0])

	// a search whose bot asks no more keeps the turn one tick more, then goes
	next()
	if paced.Spare(a, deck, far) || m.botWay == nil {
		t.Fatal("no search under way after its first part")
	}
	next()
	if paced.Spare(b, near[0], near[1]) || m.botWay == nil || m.botWay.bot != a {
		t.Fatal("the search lost its turn at the tick after its bot last asked")
	}
	next()
	if !paced.Spare(b, near[0], near[1]) {
		t.Fatal("the dropped search's turn did not go to the waiting bot")
	}
	if m.botWay == nil || m.botWay.bot != b {
		t.Fatal("the dropped search stayed")
	}
	paced.Way(near[0], near[1])

	// a goal that moves while the search runs begins it again once, toward where it moved; then the search goes on to its end whatever
	// the goal does, its way is given for the goal asked for last, and the turn goes on to the bot that waits
	moved := [3]float64{50, -2, 10}
	next()
	if paced.Spare(a, deck, far) {
		t.Fatal("spared at the first part of a long search")
	}
	next()
	if paced.Spare(a, deck, moved) || paced.Spare(b, near[1], near[0]) {
		t.Fatal("spared at the first part of the search begun again, or a second search at the same tick")
	}
	asked := moved
	for i := 1; i < nav.ClearLimit/botWayBudget; i++ {
		next()
		if paced.Spare(b, near[1], near[0]) {
			t.Fatalf("part %d: the waiting bot took the turn of the search under way", i+1)
		}
		asked[2] += 0.01
		if spared := paced.Spare(a, deck, asked); spared != (i == nav.ClearLimit/botWayBudget-1) {
			t.Fatalf("part %d with the goal moving: spared %v", i+1, spared)
		}
	}
	got, gotOK := paced.Way(deck, asked)
	if want, wantOK := whole.Way(deck, moved); gotOK != wantOK || !slices.Equal(got, want) {
		t.Fatalf("a goal moving at each tick: given %v %v, the whole search toward where it first moved %v %v", got, gotOK, want, wantOK)
	}
	next()
	if !paced.Spare(b, near[1], near[0]) {
		t.Fatal("the waiting bot was not spared once the search of the moving goal ended")
	}
}
