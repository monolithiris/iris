// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// tickRoster is a Roster whose tick the test sets.
type tickRoster struct{ tick *int }

func (r tickRoster) Viewers() []Viewer { return nil }
func (r tickRoster) Bodies() []Body    { return nil }
func (r tickRoster) Tick() int         { return *r.tick }
func (r tickRoster) Label() string     { return "test" }

// Catches: a reel key whose snapshot, put together from its node, is not the one the viewer's client held, entry for entry and to
// the bit: a kill cam or Play of the Game that opens with other states than the live match had. The snapshots go through what
// Replica.settle makes: a table shared with the last one, one entry changed, an instance gone, a whole new table, a NaN, -0 for 0,
// a binding's priority, a viewer's left copy beside the tick's snapshot, and more ticks than keyAnchor.
func TestAReelKeyIsTheSnapshotItNames(t *testing.T) {
	tick := 0
	o := &Observers{roster: tickRoster{&tick}}
	vars := func(values ...any) driver.Table[driver.VarKey, driver.SnapVar] {
		out := driver.Table[driver.VarKey, driver.SnapVar]{}
		for i, v := range values {
			out = append(out, driver.Entry[driver.VarKey, driver.SnapVar]{Key: driver.VarKey{i / 3, i}, Value: driver.SnapVar{Value: v}})
		}
		return out
	}
	states := func(active ...bool) driver.Table[driver.StateKey, driver.StateInfo] {
		out := driver.Table[driver.StateKey, driver.StateInfo]{}
		for i, on := range active {
			out = append(out, driver.Entry[driver.StateKey, driver.StateInfo]{Key: driver.StateKey{1 + i/2, i}, Value: driver.StateInfo{Class: "Wait", Active: on}})
		}
		return out
	}
	with := func(table driver.SnapTable[driver.VarKey, driver.SnapVar], at int, v any) driver.SnapTable[driver.VarKey, driver.SnapVar] {
		out := slices.Clone(table.Flat())
		out[at].Value.Value = v
		return driver.TableOf(out)
	}
	base := &driver.Snapshot{Vars: driver.TableOf(vars(1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0, 11.0, 12.0, 13.0, 14.0, 15.0, 16.0, 17.0, 18.0, 19.0, 20.0, 21.0, 22.0, 23.0, 24.0)),
		States: driver.TableOf(states(true, false, true, false, true, false, true, false, true, false, true, false))}
	var steps []*driver.Snapshot
	steps = append(steps, base)
	steps = append(steps, &driver.Snapshot{Vars: base.Vars, States: base.States})                // the tables shared
	steps = append(steps, &driver.Snapshot{Vars: with(base.Vars, 2, 30.0), States: base.States}) // one entry
	steps = append(steps, &driver.Snapshot{Vars: with(steps[2].Vars, 5, math.NaN()), States: driver.TableOf(states(true, true, true, false, true, false, true, false, true, false, true, false))})
	steps = append(steps, &driver.Snapshot{Vars: with(steps[3].Vars, 0, math.Copysign(0, -1)), States: steps[3].States})
	bound := slices.Clone(steps[4].Vars.Flat())
	bound[1].Value.Bindings = []statescript.Binding{{Instance: 1, State: 2, Priority: 0}}
	steps = append(steps, &driver.Snapshot{Vars: driver.TableOf(bound), States: steps[4].States})
	rebound := slices.Clone(bound)
	rebound[1].Value.Bindings = []statescript.Binding{{Instance: 1, State: 2, Priority: math.Copysign(0, -1)}}
	steps = append(steps, &driver.Snapshot{Vars: driver.TableOf(rebound), States: steps[5].States})
	steps = append(steps, &driver.Snapshot{Vars: driver.TableOf(rebound[:21]), States: driver.TableOf(steps[6].States.Flat()[:11])}) // an instance gone
	steps = append(steps, &driver.Snapshot{Vars: driver.TableOf(vars(9.0, 9.0, 9.0, 9.0, 9.0, 9.0))})                                // a whole new table
	for i := range 3 * keyAnchor {
		last := steps[len(steps)-1]
		steps = append(steps, &driver.Snapshot{Vars: with(last.Vars, i%6, float64(i)), States: last.States})
	}
	type key struct {
		node *keyNode
		snap *driver.Snapshot
	}
	var keys []key
	ofStep := map[int]*keyNode{}
	for i, snap := range steps {
		tick = i
		ofStep[i] = o.keyNodeOf(7, snap)
		keys = append(keys, key{ofStep[i], snap})
		if i%5 == 0 { // a viewer's left copy of the tick's snapshot, and the tick's own again after it
			left := &driver.Snapshot{Vars: snap.Vars, States: driver.TableOf(states(false, false, false))}
			keys = append(keys, key{o.keyNodeOf(7, left), left}, key{o.keyNodeOf(7, snap), snap})
		}
	}
	copies := map[*driver.Snapshot]*driver.Snapshot{} // each snapshot's tables as made, to find one a key put together wrote into
	for _, k := range keys {
		copies[k.snap] = &driver.Snapshot{Vars: driver.TableOf(slices.Clone(k.snap.Vars.Flat())), States: driver.TableOf(slices.Clone(k.snap.States.Flat()))}
	}
	used := &keyRoom{} // the room of every key's snapshot, as Full's
	for i, k := range keys {
		checkKeyNode(k.node.snapshot(), k.snap) // panics on any difference
		checkKeyNode(k.node.snapshotIn(used), k.snap)
		if n := k.node; len(n.block.nodes) > keyAnchor || &n.block.nodes[n.at] != n || n.prev >= n.at || (n.prev < 0) != (n.varTable().whole && n.stateTable().whole && n.prev == -1) {
			t.Errorf("key %d: node %d of %d, the one before it %d", i, n.at, len(n.block.nodes), n.prev)
		}
	}
	for _, k := range keys { // a snapshot's tables are the live replica's: putting a key together never writes them
		checkKeyNode(copies[k.snap], k.snap)
	}
	// -0 and 0 are two on the wire, and so are two binding priorities with other bits; a NaN is never kept from before (identical
	// refuses it), so step 4 has it again beside the -0
	if vars := ofStep[4].varTable(); vars.whole || len(vars.edits) != 2 || vars.edits[0].Key != (driver.VarKey{0, 0}) || vars.edits[1].Key != (driver.VarKey{1, 5}) {
		t.Errorf("-0 for 0 beside a NaN: %+v", vars)
	}
	// an instance gone is its keys gone, not the whole table again
	if vars, states := ofStep[7].varTable(), ofStep[7].stateTable(); vars.whole || len(vars.gone) != 3 || states.whole || len(states.gone) != 1 {
		t.Errorf("an instance gone: variables whole %v gone %v, states whole %v gone %v", vars.whole, vars.gone, states.whole, states.gone)
	}
	if got := ofStep[6].snapshot().Vars.Flat()[1].Value.Bindings[0].Priority; !math.Signbit(got) {
		t.Errorf("the binding's -0 priority came back as %v", got)
	}
	if vars, states := ofStep[1].varTable(), ofStep[1].stateTable(); ofStep[1] != ofStep[0] && (vars.edits != nil || states.edits != nil || vars.whole || states.whole) {
		t.Errorf("shared tables: %+v %+v", vars, states)
	}
	// the block is full of nodes where the next begins, and the first of a body has room for few
	if a, b := ofStep[len(steps)-1].block, ofStep[0].block; cap(a.nodes) != keyAnchor || cap(b.nodes) != 4 || len(b.nodes) != 4 {
		t.Errorf("%d places in the last block; %d nodes of %d in the first", cap(a.nodes), len(b.nodes), cap(b.nodes))
	}
}

