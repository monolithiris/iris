// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

type nl7PoolsHost struct{ Host }

func (nl7PoolsHost) Pools(entity uint32) (driver.Pools, bool) {
	return driver.Pools{Now: [3]float64{150, 0, 0}, Most: [3]float64{200, 0, 0}, FlaggedNow: [3]float64{150, 0, 0}, FlaggedMost: [3]float64{200, 0, 0}}, entity == 0xA0000201
}

// Catches (nl6 e2e census): a health pack's graph 1225 n84 read STUConfigVarGetEntityCurrentRestorableHealth / STUConfigVarGetEntityMaxRestorableHealth (the flagged amount now / most of
// one pool) of a player's body null: the pool getters read the named entity's component 51 in any
// world, so the map object's world asks its host.
func TestAMapObjectWorldAnswersABodysPools(t *testing.T) {
	t.Parallel()
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{r: &Runner{host: nl7PoolsHost{}}}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x8000035C, World: w, Registry: nodes.New(), Graphs: empty})
	inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	kind := map[string]any{"$": stuname.STUConfigVarHealthType, stuname.M_healthType: 0}
	for class, want := range map[string]expr.Value{stuname.STUConfigVarGetEntityCurrentRestorableHealth: expr.F32(150), stuname.STUConfigVarGetEntityMaxRestorableHealth: expr.F32(200)} {
		cfg := expr.Config{"$": class, "m_entity": expr.Entity{ID: 0xA0000201}, stuname.M_healthType: kind}
		if v := w.Native(cfg, inst); v != want {
			t.Errorf("%s of a body = %v, want %v", class, v, want)
		}
	}
}
