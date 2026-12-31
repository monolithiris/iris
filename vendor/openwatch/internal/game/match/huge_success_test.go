// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
)

// playersTeleported is Symmetra's Players Teleported (Huge Success: 20 in one game), tracked by the teleport graph 0x1647 n2.
const playersTeleported = 0x0860000000000288

// Live (round 18c, Eichenwalde): teleports through Symmetra's pads never moved Players Teleported. 0x1647 n1 teleports the body,
// n12 -> n9 -> n2 TrackStat 0x...288 on STUConfigVarGetPlayerResponsible(#8117), and #8117 (param 0x73 of the PlayScript) is the
// entrance pad 0x26F2, a made entity: its responsible player is its master. Catches: the player of a made entity answered as
// no one (comms World.PlayerOf knew only player entities and bodies), so the stat went nowhere.
func TestSymmetrasTeleporterCountsTheAllyItTakesAsHerPlayerTeleported(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 0}
	a := newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = stageLibrary(t, practice(sizes))
	})
	sym, ally := a.join(1, "Symmetra", 0), a.join(2, "Ally", 0)
	a.spawn(sym)
	a.spawn(ally)
	a.pick(sym, Symmetra)
	a.pick(ally, guidname.HeroReaper)
	a.run(1)
	outOfSpawnRoom(sym)
	here := sym.mover.Position
	ally.mover.Relocate([3]float64{here[0] + 0.5, here[1], here[2]})
	a.run(0.2)
	for range 10 {
		symStep(a, sym, 0, ally, 0, 0)
	}
	placeTeleporter(a, sym, ally)
	entrances, exits := madeOf(a, symEntrance), madeOf(a, symExit)
	if len(entrances) != 1 || len(exits) != 1 {
		t.Fatalf("%d entrances and %d exits, want one of each", len(entrances), len(exits))
	}
	pad, exit := entrances[0].Position, exits[0].Position
	ally.mover.Relocate([3]float64{pad.X, pad.Y, pad.Z})
	for range 60 {
		symStep(a, sym, 0, ally, 0x04, 0) // the ally's interact on the entrance
	}
	if d := symFlat(ally.mover.Position, [3]float64{exit.X, exit.Y, exit.Z}); d > 0.5 {
		t.Fatalf("the ally's interact on the entrance left it %.2f m from the exit", d)
	}
	if got := sym.stats.Value(playersTeleported); got != 1 {
		t.Fatalf("Symmetra's Players Teleported is %v after her teleporter took an ally, want 1", got)
	}
}
