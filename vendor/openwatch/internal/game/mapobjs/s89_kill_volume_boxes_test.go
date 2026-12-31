// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// s89 (community report "Volskaya kill volume, defenders spawn right side, missing"): the one generic loader of the kill volumes
// (graph.Store.KillVolumes: every placeable with a damage area, STUECDamageAreaInstanceData, and the boxes of the area it names in
// the map's chunk 0x0A) gives every map the boxes an independent reading of the same files gives it: map_query
// kill-volumes table (game/systems/kill-volumes.md section 3: lethal boxes, and in brackets those of amount 0; the
// Yeti Hunter's one amount-0 area there holds 5 boxes). Catches: a volume, a box or a map lost by the loader, or one read lethal
// that is not.
func TestS89KillVolumeBoxesPerMapMatchTheIndependentReading(t *testing.T) {
	table, err := LoadTable(testutil.DataDir(t), scripttest.Graphs(t), scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint64][2]int{ // map (low 16 bits of the GUID): lethal boxes, amount-0 boxes
		0x1DB: {7, 0}, 0x4B7: {12, 0}, 0x662: {3, 0}, 0x66D: {4, 0}, 0x68D: {7, 0}, 0x69E: {5, 2}, 0x6B7: {3, 0}, 0x6C9: {2, 0},
		0x6D3: {1, 0}, 0x705: {2, 0}, 0x70C: {1, 0}, 0x711: {2, 0}, 0x712: {0, 1}, 0x717: {12, 0}, 0x71A: {3, 0}, 0x71C: {1, 0},
		0x736: {5, 0}, 0x738: {12, 0}, 0x73A: {4, 0}, 0x73D: {1, 0}, 0x73E: {1, 0}, 0x744: {3, 0}, 0x745: {2, 0}, 0x746: {0, 1},
		0x74A: {3, 2}, 0x74C: {1, 0}, 0x74D: {1, 0}, 0x756: {2, 0}, 0x75E: {3, 0}, 0x79F: {3, 0}, 0x7E2: {3, 0}, 0x7F4: {7, 0},
		0x7F7: {1, 0}, 0x7FD: {0, 5}, 0x871: {3, 0}, 0x890: {1, 0}, 0xA5B: {3, 0}, 0xA7A: {1, 0}, 0xA86: {2, 0}, 0xCD3: {1, 0},
		0xCD7: {1, 0},
		// the maps with drops and no damage area at all (their markers are the out-of-world solids)
		0x5B: {0, 0}, 0xD4: {0, 0}, 0x165: {0, 0}, 0x184: {0, 0}, 0x1D4: {0, 0}, 0x2C3: {0, 0}, 0x5BB: {0, 0}, 0xA44: {0, 0},
	}
	for low, w := range want {
		var got [2]int
		for _, v := range table.EveryVolume(guidname.TypeMap | low) {
			if v.Lethal() {
				got[0] += len(v.Boxes)
			} else {
				got[1] += len(v.Boxes)
			}
		}
		if got != w {
			t.Errorf("map %X: %d lethal and %d amount-0 boxes, the independent reading has %d and %d", low, got[0], got[1], w[0], w[1])
		}
	}
}
