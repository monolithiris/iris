// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// settingsHost is a host that names the mode entity (SettingsHost).
type settingsHost struct {
	Host
	mode uint32
}

func (h settingsHost) ModeSettings() uint32 { return h.mode }

// A made entity's world answers STUConfigVarGetMasterEntity and STUConfigVarGetEntityFacingVector as the client's evaluators do: the
// master is the first entity with the mode component; the facing of a
// made entity its transform's forward axis, +Z turned by its yaw. Both had no
// unanswered ask in the census (batch 3).
func TestAMadeEntitysWorldAnswersTheMasterAndTheFacingAsTheClient(t *testing.T) {
	t.Parallel()
	const mode = 0x80000001
	e := &Entity{ID: 7, Yaw: math.Pi / 2}
	w := &entityWorld{set: &Set{cfg: Config{Names: scripttest.Names(), Host: settingsHost{mode: mode}}, list: []*Entity{e},
		byID: map[uint32]*Entity{7: e}}, entity: e}
	if got := w.Native(expr.Config{"$": stuname.STUConfigVarGetMasterEntity}, nil); got != (expr.Entity{ID: mode}) {
		t.Errorf("the master %#v, want the mode entity %X", got, mode)
	}
	v, known := w.Fact(stuname.STUConfigVarGetEntityFacingVector, 7, nil, nil)
	if f, ok := v.(expr.Vec3); !known || !ok || math.Abs(f.X-1) > 1e-6 || math.Abs(f.Y) > 1e-6 || math.Abs(f.Z) > 1e-6 {
		t.Errorf("the facing of a made entity turned a quarter %#v (known %v), want (1, 0, 0)", v, known)
	}
}
