// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
)

// veniceIncident is 0x100B n239's TrackStat: a Story mission won adds 1 to 0x...61E on every body of the mission
// (GameParticipantsBodyList), the stat The Venice Incident counts per hero.
const veniceIncident = 0x086000000000061E

// A mode graph's TrackStat reaches the players' stats as a body's and the controller's do (wireStatuses, cee84aa46): the
// mission mode 0x100B tracks 0x61E on its won Story mission (n242 -> n239). Without the mode World's Stat hook the node found no
// StatTracker and The Venice Incident and Redacted (n240, 0x61F) never moved.
// Catches: modescript.World not a nodes.StatTracker, or modeplay's Config.Stat left nil.
func TestARetributionStoryWinTracksTheVeniceStatOnEveryPlayer(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(2, p, q)
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Placeable == 1802 {
			ship = r
		}
	}
	shipFloor(a, ship)
	a.jumpToPhase(archives.PhaseDropship)
	for end := a.now + 60; a.now < end && !(ship.Flown && a.m.mode.Comp.Running(boardingGraph) != nil); {
		a.live(0.5, p, q)
	}
	for end := a.now + 20; a.now < end && unitDist(ship.Position, archives.DropshipOrigin) > 0.1; {
		a.live(0.5, p, q)
	}
	cabin := archives.DropshipOrigin // in the map's box of the point tagged 0x53C, the zone 0x1457 counts
	p.mover.Position, q.mover.Position = cabin, cabin
	for end := a.now + 20; a.now < end && !a.m.over(); {
		a.live(0.25, p, q)
	}
	if !a.m.over() {
		t.Fatal("the mission was not won by boarding")
	}
	a.live(1, p, q)
	for _, o := range []*Player{p, q} {
		if got := o.stats.Value(veniceIncident); got != 1 {
			t.Errorf("%s's 0x61E is %v after a won Story mission; want 1", o.name, got)
		}
	}
}
