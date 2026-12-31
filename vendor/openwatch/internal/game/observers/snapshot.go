// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// serverOnlyKept is an entity's serverOnly and the graphs it came from.
type serverOnlyKept struct {
	instanceSetID uint64
	graphs        []*graph.Graph
	found         map[int]bool
	entity        driver.VarSegment // what Snapshot put of the entity's variables
	// entityVars is what varFilter.add put of each entity variable, by its place in EntityVarsByID, when the segment did not hold
	entityVars []varPut
	// rows and instances are what the snapshots of the entity read of its instances, and the map made of them: no writer touches a
	// snapshot's Instances once it is made (deltaFrame.left copies), so snapshots share the map while the rows stay.
	rows      []instanceRow
	instances map[int]driver.InstanceInfo
	last      *driver.Snapshot // the last snapshot kept (Replica.Keep, Replica.reuse)
	share     snapShared       // what the viewers of the tick's snapshot share
	draft     snapDraft
	// room is the snapshot being taken (settle). It is each entity's own, so that most of what a snapshot puts stands there already
	// and is not written again: while the garbage collector marks, each pointer written costs about 0.1 us (the old and the new
	// object are marked).
	room driver.Snapshot
	// stirred: since last was taken a count changed or a segment was made anew; moved: the instances did (instancesChanged)
	stirred, moved bool
	// counts are each row's instance's change count (runtime.Instance.Changes), entityChanges and structure the entity's, at the last
	// snapshot's end (instancesChanged): while they hold, a variable segment that holds is the one that snapshot put
	counts                   []uint64
	entityChanges, structure uint64
}

// instanceRow is one instance as a snapshot and its graphs have it.
type instanceRow struct {
	id, parentID, parentState int
	hasParent                 bool
	owner                     uint32
	graph                     *graph.Graph
	proxy                     *runtime.State
}

func rowOf(inst *runtime.Instance) instanceRow {
	row := instanceRow{id: inst.ID, owner: driver.WireOwner(inst), graph: inst.Graph, proxy: inst.IndexProxy}
	if inst.Parent != nil {
		row.parentID, row.parentState, row.hasParent = inst.Parent.ID, inst.ParentState, true
	}
	return row
}

// instancesChanged brings rows and instances up to the entity's instances, the for-each scopes left out (Snapshot), and reports whether
// they differed; still, whether besides no variable of them or of the entity changed since the last call (counts).
func (k *serverOnlyKept) instancesChanged(src driver.Source) (moved, still bool) {
	instances := src.Comp.Instances()
	same, at := k.instances != nil, 0
	still = k.entityChanges == src.Comp.EntityChanges() && k.structure == src.Comp.Structure
	k.entityChanges, k.structure = src.Comp.EntityChanges(), src.Comp.Structure
	for _, inst := range instances {
		if inst.Unsent() || !same {
			continue
		}
		same = at < len(k.rows) && k.rows[at] == rowOf(inst)
		if same {
			still = still && k.counts[at] == inst.Changes()
			k.counts[at] = inst.Changes()
		}
		at++
	}
	if same && at == len(k.rows) {
		return false, still
	}
	k.rows, k.counts = k.rows[:0], k.counts[:0]
	k.instances = make(map[int]driver.InstanceInfo, len(instances))
	for _, inst := range instances {
		if inst.Unsent() {
			continue
		}
		row := rowOf(inst)
		k.rows, k.counts = append(k.rows, row), append(k.counts, inst.Changes())
		var parent *[2]int
		if row.hasParent {
			parent = &[2]int{row.parentID, row.parentState}
		}
		k.instances[inst.ID] = driver.InstanceInfo{Graph: inst.Graph.Index, Parent: parent, Owner: row.owner, IndexProxy: driver.IndexProxyOf(inst)}
	}
	return true, false
}

// keep takes the union of the graphs' server-only variables for the entity's variables.
func (r *Replica) keep(comp *runtime.Component, instances []*runtime.Instance) *serverOnlyKept {
	id := comp.InstanceSetID()
	kept := r.kept[comp.Entity]
	if kept != nil && kept.instanceSetID == id {
		return kept
	}
	if kept == nil {
		if r.helper {
			panic("observers: a helper's snapshot would add to the kept map the other threads read")
		}
		if r.kept == nil {
			r.kept = map[uint32]*serverOnlyKept{}
		}
		kept = &serverOnlyKept{}
		r.kept[comp.Entity] = kept
	}
	kept.instanceSetID = id
	kept.entity = driver.VarSegment{} // a replacement component can have the same variable counters
	clear(kept.entityVars)            // and holds other variables: the old ones are not kept alive
	if slices.EqualFunc(kept.graphs, instances, func(g *graph.Graph, inst *runtime.Instance) bool { return g == inst.Graph }) {
		return kept
	}
	kept.graphs = kept.graphs[:0]
	clear(kept.found)
	for _, inst := range instances {
		kept.graphs = append(kept.graphs, inst.Graph)
		for id := range driver.ServerOnlyOf(inst.Graph) {
			if kept.found == nil {
				kept.found = map[int]bool{}
			}
			kept.found[id] = true
		}
	}
	return kept
}

