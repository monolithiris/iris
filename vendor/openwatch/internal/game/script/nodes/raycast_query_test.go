// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

const rayCastFilter = `"m_castFilter": {"$": "STUConfigVarFilter", "m_rayCastType": {"m_rayCastType": "0x0000000000012345"}}`

func TestARayCastKeepsItsFilterAndReadsLiveQueryInputs(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, %s, "m_type": 1, "m_startPosWS": %s, "m_dirWS": %s, "m_castLength": %s, "m_castRadius": %s,
		"m_ignoreEntities": [%s]`, rayCastFilter, vec3Cfg(0, 1, 0), vec3Cfg(0, -1, 0), floatVar(4), dynamicVar(20), dynamicVar(21))
	w := &castWorld{answer: nodes.RayResult{Ran: true}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateRaycast", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	for frame, ignored := range []uint32{attacker, bystander} {
		radius := 0.25 * float64(frame+1)
		writeVar(inst, 20, radius)
		writeVar(inst, 21, expr.Entity{ID: ignored})
		c.RunFrame(frame+1, nil)
		if len(w.rays) != frame+1 {
			t.Fatalf("frame %d cast count %d", frame+1, len(w.rays))
		}
		q := w.rays[frame]
		if !q.Nav || q.Asset != 0x12345 || q.Filter["$"] != "STUConfigVarFilter" ||
			q.Radius != radius || !slices.Equal(q.Ignore, []uint32{ignored, victim}) {
			t.Fatalf("frame %d cast query %+v", frame+1, q)
		}
	}
}

type rayCastBenchmarkWorld struct{ runtime.BaseWorld }

func (rayCastBenchmarkWorld) CastRay(nodes.RayQuery) nodes.RayResult {
	return nodes.RayResult{Ran: true}
}

func BenchmarkRayCastStateTick(b *testing.B) {
	for _, bench := range []struct {
		name, extra string
	}{
		{"unfiltered", ""},
		{"filtered", ", " + rayCastFilter},
	} {
		b.Run(bench.name, func(b *testing.B) {
			fields := fmt.Sprintf(`, "m_startPosWS": %s, "m_dirWS": %s, "m_castLength": %s%s`,
				vec3Cfg(0, 1, 0), vec3Cfg(0, -1, 0), floatVar(4), bench.extra)
			g := graphJSON(1, []int{0}, nil, node(0, 0, "STUStatescriptStateRaycast", fields))
			store, err := graph.Parse([]byte(`{"graphs": [` + g + `], "bodies": {}}`))
			if err != nil {
				b.Fatal(err)
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &rayCastBenchmarkWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
			if err != nil {
				b.Fatal(err)
			}
			c.RunFrame(0, nil)
			state := inst.State(0)
			state.Begin(0)
			state.H.Tick()
			b.ReportAllocs()
			for b.Loop() {
				state.H.Tick()
			}
		})
	}
}
