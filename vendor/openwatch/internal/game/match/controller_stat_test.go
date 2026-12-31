// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The controller graph 0x215 counts multikills (n17 v2023++, n33 v2023 >= 3) and tracks them with TrackStat on its owner, the
// player's own entity (n31/n30: 0x...345, 0x...346, 0x...348). Its script must take that TrackStat onto the player's stats, as a
// body's script does (wireStatuses); without the hook the stat went nowhere and no multikill was ever filed.
// Catches: the controller's World.Stat left nil.
func TestTheControllersTrackedStatReachesItsPlayer(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row hybrid in the map list")
	}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.spawn(p)
	for i := 0; i < 62*2 && p.controller == nil; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("no controller from the graph")
	}
	if p.controller.World.Stat == nil {
		t.Fatal("the controller's script has no TrackStat hook")
	}
	const multikills = 0x0860000000000345 // Multikills, 0x215 n31's TrackStat
	if !p.controller.World.TrackStat(p.entity, multikills, 1) {
		t.Fatal("the controller's TrackStat on its own entity found no player")
	}
	if got := p.stats.Value(multikills); got != 1 {
		t.Fatalf("multikills %v after the controller tracked one; want 1", got)
	}
}

// The controller graph 0x215 runs its team-kill check on the player's entity: on 0x722 (n60 -> n61 -> n44) the server-only
// n46 StateFilterArray takes STUConfigVarGameParticipantsBodyList less the controller's own (relative 1), n45 wants 3 or more,
// n40 keeps the living (reject 0x10), n41 none left -> n43 Wait 2 -> n51 broadcast 0x646, whose listener n49 -> n50 sends the
// team-kill messages (n88 0xFCE, n47 0x633). The controller's world must list the bodies as a body's does (
// answers the class in every script); unanswered, the live night of 2026-11-28 logged 176 null reads of 0215 on the player
// entities A0000100..A0000B00 and the check never got past n46.
// Catches: the controller's World.PlayerBodies left nil.
func TestTheControllerListsThePlayersBodies(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row hybrid in the map list")
	}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.spawn(p)
	for i := 0; i < 62*2 && p.controller == nil; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("no controller from the graph")
	}
	a.pickBody(p, guidname.HeroTracer)
	got, _ := p.controller.World.Native(expr.Config{"$": stuname.STUConfigVarGameParticipantsBodyList}, nil).(expr.Array)
	if !slices.Contains(got, expr.Value(expr.Entity{ID: p.body})) {
		t.Fatalf("the controller's STUConfigVarGameParticipantsBodyList is %v; want it to hold the body %08X", got, p.body)
	}
}