// Snapshot is the entity as other clients should have it: every instance, every value (bindings only to chases told once) and the
// remote states that are on (or StEC states that ran), which the frames then carry (runtime.Component.Sending).
//
// While no count changed since the entity's last kept snapshot (instancesChanged's still) and every variable segment held, that snapshot
// holds the same unlinked values: only what changes with no count is compared with it, the linked variables (read again here) and the
// states' payloads (all of them), and with none different it is the last one itself, with no sort or whole compare (settle).
func (r *Replica) Snapshot(src driver.Source, hold bool) *driver.Snapshot {
	return r.Keep(src, r.Draft(src, hold))
}

// Draft is Snapshot for this tick alone: the entity's next Draft writes over it, so a caller that lets anything hold it takes Keep's
// answer first. Most ticks send nothing of most bodies (Observers.frames' lazy wait).
func (r *Replica) Draft(src driver.Source, hold bool) *driver.Snapshot {
	defer src.Comp.Sending()
	// taken in the room and copied only where it differs from the entity's last (settle)
	instances := src.Comp.Instances()
	kept := r.keep(src.Comp, instances)
	snap := &kept.room
	snap.K, snap.VarRuns = src.Frame, snap.VarRuns[:0]
	sv, ss := snap.Vars.Edit(), snap.States.Edit() // the room's, always one Table each
	*sv, *ss = (*sv)[:0], (*ss)[:0]
	r.chasing = false
	vars := varFilter{snap: snap, skip: kept.found, comp: src.Comp, under: &r.underRoom}
	last := kept.last
	quiet, remade := last != nil, false // quiet: no difference from last found yet
	// The entity's first: owner 0 sorts before every instance, so the room is in order as it fills (BodyScript.capture). What they read is
	// the instances' graphs and NotSent, which reads only them too.
	varsFrom, notSent := snap.Vars.Len(), src.NotSent != nil
	if kept.entity.HoldsEntity(src.Comp, notSent) && !driver.SnapCheck() {
		driver.AppendVars(sv, kept.entity.Entries())
		keptEnd := snap.Vars.Len()
		for _, v := range kept.entity.Linked() {
			if !notSent || !src.NotSent(v.ID) {
				vars.add(0, v, nil)
			}
		}
		quiet = quiet && varsIn((*sv)[keptEnd:], last.Vars)
		if snap.Vars.Len() != keptEnd {
			(*sv)[varsFrom:].SortRun()
		}
		kept.entity.StampRun(snap, 0)
	} else {
		quiet, remade = false, true
		entityVars := src.Comp.EntityVarsByID()
		if len(kept.entityVars) != len(entityVars) {
			kept.entityVars = make([]varPut, len(entityVars))
		}
		runtime.FetchVars(entityVars)
		for i, v := range entityVars {
			if !notSent || !src.NotSent(v.ID) {
				vars.addKept(0, v, nil, &kept.entityVars[i])
			}
		}
		held := driver.SnapCheck() && kept.entity.HoldsEntity(src.Comp, notSent)
		if held {
			kept.entity.CheckEntity(src.Comp, (*sv)[varsFrom:])
		}
		fresh := driver.KeepEntityVars(src.Comp, (*sv)[varsFrom:], notSent, kept.entity)
		if held {
			fresh.KeepStamp(kept.entity)
		}
		kept.entity = fresh
		fresh.StampRun(snap, 0)
	}
	for _, inst := range instances {
		if inst.Unsent() { // a section child no mirror names (runtime.Instance.Told), or:
			// A for-each element's scope: each client makes its own (runtime.CreateScope), as BodyScript.capture skips
			// them. writes the descriptor's u16 at the parent state instance +0x1c8 (by parent
			// state index); in a For each item (STUStatescriptStateForEachValue) that is its member's, so ending the state
			// calls a broken.
			continue
		}
		varsFrom, statesFrom := snap.Vars.Len(), snap.States.Len()
		cache, _ := inst.RemoteCache.(*remoteInstanceCache)
		if cache == nil {
			cache = &remoteInstanceCache{}
			inst.RemoteCache = cache
		}
		kept := cache.vars
		if kept != (driver.VarSegment{}) && kept.Holds(inst) && !driver.SnapCheck() {
			driver.AppendVars(sv, kept.Entries())
			keptEnd := snap.Vars.Len()
			for _, v := range kept.Linked() { // their linked states' outputs change with no write
				if !driver.OwnerBound(inst, v) {
					vars.add(inst.ID, v, inst.Graph)
				}
			}
			quiet = quiet && varsIn((*sv)[keptEnd:], last.Vars)
			if snap.Vars.Len() != keptEnd {
				(*sv)[varsFrom:].SortRun()
			}
			kept.StampRun(snap, inst.ID)
		} else {
			quiet, remade = false, true
			instVars := inst.VarsByID()
			if len(cache.puts) != len(instVars) {
				cache.puts = make([]varPut, len(instVars))
			}
			for i, v := range instVars {
				if !driver.OwnerBound(inst, v) {
					vars.addKept(inst.ID, v, inst.Graph, &cache.puts[i])
				}
			}
			held := driver.SnapCheck() && kept != (driver.VarSegment{}) && kept.Holds(inst)
			if held {
				kept.Check(inst, (*sv)[varsFrom:])
			}
			fresh := driver.KeepVars(inst, (*sv)[varsFrom:], kept)
			if held {
				fresh.KeepStamp(kept)
			}
			cache.vars = fresh
			fresh.StampRun(snap, inst.ID)
		}
		r.remoteStates(src, snap, inst, hold, cache)
		(*ss)[statesFrom:].SortRun()
		quiet = quiet && statesIn((*ss)[statesFrom:], last.States)
	}
	moved, still := kept.instancesChanged(src)
	if moved {
		kept.share.graphs = nil
	}
	kept.moved, kept.stirred = kept.moved || moved, kept.stirred || remade || !still
	// every entry of the room is the last's (its segments' and the ones compared), so with as many it holds what the last does
	again := quiet && !kept.stirred && !kept.moved && snap.Vars.Len() == last.Vars.Len() && snap.States.Len() == last.States.Len()
	if !again {
		sv.SortRuns(&r.varRoom)
		driver.SortVarRuns(snap)
		ss.SortRuns(&r.stateRoom)
	}
	return r.settle(kept, again)
}

