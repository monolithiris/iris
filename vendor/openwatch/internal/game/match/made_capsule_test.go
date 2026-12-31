// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// A made entity whose definition holds a STUTargetCapsuleOverrideComponent is the capsule it gives to a search, before its
// character mover's stance and its model's sphere: the
// Detonator 0x187E is 2.1 m by 0.9 m with its base 0.85 m over its place (DATA). Before, a search took it by its mover.
func TestAMadeEntitysCapsuleOverrideIsWhatASearchTakes(t *testing.T) {
	a, _ := stormBench(t, stormStoryNormal, 1, false)
	place := expr.Vec3{X: 480, Y: 0, Z: 480}
	id, made := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000187E, Maker: GameModeEntity, HasTeam: true, Team: 1, Position: place})
	if !made {
		t.Fatal("could not make the Detonator")
	}
	f, ok := (searchWorld{a.m}).Facts(id)
	if !ok {
		t.Fatal("no facts of the Detonator")
	}
	base := f.Position[1] + f.Shape[1]
	if math.Abs(f.Height-2.1) > 1e-6 || math.Abs(f.Radius-0.9) > 1e-6 || math.Abs(base-(f.Position[1]+0.85)) > 1e-6 {
		t.Fatalf("the Detonator's search capsule: height %.3f, radius %.3f, base %.3f over its place; want 2.1, 0.9, 0.85",
			f.Height, f.Radius, base-f.Position[1])
	}
}
