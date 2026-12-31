// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"maps"
	"math/rand"
	"reflect"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// oldVars and oldStates are deltaFrame.vars and states as they were, over one map of all the keys: the reference for the walk that
// visits each key once without it.
func oldVars(d *deltaFrame) {
	touchedVars := map[driver.VarKey]bool{}
	for key := range d.touched {
		if key.Kind == driver.KindVar {
			touchedVars[driver.VarKey{key.A, key.B}] = true
		}
	}
	varKeys := map[driver.VarKey]bool{}
	for _, e := range d.snap.Vars.Flat() {
		varKeys[e.Key] = true
	}
	for _, e := range d.base.Vars.Flat() {
		varKeys[e.Key] = true
	}
	for k := range touchedVars {
		varKeys[k] = true
	}
	for key := range varKeys {
		oldAddVar(d, key, touchedVars)
	}
}

func oldStates(d *deltaFrame) {
	touchedStates := map[driver.StateKey]bool{}
	for key := range d.touched {
		if key.Kind == driver.KindState {
			touchedStates[driver.StateKey{key.A, key.B}] = true
		}
	}
	stateKeys := map[driver.StateKey]bool{}
	for _, e := range d.snap.States.Flat() {
		stateKeys[e.Key] = true
	}
	for _, e := range d.base.States.Flat() {
		stateKeys[e.Key] = true
	}
	for k := range touchedStates {
		stateKeys[k] = true
	}
	for key := range stateKeys {
		oldAddState(d, key, touchedStates)
	}
}

func oldAddVar(d *deltaFrame, key driver.VarKey, touchedVars map[driver.VarKey]bool) {
	owner, id := key[0], key[1]
	if _, listed := d.snap.Instances[owner]; owner != 0 && !listed {
		return
	}
	now, _ := d.snap.Vars.Get(key)
	was, _ := d.base.Vars.Get(key)
	if expr.Same(now.Value, was.Value) && !touchedVars[key] {
		return
	}
	d.keys[driver.Key{Kind: driver.KindVar, A: owner, B: id}] = true
	wireVar := statescript.VarWire{Value: now.Value, Bindings: now.Bindings, Remote: true}
	if owner == 0 {
		d.entity[id] = wireVar
	} else {
		d.wire(owner).Vars[id] = wireVar
	}
}

func oldAddState(d *deltaFrame, key driver.StateKey, touchedStates map[driver.StateKey]bool) {
	owner, index := key[0], key[1]
	if _, listed := d.snap.Instances[owner]; !listed {
		return
	}
	now, nowOK := d.snap.States.Get(key)
	was, wasOK := d.base.States.Get(key)
	nowRef, wasRef := &now, &was
	if !nowOK {
		nowRef = nil
	}
	if !wasOK {
		wasRef = nil
	}
	if sameState(nowRef, wasRef) && !touchedStates[key] {
		return
	}
	var state statescript.StateWire
	if !nowOK {
		class := d.graphs[owner].State(index).Class
		if d.r.encoder.Codecs.IsSTEC(class) {
			return
		}
		state = statescript.StateWire{Class: class}
	} else {
		state = statescript.StateWire{Class: now.Class, Active: now.Active, Payload: driver.PayloadMap(now.Payload)}
	}
	d.keys[driver.Key{Kind: driver.KindState, A: owner, B: index}] = true
	d.wire(owner).States[index] = state
}

// Every key of the union goes through the comparison once: the delta has the same keys and the same wires as the walk over the union.
func TestADeltaVisitsEveryKeyAsTheUnionDid(t *testing.T) {
	encoder := &statescript.Encoder{Codecs: &codecs.Table{}}
	node := &graph.Node{Class: "STUStatescriptStateX"}
	g := &graph.Graph{States: []*graph.Node{node, node, node, node, node, node}}
	r := rand.New(rand.NewSource(174))
	replica := &Replica{encoder: encoder}
	sharing := &Replica{encoder: encoder, shared: map[*driver.Snapshot]*snapShared{}}
	for round := 0; round < 3000; round++ {
		snap := randomSnapshot(r)
		base := randomSnapshot(r)
		touched := driver.Carried{}
		for i := r.Intn(6); i > 0; i-- {
			kind := []driver.KeyKind{driver.KindVar, driver.KindState, driver.KindInstance, driver.KindRM}[r.Intn(4)]
			touched[driver.Key{Kind: kind, A: r.Intn(4), B: r.Intn(6)}]++
		}
		frame := func(replica *Replica) *deltaFrame {
			graphs := statescript.Graphs{}
			for id := range snap.Instances {
				graphs[id] = g
			}
			return &deltaFrame{
				r: replica, graphs: graphs, snap: snap, base: base, touched: touched, stream: driver.NewStream(1), // no instance known
				wires: map[int]*statescript.InstanceWire{}, keys: driver.KeySet{}, entity: map[int]statescript.VarWire{}, retired: map[int]driver.InstanceInfo{},
			}
		}
		was := frame(replica)
		oldVars(was)
		oldStates(was)
		// on its own, and twice over a shared comparison (the second viewer of a snapshot takes the first's)
		for _, now := range []*deltaFrame{frame(replica), frame(sharing), frame(sharing)} {
			now.vars()
			now.states()
			if !maps.Equal(now.keys, was.keys) {
				t.Fatalf("round %d: keys %v, the union's %v", round, now.keys, was.keys)
			}
			if !reflect.DeepEqual(now.entity, was.entity) || !reflect.DeepEqual(wireContents(now), wireContents(was)) {
				t.Fatalf("round %d: the wires differ", round)
			}
		}
		if len(sharing.shared[snap].diffs) != 1 {
			t.Fatalf("round %d: %d comparisons kept for one base", round, len(sharing.shared[snap].diffs))
		}
	}
}