// varsIn reports whether every variable of run is in t, identical (identicalVars of one key).
func varsIn(run driver.Table[driver.VarKey, driver.SnapVar], t driver.SnapTable[driver.VarKey, driver.SnapVar]) bool {
	for _, e := range run {
		v, ok := t.Get(e.Key)
		if !ok || !driver.SameBindings(e.Value.Bindings, v.Bindings) || !identical(e.Value.Value, v.Value) {
			return false
		}
	}
	return true
}

// statesIn reports whether the states of run, sorted, are in t in a row, identical (identicalStates of their keys).
func statesIn(run driver.Table[driver.StateKey, driver.StateInfo], all driver.SnapTable[driver.StateKey, driver.StateInfo]) bool {
	if len(run) == 0 {
		return true
	}
	c := all.CursorAt(run[0].Key) // across the runs a settled table cut the owner's into (runPiece)
	for i := range run {
		if c.Done() {
			return false
		}
		x, y := &run[i], c.At()
		c.Next()
		if x.Key != y.Key || x.Value.Active != y.Value.Active || x.Value.Class != y.Value.Class ||
			!identicalItems(x.Value.Payload, y.Value.Payload) || !identicalItems(x.Value.Join, y.Value.Join) {
			return false
		}
	}
	return true
}

// snapDraft is an entity's snapshot of a tick (Draft) and the room its tables are written in: the runs that are not the last kept
// snapshot's lie in vars and states in a row, as Keep finds them again. MEASURED 2026-12-28, e2e TestPerfFight at 60 s, by the
// profile: the bodies' snapshots 55 to 41 KB a tick, the mode entity's 17 to 7.
type snapDraft struct {
	snap      driver.Snapshot
	vars      driver.Table[driver.VarKey, driver.SnapVar]
	states    driver.Table[driver.StateKey, driver.StateInfo]
	varRuns   []driver.Table[driver.VarKey, driver.SnapVar]
	stateRuns []driver.Table[driver.StateKey, driver.StateInfo]
	stamps    []driver.RunStamp
}

// Keep is snap as one that streams and reels may hold: a Draft of the entity's is copied, any other answered as it is.
func (r *Replica) Keep(src driver.Source, snap *driver.Snapshot) *driver.Snapshot {
	kept := r.kept[src.Comp.Entity]
	if kept == nil || snap != &kept.draft.snap {
		return snap
	}
	d := &kept.draft
	out := &driver.Snapshot{K: snap.K, Instances: snap.Instances, VarRuns: snap.VarRuns, Vars: snap.Vars, States: snap.States}
	if kept.last == nil || !snap.Vars.Same(kept.last.Vars) {
		out.Vars, out.VarRuns = keepRuns(snap.Vars, d.vars), slices.Clone(snap.VarRuns)
	}
	if kept.last == nil || !snap.States.Same(kept.last.States) {
		out.States = keepRuns(snap.States, d.states)
	}
	if r.reuse {
		kept.last, kept.moved, kept.stirred, kept.share.ofLast = out, false, false, true
	}
	if r.shared != nil {
		r.shared[out] = &kept.share
	}
	return out
}

