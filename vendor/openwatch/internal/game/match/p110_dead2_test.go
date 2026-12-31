// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// A barrier whose StateUnkillable spends it to 1 (m_immuneToKillVolumes alone: Sigma's 0x1A2A n38 on 0x2D25, Brigitte's 0x0EE4 n39 on
// 0x2284) is broken by Sombra's EMP, not killed: the pet lives as long as its owner's ability (0x1B55 n7 -> n27 -> n64 -> n6,
// 0x0EE3 n45 -> n161 -> n8, no graph makes it again), and the owners' break paths read the spent 1 exactly: Brigitte's
// cooldown 0x0EE3 n49 (#586 == 1.0) -> n47 #61 = #472 and her barrier's break 0x0EE4 n0 (health == 1.0) -> n47; Sigma's 0x1B55
// n29 (#586 <= 1.0) -> n30 #59 = 1 -> n100 #61 = #472 (while deployed). After the cooldown the same barrier regrows (0x1A2A n46 -> n45 -> n50,
// 0x0EE3 n160 -> n159). Catches: the lethal EMP package (m_evenIfInvincible) killing them through the spent floor: the pet went with
// its entity (petState), the owner kept no barrier for the rest of the life, Brigitte got no cooldown.
func TestSombrasEMPBreaksASpentBarrierWhichLivesAndRegrows(t *testing.T) {
	for _, c := range []struct {
		hero  string
		def   uint64
		graph int
		in    input
		// cooldown: the break starts the owner's cooldown. Sigma's does not here: the hack (0x0B32 n9 -> n6 0x0B1F) has her
		// graph stow the barrier (#59 = 1) a frame before the damage reaches it (#586 still 700), so n28 (#59 == 2 or 3) and
		// its n29 are off when #586 reaches 1; the stowed barrier regrows from 1 (0x1A2A n46).
		cooldown bool
	}{
		{"Sigma", 0x2D25, 0x1B55, input{buttons: btnSecondary}, false},
		{"Brigitte", 0x2284, 0x0EE3, input{buttons: btnSecondary, held: true}, true},
	} {
		c := c
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Sombra", empHero(t, "Sombra"), 0}, sceneHero{"Target", empHero(t, c.hero), 1})
			so, tg := s.order[0], s.order[1]
			s.placeFrom(so, so, [3]float64{0, 0, 30})
			s.placeFrom(tg, so, [3]float64{0, 0, 8})
			so.bodyScript.SetUltCharge(so.bodyScript.UltCost())
			face := c.in
			face.yaw = 32768
			hold := face
			if !face.held {
				hold.buttons = 0
			}
			s.drive(0.3, actor{so, steady(input{})}, actor{tg, steady(input{yaw: 32768})})
			s.drive(1.0, actor{so, steady(input{})}, actor{tg, steady(face)})
			barrier := func() (uint32, bool, float64) {
				for _, e := range s.madeAll() {
					if e.Definition&0xFFFF == c.def && !e.Gone() {
						h := -1.0
						if v := s.a.m.combat.Vitals(e.ID); v != nil {
							h = v.Now[0] + v.Now[1] + v.Now[2]
						}
						return e.ID, e.Died(), h
					}
				}
				return 0, false, 0
			}
			id, _, was := barrier()
			if id == 0 {
				t.Fatalf("no barrier %04X before the EMP", c.def)
			}
			s.drive(0.3, actor{so, steady(input{buttons: zBtnUltimate})}, actor{tg, steady(hold)})
			s.drive(1.0, actor{so, steady(input{})}, actor{tg, steady(hold)})
			after, died, h := barrier()
			t.Logf("%s barrier %08X health %v -> %08X died %v health %v", c.hero, id, was, after, died, h)
			if after != id || died || h != 1 {
				t.Errorf("%s: barrier %08X after the EMP is %08X died %v health %v, want the same barrier alive at the spent 1", c.hero, id, after, died, h)
			}
			cooldown := 0.0
			snap := tg.bodyScript.Snapshot()
			for inst, info := range snap.Instances {
				if info.Graph == c.graph {
					if v, ok := snap.Vars.Get(driver.VarKey{inst, 61}); ok {
						cooldown = expr.Float(v.Value)
					}
				}
			}
			if c.cooldown && cooldown <= 0 {
				t.Errorf("%s: the barrier's cooldown #61 is %v after the EMP, want it running (#61 = #472)", c.hero, cooldown)
			}
			s.drive(9, actor{so, steady(input{})}, actor{tg, steady(input{yaw: 32768})})
			later, died, h := barrier()
			t.Logf("%s 9 s later: barrier %08X died %v health %v", c.hero, later, died, h)
			if later != id || died || h <= 1 {
				t.Errorf("%s: 9 s after the EMP the barrier is %08X died %v health %v, want %08X regrown above 1", c.hero, later, died, h, id)
			}
		})
	}
}