// Every kind of value comes back from a node as it was, type and all, nil lists told from empty ones; and every field of a variable, a
// state, a payload item and a binding does, one added later too.
func TestAKeyNodeGivesEveryFieldBack(t *testing.T) {
	values := []any{nil, false, true, 0, -7, math.MaxInt, math.MinInt, 0.0, math.Copysign(0, -1), math.Inf(1), 1e-300, "", "a", "a", expr.Asset{GUID: math.MaxUint64},
		expr.Entity{ID: math.MaxUint32}, expr.Entity{ID: 5, Eye: true}, expr.Vec3{X: 1, Y: math.Copysign(0, -1), Z: 3}, expr.Handle{Kind: 1, Instance: -2, State: 3, Extra: 4},
		expr.Color(math.MaxUint32), expr.Array{1, "b"}, expr.Map{Items: []expr.MapItem{{Key: 1, Value: 2.0}}}, &expr.ClientText{Text: "c"}, int32(3), []int{4}}
	snap := &driver.Snapshot{Instances: map[int]driver.InstanceInfo{3: {Graph: 4}}}
	vars, states := driver.Table[driver.VarKey, driver.SnapVar]{}, driver.Table[driver.StateKey, driver.StateInfo]{}
	for i, v := range values {
		items := []driver.PayloadItem{{Name: "x", Value: v}, {Name: "", Value: i}}
		vars = append(vars, driver.Entry[driver.VarKey, driver.SnapVar]{Key: driver.VarKey{-1 + i, i << 20}, Value: driver.SnapVar{Value: v}})
		states = append(states, driver.Entry[driver.StateKey, driver.StateInfo]{Key: driver.StateKey{i, -i}, Value: driver.StateInfo{Payload: items, Join: items[:i%2]}})
	}
	vars[0].Value.Bindings = []statescript.Binding{}
	states[1].Value = driver.StateInfo{Payload: []driver.PayloadItem{}}
	filled := func(of any) {
		v := reflect.ValueOf(of).Elem()
		for i := range v.NumField() {
			switch f := v.Field(i); f.Kind() {
			case reflect.Bool:
				f.SetBool(true)
			case reflect.Int:
				f.SetInt(int64(100 + i))
			case reflect.Float64:
				f.SetFloat(float64(i) + 0.5)
			case reflect.String:
				f.SetString("text")
			case reflect.Interface:
				f.Set(reflect.ValueOf("value"))
			case reflect.Slice:
				f.Set(reflect.MakeSlice(f.Type(), 1, 1))
			default:
				t.Fatalf("%s.%s: a field of a kind this test does not fill", v.Type(), v.Type().Field(i).Name)
			}
		}
	}
	filled(&vars[1].Value)
	filled(&vars[1].Value.Bindings[0])
	filled(&states[2].Value)
	filled(&states[2].Value.Payload[0])
	snap.Vars, snap.States = driver.TableOf(vars), driver.TableOf(states)
	tick := 1
	o := &Observers{roster: tickRoster{&tick}}
	first := o.keyNodeOf(7, snap)
	one := slices.Clone(vars)
	one[4].Value.Value = 8
	second := o.keyNodeOf(7, &driver.Snapshot{Instances: maps.Clone(snap.Instances), Vars: driver.TableOf(one), States: snap.States})
	used := &keyRoom{}
	for i, n := range []*keyNode{first, second} {
		second.snapshotIn(used)
		got := n.snapshotIn(used)
		if want := [2]driver.Table[driver.VarKey, driver.SnapVar]{vars, one}[i]; !reflect.DeepEqual(got.Vars.Flat(), want) || !reflect.DeepEqual(got.States.Flat(), states) {
			t.Errorf("node %d came back as %+v, %+v", i, got.Vars.Flat(), got.States.Flat())
		}
		if !maps.Equal(got.Instances, snap.Instances) {
			t.Errorf("node %d: instances %v", i, got.Instances)
		}
	}
	if len(first.block.sets) != 1 {
		t.Errorf("%d sets of the same instances", len(first.block.sets))
	}
	first.end, first.keyed = 16, true
	later := first.again(32)
	if later == nil || later == first || later.end != 32 || first.end != 16 || first.again(32) != later || &later.block.nodes[later.at] != later {
		t.Errorf("a later key of the first node: %+v", later)
	} else if got := later.snapshot(); !reflect.DeepEqual(got.Vars.Flat(), vars) || !reflect.DeepEqual(got.States.Flat(), states) {
		t.Errorf("a later key of the first node came back as %+v", got)
	}
	if first.again(48) == nil || first.again(64) != nil {
		t.Error("a full block has a place, or one with a place has none")
	}
}