// keepRuns is t with its runs that lie in block, a draft's, copied into one of their own.
func keepRuns[K ~[2]int, V any](t driver.SnapTable[K, V], block driver.Table[K, V]) driver.SnapTable[K, V] {
	if t.Runs() == nil { // edited since into a table of its own (match.modeAdjust)
		return t
	}
	runs, own := slices.Clone(t.Runs()), slices.Clone(block)
	at := 0
	for i, run := range runs {
		// a run written since (SnapTable.Set) is its own, and has the place of the one it was copied from
		for at < len(block) && keyBefore(block[at].Key, run[0].Key) {
			at++
		}
		if at < len(block) && &run[0] == &block[at] {
			runs[i] = own[at : at+len(run) : at+len(run)]
		}
	}
	return driver.TableOfRuns(runs)
}

// settle is the snapshot in the room as the tick's: the draft, or the last one kept when nothing changed. A table that holds exactly what the entity's last snapshot's does is that one's, a
// changed one shares the last one's runs that did not change (shareRuns), and a snapshot with nothing changed is the last one itself: nothing writes a kept snapshot's tables (Replica.reuse keeps the one
// that does off this), and every comparison of two snapshots answers for one as it does for two equal ones, because identical refuses
// what such a comparison could find different from itself (a NaN, a value expr.Same does not know). K alone is written: it is read only
// as the snapshot is taken (SnapshotTracer). again: Snapshot found the room the last one's already, unsorted.
func (r *Replica) settle(kept *serverOnlyKept, again bool) *driver.Snapshot {
	room, last := &kept.room, kept.last
	sameVars := again || last != nil && identicalVars(room, last)
	sameStates := again || last != nil && identicalStates(room.States, last.States)
	out := last
	if last != nil && !kept.moved && sameVars && sameStates {
		last.K = room.K
		kept.stirred = false
	} else {
		d := &kept.draft
		out = &d.snap
		*out = driver.Snapshot{K: room.K, Instances: kept.instances}
		var lastVars driver.SnapTable[driver.VarKey, driver.SnapVar]
		var lastStates driver.SnapTable[driver.StateKey, driver.StateInfo]
		if last != nil {
			lastVars, lastStates = last.Vars, last.States
		}
		if sameVars {
			out.Vars, out.VarRuns = last.Vars, last.VarRuns
		} else {
			out.Vars, d.varRuns, d.vars = shareRuns(room.Vars.Flat(), lastVars, identicalVar, runPiece, d.varRuns, d.vars)
			out.VarRuns = append(d.stamps[:0], room.VarRuns...)
			d.stamps = out.VarRuns
		}
		if sameStates {
			out.States = last.States
		} else {
			out.States, d.stateRuns, d.states = shareRuns(room.States.Flat(), lastStates, sameKeyState, runPiece, d.stateRuns, d.states)
		}
	}
	// the activity's text reads the instances and the states alone, so it stays through a tick that changed variables only
	sameActivity := last != nil && !kept.moved && sameStates
	kept.share.hasActivity = kept.share.hasActivity && kept.share.ofLast && sameActivity
	kept.share.ofLast = sameActivity
	if r.shared != nil {
		for _, d := range kept.share.diffs { // the share alone held them, for its snapshot's frames (diffOf)
			r.diffRooms = append(r.diffRooms, d)
		}
		clear(kept.share.diffs)
		r.keepKeys(kept.share.frames)
		clear(kept.share.frames)
		clear(kept.share.sames)
		kept.share.frames, kept.share.sames = kept.share.frames[:0], kept.share.sames[:0]
		r.shared[out] = &kept.share
	}
	return out
}

// shareRuns is room's entries as runs of one owner (Key[0]) each, for a tick's snapshot, with the lists it is made in, list and block,
// written over: a run identical (same) to the last
// table's run of that owner is that run, which nothing writes once settled, and the others are copied, into block. Settled
// copies changed about a tenth of their entries, in a few of their owners' runs (MEASURED 2026-12-19: 41% of the variables
// and 34% of the states were in a run that changed), and copied whole they were a fifth of what a fight allocated. piece, when
// not 0, cuts an owner's run into runs of at most that many entries, so a change copies its piece alone; a run is matched to the
// last table's by its first key.
func shareRuns[K ~[2]int, V any](room driver.Table[K, V], last driver.SnapTable[K, V], same func(a, b *V) bool, piece int, list []driver.Table[K, V], block driver.Table[K, V]) (driver.SnapTable[K, V], []driver.Table[K, V], driver.Table[K, V]) {
	lastRuns := last.Runs()
	if lastRuns == nil && last.Len() > 0 {
		lastRuns = ownerRuns(last.Flat(), nil, piece)
	}
	clear(list) // the past tick's values are let go
	clear(block)
	runs := ownerRuns(room, slices.Grow(list[:0], len(lastRuns)+1), piece)
	dirty, j := 0, 0
	for i, run := range runs {
		first := run[0].Key
		for j < len(lastRuns) && keyBefore(lastRuns[j][0].Key, first) {
			j++
		}
		if j < len(lastRuns) && lastRuns[j][0].Key == first && sameRun(run, lastRuns[j], same) {
			runs[i] = lastRuns[j]
		} else {
			dirty += len(run)
		}
	}
	block = slices.Grow(block[:0], dirty)
	if dirty > 0 {
		at := 0
		for i, run := range runs {
			if &run[0] == &room[at] { // still the room's: copied
				from := len(block)
				block = append(block, run...)
				runs[i] = block[from:len(block):len(block)]
			}
			at += len(run)
		}
	}
	return driver.TableOfRuns(runs), runs, block
}

