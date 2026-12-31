// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// nl5 census: a body's graphs read the players' bodies as the
// mode's and made entities' worlds do: with m_alwaysGetPrimaryBody each player's hero, else the body each controls.
func TestABodyWorldAnswersThePlayersBodies(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	if v := w.Native(expr.Config{"$": stuname.STUConfigVarGameParticipantsBodyList}, inst); v != nil {
		t.Fatalf("players' bodies without a match = %v, want null", v)
	}
	w.PlayerBodies = func(hero bool) []uint32 {
		if hero {
			return []uint32{7, 9}
		}
		return []uint32{7}
	}
	got, _ := w.Native(expr.Config{"$": stuname.STUConfigVarGameParticipantsBodyList, stuname.M_alwaysGetPrimaryBody: true}, inst).(expr.Array)
	if len(got) != 2 || expr.ToEntity(got[1]) != 9 {
		t.Errorf("players' heroes = %v, want [7 9]", got)
	}
	got, _ = w.Native(expr.Config{"$": stuname.STUConfigVarGameParticipantsBodyList}, inst).(expr.Array)
	if len(got) != 1 || expr.ToEntity(got[0]) != 7 {
		t.Errorf("players' bodies = %v, want [7]", got)
	}
}

// nl5 census: the movement parent always writes an entity: the mover's parent of a body, the
// invalid id for an entity the world does not hold. Asked of itself by 0232 n? (e2e census A0000101), null before.
func TestABodyWorldAnswersAMovementParent(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	if v := w.Native(expr.Config{"$": stuname.STUConfigVarGetSurfaceEntity}, inst); v != (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("movement parent of no entity = %v, want the invalid entity", v)
	}
	w.MoveParent = func(entity uint32) (uint32, bool) { return 0x80000044, entity == 7 }
	if v := w.Native(expr.Config{"$": stuname.STUConfigVarGetSurfaceEntity, "m_entity": expr.Entity{ID: 7}}, inst); v != (expr.Entity{ID: 0x80000044}) {
		t.Errorf("movement parent of the body on a lift = %v, want 80000044", v)
	}
}
