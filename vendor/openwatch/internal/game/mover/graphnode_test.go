// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"os"
	"sort"
	"sync"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/paths"
)

// Goldens from real graph data: a scenario's settings are read from a node of the install's graphs (the server's store,
// gamedata.Load with OW_CLIENT_EXE and OPENWATCH_CACHE, as cmd/gdump reads it), evaluated by the expression evaluator in an
// context with no variables that holds the node's own entity (nodeContext: the entity scale, STUConfigVarGetEntityScale, is 1 for it), never typed in by
// hand. Each golden scenario carries the node records it used (graph, editor position, the fields read and their numbers),
// and the client's test reads the same node with its own parser and evaluator (ow-formats statescript Program, eval_field)
// and asserts equal numbers, so a golden is proven to hold the game's values.

// nodeRecord is one node's settings as a golden carries them: the numbers of the fields the node has (a field the node
// leaves out is absent; its default is the reader's).
type nodeRecord struct {
	Graph  int                `json:"graph"`
	Pos    int                `json:"pos"`
	Fields map[string]float64 `json:"fields"`
	// Ops are a MovementMod's operations (m_ops) in order: index, op, value (the class's empty value when unset).
	Ops []nodeOp `json:"ops,omitempty"`
}

type nodeOp struct {
	Class string  `json:"class"`
	Index int     `json:"index"`
	Op    int     `json:"op"`
	Value float64 `json:"value"`
}

var (
	graphStoreOnce sync.Once
	graphStore     *graph.Store
	graphStoreErr  error
	graphNames     *expr.Names
)

// graphNode is the node at editor position pos of graph 0x<index>, skipping the test when the game data is not configured.
func graphNode(t *testing.T, index, pos int) data.Object {
	t.Helper()
	graphStoreOnce.Do(func() {
		if os.Getenv("OW_CLIENT_EXE") == "" || os.Getenv("OPENWATCH_CACHE") == "" {
			graphStoreErr = os.ErrNotExist
			return
		}
		dir, err := paths.FindData()
		if err != nil {
			graphStoreErr = err
			return
		}
		graphStore, graphStoreErr = gamedata.Load(os.Getenv("OW_CLIENT_EXE"), os.Getenv("OPENWATCH_CACHE"), dir)
		graphNames = expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())
	})
	if graphStoreErr != nil {
		t.Skipf("graph data not configured (OW_CLIENT_EXE, OPENWATCH_CACHE): %v", graphStoreErr)
	}
	g := graphStore.Graph(index)
	if g == nil {
		t.Fatalf("no graph 0x%X", index)
	}
	for _, n := range g.Nodes {
		if n.Pos == pos {
			return n.Fields
		}
	}
	t.Fatalf("graph 0x%X has no node at %d", index, pos)
	return nil
}

// nodeContext is the context a node's numbers are read in: no variables, and the node's own entity held, so that the stock
// evaluators that need a held entity answer for it (an entity's scale, is 1 for a held entity and nothing for one
// the context does not hold).
type nodeContext struct{ expr.BaseContext }

const nodeEntity = 1

func (nodeContext) Owner() expr.Value                 { return expr.Entity{ID: nodeEntity} }
func (nodeContext) ProxyEntity(levels int) expr.Value { return expr.Entity{ID: nodeEntity} }
func (nodeContext) EntityValid(entity uint32) bool    { return entity == nodeEntity }

// nodeNumber evaluates a config var of a node as the float evaluator does (a bool is 0 or 1), ok false when the node leaves
// the field out.
func nodeNumber(cfg any) (float64, bool) {
	if cfg == nil {
		return 0, false
	}
	v := expr.Evaluate(cfg, nodeContext{expr.BaseContext{N: graphNames, W: &expr.Warner{}}})
	if b, isBool := v.(bool); isBool {
		if b {
			return 1, true
		}
		return 0, true
	}
	return expr.F32(expr.Float(v)), true
}

// loadNode reads the named fields of a node into a record.
func loadNode(t *testing.T, index, pos int, fields ...string) nodeRecord {
	t.Helper()
	n := graphNode(t, index, pos)
	r := nodeRecord{Graph: index, Pos: pos, Fields: map[string]float64{}}
	for _, f := range fields {
		if v, ok := nodeNumber(n[f]); ok {
			r.Fields[f] = v
		}
	}
	return r
}

func (r nodeRecord) num(field string, def float64) float64 {
	if v, ok := r.Fields[field]; ok {
		return v
	}
	return def
}

// moveToFields are the fields nodes/heldflight.go configureFlight reads of a StateMoveTo.
var moveToFields = []string{"m_speed", stuname.M_fixedDuration, stuname.M_accel, stuname.M_decelDistance, stuname.M_durationUntilGoingPerfectlyStraight, stuname.M_stuckRadius, stuname.M_stuckTimeout,
	stuname.M_maxHorizSpeedOnEnd, stuname.M_maxVertSpeedOnEnd, stuname.M_maxTotalSpeedOnEnd, stuname.M_enforceEndSpeedOnAbort}