// runPiece is the most entries a settled snapshot's run holds (shareRuns): MEASURED 2026-12-19, e2e TestPerfFight at 60 s, an
// owner's whole run copied for its changed entries was 141 MB (variables) and 86 MB (states) of the fight's allocation.
const runPiece = 16

// ownerRuns appends t's runs of one owner each to out, each capped at its end; piece, when not 0, cuts each into runs of at most
// that many entries, and at the keys that start one (startsPiece).
func ownerRuns[K ~[2]int, V any](t driver.Table[K, V], out []driver.Table[K, V], piece int) []driver.Table[K, V] {
	for i := 0; i < len(t); {
		j := i + 1
		for j < len(t) && t[j].Key[0] == t[i].Key[0] && (piece == 0 || j-i < piece && !startsPiece(t[j].Key[1])) {
			j++
		}
		out = append(out, t[i:j:j])
		i = j
	}
	return out
}

// startsPiece reports whether a piece of an owner's run begins at the key, about one in eight. Cut by their count alone, every piece
// after an entry that came or went held other entries than the last snapshot's and was copied, of a state that began all the owner's
// later ones: MEASURED 2026-12-29, e2e TestPerfFight at 60 s, 93 % of the variables and 87 % of the states copied had not changed.
func startsPiece(key int) bool { return uint32(key)*0x9E3779B1>>29 == 0 }

// sameRun reports whether two runs hold the same keys with values same finds identical.
func sameRun[K ~[2]int, V any](a, b driver.Table[K, V], same func(a, b *V) bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || !same(&a[i].Value, &b[i].Value) {
			return false
		}
	}
	return true
}

// identicalVar is identicalVars of one key.
func identicalVar(x, y *driver.SnapVar) bool {
	return driver.SameBindings(x.Bindings, y.Bindings) && identical(x.Value, y.Value)
}

func identicalVars(a, b *driver.Snapshot) bool {
	same := a.Vars.Len() == b.Vars.Len()
	if same {
		driver.WalkVars(a, b, func(_ driver.VarKey, x, y *driver.SnapVar) { // two runs it steps over are one fill's: the same bits
			same = same && x != nil && y != nil && driver.SameBindings(x.Bindings, y.Bindings) && identical(x.Value, y.Value)
		})
	}
	return same
}

func identicalStates(a, b driver.SnapTable[driver.StateKey, driver.StateInfo]) bool {
	if a.Len() != b.Len() {
		return false
	}
	for ca, cb := a.Cursor(), b.Cursor(); !ca.Done(); ca.Next() {
		x, y := ca.At(), cb.At()
		if x.Key != y.Key || x.Value.Active != y.Value.Active || x.Value.Class != y.Value.Class ||
			!identicalItems(x.Value.Payload, y.Value.Payload) || !identicalItems(x.Value.Join, y.Value.Join) {
			return false
		}
		cb.Next()
	}
	return true
}

// identicalItems tells nil from empty too: a full frame does (Join).
func identicalItems(a, b []driver.PayloadItem) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || !identical(a[i].Value, b[i].Value) {
			return false
		}
	}
	return true
}

// identical reports whether two values are one to the bit (0 and -0 are two on the wire), where expr.Same and pyEqual call such a pair
// the same: not a NaN, nor a type expr.Same does not name.
func identical(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		return equalTo(x, b)
	case int:
		return equalTo(x, b)
	case string:
		return equalTo(x, b)
	case expr.Asset:
		return equalTo(x, b)
	case expr.Entity:
		return equalTo(x, b)
	case expr.Handle:
		return equalTo(x, b)
	case expr.Color:
		return equalTo(x, b)
	case float64:
		y, ok := b.(float64)
		return ok && sameFloat(x, y)
	case expr.Vec3:
		y, ok := b.(expr.Vec3)
		return ok && sameFloat(x.X, y.X) && sameFloat(x.Y, y.Y) && sameFloat(x.Z, y.Z)
	case expr.Array:
		y, ok := b.(expr.Array)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !identical(x[i], y[i]) {
				return false
			}
		}
		return true
	case expr.Map: // a Workshop parameter (statescript.ClientValue): a new one each frame, the same items
		y, ok := b.(expr.Map)
		if !ok || len(x.Items) != len(y.Items) {
			return false
		}
		for i := range x.Items {
			if !identical(x.Items[i].Key, y.Items[i].Key) || !identical(x.Items[i].Value, y.Items[i].Value) {
				return false
			}
		}
		return true
	case *expr.ClientText:
		y, ok := b.(*expr.ClientText)
		return ok && (x == y || x != nil && y != nil && x.Text == y.Text && identical(x.Value, y.Value))
	}
	return false
}

