// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

const testSurfaceEntity = 0xA0040002

type surfaceDeck struct{}

func (surfaceDeck) Ray(origin, direction [3]float64, length float64, _ int) (float64, collision.TriInfo, bool) {
	distance := origin[1] - 3
	if direction != ([3]float64{0, -1, 0}) || distance < 0 || distance > length {
		return 0, collision.TriInfo{}, false
	}
	return distance, collision.TriInfo{A: [3]float64{-2, 3, -2}, B: [3]float64{2, 3, -2}, C: [3]float64{0, 3, 2}, Owner: testSurfaceEntity}, true
}

// The made controller's dismount graph (0x144D n4) reads its pawn's surface entity to determine when it has walked off it.
func TestAMadeControllerReadsItsPawnsSurfaceEntity(t *testing.T) {
	t.Parallel()
	const pawn, controller = 0xA0040000, 0xA0040001
	ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	deck := collision.FlatWorld(1, 200).WithOverlay(surfaceDeck{})
	mv := ms.New([3]float64{0, 4, 0}, 0, deck, mover.DefaultData(), collision.Mover)
	mv.SetCarrier(func(entity, _ uint32, _ bool) ([3]float64, props.Quat, bool) {
		return [3]float64{}, props.Quat{0, 0, 0, 1}, entity == testSurfaceEntity
	})
	for frame := 1; frame <= 60 && mv.Parent() == 0; frame++ {
		mv.Step(commands.Command{Frame: uint32(frame), Subframe: commands.NoSubframe}, 0.016, frame)
	}
	if mv.Parent() != testSurfaceEntity {
		t.Fatal("the pawn did not board the deck")
	}
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{pawn: {ID: pawn, mover: mv}}}, entity: &Entity{ID: controller}}
	component := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: controller, World: w})
	inst, err := component.Create(&graph.Graph{}, 0, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ entity, want uint32 }{{pawn, testSurfaceEntity}, {expr.InvalidEntity, expr.InvalidEntity}} {
		cfg := expr.Config{"$": stuname.STUConfigVarGetSurfaceEntity, "m_entity": expr.Entity{ID: tc.entity}}
		if got := inst.Evaluate(cfg, nil); got != (expr.Entity{ID: tc.want}) {
			t.Errorf("surface entity of %08X = %v, want %08X", tc.entity, got, tc.want)
		}
	}
}
