// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// keeperWorld holds one set of kept values for every "Keep values" state (nodes.ValueKeeper).
type keeperWorld struct {
	runtime.BaseWorld
	values []expr.Value
	taken  int
}

func (w *keeperWorld) TakeKeptValues(entity uint32, node *graph.Node) ([]expr.Value, bool) {
	if w.values == nil {
		return nil, false
	}
	w.taken++
	v := w.values
	w.values = nil
	return v, true
}

// Catches: STUStatescriptStateReloader "Keep values" (Practice Range graph 0xC90 n220) left unmodelled, not following m_varsWereNotLoadedSubgraphPlug when
// nothing is kept, not writing kept values into m_vars[i].m_out_VarToLoadInto and following m_varsWereLoadedSubgraphPlug, or not going back to
// m_varsWereNotLoadedSubgraphPlug on a later tick once the entry is used. Runs every instance of every real graph.
func TestKeepValuesRunsOnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	ran := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptStateReloader || !n.IsState() || n.State < 0 {
				continue
			}
			for _, keep := range []bool{false, true} {
				w := &keeperWorld{}
				vars := data.Lst(n.Fields["m_vars"])
				if keep {
					for i := range vars {
						w.values = append(w.values, 1000+i)
					}
				}
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: w, Registry: nodes.New(), Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					t.Fatalf("graph %d: %v", index, err)
				}
				c.RunFrame(0, nil)
				s := inst.State(n.State)
				if !s.Active {
					s.Begin(0)
				}
				p := s.H.Payload()
				// kept: the entry is used at the begin, and the tick after it goes back to m_varsWereNotLoadedSubgraphPlug
				if p == nil || (keep && w.taken != 1) || (!keep && (p["kept"] != false || p["missing"] != true)) {
					t.Fatalf("graph %d n%d keep=%v: %T payload %v taken %d vars %d fields %v", index, n.Pos, keep, s.H, p, w.taken, len(vars), n.Fields)
				}
				if !keep {
					continue
				}
				for i, e := range vars {
					target, ok := expr.Dynamic(data.Obj(e)[stuname.M_out_VarToLoadInto])
					if !ok {
						continue
					}
					if got := inst.FindVar(target.Scope, target.ID, false); got == nil || expr.Int(got.Value()) != 1000+i {
						t.Fatalf("graph %d n%d: m_vars[%d] -> v%d not written (%v)", index, n.Pos, i, target.ID, got)
					}
				}
				c.RunFrame(1, nil)
				if p := s.H.Payload(); s.Active && (p["kept"] != false || p["missing"] != true) {
					t.Fatalf("graph %d n%d: after the entry is used: %v", index, n.Pos, p)
				}
				ran++
			}
		}
	}
	if ran == 0 {
		t.Skip("no " + stuname.STUStatescriptStateReloader + " graph in the cache")
	}
	t.Logf("Keep values ran in %d instances", ran)
}