func equalTo[T comparable](x T, b any) bool {
	y, ok := b.(T)
	return ok && x == y
}

func sameFloat(x, y float64) bool { return x == y && math.Signbit(x) == math.Signbit(y) }

// varFilter adds the variables the server does not keep to itself to a snapshot.
type varFilter struct {
	snap    *driver.Snapshot
	skip    map[int]bool       // for the entity's variables: no graph owns them
	ownOf   *graph.Graph       // the graph of the instance being added: its variables come together
	ownList map[int]bool       // that graph's own list, for its instances' variables
	ownSite statescript.Sites  // that graph's statescript.SitesOf
	comp    *runtime.Component // the component the variables come from (holds)
	under   *[]runtime.Link    // toldValue's room
}

// holds answers a condition on the instance owner of the component the filter adds from (statescript.ClientValue); nil for an
// entity variable or an instance the component no longer has.
func (f *varFilter) holds(owner int) func(cond any) bool {
	if owner == 0 || f.comp == nil {
		return nil
	}
	inst := f.comp.Instance(owner)
	if inst == nil {
		return nil
	}
	return func(cond any) bool { return expr.Truthy(inst.Evaluate(cond, nil)) }
}

func (f *varFilter) add(owner int, v *runtime.Var, g *graph.Graph) {
	if entry, put := f.entry(owner, v, g); put {
		driver.PutVar(&f.snap.Vars, driver.VarKey{owner, v.ID}, &entry)
	}
}

// varPut is what add put of a variable with no link and no client site (put false: nothing) at its version. Such a variable's entry
// reads its base alone, which only a write that counts (runtime.Var.Touched) changes, its ID and its graph's lists: an entity's or an
// instance's variables change a few at a time, and an entity has hundreds. None of it is the viewer's, so an instance's are shared.
type varPut struct {
	v       *runtime.Var
	version uint64
	put     bool
	entry   driver.SnapVar
}

// addKept is add through what it put of the variable at its last version (never in check mode).
func (f *varFilter) addKept(owner int, v *runtime.Var, g *graph.Graph, kept *varPut) {
	if len(v.Links) > 0 || driver.SnapCheck() || g == nil && f.skip[v.ID] || g != nil && f.sited(g, v.ID) {
		f.add(owner, v, g)
		return
	}
	if kept.v != v || kept.version != v.Version() {
		entry, put := f.entry(owner, v, g)
		*kept = varPut{v: v, version: v.Version(), put: put, entry: entry}
	}
	if kept.put {
		driver.PutVar(&f.snap.Vars, driver.VarKey{owner, v.ID}, &kept.entry)
	}
}

// sited reports whether the graph has a client site of the variable: its value then reads a condition on the instance
// (statescript.ClientValueIn).
func (f *varFilter) sited(g *graph.Graph, id int) bool {
	f.own(g)
	return len(f.ownSite[id]) > 0
}

// own makes the graph's lists the ones at hand.
func (f *varFilter) own(g *graph.Graph) {
	if f.ownOf != g {
		f.ownOf, f.ownList, f.ownSite = g, driver.ServerOnlyOf(g), statescript.SitesOf(g)
	}
}

// entry is what add puts of a variable, and whether it puts one.
func (f *varFilter) entry(owner int, v *runtime.Var, g *graph.Graph) (driver.SnapVar, bool) {
	if g == nil {
		if f.skip[v.ID] {
			return driver.SnapVar{}, false
		}
	} else {
		f.own(g)
		if f.ownList[v.ID] {
			return driver.SnapVar{}, false
		}
	}
	if driver.DroppedVar(int(v.ID)) {
		return driver.SnapVar{}, false // OW_BISECT_DROP_VARS
	}
	value, bindings := toldValue(v, f.under)
	var sites statescript.Sites
	if g != nil {
		sites = f.ownSite
	}
	// holds is read only through a site of the variable: no closure for the variables with none
	var holds func(cond any) bool
	if len(sites[int(v.ID)]) > 0 {
		holds = f.holds(owner)
	}
	value = statescript.ClientValueIn(sites, int(v.ID), value, holds)
	if value != nil && !statescript.VarSendable(int(v.ID), value) {
		value = nil
	}
	// a variable with no base under its bindings goes with the bindings alone, as an owner frame sends it (driver.putVar): the
	// placement aim's validity (0x622 #983) is written by its state alone
	return driver.SnapVar{Value: value, Bindings: bindings}, value != nil || len(bindings) > 0
}