// The short ways of pyEqual answer as the printed forms do.
func TestPyEqualAnswersAsThePrintedForms(t *testing.T) {
	type named string
	values := []any{nil, "", "a", "b", "<nil>", "1", "true", true, false, 0, 1, 1.0, 0.5, []int{1}, []string{"a"}, map[string]int{"a": 1}, named("a"), named("<nil>"), (*int)(nil), uint64(1), int32(1)}
	for _, a := range values {
		for _, b := range values {
			_, aNumber := driver.PayloadNumber(a)
			_, bNumber := driver.PayloadNumber(b)
			if aNumber || bNumber {
				continue // those never print
			}
			if got, want := pyEqual(a, b), fmt.Sprint(a) == fmt.Sprint(b); got != want {
				t.Errorf("pyEqual(%#v, %#v) = %v, the printed forms say %v", a, b, got, want)
			}
		}
	}
}

func wireContents(d *deltaFrame) map[int][2]any {
	out := map[int][2]any{}
	for id, w := range d.wires {
		out[id] = [2]any{w.Vars, w.States}
	}
	return out
}

func randomSnapshot(r *rand.Rand) *driver.Snapshot {
	snap := &driver.Snapshot{Instances: map[int]driver.InstanceInfo{}}
	for i := r.Intn(4); i > 0; i-- {
		snap.Instances[1+r.Intn(3)] = driver.InstanceInfo{}
	}
	for i := r.Intn(8); i > 0; i-- {
		snap.Vars.Set(driver.VarKey{r.Intn(4), r.Intn(6)}, driver.SnapVar{Value: float64(r.Intn(3))})
	}
	for i := r.Intn(8); i > 0; i-- {
		snap.States.Set(driver.StateKey{r.Intn(4), r.Intn(6)}, driver.StateInfo{Class: "STUStatescriptStateX", Active: r.Intn(2) == 0, Payload: []runtime.PayloadItem{{Name: "n", Value: float64(r.Intn(2))}}})
	}
	return snap
}

// Catches: the shared runs of withStates losing, doubling or misplacing a state against the table copied whole: for owners the
// snapshot lost (between, before and after its own), and for one it still has.
func TestWithStatesIsTheWholeTablesCopy(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	random := func(owners, most int) driver.Table[driver.StateKey, driver.StateInfo] {
		var out driver.Table[driver.StateKey, driver.StateInfo]
		for i := r.Intn(most); i > 0; i-- {
			out.Set(driver.StateKey{2*r.Intn(6) + owners, r.Intn(40)}, driver.StateInfo{Class: "STUStatescriptStateX", Active: r.Intn(2) == 0})
		}
		return out
	}
	shared := 0
	for round := range 3000 {
		states := random(0, 120)
		put := random(1, 30) // owners the snapshot has none of
		if round%4 == 0 {
			put = random(0, 5)
		}
		settled := driver.TableOfRuns(ownerRuns(states, nil, runPiece))
		got, want := withStates(settled, put), withStates(driver.TableOf(states), put)
		if !reflect.DeepEqual(got.Flat(), want.Flat()) && got.Len()+want.Len() > 0 {
			t.Fatalf("round %d: %v, want %v", round, got.Flat(), want.Flat())
		}
		if got.Runs() != nil {
			shared++
		}
	}
	if shared < 2000 {
		t.Errorf("only %d tables shared their runs", shared)
	}
}
