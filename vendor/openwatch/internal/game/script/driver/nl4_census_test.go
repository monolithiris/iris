// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// anglesMade is a Made that holds entity 0xA0040000, turned 90 degrees and pitched -30 degrees.
type anglesMade struct{ driver.Made }

func (anglesMade) YawDegrees(entity uint32) (float64, bool)   { return 90, entity == 0xA0040000 }
func (anglesMade) PitchDegrees(entity uint32) (float64, bool) { return -30, entity == 0xA0040000 }

// Catches (nl4, census items 17): a body's 026A n17 asked the yaw and pitch (STUConfigVarGetEntityYaw / STUConfigVarGetEntityPitch, and
// ) of the made entities in its var 38 and read null: the body world answered neither for a made entity.
func TestABodyWorldAnswersAMadeEntitysYawAndPitch(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	w.Made = anglesMade{}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityYaw, 0xA0040000, nil, nil); !ok || v != float64(90) {
		t.Errorf("yaw of the made entity = %v %v, want 90 known", v, ok)
	}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityPitch, 0xA0040000, nil, nil); !ok || v != float64(-30) {
		t.Errorf("pitch of the made entity = %v %v, want -30 known", v, ok)
	}
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityPitch, 0xA0040001, nil, nil); ok {
		t.Errorf("pitch of an entity nobody holds = %v, want unanswered", v)
	}
}

// Catches (nl4, census item 12): STUConfigVarIsPointInArea in a body's graph (Symmetra's teleporter 1571 n72) read null for a
// list of no entity; the client writes false then.
func TestABodyWorldAnswersInsideOfNoneFalse(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	if v := w.Native(expr.Config{"$": driver.InsideClass}, inst); v != false {
		t.Errorf("inside of no entity = %v, want false", v)
	}
}