// toldValue is what a frame gives of a variable. One that a chase told once writes goes bound to the client's copy of the chase, with
// the value under it, which stays as it is while the chase moves: a frame's value is the variable's base and its bindings are its
// writers, so a frame with no binding took the variable from the chase and it stood still until the
// next frame (0132 n31 -> #432, the cosmetics' place, in hd1's batches 2 and 3). The links under them are put in room.
func toldValue(v *runtime.Var, room *[]runtime.Link) (expr.Value, []statescript.Binding) {
	var bindings []statescript.Binding
	bound := 0
	for _, link := range v.Links {
		if isTold(link) {
			bindings = append(bindings, driver.WriterBinding(link))
			bound++
		} else if mirrorsController(link) {
			bound++ // the client's own copy of the stack writes it
		}
	}
	if bound == 0 {
		return v.Value(), nil
	}
	saved := v.Links
	under := (*room)[:0]
	for _, link := range saved {
		if !isTold(link) && !mirrorsController(link) {
			under = append(under, link)
		}
	}
	v.Links = under
	value := v.Value()
	v.Links = saved
	clear(under)
	*room = under
	return value, bindings
}

// isTold reports whether the link's state runs on a client's copy of the instance with the variable as its output: one told once
// (a chase), or a class whose client copy links that output itself (runtime.OutputLinker). Sent unbound, the placement aim's
// validity cut the link of the other clients' copies, whose own aim finds no point there: Mei's Ice Wall preview (0x622 n29,
// hidden while !#983) stood on her foes' and allies' screens wherever she aimed (s96, community list "being able to see
// placement of (enemy) Mei").
// mirrorsController reports a remote-synced stack on whose m_value a body mirrors a variable of its controller (STUConfigVarGetEntityController):
// 0xE5E n9 and 0xE45 n22, #10147. The state's payload is two bits and the client evaluates m_value on its own copy (
// ), so sending the server's result as the variable's value overrode that: MEASURED live 2026-11-09, #10147 = true
// reached all seven opening Nulltroopers in one frame and their models hid for good.
func mirrorsController(link runtime.Link) bool {
	return link.Stack && link.State.Active && link.State.Node.MirrorsController
}

// isTold reports whether the link's state runs on a client's copy of the instance, told once, with the variable as its output.
func isTold(link runtime.Link) bool {
	// an orphaned section child (a Workshop presentation kept past its state's abort, nodes.perTarget.OnEnd) is told as its own
	if link.Stack || !link.State.Active || link.State.Inst.Section != 0 && !link.State.Inst.Orphaned || link.State.Inst.Scope || !link.State.Node.RemoteListed {
		return false
	}
	if linker, ok := link.State.H.(runtime.OutputLinker); ok && linker.LinksOutput(link.Slot) {
		return true
	}
	told, ok := link.State.H.(runtime.RemotePayloader)
	if !ok || link.Slot != 0 {
		return false
	}
	_, remote := told.RemotePayload()
	return remote
}

// chaseClass is a chase. One on that is not told once (one toward a bone or an object: chaseVar.RemotePayload) sends its variable
// as its value as it moves, which the other clients' copy of the state does not move, so the body's values go the tick they change
// while it runs (Replica.chasing, Observers.frames' eager), not after the lazy wait: the enemy's respawn time (0x0C8E n33 -> #384,
// the Tab scoreboard's respawn circle, its RespawnProgress, a timed chase sent so before #487) stepped at LazyTicks, 8 Hz, on the
// other clients (s166).
const chaseClass = "STUStatescriptStateChaseVar"

// volleyHeld reports whether a holder's volley that has begun is told on now: through the command frame it ended in and the next,
// which carries the shot records of its last shots (combat releases a record the frame after the statescript frame that fired
// it), and no longer. Told on for good, a made Trooper's rifle (0x102E state 23, 999 shots at 20 a second, ended by its burst's
// wait) stayed on in every client's copy between its bursts and after its death, the muzzle effect running with no shot, as the
// AI-player route's copy did before it stopped holding (live: "shoot but do not"; a killed unit that goes on firing). INFERRED
// (gap-held-volley-window): the length, from when this server sends a record; whether the client keeps a volley's record past
// the state's end is not read.
func volleyHeld(comp *runtime.Component, state *runtime.State) bool {
	frame := max(comp.FrameMS, 1)
	return state.Counter != 0 && comp.Frame <= state.EndedAt/frame+1
}

const volleyClass = "STUStatescriptStateWeaponVolley"

