// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches (nl2 golden census, Practice Range): a training bot's controller asks its pawn's facing (STUConfigVarGetEntityFacingVector of
// STUConfigVarGetPrimaryPossessedEntity(self), 0BC1 n14 / 0B92 var 7139; client) and the world answered nothing.
func TestBodyWorldAnswersAnotherEntitysFacing(t *testing.T) {
	t.Parallel()
	yaw := math.Pi / 2
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		if e == 0x20 {
			return EntityFacts{Yaw: &yaw}, true
		}
		return EntityFacts{}, false
	}}
	v, ok := w.Fact(ViewDirection, 0x20, nil, nil)
	f, isVec := v.(expr.Vec3)
	if !ok || !isVec || math.Abs(float64(f.X)-1) > 1e-6 || math.Abs(float64(f.Z)) > 1e-6 || f.Y != 0 {
		t.Fatalf("pawn facing = %v %v, want (1, 0, 0)", v, ok)
	}
	if v, ok := w.Fact(ViewDirection, 0x30, nil, nil); ok {
		t.Fatalf("unknown entity settled: %v", v)
	}
}

// A body's world answers STUConfigVarGetMasterEntity as the client's evaluator does whoever asks (
// ss_eval_game_mode_entity: the first entity with the mode component, the mode entity): the match gives every body's, bot's
// and controller's world the mode entity (Match.modeSettings). It had no unanswered ask in the census (batch 3).
func TestBodyWorldAnswersTheMasterAsTheModeEntity(t *testing.T) {
	t.Parallel()
	const mode = 0x80000001
	w := &BodyWorld{body: 0x10, Settings: mode}
	if got := w.Native(expr.Config{"$": settingsClass}, nil); got != (expr.Entity{ID: mode}) {
		t.Fatalf("the master %#v, want the mode entity %X", got, mode)
	}
}
