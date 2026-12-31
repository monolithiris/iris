// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: the Repair Pack invisible on every client while its heal lands. 0xEDD's counted state n77
// (STUStatescriptStateForEachIndex) aborts itself in its begin and only launches its section-451 child, which flies the pack:
// n73 copies the target #536 and the rate #6368, n17 ChaseVar moves #431 from Brigitte's hard point to the target's, n15
// CosmeticEntity draws 0x22DB at #431. A client never runs n77 (it ends in the tick it begins), so it never makes the child
// itself; the server kept the child out of every frame (runtime.Instance.Unsent) and no client drew the pack. Asserts every
// client holds the child as section 451 with no holder, with n17 and n15 on and #536 naming the teammate, and drops it when
// the pack lands.
func TestBrigittesRepairPackFliesOnEveryClient(t *testing.T) {
	t.Parallel()
	x := s81New(t, "Reinhardt", "Soldier: 76")
	x.placeFrom(x.ally, x.me, [3]float64{0, 0, 10})
	x.idle(0.5)
	for _, p := range x.order {
		if f := uint32(x.a.tick); x.frames[p] < f {
			x.frames[p] = f
		}
	}
	hurtBody(x.a, x.ally, 200)
	g := x.a.m.deps.Graphs.Graph(0xEDD)
	chase, cosmetic := g.Node(17).State, g.Node(15).State
	flying := make([]bool, len(x.views))
	for i := 0; i < 120; i++ {
		yaw, pitch := x.aim(x.ally)
		in := input{yaw: yaw, pitch: pitch}
		if i == 20 {
			in.buttons = btnAbility2
		}
		x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{})})
		x.s73Ack()
		for vi, v := range x.views {
			body := v.Entity(x.me.body).Body
			for id, graph := range body.Instances {
				if graph != 0xEDD {
					continue
				}
				proxy := body.Records[id].IndexProxy
				if proxy == nil {
					continue // Brigitte's own 0xEDD
				}
				if proxy.Section != 451 || proxy.Entity != 0 {
					t.Fatalf("client %d holds 0xEDD %d as %+v, want section 451 with no holder", vi, id, *proxy)
				}
				if body.States[[2]int{id, chase}] && body.States[[2]int{id, cosmetic}] &&
					expr.Same(body.Vars[[2]int{id, 536}], expr.Entity{ID: x.ally.body}) {
					flying[vi] = true
				}
			}
		}
	}
	for vi, v := range x.views {
		if !flying[vi] {
			t.Errorf("client %d never showed the pack flying (0xEDD section 451, n17 and n15 on, #536 the teammate)", vi)
		}
		body := v.Entity(x.me.body).Body
		for id, graph := range body.Instances {
			if graph == 0xEDD && body.Records[id].IndexProxy != nil {
				t.Errorf("client %d still holds the pack's section %d after it landed", vi, id)
			}
		}
	}
}
