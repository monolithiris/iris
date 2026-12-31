// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a map object a Show or hide (STUStatescriptActionSetGameHideState) left hidden still in the bodies' way. The action sets entity byte +0x24e
// bit 0, the bit the Set Invisible not-solid switch sets, and it stays after the action.
func TestAHiddenObjectIsSwitchedOff(t *testing.T) {
	t.Parallel()
	r := &Runner{Comp: runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 7, World: &runtime.BaseWorld{}})}
	if r.SwitchedOff() {
		t.Fatal("an object with no state and no switch is switched off")
	}
	r.Comp.Hidden = true
	if !r.SwitchedOff() {
		t.Fatal("a hidden object is still solid")
	}
}
