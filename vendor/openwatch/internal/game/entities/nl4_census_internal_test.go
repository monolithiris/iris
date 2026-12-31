// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// tagHost knows entity 0x8000002A by tag 0x0D600000000002FC.
type tagHost struct{ Host }

func (tagHost) FirstTagged(anyOf, _, _ []uint64) (uint32, bool) {
	if len(anyOf) == 1 && anyOf[0] == guidname.TagGoalTeam0 {
		return 0x8000002A, true
	}
	return 0, true
}

// Catches (nl4, census item 16): STUConfigVarFindEntity in a made entity's graph (15DE's 0C43 n99, the entity of tags 0x2FC/0x2FD)
// read null: the made entity's world was no tag finder, while the client asks the world's tag index.
func TestAMadeEntityFindsTheEntityOfATag(t *testing.T) {
	t.Parallel()
	w := censusWorld()
	w.set.cfg.Host = tagHost{}
	if e, ok := w.FirstTagged([]uint64{guidname.TagGoalTeam0}, nil, nil); !ok || e != 0x8000002A {
		t.Errorf("entity of the tag = %#x %v, want 0x8000002A known", e, ok)
	}
	if _, ok := censusWorld().FirstTagged(nil, nil, nil); ok {
		t.Error("a host without tags looks entities up by tag")
	}
}

// Catches (nl4, census item 17): a made entity's yaw/pitch for a body's graph (026A n17): Set.YawDegrees/PitchDegrees.
func TestASetGivesItsEntitysAngles(t *testing.T) {
	t.Parallel()
	w := censusWorld()
	w.entity.Yaw = 3.14159265358979 / 2
	if d, ok := w.set.YawDegrees(7); !ok || d != 90 {
		t.Errorf("yaw = %v %v, want 90", d, ok)
	}
	if d, ok := w.set.PitchDegrees(7); !ok || d != 0 {
		t.Errorf("pitch = %v %v, want 0", d, ok)
	}
	if _, ok := w.set.YawDegrees(8); ok {
		t.Error("an entity the set does not hold has a yaw")
	}
}
