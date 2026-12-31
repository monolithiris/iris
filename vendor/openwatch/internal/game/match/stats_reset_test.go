// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stats"
)

// Catches: stats earned in the setup stayed on the board and the career after the match began (player report: setup
// damage and kills still counted once the gates opened). The record is emptied at the first control release, its hero
// page too, and what comes after counts again. The time played counts from there as well (PlayedFor, a ranked leave's window, #752).
func TestTheStatsOfTheSetupAreDroppedWhenTheMatchBegins(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	a := newBenchCard(t, game, 0xED, serverOnly(nil))
	p := a.join(1, "Tester", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroReaper)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody || a.m.modePlay.playing {
		t.Fatalf("want a Reaper body in the setup: body %v, playing %v", p.hasBody, a.m.modePlay.playing)
	}
	p.stats.Event(stats.EventFinalBlow, 1)
	p.stats.Event(stats.EventHeroDamage, 150)
	if got := p.stats.Value(guidname.StatFinalBlows); got != 1 {
		t.Fatalf("a setup kill counted %v final blows, want 1", got)
	}
	var setup float64
	for i := 0; i < 120*62 && !a.m.modePlay.playing; i++ {
		setup = a.m.PlayedFor()
		a.skipIdle(p, stageSetup)
		a.step()
	}
	if !a.m.modePlay.playing {
		t.Fatal("the match never plays")
	}
	if got := a.m.PlayedFor(); setup != 0 || got > 1 {
		t.Errorf("the match counts %.1f s played in the setup and %.1f as its doors open, want 0 and 0", setup, got)
	}
	for _, stat := range []uint64{guidname.StatFinalBlows, guidname.StatHeroDamage} {
		if got := p.stats.Value(stat); got != 0 {
			t.Errorf("after the start stat %#x is %v, want 0", stat, got)
		}
		if got := p.stats.OfHero(guidname.HeroReaper).Value(stat); got != 0 {
			t.Errorf("after the start the Reaper page's stat %#x is %v, want 0", stat, got)
		}
	}
	p.stats.Event(stats.EventFinalBlow, 1)
	if got := p.stats.OfHero(guidname.HeroReaper).Value(guidname.StatFinalBlows); got != 1 {
		t.Fatalf("a kill after the start counted %v final blows on the Reaper page, want 1", got)
	}
	from := a.m.PlayedFor()
	for range 125 {
		a.step()
	}
	if got := a.m.PlayedFor() - from; got < 1.9 || got > 2.1 {
		t.Errorf("125 ticks of play count as %.2f s played, want 2", got)
	}
}
