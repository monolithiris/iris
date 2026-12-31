// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// The partner's order gate 0x456 n85 (!STUConfigVarGetAITarget(self, slot 0) || STUConfigVarAITargetNotVisibleTime > 2) asks her controller's fire control
// (component 70): a bot brain with no engaged target (and no AI engine) answers slot 0 with the null entity (known), and
// another entity is unknown.
func TestABotControllersFireControlSlotIsEmptySoTheOrderGateHolds(t *testing.T) {
	t.Parallel()
	br := &botBrain{}
	w := &driver.BodyWorld{AI: driver.AIHooks{FireTarget: br.fireTarget(0x80000710)}}
	if got, known := w.FireTarget(0x80000710, 0); !known || got != 0 {
		t.Fatalf("controller slot 0 = %#x known %v, want empty and known", got, known)
	}
	if _, known := w.FireTarget(0x80000711, 0); known {
		t.Fatal("another entity's fire control answered")
	}
	if _, known := (&driver.BodyWorld{}).FireTarget(0x80000710, 0); known {
		t.Fatal("a world without the hook answered")
	}
}