// moveToNode is a MoveTo node's held flight settings as configureFlight makes them (destination, way and top speed are the
// scenario's), with its speed and duration.
func moveToNode(t *testing.T, index, pos int) (PullConfig, float64, float64, nodeRecord) {
	t.Helper()
	r := loadNode(t, index, pos, moveToFields...)
	numbers := graphNames.MoveTo()
	cfg := PullConfig{
		Accel: r.num(stuname.M_accel, 0), Slow: r.num(stuname.M_decelDistance, 0), Lateral: r.num(stuname.M_durationUntilGoingPerfectlyStraight, 0),
		Progress: r.num(stuname.M_stuckRadius, numbers.Progress), Stuck: r.num(stuname.M_stuckTimeout, numbers.Stuck),
		CapFlat: r.num(stuname.M_maxHorizSpeedOnEnd, numbers.Cap), CapUp: r.num(stuname.M_maxVertSpeedOnEnd, numbers.Cap), CapTotal: r.num(stuname.M_maxTotalSpeedOnEnd, numbers.Cap),
		ExitOnDrop: r.num(stuname.M_enforceEndSpeedOnAbort, 0) != 0,
		StopPast:   uint64(graph.GraphType)<<48|uint64(index) == numbers.StopPastGraph,
	}
	return cfg, r.num("m_speed", 0), r.num(stuname.M_fixedDuration, 0), r
}

// The mod classes of a MovementMod: op and the value of an empty config var.
var nodeModOps = map[string]struct {
	op    int
	empty float64
}{
	stuname.STUStatescriptStateMovementModOp_Add_Float: {OpAdd, 0},
	stuname.STUStatescriptStateMovementModOp_Mul_Float: {OpMultiply, 1},
	stuname.STUStatescriptStateMovementModOp_Set_Float: {OpSet, 0},
	stuname.STUStatescriptStateMovementModOp_Min_Float: {OpMinimum, 3.4028234663852886e38},
	stuname.STUStatescriptStateMovementModOp_Max_Float: {OpMaximum, 1.1754943508222875e-38},
}

// movementModNode reads a MovementMod's (STUStatescriptStateMovementMod) operations m_ops: index m_float, value m_val (the class's
// empty value when unset), priority m_priority (0 when unset). Operations of other classes (velocity, component) fail the test.
func movementModNode(t *testing.T, index, pos int) ([]nodeOp, []float64, nodeRecord) {
	t.Helper()
	n := graphNode(t, index, pos)
	r := nodeRecord{Graph: index, Pos: pos, Fields: map[string]float64{}}
	list, _ := n[stuname.M_ops].([]any)
	var prios []float64
	for i, e := range list {
		o, _ := e.(data.Object)
		class, _ := o["$"].(string)
		op, known := nodeModOps[class]
		if !known {
			t.Fatalf("graph 0x%X n%d op %d: class %s is not a mod", index, pos, i, class)
		}
		idx, _ := nodeNumber(o[stuname.M_float])
		v, set := nodeNumber(o[stuname.M_val])
		if !set {
			v = op.empty
		}
		p, _ := nodeNumber(o["m_priority"])
		r.Ops = append(r.Ops, nodeOp{Class: class, Index: int(idx), Op: op.op, Value: v})
		prios = append(prios, p)
	}
	return r.Ops, prios, r
}

// TestGraphNodeHelperReadsMoveTo pins the helper on Genji's Swift Strike (0x1DB n4): the numbers gdump prints.
func TestGraphNodeHelperReadsMoveTo(t *testing.T) {
	cfg, speed, _, r := moveToNode(t, 0x1DB, 4)
	keys := make([]string, 0, len(r.Fields))
	for k := range r.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	t.Logf("0x1DB n4 %v %+v speed %v", keys, cfg, speed)
	if speed != 50 || cfg.Accel != 100 || f32(cfg.Lateral) != f32(0.3) || cfg.Progress != 0.5 || cfg.CapTotal != 0 || !cfg.ExitOnDrop {
		t.Fatalf("0x1DB n4 read %+v speed %v", cfg, speed)
	}
}

// leapNodes reads Winston's leap MovementMods (0x10A n12, n84) and fails when leapCase's mods differ from them (index, op,
// value, priority), so the leap golden's mods are the graph's.
func leapNodes(t *testing.T) []nodeRecord {
	t.Helper()
	l := newLeapCase(1, 0)
	var out []nodeRecord
	for _, c := range []struct {
		pos  int
		mods []*Mod
	}{{12, l.n12}, {84, l.n84}} {
		ops, prios, r := movementModNode(t, 0x10A, c.pos)
		if len(ops) != len(c.mods) {
			t.Fatalf("0x10A n%d: %d ops in the graph, %d in leapCase", c.pos, len(ops), len(c.mods))
		}
		for i, o := range ops {
			m := c.mods[i]
			if o.Index != m.Index || o.Op != m.Op || f32(o.Value) != f32(m.Value) || prios[i] != m.Priority {
				t.Fatalf("0x10A n%d op %d: graph %+v prio %v, leapCase %+v", c.pos, i, o, prios[i], *m)
			}
		}
		out = append(out, r)
	}
	return out
}
