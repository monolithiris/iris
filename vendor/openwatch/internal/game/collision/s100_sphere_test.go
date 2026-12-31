// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision_test

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// A made entity's rig carries its model's bounding sphere (props.ModelSphere, the MDLC chunk's +0x20 centre and +0x30 radius
// the client's model resource holds, reads for a TrackTargets candidate): Junkrat's trap 0x103A has one though no
// shape of its model stops a character (s100).
func TestAMadeEntitysRigHasItsModelsBoundingSphere(t *testing.T) {
	t.Parallel()
	gamePath := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath, graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	for _, definition := range []uint64{guidname.EntitySteelTrap, guidname.EntitySigmaBarrier, guidname.EntityBarrierProjector} {
		rig := library.EntityRig(definition)
		if rig.Sphere == nil {
			t.Errorf("definition %#x: no bounding sphere", definition)
			continue
		}
		t.Logf("definition %#x: sphere centre %v radius %v, %d shapes (%d static)", definition, rig.Sphere.Centre, rig.Sphere.Radius,
			len(library.EntityShapes(definition)), len(library.EntityStaticShapes(definition)))
		if rig.Sphere.Radius <= 0 || rig.Sphere.Radius > 20 {
			t.Errorf("definition %#x: radius %v", definition, rig.Sphere.Radius)
		}
	}
}
