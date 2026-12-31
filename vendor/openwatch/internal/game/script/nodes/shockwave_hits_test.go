// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// The Shockwave's tests after commit bd2698de (shockwave_hits_test.go).

// regionWorld answers a search with its list and keeps the fields of the last search it was asked.
type regionWorld struct {
	runtime.BaseWorld
	found  []uint32
	fields data.Object
	radii  []float64
}

func (w *regionWorld) SearchTargets(s *runtime.State) ([]uint32, bool) {
	w.fields = s.Node.Fields
	if v, ok := s.Node.Fields["m_radius"].(data.Object); ok {
		w.radii = append(w.radii, data.Float(v["m_value"]))
	}
	return append([]uint32(nil), w.found...), true
}

func shockwaveRig(t *testing.T, w *regionWorld, fields string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	nodesJSON := []string{
		stateNode(0, "STUStatescriptStateShockwave", fields+`, "m_out_Targets": `+dynamicVar(12)+
			`, "m_subgraphPlug": {"$": "STUStatescriptOutputPlugSubgraph", "links": [[1, "m_beginPlug"]], "m_subgraphStateIndices": [1]}`),
		stateNode(1, "STUStatescriptState", ""),
	}
	text := fmt.Sprintf(`{"graphs": [{"index": 1, "fields": {"m_logicalButtonStateIndices": [0]}, "states": [0, 1], "entries": [], "nodes": [%s]}], "bodies": {}, "records": {}}`,
		strings.Join(nodesJSON, ",\n"))
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	return c, inst
}

// Catches: a Shockwave that finds nobody leaving a list variable that holds no array as it was. The client's update
// finds the variable and writes the list when an entity joined it or when the variable is
// absent or holds no array. The Seismic Slam sets #375 to 0 (0B27 n97) before its wave n95
// runs; after a direct hit the wave lists nobody, and the server's 0 against the client's empty list was a rollback a slam.
func TestAShockwaveThatFindsNobodyWritesAnEmptyListOverANonList(t *testing.T) {
	t.Parallel()
	w := &regionWorld{}
	_, inst := shockwaveRig(t, w, `, "m_instantTravel": `+boolVar(1)+`, "m_distance": `+floatVar(8)+`, "m_speed": `+floatVar(30))
	writeVar(inst, 12, 0)
	inst.State(0).Begin(0)
	if got, ok := varOf(inst, 12).(expr.Array); !ok || len(got) != 0 {
		t.Fatalf("the list %#v, want an empty list", varOf(inst, 12))
	}
}

// An instant Shockwave puts the entities its sector holds (the search of a TrackTargets state, its radius the wave's
// whole distance, at most m_contactSetAngleInDegreesBetween of them) into its output variable at its begin, its subgraph begins, and it is over
// at its first update (Catches: a wave that lists nobody, or ends at its begin and drops its subgraph's begins): the uppercut's pull and lift package under it is given once, to whom the list holds.
func TestAnInstantShockwaveListsWhatItsSectorHoldsBeforeItsSubgraphBeginsAndEnds(t *testing.T) {
	t.Parallel()
	w := &regionWorld{found: []uint32{7, 9}}
	c, inst := shockwaveRig(t, w, `, "m_instantTravel": `+boolVar(1)+`, "m_distance": `+floatVar(8)+`, "m_speed": `+floatVar(30)+
		`, "m_contactSetAngleInDegreesBetween": `+intVar(15))
	inst.State(0).Begin(0)
	want := expr.Array{expr.Entity{ID: 7}, expr.Entity{ID: 9}}
	if got := varOf(inst, 12); !expr.Same(got, want) {
		t.Fatalf("the list %v, want %v", got, want)
	}
	if len(w.radii) == 0 || w.radii[0] != 8 {
		t.Fatalf("the search's radii %v, want the whole 8 m", w.radii)
	}
	if got := data.Int(w.fields[stuname.M_maxNumberOfTargets].(data.Object)["m_value"]); got != 15 {
		t.Fatalf("the search's limit %d, want the wave's 15", got)
	}
	c.RunFrame(1, nil)
	if inst.State(0).Active || inst.State(1).Counter == 0 {
		t.Fatalf("after its first frame: the wave on %v, its subgraph's state begun %d times (want off, begun)",
			inst.State(0).Active, inst.State(1).Counter)
	}
}

// Catches: a ticked wave that lists nobody or searches at a fixed radius. A ticked wave finds the bodies as its front reaches them: the radius grows with its speed, and the list only grows.
func TestATickedShockwaveListsBodiesAsItsFrontReachesThem(t *testing.T) {
	t.Parallel()
	w := &regionWorld{}
	c, inst := shockwaveRig(t, w, `, "m_useNewShockwave": `+boolVar(1)+`, "m_distance": `+floatVar(20)+`, "m_speed": `+floatVar(40))
	inst.State(0).Begin(0)
	for frame := 1; frame <= 10; frame++ {
		if frame == 5 {
			w.found = []uint32{4}
		}
		c.RunFrame(frame, nil)
	}
	if got := varOf(inst, 12); !expr.Same(got, expr.Array{expr.Entity{ID: 4}}) {
		t.Fatalf("the list %v", got)
	}
	last := -1.0
	for _, r := range w.radii {
		if r < last || r > 20 {
			t.Fatalf("the front's radii %v: not growing within 20 m", w.radii)
		}
		last = r
	}
	if last < 5 {
		t.Fatalf("the front reached %v m after 10 frames at 40 m/s", last)
	}
}
