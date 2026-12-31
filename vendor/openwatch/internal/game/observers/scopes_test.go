// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"math"
	"math/rand"
	"slices"
	"sort"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/stu/stuname"
)

func TestRemoteSnapshotRechecksServerOnlyVarsWhenAnEntityChangesGraphs(t *testing.T) {
	const key = 123
	store, err := graph.Parse([]byte(`{"graphs":[
		{"index":1},
		{"index":2,"fields":{"m_serverOnlyVars":["0x000000000000007B"]}}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	comp := func(value int) *runtime.Component {
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Graphs: store})
		c.Set(key, value)
		return c
	}
	makeInstance := func(c *runtime.Component, graphID int) *runtime.Instance {
		t.Helper()
		inst, err := c.Create(store.Graph(graphID), 1, nil, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return inst
	}
	r := NewReplica(store, &statescript.Encoder{})
	check := func(c *runtime.Component, want expr.Value) {
		t.Helper()
		snap := r.Snapshot(driver.Source{Comp: c}, false)
		got, present := snap.Vars.Get(driver.VarKey{0, key})
		if present != (want != nil) || present && !expr.Same(got.Value, want) {
			t.Fatalf("entity variable = %v (present %v), want %v", got.Value, present, want)
		}
	}
	c := comp(42)
	inst := makeInstance(c, 1)
	check(c, 42)
	c.Destroy(inst)
	makeInstance(c, 2)
	check(c, nil)
	replaced := comp(51)
	makeInstance(replaced, 1)
	check(replaced, 51)
	sameGraph := comp(63)
	makeInstance(sameGraph, 1)
	check(sameGraph, 63)
	privateGraph := comp(76)
	makeInstance(privateGraph, 2)
	check(privateGraph, nil)
}

// Catches: a remote snapshot (other clients' view: the game mode entity, other players) that carries a for-each element's
// scope. The stock client writes a u16 into the parent state's +0x1c8, which in a For each item is a,
// and crashes when the state ends. Every
// server-run for-each whose list is a variable, in the first graphs that hold one (>= 3), with a 3-element list.
func TestRemoteSnapshotsCarryNoForEachScope(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	enc := &statescript.Encoder{Codecs: table}
	indexes := store.Indexes()
	sort.Ints(indexes)
	tested := 0
	for _, index := range indexes {
		g := store.Graph(index)
		for _, n := range g.Nodes {
			if tested >= 6 || n.Class != stuname.STUStatescriptStateForEachValue || n.ClientOnly || n.State < 0 {
				continue
			}
			list, ok := expr.Lvalue(n.Fields[stuname.M_array])
			if !ok {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
			if err != nil {
				t.Fatalf("graph %04X: %v", index, err)
			}
			inst.Initialized = true
			inst.Write(list, true, expr.Array{7, 8, 9})
			inst.State(n.State).Begin(0)
			c.RunFrame(0, nil)
			scopes := 0
			for _, s := range c.Instances() {
				if s.Scope {
					scopes++
				}
			}
			if scopes == 0 {
				continue // the plug begins nothing here: no scope to leak
			}
			tested++
			snap := NewReplica(store, enc).Snapshot(driver.Source{Comp: c, Frame: 1}, false)
			graphs, parents := map[int]int{}, map[int]*[2]int{}
			for id, info := range snap.Instances {
				graphs[id], parents[id] = info.Graph, info.Parent
			}
			if err := stockcheck.CheckWireParents(store, graphs, parents); err != nil {
				t.Errorf("graph %04X node %d: %v", index, n.Pos, err)
			}
		}
	}
	if tested < 3 {
		t.Fatalf("%d for-each states made scopes, want >= 3", tested)
	}
}

// Catches: a snapshot shared between ticks that is not what the body holds now, or a table written under a stream that keeps it. With
// nothing changed the Observers' Replica answers its last snapshot; with a value changed another one, and the kept one still says what it said.
// A Replica with no reuse (the mode entity's, whose snapshots are adjusted once made) shares no table.
func TestASnapshotIsTheLastOnlyWhileNothingChanged(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	enc := &statescript.Encoder{Codecs: table}
	indexes := store.Indexes()
	sort.Ints(indexes)
	for _, index := range indexes {
		g := store.Graph(index)
		for _, n := range g.Nodes {
			list, ok := expr.Lvalue(n.Fields[stuname.M_array])
			if n.Class != stuname.STUStatescriptStateForEachValue || !ok {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
			if err != nil {
				t.Fatalf("graph %04X: %v", index, err)
			}
			inst.Initialized = true
			inst.Write(list, true, expr.Array{7, 8, 9})
			r := &Replica{graphs: store, encoder: enc, reuse: true}
			first := r.Snapshot(driver.Source{Comp: c, Frame: 1}, false)
			if first.Vars.Len() == 0 {
				continue // the graph keeps it to the server
			}
			before := slices.Clone(first.Vars.Flat())
			if again := r.Snapshot(driver.Source{Comp: c, Frame: 2}, false); again != first || again.K != 2 {
				t.Fatalf("graph %04X: nothing changed and the snapshot is %p, the last %p (K %d)", index, again, first, again.K)
			}
			inst.Write(list, true, expr.Array{7, 8, 10})
			later := r.Snapshot(driver.Source{Comp: c, Frame: 3}, false)
			if later == first || identicalVars(later, first) {
				t.Fatalf("graph %04X: the changed value did not make a snapshot", index)
			}
			firstVars := first.Vars.Flat()
			for i := range before {
				if firstVars[i].Key != before[i].Key || !expr.Same(firstVars[i].Value.Value, before[i].Value.Value) {
					t.Fatalf("graph %04X: the kept snapshot changed: %v, it said %v", index, firstVars[i], before[i])
				}
			}
			// a draft is written over by the next one, a snapshot kept of it is not
			src := driver.Source{Comp: c, Frame: 4}
			inst.Write(list, true, expr.Array{7, 8, 11})
			draft := r.Draft(src, false)
			kept := r.Keep(src, draft)
			said := slices.Clone(draft.Vars.Flat())
			if kept == draft || !identicalVars(kept, draft) || !identicalStates(kept.States, draft.States) {
				t.Fatalf("graph %04X: a kept draft is not a snapshot of its own that says the same", index)
			}
			inst.Write(list, true, expr.Array{7, 8, 12})
			if next := r.Draft(src, false); next != draft || identicalVars(next, kept) {
				t.Fatalf("graph %04X: the next draft is not in the last one's room, or says what the kept one does", index)
			}
			for i, e := range kept.Vars.Flat() {
				if e.Key != said[i].Key || !expr.Same(e.Value.Value, said[i].Value.Value) {
					t.Fatalf("graph %04X: the next draft wrote over a kept snapshot: %v, it said %v", index, e, said[i])
				}
			}
			inst.Write(list, true, expr.Array{7, 8, 11})
			if again := r.Draft(src, false); again != kept {
				t.Fatalf("graph %04X: the values of the kept snapshot again and it was not the answer", index)
			}
			alone := NewReplica(store, enc)
			a, b := alone.Snapshot(driver.Source{Comp: c, Frame: 4}, false), alone.Snapshot(driver.Source{Comp: c, Frame: 5}, false)
			if a == b || a.Vars.Same(b.Vars) || a.Vars.Same(alone.kept[c.Entity].room.Vars) {
				t.Fatalf("graph %04X: a Replica with no reuse shares a table", index)
			}
			return
		}
	}
	t.Fatal("no graph has a for-each list the clients are sent")
}

// moving is a state whose output and payload change with no count, as a chase's or a probe's do.
type moving struct {
	runtime.Base
	out float64
	pay int
}

func (m *moving) Output(int) expr.Value    { return m.out }
func (m *moving) Payload() runtime.Payload { return runtime.Payload{"x": m.pay} }

// Catches: a snapshot reused while something it reads changed. A state that goes on is sent (its count, StateChanges), and with no count
// changed a linked state's output and a sent state's payload are still read again: a change of either makes a new snapshot, and
// with neither the last one is answered.
func TestASnapshotReadsAgainWhatChangesWithNoCount(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	enc := &statescript.Encoder{Codecs: table}
	indexes := store.Indexes()
	sort.Ints(indexes)
	const id = 0x7FFE // a variable no graph has: sent as it is
	for _, index := range indexes {
		g := store.Graph(index)
		for _, node := range g.RemoteStates() {
			if family := enc.FamilyOfNode(node); family == "none" || family == "unknown" || driver.ServerOnlyOf(g)[id] {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
			if err != nil {
				t.Fatalf("graph %04X: %v", index, err)
			}
			state := inst.State(node.State)
			m := &moving{Base: runtime.Base{State: state}, out: 1}
			state.H = m
			v := inst.FindVar(expr.InstanceScope, id, true)
			v.Links = []runtime.Link{{State: state}}
			v.Touched()
			r := &Replica{graphs: store, encoder: enc, reuse: true}
			frame := 0
			take := func() *driver.Snapshot { frame++; return r.Snapshot(driver.Source{Comp: c, Frame: frame}, false) }
			key := driver.StateKey{inst.ID, node.State}
			if _, on := take().States.Get(key); on {
				t.Fatalf("graph %04X: a state that is off was sent", index)
			}
			state.Active = true
			inst.StateChanges++ // what Begin counts
			on := take()
			got, sent := on.States.Get(key)
			value, _ := on.Vars.Get(driver.VarKey{inst.ID, id})
			if !sent || !identicalItems(got.Payload, []driver.PayloadItem{{Name: "x", Value: 0}}) || value.Value != 1.0 {
				t.Fatalf("graph %04X: the state that went on is %v (sent %v), the linked value %v", index, got, sent, value.Value)
			}
			if take() != on {
				t.Fatalf("graph %04X: nothing changed and a new snapshot was made", index)
			}
			m.out = 2
			moved := take()
			if value, _ := moved.Vars.Get(driver.VarKey{inst.ID, id}); moved == on || value.Value != 2.0 {
				t.Fatalf("graph %04X: a linked output that changed with no count went as %v", index, value.Value)
			}
			m.pay = 3
			paid := take()
			if got, _ := paid.States.Get(key); paid == moved || !identicalItems(got.Payload, []driver.PayloadItem{{Name: "x", Value: 3}}) {
				t.Fatalf("graph %04X: a payload that changed with no count went as %v", index, got.Payload)
			}
			if take() != paid {
				t.Fatalf("graph %04X: nothing changed after a payload and a new snapshot was made", index)
			}
			return
		}
	}
	t.Fatal("no graph has a remote state with a payload")
}

// What is one value to the bit, and only that, lets a snapshot stand for another: a frame writes the two zeros apart, and a comparison
// finds a NaN or a value it does not know different from itself every time.
func TestIdenticalValues(t *testing.T) {
	zero := 0.0
	for _, c := range []struct {
		a, b any
		want bool
	}{
		{nil, nil, true}, {1, 1, true}, {1, 1.0, false}, {true, 1, false}, {1.5, 1.5, true}, {zero, zero, true}, {zero, math.Copysign(0, -1), false},
		{math.NaN(), math.NaN(), false}, {"a", "a", true}, {expr.Vec3{X: 1}, expr.Vec3{X: 1}, true}, {expr.Vec3{X: zero}, expr.Vec3{X: math.Copysign(0, -1)}, false},
		{expr.Array{1, 2}, expr.Array{1, 2}, true}, {expr.Array{1}, expr.Array{1.0}, false}, {expr.Asset{GUID: 1}, expr.Asset{GUID: 1}, true},
		{uint32(1), uint32(1), false}, {[]int{1}, []int{1}, false},
	} {
		if got := identical(c.a, c.b); got != c.want {
			t.Errorf("identical(%#v, %#v) = %v", c.a, c.b, got)
		}
	}
	if identicalItems(nil, []driver.PayloadItem{}) {
		t.Error("nil and an empty list went as one: a full frame tells them apart (Join)")
	}
}

// sharedRuns is shareRuns in room of its own.
func sharedRuns[K ~[2]int, V any](room driver.Table[K, V], last driver.SnapTable[K, V], same func(a, b *V) bool, piece int) driver.SnapTable[K, V] {
	table, _, _ := shareRuns(room, last, same, piece, nil, nil)
	return table
}

// An owner's variables settle in pieces of at most runPiece: a change copies its own piece, one that comes or goes the pieces beside
// it, the owner's other pieces are shared, and every key is found across the pieces.
func TestASettledOwnersVariablesShareThePiecesThatDidNotChange(t *testing.T) {
	var room driver.Table[driver.VarKey, driver.SnapVar]
	for id := range 200 {
		room = append(room, driver.Entry[driver.VarKey, driver.SnapVar]{Key: driver.VarKey{7, 2*id + 1}, Value: driver.SnapVar{Value: float64(id)}})
	}
	last := sharedRuns(room, driver.SnapTable[driver.VarKey, driver.SnapVar]{}, identicalVar, runPiece)
	settle := func(what string, most int) {
		t.Helper()
		old := map[*driver.Entry[driver.VarKey, driver.SnapVar]]bool{}
		for _, run := range last.Runs() {
			old[&run[0]] = true
		}
		next := sharedRuns(room, last, identicalVar, runPiece)
		copied := 0
		for _, run := range next.Runs() {
			if len(run) == 0 || len(run) > runPiece {
				t.Fatalf("%s: a piece of %d variables", what, len(run))
			}
			if !old[&run[0]] {
				copied++
			}
		}
		if copied == 0 || copied > most {
			t.Errorf("%s: %d of %d pieces copied, want 1 to %d", what, copied, len(next.Runs()), most)
		}
		if next.Len() != len(room) {
			t.Fatalf("%s: %d variables, want %d", what, next.Len(), len(room))
		}
		for _, e := range room {
			if v, ok := next.Get(e.Key); !ok || v.Value != e.Value.Value {
				t.Fatalf("%s: key %v: %v, %v; want %v", what, e.Key, v.Value, ok, e.Value.Value)
			}
		}
		last = next
	}
	for at := 1; at < 200; at += 13 {
		room[at].Value.Value = -float64(at)
		settle("a change", 1)
		gone := room[at]
		room = slices.Delete(room, at, at+1)
		settle("one gone", 4) // to the next key that starts a piece
		room = slices.Insert(room, at, gone)
		settle("one come", 4)
	}
}

// A settled table shares the last one's runs that did not change and copies the others, never the room itself.
func TestASettledTableSharesTheRunsThatDidNotChange(t *testing.T) {
	entry := func(owner, id int, v any) driver.Entry[driver.VarKey, driver.SnapVar] {
		return driver.Entry[driver.VarKey, driver.SnapVar]{Key: driver.VarKey{owner, id}, Value: driver.SnapVar{Value: v}}
	}
	room := driver.Table[driver.VarKey, driver.SnapVar]{entry(0, 1, 1.0), entry(0, 2, 2.0), entry(3, 1, 3.0), entry(5, 1, 4.0), entry(5, 2, 5.0)}
	sameEntry := func(a, b driver.Entry[driver.VarKey, driver.SnapVar]) bool {
		return a.Key == b.Key && a.Value.Value == b.Value.Value
	}
	first := sharedRuns(room, driver.SnapTable[driver.VarKey, driver.SnapVar]{}, identicalVar, runPiece)
	if runs := first.Runs(); len(runs) != 3 || !slices.EqualFunc(first.Flat(), room, sameEntry) || &runs[0][0] == &room[0] {
		t.Fatalf("first settle: runs %v", runs)
	}
	room[3].Value.Value = 40.0 // owner 5 changed
	second := sharedRuns(room, first, identicalVar, runPiece)
	a, b := first.Runs(), second.Runs()
	if &a[0][0] != &b[0][0] || &a[1][0] != &b[1][0] || &a[2][0] == &b[2][0] || &b[2][0] == &room[3] {
		t.Fatal("the unchanged runs are not shared, or the changed one is not a copy")
	}
	if !slices.EqualFunc(second.Flat(), room, sameEntry) || first.Flat()[3].Value.Value != 4.0 {
		t.Fatalf("second settle %v, first now %v", second.Flat(), first.Flat())
	}
	nan := driver.Table[driver.VarKey, driver.SnapVar]{entry(0, 1, math.NaN())} // identical refuses a NaN: never shared
	n1 := sharedRuns(nan, driver.SnapTable[driver.VarKey, driver.SnapVar]{}, identicalVar, runPiece)
	if n2 := sharedRuns(nan, n1, identicalVar, runPiece); &n1.Runs()[0][0] == &n2.Runs()[0][0] {
		t.Fatal("a run with a NaN was shared")
	}
	if empty := sharedRuns(nil, second, identicalVar, runPiece); empty.Len() != 0 {
		t.Fatalf("an empty room: %d entries", empty.Len())
	}
}

// Catches: an entry of the entity's last snapshot left in its room (serverOnlyKept.room) where another belongs. A Replica that took every
// snapshot before answers what a new one does, while variables change and instances come and go.
func TestASnapshotInAUsedRoomIsWhatANewOneHolds(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	enc := &statescript.Encoder{Codecs: table}
	indexes := store.Indexes()
	sort.Ints(indexes)
	random := rand.New(rand.NewSource(11))
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
	var live []*runtime.Instance
	used, most := NewReplica(store, enc), 0
	used.reuse = true
	for frame := range 400 {
		if len(live) < 3 || random.Intn(4) == 0 && len(live) < 12 {
			if inst, err := c.Create(store.Graph(indexes[random.Intn(len(indexes))]), runtime.NoID, nil, -1, nil, false); err == nil {
				inst.Initialized = true
				live = append(live, inst)
			}
		} else if random.Intn(6) == 0 {
			k := random.Intn(len(live))
			c.Destroy(live[k])
			live = slices.Delete(live, k, k+1)
		}
		for range random.Intn(3) {
			inst := live[random.Intn(len(live))]
			if vars := inst.VarsByID(); len(vars) > 0 {
				vars[random.Intn(len(vars))].SetBase(random.Intn(1000))
			} else {
				c.Set(500+random.Intn(4), random.Intn(1000))
			}
		}
		got := used.Snapshot(driver.Source{Comp: c, Frame: frame}, false)
		want := NewReplica(store, enc).Snapshot(driver.Source{Comp: c, Frame: frame}, false)
		if !identicalVars(got, want) || !identicalStates(got.States, want.States) {
			t.Fatalf("frame %d: vars %v states %v, a new Replica's %v %v", frame, got.Vars.Flat(), got.States.Flat(), want.Vars.Flat(), want.States.Flat())
		}
		most = max(most, got.Vars.Len())
	}
	if most < 5 {
		t.Fatalf("at most %d variables in a snapshot, so nothing is checked", most)
	}
}
