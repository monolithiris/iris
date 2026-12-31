// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package models

import (
	"testing"

	"openwatch/internal/game/props"
)

// posedSource holds one model with one hit volume, whatever the layers.
type posedSource struct{ Source }

func (posedSource) Skeleton(uint64) (*props.Skeleton, []props.HitVolume, bool) {
	return &props.Skeleton{}, []props.HitVolume{{Radius: 1}}, true
}

func (posedSource) BakedRig(uint64) *props.BakedRig { return nil }

// Each aim makes a new key, for as long as a fight lasts: the posed answers a Library keeps stay bounded.
func TestPosedAnswersStayBounded(t *testing.T) {
	l := New(posedSource{})
	for frame := range layeredKeep * 3 {
		l.LayeredHitVolumes(1, Layers{Frame: frame})
		if len(l.layered) > layeredKeep {
			t.Fatalf("%d answers kept at frame %d, at most %d", len(l.layered), frame, layeredKeep)
		}
	}
}
