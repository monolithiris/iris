// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// sh2/br1 (user report 2026-10-31: Brigitte's Barrier Shield breaks on the server, the client still shows it up). Brigitte
// holds her barrier (pet 0x...2284, graph 0x0EE4, HealthPool #587 = 250, held by StateUnkillable n39 with m_immuneToKillVolumes alone)
// 5 m in front of a Soldier: 76 who fires at it. The graphs read the break as health 1 (0x0EE4 n0 STUConfigVarGetEntityCombinedHealth() == 1.0;
// 0x0EE3 n52 #586 = that health, n49 #586 == 1.0 -> n47 #61 = #472): its health must stop at 1 (combat.spentFloor), the
// pet must stay (not die and go: the client's graphs then never see 1), Brigitte's instance #586 must read 1, her
// instance cooldown #61 must begin and her entity #586 (the meter) must follow the barrier's share. Catches the floor at 0 (combat.unkillableFloor) and a death of the held pet (match.stepMade).
func TestBrigittesBarrierBreaksUnderSoldierFire(t *testing.T) {
	t.Parallel()
	const (
		brigitte uint64 = guidname.HeroBrigitte
		soldier  uint64 = guidname.HeroSoldier76
	)
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Soldier", soldier, 0}, sceneHero{"Brigitte", brigitte, 1})
	so, b := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(b, so, [3]float64{0, 0, 5})
	shield := input{buttons: btnSecondary, held: true, yaw: hk20Yaw(b, so)}
	s.drive(0.6, actor{so, steady(input{yaw: hk20Yaw(so, b)})}, actor{b, steady(shield)})
	if len(bodiesMade(s.a.m)) == 0 {
		t.Fatal("Brigitte's barrier was not made")
	}
	barrier := bodiesMade(s.a.m)[0]
	most := barrier.Pools
	t.Logf("barrier %s pools %v of %v", barrier.Name(), barrier.PoolsNow(), most)
	died, lowest, broken, cooled := false, barrier.PoolsNow(), false, 0.0
	comp := b.Script().Comp
	// #586 (n52 out_Var, m_global = 0) and #61 (n47 out_Var) are variables of Brigitte's 0x0EE3 instance, not of her
	// entity: the entity's #586 is the meter (n179, m_global = 1, remote-synced 0x24A) that the HUD reads
	var meter float64
	instanceVar := func(id int) *runtime.Var {
		for _, in := range comp.Instances() {
			if in.Graph.Index == 0x0EE3 {
				return in.FindVar(expr.InstanceScope, id, false)
			}
		}
		return nil
	}
	s.a.onTick = func() {
		died = died || barrier.Died()
		if p := barrier.PoolsNow(); p[0]+p[1]+p[2] < lowest[0]+lowest[1]+lowest[2] {
			lowest = p
		}
		if v := instanceVar(586); v != nil && v.Value() != nil && expr.Float(v.Value()) == 1 {
			broken = true
		}
		if v := comp.EntityVar(586, false); !broken && v != nil && v.Value() != nil {
			meter = max(meter, expr.Float(v.Value()))
		}
		if v := instanceVar(61); broken && v != nil && v.Value() != nil {
			cooled = max(cooled, expr.Float(v.Value()))
		}
	}
	s.drive(8, actor{so, steady(input{buttons: btnPrimary, held: true, yaw: hk20Yaw(so, b)})}, actor{b, steady(shield)})
	t.Logf("lowest pools %v, died %v, gone %v, #586 read 1 %v, cooldown #61 %.2f, Brigitte health %.1f", lowest, died,
		barrier.Gone(), broken, cooled, healthOf(s, b))
	if total := lowest[0] + lowest[1] + lowest[2]; total != 1 {
		t.Fatalf("8 s of fire left the barrier at %v of %v: want it held at 1 (the graphs' break)", lowest, most)
	}
	if died {
		t.Fatal("the held barrier died: its graphs (and the client's) never read the break at 1")
	}
	// br2: the server answers STUConfigVarGetEntityCombinedHealth(#13214) from the made barrier's pools (driver.poolNative -> madePools, polled
	// every update), so the instance's #586 follows its health and reads 1 at the break; n49 then sets #61 = #472 (5 s).
	if !broken {
		t.Fatal("Brigitte's instance #586 (n52 " + stuname.STUConfigVarGetEntityCombinedHealth + " of the barrier) never read 1 at the break")
	}
	if cooled < 4 {
		t.Fatalf("Brigitte's cooldown #61 reached %.2f after the break: want #472 (5 s) set by n47", cooled)
	}
	if meter <= 0 || meter > 1 {
		t.Fatalf("Brigitte's meter (entity #586, n179 #586 / #587) read %.3f before the break: want the barrier's share", meter)
	}
}
