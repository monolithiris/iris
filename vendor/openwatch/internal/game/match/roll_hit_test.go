// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
)

// Wrecking Ball rolled into a wall: the ball graph 0x1203's roll state n174 (STUStatescriptStateNewWallBounce) follows m_onBounce at the bounce
// , which begins the impact Wait n94 (state 58), its vibration n163
// (state 82) and n204 (state 101). Live key key-01ca-901 (2026-11-14, Practice Range wall): the client began them at its bounce
// (C 1970 +57 +58 +82 +101) and ended them the next frame, the server never began them.
// Catches: the roll's hit plugs never followed on the server.
func TestTheBallsBounceOffAWallBeginsItsImpact(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Wrecking Ball" {
			guid = h.GUID
		}
	}
	const spawn = 42.1474609375 // the practice room's spawn z, facing +z
	game := practice([2]int{1, 0})
	library := solidLibrary(t, game, wallPlane([3]float64{54.5654296875, 2.83, spawn + 9.85}, 0))
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(6, nil)
	rolled, impact := false, 0
	for i := 0; i < 150; i++ {
		in := input{forward: 127}
		if i < 6 {
			in.buttons = 0x08 // logical button 35, Roll
		}
		drive(0.016, &in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x1203 {
				continue
			}
			for _, st := range inst.States() {
				if !st.Active {
					continue
				}
				switch st.Node.Pos {
				case 174:
					rolled = true
				case 94:
					impact++
				}
			}
		}
	}
	if !rolled {
		t.Fatal("the roll state 0x1203 n174 never came on")
	}
	if impact == 0 {
		t.Fatal("the ball rolled into the wall and 0x1203 n94 (the impact) never began")
	}
}
