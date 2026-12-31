// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// TestProjectileSweepCensus logs every projectile volley's cast filter (m_rayCastType: a literal asset, a variable, or none =
// the shots' default 0x...02) and the map category its world sweep meets (rayfilter.Table.SweepCategory): 0x1FDF meets the
// team proxy faces and the Shots faces, 0x1F9F the team proxy faces only. 4a8ee5cb swept every projectile in Shots (0x40),
// sb8 in Mover (0x18).
func TestProjectileSweepCensus(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	table, err := rayfilter.Parse(gamedatatest.Graphs(t).RayFilters())
	if err != nil {
		t.Fatal(err)
	}
	counts := map[uint16]int{}
	for i := range 0x4000 {
		g := graphs.Graph(i)
		if g == nil {
			continue
		}
		for _, node := range g.Nodes {
			if node == nil || node.Field("m_projectileEntity") == nil {
				continue
			}
			filter, how := uint64(guidname.FilterDefaultShot), "default"
			if cfg := node.Field(stuname.M_rayCastType); cfg != nil {
				how = "variable"
				if o := data.Obj(cfg); o != nil && o["$"] == shotFilterLiteral {
					how = "literal"
					if asset := data.GUID(o[stuname.M_rayCastType]); asset != 0 {
						filter = asset
					}
				}
			}
			category := table.SweepCategory(filter)
			counts[category]++
			if how != "default" || category != 0x40 {
				t.Logf("graph %04X n%d filter %s %#x sweeps in %#x", i, node.Pos, how, filter, category)
			}
		}
	}
	t.Logf("volleys per sweep category: %v", counts)
	if counts[0x40] == 0 { // pj3: the default filter 0x...02 (layers 0x04) sweeps the Shots hull alone
		t.Fatal("no volley sweeps the Shots hull alone; the default filter 0x...02 has layers 0x04")
	}
}
