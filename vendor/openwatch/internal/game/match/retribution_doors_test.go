// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: an arrival door kept whole by a rule of the server's (damageProp refused any prop of a 0xF65 object) and broken by
// another (kickDoors, deleted) instead of by the data. DATA: every arrival prop of Retribution (0x23ED, 0x23D7, 0x22EF) is a breakable zone
// of health 1 and damage level 10; 0xF65's kick n30 is a PhysicsExplosion of magnitude 100, radius 3, m_damageClass 10 at its
// owner. No weapon's impact or explosion carries a level above 3 (STUStatescriptWeaponProjectileImpact: 3 x60, 2 x38, -1 x1;
// .Explosion: 3 x24, 2 x2), and a weapon's hit takes a zone only at its own level or above (CODE: hands the direct form
// the queued impact's +0x3C, the impact record's m_damageClass). So a shot or a weapon's blast leaves the door
// whole, and the door's own kick, sent the arrival message 0x7C8 as the spawn service sends it, breaks the prop and its 0xF65 solid.
func TestARetributionArrivalDoorBreaksByItsOwnKickAndByNoShot(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	m := a.m
	// main's rule of a blast's damage at any level (BreakScriptedAround) is for a prop whose graph waits for its death: the
	// target block's 0xB5C holds a filter on its owner, the arrival door's 0xF65 none
	if !watchesOwnerDeath(m.deps.Graphs.Graph(0xB5C)) || watchesOwnerDeath(m.deps.Graphs.Graph(0xF65)) {
		t.Fatalf("owner filters: 0xB5C %v, 0xF65 %v; want true, false",
			watchesOwnerDeath(m.deps.Graphs.Graph(0xB5C)), watchesOwnerDeath(m.deps.Graphs.Graph(0xF65)))
	}
	var door *solid
	for i := range m.solids {
		s := &m.solids[i]
		if s.runner == nil || s.object.Definition != 0x04000000000023ED || m.props.Zones[s.object.Placeable] == nil {
			continue
		}
		if expr.Truthy(s.runner.Var(9887)) { // n31: the door is kicked, not swung
			door = s
			break
		}
	}
	if door == nil {
		t.Fatal("no arrival door of 0x23ED with a zone is kicked (#9887)")
	}
	placeable := door.object.Placeable
	prop := func() *solid {
		for i := range m.solids {
			if s := &m.solids[i]; s.prop && s.object.Placeable == placeable {
				return s
			}
		}
		t.Fatalf("door %d has no prop solid", placeable)
		return nil
	}
	centre := combat.Vec{(door.low[0] + door.high[0]) / 2, (door.low[1] + door.high[1]) / 2, (door.low[2] + door.high[2]) / 2}
	from := combat.Vec{centre[0] + 2, centre[1], centre[2]}
	arena{m}.BreakAlongAt(from, combat.Vec{-1, 0, 0}, 4, 3, func(float64) float64 { return 1000 })
	arena{m}.BreakAroundAt(centre, 3, 3, func(float64) float64 { return 1000 })
	arena{m}.BreakScriptedAround(centre, 3, func(float64) float64 { return 1000 }) // a rocket's damage: 0xF65 never asks its death
	if prop().broken || door.broken {
		t.Fatalf("door %d broke under a weapon's hit of level 3 (its zone is level 10)", placeable)
	}
	m.playDoorProp(door.object.Entity(), 0, false, 0)
	for range 40 {
		a.run(0.1)
		if prop().broken {
			break
		}
	}
	if s := door.runner.Comp.Running(0xF65); s == nil || s.State(13) == nil {
		t.Fatalf("door %d: 0xF65 has no kick state", placeable)
	}
	if !prop().broken || !door.broken {
		t.Fatalf("door %d told 0x7C8: prop broken %v, its 0xF65 solid broken %v; want both by the kick's blast",
			placeable, prop().broken, door.broken)
	}
}
