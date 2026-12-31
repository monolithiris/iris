// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/props"
	"openwatch/internal/testutil"
)

type silent struct{}

func (silent) Infof(string, ...any) {}
func (silent) Warnf(string, ...any) {}

// Catches (Eichenwalde's castle gate, PR #395): a hull's bone placed by a parent other than its skeleton chunk's. The client's
// ragdoll-part builder stands each hull body at its bone's entry of the model-space bind pose the skeleton chunk holds
// (docs/MAP-OBJECTS.md, "What the client builds for a model"), so every bone a model's hulls hang on must stand where
// Skeleton.Place puts it from that chunk: the gate's leaves (0x16B8), Ice Wall's base (0x932, bone 107 under 106), Retribution's
// units (0x1775, 0x2279, 0x184A: bone 13 under 80) and the rest of the install's models.
func TestEveryHullBoneStandsAtItsSkeletonsBindPlace(t *testing.T) {
	gamePath := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	graphs := gamedatatest.Graphs(t)
	l, err := NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath, graphs, silent{})
	if err != nil || !l.openInstall() {
		t.Fatalf("the install does not open: %v", err)
	}
	checked, models := 0, 0
	for _, definition := range graphs.ModelDefinitions() {
		model, ok := l.modelOf(definition)
		if !ok {
			continue
		}
		data, err := l.install.Read(model.Key)
		if err != nil {
			continue
		}
		rig, err := props.ModelRig(data, Kept)
		if err != nil || len(rig.Shapes) == 0 {
			continue
		}
		skeleton, err := props.ReadSkeleton(data)
		if err != nil {
			continue
		}
		models++
		frames, seen := rig.NodeFrames(nil), map[uint32]bool{}
		for _, number := range rig.FrameNodes {
			want, ok := skeleton.Place(props.BoneKind<<48|uint64(number), nil)
			if !ok || seen[number] {
				continue
			}
			seen[number] = true
			checked++
			got := frames[number]
			if d := math.Sqrt(float64((got.T[0]-want.T[0])*(got.T[0]-want.T[0]) + (got.T[1]-want.T[1])*(got.T[1]-want.T[1]) +
				(got.T[2]-want.T[2])*(got.T[2]-want.T[2]))); d > 0.01 {
				t.Errorf("%X: the hulls' bone %d stands %.2f m from its skeleton's bind place (%.2f, want %.2f)", definition, number, d,
					got.T, want.T)
			}
		}
	}
	if checked < 1000 {
		t.Fatalf("only %d bones of %d models checked", checked, models)
	}
	t.Logf("%d bones of %d models", checked, models)
}
