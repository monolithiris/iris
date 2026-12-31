// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// The mode entity's lists are left out of its frames in the Tutorial only (main's rule); King's Row's mode keeps them (gv1).
func TestModeListsAreCutInTheTutorialOnly(t *testing.T) {
	t.Parallel()
	snapWithList := func() *driver.Snapshot {
		return &driver.Snapshot{
			Instances: map[int]driver.InstanceInfo{0: {Graph: 0x13A3}},
			Vars:      driver.TableOf(driver.Table[driver.VarKey, driver.SnapVar]{{Key: driver.VarKey{0, 0x1}, Value: driver.SnapVar{Value: 3.0}}, {Key: driver.VarKey{0, 0x20AC}, Value: driver.SnapVar{Value: expr.Array{1.0, 2.0}}}}),
		}
	}
	other := snapWithList()
	modeAdjustFor(0x0230000000000002, other)
	if _, ok := other.Vars.Get(driver.VarKey{0, 0x20AC}); !ok {
		t.Fatalf("a mode other than the Tutorial lost its list variable")
	}
	tut := snapWithList()
	modeAdjustFor(guidname.ModeTutorial, tut)
	if _, ok := tut.Vars.Get(driver.VarKey{0, 0x20AC}); ok {
		t.Fatalf("the Tutorial kept its mode list variable")
	}
	if _, ok := tut.Vars.Get(driver.VarKey{0, 0x1}); !ok {
		t.Fatalf("the Tutorial lost a number variable")
	}
}