type remoteInstanceCache struct {
	vars    driver.VarSegment
	puts    []varPut // what varFilter.add put of each variable, by its place in VarsByID, when vars did not hold
	encoder *statescript.Encoder
	table   *codecs.Table
	changes uint64
	ready   bool
	states  []remoteStateCandidate
}

type remoteStateCandidate struct {
	node   *graph.Node
	state  *runtime.State
	family string
	volley bool // a volley that ended can still be active for one frame
	stec   bool
}

// fetchCandidates is runtime.FetchStates of a list of candidates.
//
//go:noinline
func fetchCandidates(candidates []remoteStateCandidate) (sum int) {
	for i := range candidates {
		sum += candidates[i].state.Index
	}
	return sum
}

// remoteStates adds the instance's remote-synced states that are on (or held, or StEC states that ran) to the snapshot.
func (r *Replica) remoteStates(src driver.Source, snap *driver.Snapshot, inst *runtime.Instance, hold bool, cache *remoteInstanceCache) {
	candidates, cached := r.keptRemoteStates(inst, cache)
	var nodes []*graph.Node
	count := len(candidates)
	if !cached {
		nodes = inst.MadeRemoteNodes()
		count = len(nodes)
	}
	fetchCandidates(candidates)
	for i := 0; i < count; i++ {
		var node *graph.Node
		var state *runtime.State
		var family string
		var held bool
		if cached {
			row := candidates[i]
			node, state, family = row.node, row.state, row.family
			if row.volley {
				held = hold && volleyHeld(src.Comp, state)
				if !held && !row.stec {
					continue
				}
			}
		} else {
			node = nodes[i]
			state = inst.MadeState(node.State)
			held = hold && node.Class == volleyClass && volleyHeld(src.Comp, state)
			if !(state.Active || held || state.Counter != 0 && r.encoder.STECOfNode(node)) {
				continue
			}
			family = r.encoder.FamilyOfNode(node)
		}
		class := node.Class
		if family == "unknown" {
			src.Comp.Warn().Once("observe"+class, "remote state class %s has no H=0 payload", class)
			continue
		}
		var payload, join []driver.PayloadItem
		if family != "none" {
			told, ok := state.H.(runtime.RemotePayloader)
			var p runtime.Payload
			remote := false
			if ok {
				p, remote = told.RemotePayload()
			}
			if remote {
				payload = state.RemoteItems(p)
				join = told.JoinItems()
				if family == "anim" && frameEndOf(src)-1 != src.Comp.Now {
					// JoinItems gives the clip's begin, from which the frame's end makes the time. The mode entity's frame can be ticks
					// behind its clock (MEASURED 2026-12-28, TestPerfFight: 1 to 7 frames, no body's was): the time as it is now
					join = runtime.PayloadList(state.H)
				}
			} else {
				payload = runtime.PayloadList(state.H)
				r.chasing = r.chasing || (ok && state.Active && class == chaseClass)
			}
		}
		driver.PutState(&snap.States, driver.StateKey{inst.ID, node.State}, class, state.Active || held, payload, join)
	}
}

func (r *Replica) keptRemoteStates(inst *runtime.Instance, cache *remoteInstanceCache) ([]remoteStateCandidate, bool) {
	enc := r.encoder
	if enc == nil || enc.Codecs == nil || enc.FamilyOf != nil {
		return nil, false
	}
	if cache.encoder != enc || cache.table != enc.Codecs || cache.changes != inst.StateChanges {
		cache.encoder, cache.table, cache.changes = enc, enc.Codecs, inst.StateChanges
		cache.ready = false
		return nil, false
	}
	if !cache.ready {
		// An instance whose states change every snapshot uses one scan each time.
		cache.states = r.remoteCandidates(inst, cache.states[:0])
		cache.ready = true
	} else if driver.SnapCheck() {
		fresh := r.remoteCandidates(inst, nil)
		if !slices.Equal(cache.states, fresh) {
			panic(fmt.Sprintf("OW_SNAP_CHECK: instance %d (graph %04X) kept %d remote state candidates, a fresh snapshot finds %d", inst.ID, inst.Graph.Index, len(cache.states), len(fresh)))
		}
	}
	return cache.states, true
}

// remoteCandidates keeps graph order. A held volley can expire with no state change.
func (r *Replica) remoteCandidates(inst *runtime.Instance, candidates []remoteStateCandidate) []remoteStateCandidate {
	for _, node := range inst.MadeRemoteNodes() {
		state := inst.MadeState(node.State)
		candidate := remoteStateCandidate{node: node, state: state}
		if !state.Active {
			if state.Counter == 0 {
				continue
			}
			candidate.volley = node.Class == volleyClass
			candidate.stec = r.encoder.STECOfNode(node)
			if !candidate.volley && !candidate.stec {
				continue
			}
		}
		candidate.family = r.encoder.FamilyOfNode(node)
		candidates = append(candidates, candidate)
	}
	return candidates
}
