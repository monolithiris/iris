// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

type rayWorld struct {
	BaseWorld
	got []RayQuery
	res RayResult
}

func (w *rayWorld) CastRay(q RayQuery) RayResult {
	w.got = append(w.got, q)
	return w.res
}

// Catches: STUConfigVarGetDistanceViaRayCast's cast (expr.RayDistanceClass) measuring anything but the start to the hit point, or to the end
// when nothing is hit; taking the caster's or no ignore list instead of the instigator; or answering in a world that cast
// nothing; or rewinding the bodies it meets.
func TestARayDistanceRunsToTheHitOrTheEnd(t *testing.T) {
	t.Parallel()
	filter := data.Object{"$": "STUConfigVarFilter", "m_rayCastType": data.Object{"m_rayCastType": "0x09700000000000A1"}}
	from, to := expr.Vec3{X: 1, Y: 2, Z: 3}, expr.Vec3{X: 1, Y: 6, Z: 3}
	w := &rayWorld{res: RayResult{Ran: true, Hit: true, Point: expr.Vec3{X: 1, Y: 3.5, Z: 3}}}
	inst := &Instance{Comp: &Component{World: w, Entity: 9}}
	ctx := inst.Context(nil)
	if d, ok := ctx.RayDistance(from, to, 7, filter); !ok || d != 1.5 {
		t.Fatalf("hit: %v %v, want 1.5 true", d, ok)
	}
	want := RayQuery{Caster: 9, Origin: from, End: to, Ignore: []uint32{7}, Filter: filter, Asset: 0x0970_0000_0000_00A1, Present: true}
	if !reflect.DeepEqual(w.got[0], want) {
		t.Fatalf("query %+v, want %+v", w.got[0], want)
	}
	w.res = RayResult{Ran: true}
	if d, ok := ctx.RayDistance(from, to, 0, nil); !ok || d != 4 || w.got[1].Ignore != nil {
		t.Fatalf("no hit: %v %v ignore %v, want 4 true none", d, ok, w.got[1].Ignore)
	}
	w.res = RayResult{}
	if _, ok := ctx.RayDistance(from, to, 0, nil); ok {
		t.Fatal("a world that ran no cast answered")
	}
	if _, ok := (&Instance{Comp: &Component{World: &BaseWorld{}}}).Context(nil).RayDistance(from, to, 0, nil); ok {
		t.Fatal("a world that casts no rays answered")
	}
}
