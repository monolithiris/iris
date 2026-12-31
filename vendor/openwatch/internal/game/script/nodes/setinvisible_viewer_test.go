// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// viewerWorld is a body's world (it stands for a client: STUConfigVarGetLocalPlayerPossessedView answers its view, STUConfigVarGetTeam that view's team) that records
// what its Set Invisible states tell it.
type viewerWorld struct {
	runtime.BaseWorld
	view      uint32
	viewTeam  int
	concealed []int
}

func (w *viewerWorld) Native(cfg expr.Config, inst *runtime.Instance) expr.Value {
	if cfg["$"] == expr.LocalViewClass {
		return expr.Entity{ID: w.view}
	}
	return w.BaseWorld.Native(cfg, inst)
}
func (w *viewerWorld) Asks() bool             { return true }
func (w *viewerWorld) Setting(int) expr.Value { return nil }
func (w *viewerWorld) GameMode() uint64       { return 0 }
func (w *viewerWorld) Fact(class string, entity uint32, _ expr.Config, _ *runtime.Instance) (expr.Value, bool) {
	if class == expr.TeamClass && entity == w.view {
		return w.viewTeam, true
	}
	return nil, false
}
func (w *viewerWorld) Conceal(_ uint32, team int, _ *runtime.State, on bool) bool {
	if on {
		w.concealed = append(w.concealed, team)
	}
	return true
}

// Catches: a server-run Set Invisible (STUStatescriptStateInvisible) concealing its entity from every viewer (bit 9) on its own answer to an
// m_firstPersonInvisible that each client answers for itself. The client ANDs the state's m_firstPersonInvisible (getter, evaluated by each
// client with its own local player) into 's outputs; the word bit only lets that walk count
// the state. Sweep of the install (every node of the class): 51 constants (45 true), 40 absent, and 3 that read the local view's
// team STUConfigVarGetLocalPlayerPossessedViewTeam: the spawn walls 0x00F6 n13, 0x0D73 n6 and 0x0FA8 n6 ("the viewer is the opponent of the wall's team 0x6F1").
// Those are the clients' and must never set bit 9, whichever team the server's world stands for.
func TestASetInvisibleWhoseFirstPersonFlagReadsTheViewerNeverConcealsFromAll(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	viewer, constant := 0, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptStateInvisible || n.ClientOnly || n.Fields[stuname.M_firstPersonInvisible] == nil {
				continue
			}
			f := n.Fields[stuname.M_firstPersonInvisible]
			if !expr.ReadsViewer(f) {
				constant++
				continue
			}
			viewer++
			var vars []expr.VarRef
			collectDynamic(f, &vars)
			truthy := false
			for combo := 0; combo < 1<<len(vars); combo++ {
				for _, viewTeam := range []int{0, 1} {
					w := &viewerWorld{view: 0x80000031, viewTeam: viewTeam}
					c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x80000025, World: w, Registry: nodes.New(), Graphs: store})
					inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
					if err != nil {
						t.Fatalf("graph %04X: %v", index, err)
					}
					for i, v := range vars {
						inst.Write(v, true, combo>>i&1)
					}
					truthy = truthy || expr.Truthy(inst.Evaluate(f, nil))
					s := inst.NodeState(n)
					if s == nil {
						t.Fatalf("graph %04X n%d is no state", index, n.Pos)
					}
					s.H.OnEnter()
					s.H.OnEnd(false)
					if len(w.concealed) > 0 {
						t.Errorf("graph %04X n%d (team vars %b, view team %d): concealed %v; "+stuname.M_firstPersonInvisible+" reads the viewer, each client's own",
							index, n.Pos, combo, viewTeam, w.concealed)
					}
				}
			}
			if !truthy {
				t.Errorf("graph %04X n%d: "+stuname.M_firstPersonInvisible+" never true in this world; the test does not reach the case", index, n.Pos)
			}
		}
	}
	if viewer < 3 || constant < 35 {
		t.Fatalf("swept %d viewer-dependent and %d other "+stuname.M_firstPersonInvisible+" fields; want >= 3 and >= 35", viewer, constant)
	}
	t.Logf("%d viewer-dependent, %d not", viewer, constant)
}

// collectDynamic gathers the variables (STUConfigVarDynamic) a config var's tree reads, each once.
func collectDynamic(cfg any, out *[]expr.VarRef) {
	switch v := cfg.(type) {
	case map[string]any:
		if v["$"] == "STUConfigVarDynamic" {
			scope := expr.InstanceScope
			if data.Truthy(v[stuname.M_global]) {
				scope = expr.EntityScope
			}
			ref := expr.VarRef{Scope: scope, ID: data.Int(v["m_identifier"])}
			for _, have := range *out {
				if have == ref {
					return
				}
			}
			*out = append(*out, ref)
			return
		}
		for _, item := range v {
			collectDynamic(item, out)
		}
	case []any:
		for _, item := range v {
			collectDynamic(item, out)
		}
	}
}
