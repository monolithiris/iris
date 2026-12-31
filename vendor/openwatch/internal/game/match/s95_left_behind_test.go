// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches (s95, PvE list: "players can get stuck before the final phase in the 'spawn room' if someone triggers the end battle
// scene and others are still behind as the doors close"): the hold phase (0x105C n942, 0x9E5) applies 0xA79 to #14387, the zone
// 0x14D4 (placeable 1406, tag 0x55D) for as long as it lasts (n986), and the zone's n5 -> n14 tracks every player outside its
// volume and n24 moves them (#375, a list) to it every second. A player left behind when another ends the rendezvous must be
// put in the zone (he stayed where he was: TeleportTo moved only a list's first entity, and a map object's graph moved no
// player), and one already in the zone's volume must stay where he stands.
func TestS95HoldPullsPlayersLeftBehindIntoTheZone(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	r := a.join(3, "C", 0)
	a.spawn(r)
	a.runToPlay()
	a.live(2, p, q, r)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	phase := func() int { return expr.Int(obj.FindVar(expr.InstanceScope, archives.PhaseVar, false).Value()) }
	p.mover.Position = [3]float64{-91, 3.15, -100.5} // by the breach prompt
	a.live(2, p, q, r)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p, q, r)
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(3, p, q, r)
	if phase() != archives.PhaseRendezvous {
		t.Fatalf("phase %d, not the rendezvous", phase())
	}
	behind := [3]float64{150, -1.2, -20.6} // the rotunda's side, west of the zone's area (x from 163.6)
	inside := [3]float64{168, -1.2, -24}   // in the zone's area, away from its place
	q.mover.Position, r.mover.Position = behind, inside
	a.live(1, p, q, r)
	p.mover.Position = archives.Rendezvous
	// with a player outside the zone's area 0x14DA ends the phase #14388 (120 s) after the first came in (n12 -> n1)
	for i := 0; i < 1300 && phase() < archives.PhaseHold; i++ {
		a.live(0.1, p, q, r)
	}
	if phase() < archives.PhaseHold {
		t.Fatalf("phase %d: the rendezvous did not end", phase())
	}
	a.live(1.5, p, q, r)
	if d := across(q.mover.Position, archives.Rendezvous); d > 1 {
		t.Fatalf("the player left behind is at %v, %.1f m from the zone, in phase %d", q.mover.Position, d, phase())
	}
	if r.mover.Position != inside {
		t.Fatalf("the player in the zone's area was moved, to %v", r.mover.Position)
	}
}
