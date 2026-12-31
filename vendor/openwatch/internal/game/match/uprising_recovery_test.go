// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/script/expr"
	"testing"
)

func TestUprisingDeathPlaneRecoveryAndTeammateRevive(t *testing.T) {
	a, p := uprisingBench(t, true)
	q := a.join(2, "Rescuer", 0)
	a.spawn(q)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	a.run(5)
	value := p.bodyScript.Comp.EntityVar(10384, false)
	if value == nil {
		t.Fatal("original revive graph did not sample last-safe ground")
	}
	saved, known := value.Value().(expr.Vec3)
	if !known {
		t.Fatalf("safe ground value%v", value.Value())
	}
	unsafe := [3]float64{}
	nearest := math.Inf(1)
	for _, solid := range a.m.baseWorld().Solids() {
		centre := [3]float64{(solid.Min[0] + solid.Max[0]) / 2, (solid.Min[1] + solid.Max[1]) / 2, (solid.Min[2] + solid.Max[2]) / 2}
		if !solid.Inside(centre) {
			continue
		}
		if d := flat(p.feet(), centre) + math.Abs(p.feet()[1]-centre[1]); d < nearest {
			unsafe, nearest = centre, d
		}
	}
	if math.IsInf(nearest, 1) {
		t.Fatal("no authored Uprising out-of-world solid available")
	}
	if a.m.safeGround(unsafe) {
		t.Fatal("authored out-of-world solid was accepted as safe revive ground")
	}
	p.mover.Relocate(unsafe)
	// The fall goes on through the solid (#761): the map's lowest height kills under it.
	for end := a.now + 3; a.now < end && !a.m.combat.IsDead(p); {
		a.run(0.016)
	}
	if !a.m.combat.IsDead(p) {
		t.Fatal("the fall under the map did not incapacitate player")
	}
	a.run(2)
	if !a.m.safeGround(p.feet()) {
		t.Fatalf("original recovery kept casualty unsafe: feet%v saved%v", p.feet(), saved)
	}
	q.mover.Relocate([3]float64{p.feet()[0] + 1.5, p.feet()[1], p.feet()[2]})
	old := p.body
	for end := a.now + 20; a.now < end && p.body == old; {
		a.run(0.016)
	}
	if p.body == old || a.m.combat.IsDead(p) || !a.m.safeGround(p.feet()) {
		t.Fatalf("safe revive failed: body%X dead%v feet%v", p.body, a.m.combat.IsDead(p), p.feet())
	}
	a.run(5)
	if a.m.combat.IsDead(p) || a.m.over() {
		t.Fatal("recovered casualty entered a death/revive loop")
	}
}
