// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/scripttest"
)

// Catches: a terminal captured from anywhere in its 25 m search radius. 0xD48 names each terminal's capture area by tag (0x3E0, 0x3E1,
// 0x3E2) and 0xD56's search only tests the area when the tag finds one; these areas are client placeables the map loader dropped.
func TestUprisingTerminalAreasAreOnTheMap(t *testing.T) {
	const uprisingMap uint64 = 0x08000000000006FE
	found := map[uint64]bool{}
	store := scripttest.Graphs(t)
	for _, point := range slices.Concat(store.Points(uprisingMap), store.ClientPoints(uprisingMap)) { // the clients' placeables are a section of their own
		for _, tag := range point.Tags {
			if id := tag & 0xFFFFFF; id >= 0x3E0 && id <= 0x3E2 && len(point.Area) > 0 {
				found[id] = true
			}
		}
	}
	if len(found) != 3 {
		t.Fatalf("terminal areas found %v, want the tags 0x3E0, 0x3E1 and 0x3E2", found)
	}
}
