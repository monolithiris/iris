// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"
)

// TestAStuckProjectileOfAVolleyWithoutExplosionTellsItsEntity: Hanzo's Sonic Arrow (shift, entity 0x020D) sticks and never
// explodes; its graph 0x00C3 has no way in but message.detonated, which the stick now sends (with the parent it stuck to).
func TestAStuckProjectileOfAVolleyWithoutExplosionTellsItsEntity(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var hanzo uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Hanzo" {
			hanzo = h.GUID
		}
	}
	for _, r := range me5Run(t, hanzo, btnShift, false) {
		if strings.HasPrefix(r, "020D,") {
			if !strings.Contains(r, "begun[00C3]") {
				t.Fatalf("sonic arrow entity: %s", r)
			}
			return
		}
	}
	t.Fatal("no sonic arrow entity made")
}
