// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/query"
)

func TestSightReachesItsTargetMapObjectAtTheHull(t *testing.T) {
	a := &bench{m: &Match{deps: testDeps(t)}}
	mask := a.m.deps.castCategory(a.m.deps.Names.SightFilter())
	hull := boxShape(block{-0.5, 0.5, 0, 2, -1, 1}, mask)
	target := a.stand(1, hull, [3]float64{3, 0, 0}, false)
	a.stand(2, hull, [3]float64{5, 0, 0}, false)
	ray := query.SightRay{From: [3]float64{0, 1, 0}, To: [3]float64{6, 1, 0}, Target: a.m.solids[target].object.Entity()}
	w := searchWorld{a.m}
	if !w.Clear(ray) {
		t.Error("the target hull stopped sight to itself")
	}
	a.stand(3, hull, [3]float64{1, 0, 0}, false)
	if w.Clear(ray) {
		t.Error("a different object's hull before the target did not block sight")
	}
}
