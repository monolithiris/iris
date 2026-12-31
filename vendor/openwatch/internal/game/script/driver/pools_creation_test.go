// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A body reads its own pools before any HealthPool state of its graphs began (graph 0033 n66 at creation: shields now <
// shields max, STUConfigVarGetEntityHealth < STUConfigVarGetEntityMaxHealth with pool 2 and GetOwner). The stock per-list helper gives 0 for an entity
// it finds with no component 51, and a component with no part adds up to 0 (slot +0x70), so both
// answer 0 and the comparison is false. Before, the server answered nothing (34 warnings each, bodies and training bots).
//
// Catches: the pool evaluators stay unknown for a body that holds no pool yet.
// Oracle:.
func TestOwnPoolsBeforeAnyHealthPoolAreZero(t *testing.T) {
	f := loadFixture(t)
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroReaper, guidname.HeroTracer} {
		b := f.body(t, hero, entityID, start)
		b.World.HasPools, b.World.Pools = false, driver.Pools{}
		inst := b.Comp.Instances()[0]
		for _, class := range []string{stuname.STUConfigVarGetEntityHealth, stuname.STUConfigVarGetEntityMaxHealth} {
			cfg := expr.Config{"$": class, "m_entity": expr.Config{"$": stuname.STUConfigVarGetOwner},
				stuname.M_healthType: expr.Config{"$": stuname.STUConfigVarHealthType, stuname.M_healthType: 2}}
			if got := b.World.Native(cfg, inst); got != expr.F32(0) && got != 0.0 {
				t.Errorf("hero %X %s: %v (%T), want 0", hero, class, got, got)
			}
		}
	}
}

// A health pool's state (StatescriptStateHealthPool, graph 0033 n0) lists its own pool amount 0x208 among its
// m_remoteSyncVars_Prereqs. A prerequisite the state's own node writes (m_out*) is held back while it reads as none, as
// before the waiting states' prerequisites were filled with 0: only the ones fillPrereqs fills (a Pet's entity, a switch)
// may go with 0. So a pool emptied to 0 stops going out at the next fresh capture, as on main (PR #442 review).
//
// Catches: a pool whose amount went back to 0 sent with 0.
func TestAHealthPoolEmptiedToZeroIsHeldBackAgain(t *testing.T) {
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	for i := 1; i <= 5; i++ {
		b.Run(driver.Command{Frame: start + i})
	}
	var inst *runtime.Instance
	var pool *runtime.State
	for _, in := range b.Comp.Instances() {
		for _, s := range in.States() {
			if in.Graph.Index == 0x33 && s.Index == 0 && s.Node.Class == "STUStatescriptStateHealthPool" && s.Active {
				inst, pool = in, s
			}
		}
	}
	if pool == nil {
		t.Fatal("no active graph 0033 n0 health pool state")
	}
	amount := inst.FindVar(0, 0x208, true)
	sent := func() bool {
		_, ok := b.FreshCapture().States.Get(driver.StateKey{inst.ID, pool.Index})
		return ok
	}
	amount.SetBase(200)
	if !sent() {
		t.Fatal("pool amount 200: the health pool state is not sent")
	}
	amount.SetBase(0)
	if sent() {
		t.Fatal("pool amount back to 0: the health pool state is still sent")
	}
}
