// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// Catches: the idle fidget graph 0x2C5 (every hero) turning its fidget branch on or off on another tick than the client.
// n57 (BooleanSwitch, a true subgraph of n50 whose condition is !IsMoving, entity var 0x656) holds n49 (Wait random(6,12)),
// n59 and n71; IsMoving is TrackMovement's bit 4 (0x1C7 n7, STUStatescriptStateTrackMovement, update: speed^2 > 1.1920929e-06 of the
// command's own step, match.bodyCommand: live 2026-11-13). The matrix's baseline ss_rollback rows at each walk start and stop list exactly these states
// (k1 s17/s24/s30/s22, k0 n51/n62/n44/n49) but the client's re-run equals its prediction in every record: the only
// difference the DLL sees is the holder's byte +0xE8, so no state differs (OPEN ae1).
// This pins the server side: n57 goes off on the tick the forward throttle starts (TrackMovement sees the walk's first
// step) and on again on the tick after the body's speed falls under the threshold, both the tick
// IsMoving changes.
func TestTheIdleFidgetBranchFollowsIsMovingOnItsTick(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	for _, hero := range []string{"Tracer", "Soldier: 76", "Reinhardt"} {
		var guid uint64
		for _, h := range deps.Spawnable.All() {
			if h.Name == hero {
				guid = h.GUID
			}
		}
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, guid)
		drive := ackedDrive(s, p)
		drive(3, nil)
		branch := func() (on, found bool) {
			for _, inst := range p.bodyScript.Comp.Instances() {
				if inst.Graph.Index != 0x2C5 {
					continue
				}
				for _, st := range inst.States() {
					if st.Node.Pos == 57 {
						return st.Active, true
					}
				}
			}
			return false, false
		}
		var flips []int
		var moves []int
		wasOn, found := branch()
		if !found || !wasOn {
			t.Fatalf("%s: 0x2C5 n57 found %v on %v before the walk", hero, found, wasOn)
		}
		wasMoving := false
		for i := 0; i < 300; i++ {
			in := input{pitch: -4000}
			if i >= 60 && i < 180 {
				in.forward = 127
			}
			drive(0.016, &in)
			moving := expr.Truthy(p.bodyScript.Comp.EntityVar(0x656, true).Value())
			if moving != wasMoving {
				moves = append(moves, i)
				wasMoving = moving
			}
			if on, _ := branch(); on != wasOn {
				flips = append(flips, i)
				wasOn = on
			}
		}
		t.Logf("%s: IsMoving changed at %v, n57 at %v", hero, moves, flips)
		if len(flips) != 2 || len(moves) != 2 || flips[0] != 60 || flips[0] != moves[0] || flips[1] != moves[1] || flips[1] < 180 {
			t.Errorf("%s: n57 flipped at %v, IsMoving at %v; want off at tick 60 (the walk's first step) and on again when IsMoving clears", hero, flips, moves)
		}
	}
}
