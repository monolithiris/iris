// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
)

// Every barrier's definition carries the target tag 0x3A that Mei's Blizzard's ray filter (0x065E n2's m_lineOfSightFilter) lists among
// the ones its sight does not meet, so the storm reaches a target behind one (query.SightRay.Tags): Reinhardt's Barrier Field
// 0x11A, Winston's dome 0x1C3, Brigitte's barrier 0x2284 and Sigma's Experimental Barrier 0x2D25 (graph cache d83).
func TestEveryBarrierCarriesTheTagBlizzardsSightPassesThrough(t *testing.T) {
	t.Parallel()
	tables, err := comms.Parse(scripttest.Graphs(t).Comms())
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range []uint64{guidname.EntityBarrierField, guidname.EntityBarrierProjector, guidname.EntityBrigitteBarrier, guidname.EntitySigmaBarrier} {
		if !slices.Contains(tables.Tags[def], guidname.TagBarrier) {
			t.Errorf("barrier %#x carries the tags %x, not 0x3A", def, tables.Tags[def])
		}
	}
}
