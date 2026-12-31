// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// FullFrame is the plain H = 0 frame that gives a client the whole snapshot.
func (r *Replica) FullFrame(src driver.Source, snap *driver.Snapshot) (*bits.Writer, error) {
	return r.fullFrame(snapGraphs(src, snap), snap, frameEndOf(src))
}

// frameEndOf is the end of the frame the source's component last ran, in its clock (statescript.InstanceWire.FrameEnd).
func frameEndOf(src driver.Source) int {
	if src.Comp == nil {
		return 0
	}
	return (src.Frame + 1) * src.Comp.FrameMS
}

// fullFrame is FullFrame with the instances' graphs and frame end taken already (a reel key frame is built after the body moved on).
func (r *Replica) fullFrame(graphs statescript.Graphs, snap *driver.Snapshot, frameEnd int) (*bits.Writer, error) {
	room := fullRooms.Get().(*fullRoom) // not the replica's: helpers build a reel's frames side by side
	defer room.free()
	wires, entity, list := room.wires, room.entity, room.list
	owned := false // graphs may be the snapshot's for all of its viewers (graphsOf)
	for id, info := range snap.Instances {
		if graphs[id] == nil { // the body lost it since (a retired instance stays in the snapshot its chunk leaves): the snapshot names its graph
			graph := r.graphs.Graph(info.Graph)
			if graph == nil {
				return nil, fmt.Errorf("observers: instance %d has the unknown graph %04X", id, info.Graph)
			}
			if !owned {
				graphs, owned = maps.Clone(graphs), true
			}
			graphs[id] = graph
		}
		w := room.pool.New(id, graphs[id], info.Parent)
		w.Owner, w.IndexProxy, w.FrameEnd = info.Owner, info.IndexProxy, frameEnd
		wires[id] = w
		list = append(list, w)
	}
	room.list = list
	slices.SortFunc(list, func(a, b *statescript.InstanceWire) int { return a.ID - b.ID })
	for entry := range snap.Vars.All() {
		key, v := entry.Key, entry.Value
		owner, id := key[0], key[1]
		if owner == 0 {
			entity[id] = statescript.VarWire{Value: v.Value, Bindings: v.Bindings, Remote: true}
		} else if w, ok := wires[owner]; ok {
			w.Vars[id] = statescript.VarWire{Value: v.Value, Bindings: v.Bindings, Remote: true}
		}
	}
	for entry := range snap.States.All() {
		key, st := entry.Key, entry.Value
		if w, ok := wires[key[0]]; ok {
			payload := st.Payload
			if st.Join != nil {
				payload = st.Join
			}
			w.States[key[1]] = statescript.StateWire{Class: st.Class, Active: st.Active, Payload: driver.PayloadOf(&room.pool, payload)}
		}
	}
	return r.encoder.RemoteFullFrame(list, entity, graphs)
}

// fullRoom is what a full frame is put together in. MEASURED 2026-12-28, e2e TestPerfFight: made anew for each, wires and payloads were
// 31 KB a tick of the fight's 791.
type fullRoom struct {
	pool   statescript.WirePool
	wires  map[int]*statescript.InstanceWire
	entity map[int]statescript.VarWire
	list   []*statescript.InstanceWire
}

var fullRooms = sync.Pool{New: func() any {
	return &fullRoom{wires: map[int]*statescript.InstanceWire{}, entity: map[int]statescript.VarWire{}}
}}

// free gives the room back, empty: it must not hold a past match's values.
func (r *fullRoom) free() {
	r.pool.Clear()
	clear(r.wires)
	clear(r.entity)
	clear(r.list)
	r.list = r.list[:0]
	fullRooms.Put(r)
}

// sameValues reports whether two snapshots hold the same variables with the same values.
func sameValues(a, b *driver.Snapshot) bool {
	if a == nil || b == nil || a.Vars.Len() != b.Vars.Len() {
		return false
	}
	for ca, cb := a.Vars.Cursor(), b.Vars.Cursor(); !ca.Done(); ca.Next() { // two tables of one length: the same keys are in the same places
		x, y := ca.At(), cb.At()
		if x.Key != y.Key || !expr.Same(x.Value.Value, y.Value.Value) {
			return false
		}
		cb.Next()
	}
	return true
}

// sameValuesOf is sameValues of a tick's snapshot and the one a viewer was last sent, once per pair within Observers.Update (as
// diffOf): the viewers of a body were mostly last sent the same snapshot.
func (r *Replica) sameValuesOf(snap, sent *driver.Snapshot) bool {
	shared := r.sharedOf(snap)
	if shared == nil {
		return sameValues(snap, sent)
	}
	for _, a := range shared.sames {
		if a.sent == sent {
			return a.same
		}
	}
	same := sameValues(snap, sent)
	shared.sames = append(shared.sames, sameAnswer{sent, same})
	return same
}

// pyEqual compares the values a payload holds: bools, ints and floats compare as numbers (true is 1), anything else by
// its printed form.
func pyEqual(a, b any) bool {
	if equal, compared := driver.EqualPayloadNumbers(a, b); compared {
		return equal
	}
	if identical(a, b) { // they print the same, and printing is most of a snapshot's comparison
		return true
	}
	// the two commonest pairs print the same exactly when they are the same: every tick compares these for every viewer of every body
	switch x := a.(type) {
	case nil:
		if b == nil {
			return true
		}
	case string:
		if y, ok := b.(string); ok {
			return x == y
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func sameState(a, b *driver.StateInfo) bool {
	if a == nil || b == nil {
		return (a == nil) == (b == nil)
	}
	if a.Class != b.Class || a.Active != b.Active || len(a.Payload) != len(b.Payload) {
		return false
	}
	for i := range a.Payload {
		if a.Payload[i].Name != b.Payload[i].Name || !pyEqual(a.Payload[i].Value, b.Payload[i].Value) {
			return false
		}
	}
	return true
}

// Activity is a text of all in a snapshot that may not wait for other clients: which instances there are, which states are on, and the
// payloads of the StEC states (a counter in one begins the state anew). A delta whose Activity is that of the last one sent carries only
// values, and may wait (LazyTicks).
func (r *Replica) Activity(snap *driver.Snapshot) string {
	shared := r.sharedOf(snap)
	if shared == nil {
		return r.activity(snap, "")
	}
	if !shared.hasActivity {
		shared.activity, shared.hasActivity = r.activity(snap, shared.activity), true
	} else if driver.SnapCheck() {
		if fresh := r.activity(snap, ""); fresh != shared.activity {
			panic(fmt.Sprintf("OW_SNAP_CHECK: kept activity %s, a fresh one is %s", shared.activity, fresh))
		}
	}
	return shared.activity
}

// sharedOf is what the viewers of a snapshot share this tick, nil outside Observers.Update.
func (r *Replica) sharedOf(snap *driver.Snapshot) *snapShared {
	if r.shared == nil {
		return nil
	}
	if snap == r.lastSnap {
		return r.lastShared
	}
	found := r.shared[snap]
	if found == nil {
		found = &snapShared{}
		r.shared[snap] = found
	}
	r.lastSnap, r.lastShared = snap, found
	return found
}

// setShared starts or ends the shares of a tick.
func (r *Replica) setShared(shared map[*driver.Snapshot]*snapShared) {
	r.shared, r.lastSnap, r.lastShared, r.touchedRoom = shared, nil, nil, r.touchedRoom[:0]
}

// graphsOf is snapGraphs, once per snapshot for all of its viewers within Observers.Update, and for the entity's snapshots after it while
// its instances stay (settle). Nothing writes to the answer, and no script runs between two viewers of a tick's snapshot.
func (r *Replica) graphsOf(src driver.Source, snap *driver.Snapshot) statescript.Graphs {
	shared := r.sharedOf(snap)
	if shared == nil {
		return snapGraphs(src, snap)
	}
	if shared.graphs == nil {
		shared.graphs = snapGraphs(src, snap)
	}
	return shared.graphs
}

// snapDiff are the keys whose variable or state differs between a snapshot and an acknowledged one. It says nothing of any viewer's
// stream, so the viewers that acknowledged the same snapshot of a body share it.
type snapDiff struct {
	vars   []driver.VarKey
	states []driver.StateKey
	added  []int // instances the snapshot has and the acknowledged one has not
	went   []int // and the other way round
}

// diffOf is diffSnaps, once per pair within Observers.Update: no script runs between two viewers of a tick's snapshot, and nothing writes
// to a snapshot once it is built.
func (r *Replica) diffOf(snap, base *driver.Snapshot) *snapDiff {
	if snap == base {
		return &r.noDiff
	}
	shared := r.sharedOf(snap)
	if shared == nil {
		return diffSnaps(&snapDiff{}, snap, base)
	}
	found := shared.diffs[base]
	if found == nil {
		var room *snapDiff
		if n := len(r.diffRooms); n > 0 {
			room, r.diffRooms[n-1] = r.diffRooms[n-1], nil
			r.diffRooms = r.diffRooms[:n-1]
		} else {
			room = new(snapDiff)
		}
		found = diffSnaps(room, snap, base)
		if shared.diffs == nil {
			shared.diffs = map[*driver.Snapshot]*snapDiff{}
		}
		shared.diffs[base] = found
	}
	return found
}

func (d *snapDiff) none() bool {
	return len(d.vars) == 0 && len(d.states) == 0 && len(d.added) == 0 && len(d.went) == 0
}

// diffSnaps is the difference, written into diff.
func diffSnaps(diff *snapDiff, snap, base *driver.Snapshot) *snapDiff {
	*diff = snapDiff{vars: diff.vars[:0], states: diff.states[:0], added: diff.added[:0], went: diff.went[:0]}
	for item := range snap.Instances {
		if _, ok := base.Instances[item]; !ok {
			diff.added = append(diff.added, item)
		}
	}
	for item := range base.Instances {
		if _, there := snap.Instances[item]; !there {
			diff.went = append(diff.went, item)
		}
	}
	// A table two snapshots share is one settle found identical to the last (Replica.settle), which refuses every value the
	// comparisons below could find unequal to itself: walking it finds nothing.
	if !snap.Vars.Same(base.Vars) {
		diffVars(diff, snap, base)
	}
	if !snap.States.Same(base.States) {
		driver.WalkTables(snap.States, base.States, func(key driver.StateKey, now, was *driver.StateInfo) {
			if now == nil || !sameState(now, was) {
				diff.states = append(diff.states, key)
			}
		})
	}
	return diff
}

func diffVars(diff *snapDiff, snap, base *driver.Snapshot) {
	driver.WalkVars(snap, base, func(key driver.VarKey, now, was *driver.SnapVar) {
		var nowValue, wasValue expr.Value // an absent one as nil, as it was read
		var nowBound, wasBound []statescript.Binding
		if now != nil {
			nowValue, nowBound = now.Value, now.Bindings
		}
		if was != nil {
			wasValue, wasBound = was.Value, was.Bindings
		}
		if !expr.Same(nowValue, wasValue) || !driver.SameBindings(nowBound, wasBound) {
			diff.vars = append(diff.vars, key)
		}
	})
}

// activity is Activity's text; prev is the entity's last one, which it answers when the text is that (it mostly is).
func (r *Replica) activity(snap *driver.Snapshot, prev string) string {
	ids := r.activityIDs[:0]
	for id := range snap.Instances {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	on, stec, text := r.activityOn[:0], r.activityStec[:0], r.activityText[:0]
	defer func() { r.activityOn, r.activityStec, r.activityIDs, r.activityText = on, stec, ids, text }()
	for entry := range snap.States.All() { // in order of their keys
		if entry.Value.Active {
			on = append(on, entry.Key)
		}
		if r.encoder.Codecs.IsSTEC(entry.Value.Class) {
			stec = append(stec, entry.Key)
		}
	}
	// The text fmt.Sprint(ids, on) made ("[1 2] [[0 1] [2 3]]"), built without reflection: this runs for every body every
	// tick (a tenth of a match's tick cost).
	text = append(text, '[')
	for i, id := range ids {
		if i > 0 {
			text = append(text, ' ')
		}
		text = strconv.AppendInt(text, int64(id), 10)
	}
	text = append(text, "] ["...)
	for i, key := range on {
		if i > 0 {
			text = append(text, ' ')
		}
		text = append(text, '[')
		text = strconv.AppendInt(text, int64(key[0]), 10)
		text = append(text, ' ')
		text = strconv.AppendInt(text, int64(key[1]), 10)
		text = append(text, ']')
	}
	text = append(text, ']')
	for _, key := range stec {
		st, _ := snap.States.Get(key)
		text = append(text, "|["...)
		text = strconv.AppendInt(text, int64(key[0]), 10)
		text = append(text, ' ')
		text = strconv.AppendInt(text, int64(key[1]), 10)
		text = append(text, ']')
		text = append(text, st.Class...)
		text = strconv.AppendBool(text, st.Active)
		for _, item := range st.Payload {
			text = append(text, ',')
			text = append(text, item.Name...)
			text = append(text, '=')
			if n, ok := driver.PayloadNumber(item.Value); ok {
				text = strconv.AppendFloat(text, n, 'g', -1, 64)
			} else {
				text = fmt.Append(text, item.Value)
			}
		}
	}
	if string(text) == prev {
		return prev
	}
	return string(text)
}

// DeltaSnap is an H = 0 delta from what the client acknowledged (stream.base), carrying again everything the chunks since
// then carried (the client may have applied them); the frame is nil when nothing changed. It also answers the snapshot the
// chunk leaves the client with: snap itself, or a copy that still holds the instances the chunk only told to switch their
// states off (see deltaFrame.retire). Every caller keeps that snapshot: dropping it lost the Gone of a retired instance (the
// mode entity's round results 0xC35 stayed on screen, p110_round).
func (r *Replica) DeltaSnap(src driver.Source, s *driver.Stream, snap *driver.Snapshot, plays []runtime.Play) (*bits.Writer, driver.KeySet, *driver.Snapshot, error) {
	share, owed := r.sharedOf(snap), s.Owed()
	if share != nil && owed == nil {
		if same := share.frameFor(s.Base(), s.Touched(), plays, s.Last()+1); same != nil {
			return same.frame, same.keys, snap, nil
		}
	}
	diff := r.diffOf(snap, s.Base())
	if diff.none() && len(plays) == 0 && len(s.Touched()) == 0 && owed == nil {
		return nil, nil, snap, nil // most pairs of a viewer and a body, most ticks
	}
	d := r.newDeltaFrame(src, s, snap)
	d.diff = diff
	d.instances()
	d.vars()
	d.states()
	d.owe(owed)
	rm := d.rm(plays, s.Last()+1)
	if len(d.keys) == 0 {
		return nil, d.keys, snap, nil
	}
	frame, err := r.encoder.RemoteDeltaRM(d.sortedWires(), d.entity, d.graphs, rm)
	if share != nil && err == nil && len(d.retired) == 0 && !d.asked && d.owedOn == nil {
		from := len(r.touchedRoom)
		for key := range s.Touched() {
			r.touchedRoom = append(r.touchedRoom, key)
		}
		share.frames = append(share.frames, sharedFrame{base: s.Base(), touched: r.touchedRoom[from:], plays: plays, next: s.Last() + 1,
			frame: frame, keys: d.keys})
	}
	return frame, d.keys, d.left(), err
}

// sharedFrame is a delta frame made this tick: the delta is the snapshot against the base, the keys the unacknowledged chunks carried
// (their counts do not matter, an effect's key names the chunk it first went in) and the effects played since the last tick, which name
// the chunk being made (next), so a viewer with the same four is sent the same frame, keys included (neither is written once made), and
// the same chunk around it when its stream stands as the twin's did (driver.Twin). A frame of an instance that went (retired or gone)
// is its viewer's alone: the instances the client may hold are more than the base and the keys say (deltaFrame.knownInstances).
type sharedFrame struct {
	base    *driver.Snapshot
	touched []driver.Key // in Replica.touchedRoom, for the tick
	plays   []runtime.Play
	next    int // the chunk the plays name (none: any)
	frame   *bits.Writer
	keys    driver.KeySet
	twin    driver.Twin
}

// frameFor is the frame made this tick from the same base, keys and plays, nil for none.
func (s *snapShared) frameFor(base *driver.Snapshot, touched driver.Carried, plays []runtime.Play, next int) *sharedFrame {
	for i := range s.frames {
		f := &s.frames[i]
		if f.base != base || len(f.touched) != len(touched) || !slices.Equal(f.plays, plays) || len(plays) > 0 && f.next != next {
			continue
		}
		same := true
		for _, key := range f.touched {
			if _, ok := touched[key]; !ok {
				same = false
				break
			}
		}
		if same {
			return f
		}
	}
	return nil
}

// twinOf is the twin of a frame the viewers of snap share this tick (sharedFrame), nil for a frame that is its viewer's alone.
func (r *Replica) twinOf(snap *driver.Snapshot, frame *bits.Writer) *driver.Twin {
	if share := r.sharedOf(snap); share != nil {
		for i := range share.frames {
			if share.frames[i].frame == frame {
				return &share.frames[i].twin
			}
		}
	}
	return nil
}

// deltaFrame is a delta being put together: the snapshot against the acknowledged one, the keys it carries, and the
// instance wires and entity variables they make.
type deltaFrame struct {
	r       *Replica
	graphs  statescript.Graphs
	snap    *driver.Snapshot
	base    *driver.Snapshot
	touched driver.Carried // the keys the unacknowledged chunks carried
	stream  *driver.Stream
	end     int  // the frame end of the body's source (frameEndOf), every wire's
	asked   bool // knownInstance was asked
	wires   map[int]*statescript.InstanceWire
	keys    driver.KeySet
	entity  map[int]statescript.VarWire
	retired map[int]driver.InstanceInfo          // instances only told their states are off this chunk; Gone follows once it is acknowledged
	owedOn  map[driver.StateKey]driver.StateInfo // states the chunk carries on though the snapshot has them off (owe)
	diff    *snapDiff                            // changes
	on      map[int]map[int]driver.StateInfo     // mayHaveOn's answers
}

// knownInstance is the stream's KnownInstance, asked when an instance is missing from the snapshot, which nearly no delta has: such
// a delta is this stream's own (DeltaSnap).
func (d *deltaFrame) knownInstance(id int) (driver.InstanceInfo, bool) {
	d.asked = true
	return d.stream.KnownInstance(id)
}

// mayHaveOn is the stream's MayHaveOnStates of an instance, asked once a frame: retire and left both read it.
func (d *deltaFrame) mayHaveOn(id int) map[int]driver.StateInfo {
	on, ok := d.on[id]
	if !ok {
		on = d.stream.MayHaveOnStates(id)
		if d.on == nil {
			d.on = map[int]map[int]driver.StateInfo{}
		}
		d.on[id] = on
	}
	return on
}

// left is the snapshot this chunk leaves the client with: the retired instances stay in it with their states off.
func (d *deltaFrame) left() *driver.Snapshot {
	if len(d.retired) == 0 && len(d.owedOn) == 0 {
		return d.snap
	}
	out := *d.snap
	out.Instances = maps.Clone(d.snap.Instances)
	var put driver.Table[driver.StateKey, driver.StateInfo] // the states the snapshot has otherwise or lacks
	for id, info := range d.retired {
		out.Instances[id] = info
		g := d.r.graphs.Graph(info.Graph)
		on := d.mayHaveOn(id)
		for _, node := range g.RemoteStates() {
			key := driver.StateKey{id, node.State}
			if was, ok := d.base.States.Get(key); ok {
				was.Active = false
				put.Set(key, was)
			} else if was, ok := on[node.State]; ok { // on only in an unacknowledged chunk's
				was.Active = false
				put.Set(key, was)
			}
		}
	}
	for key, info := range d.owedOn { // over the retired instances' states off
		put.Set(key, info)
	}
	out.States = withStates(d.snap.States, put)
	return &out
}

// withStates is a snapshot's states with those of put, sorted, over them. The runs of a settled table are shared when put is all of
// owners it has no state of (retired instances, which the snapshot lost): copied whole, the tables were 3 % of what a match allocated
// (MEASURED 2026-12-27, e2e TestLoadMatches).
func withStates(states driver.SnapTable[driver.StateKey, driver.StateInfo], put driver.Table[driver.StateKey, driver.StateInfo]) driver.SnapTable[driver.StateKey, driver.StateInfo] {
	runs, added := states.Runs(), ownerRuns(put, nil, runPiece)
	if runs != nil {
		out, i := make([]driver.Table[driver.StateKey, driver.StateInfo], 0, len(runs)+len(added)), 0
		apart := true
		for _, run := range added {
			owner := run[0].Key[0]
			for i < len(runs) && runs[i][0].Key[0] < owner {
				out, i = append(out, runs[i]), i+1
			}
			apart = apart && (i == len(runs) || runs[i][0].Key[0] != owner)
			out = append(out, run)
		}
		if apart {
			return driver.TableOfRuns(append(out, runs[i:]...))
		}
	}
	all := make(driver.Table[driver.StateKey, driver.StateInfo], 0, states.Len()+len(put))
	for e := range states.All() {
		all = append(all, *e)
	}
	for _, e := range put {
		all.Set(e.Key, e.Value)
	}
	return driver.TableOf(all)
}

// retire tells the client an instance that is going has its synced states off, in a chunk of its own: the client destroys an
// instance before it reads the chunk's states, so a Gone alone never ends the states, and the
// client-only effect states under them (STUStatescriptStateEffect stops when its state exits) played on. An instance it retires
// is kept (retired): its Gone waits for the next chunk (the acknowledged snapshot no longer has the states on).
//
// The states are the ones the client may have on: on in the acknowledged snapshot or in an unacknowledged chunk's (a play
// made and gone again within a round trip: Immortality Field's 0x1763 on a teammate leaving 1762 n13's sight for a frame,
// s180). An instance the acknowledged snapshot lacks goes with its descriptor again: a client that missed the chunk that
// made it makes it with its states off (it refuses states of an instance it has no record of), one that has it keeps it
// (same id, graph and parent).
func (d *deltaFrame) retire(item int) {
	known, _ := d.knownInstance(item)
	g := d.r.graphs.Graph(known.Graph)
	if g == nil {
		return
	}
	_, acknowledged := d.base.Instances[item]
	any := false
	on := d.mayHaveOn(item)
	for _, node := range g.RemoteStates() {
		if was, ok := on[node.State]; ok {
			any = true
			d.keys[driver.Key{Kind: driver.KindState, A: item, B: node.State}] = true
			w := d.wire(item)
			w.States[node.State] = statescript.StateWire{Class: was.Class}
			if !acknowledged {
				w.Descriptor = true
			}
		}
	}
	if any {
		if d.retired == nil {
			d.retired = map[int]driver.InstanceInfo{}
		}
		d.retired[item] = known
		d.keys[driver.Key{Kind: driver.KindInstance, A: item}] = true
	}
}

func (r *Replica) newDeltaFrame(src driver.Source, s *driver.Stream, snap *driver.Snapshot) *deltaFrame {
	r.wirePool.Reset()
	if r.wireMap == nil {
		r.wireMap, r.entityMap = map[int]*statescript.InstanceWire{}, map[int]statescript.VarWire{}
	}
	clear(r.wireMap)
	clear(r.entityMap)
	d := &r.frame
	*d = deltaFrame{
		r: r, graphs: r.graphsOf(src, snap), snap: snap, base: s.Base(), touched: s.Touched(), stream: s, end: frameEndOf(src),
		wires: r.wireMap, keys: r.keysRoom(), entity: r.entityMap,
	}
	r.lastKeys = d.keys
	return d
}

// frameKeyRooms is the most empty key sets a replica keeps (keepKeys).
const frameKeyRooms = 8

// keysRoom is an empty key set for a delta frame: one a past tick's shared frame held (keepKeys), or a new one about as big as the
// last frame's.
func (r *Replica) keysRoom() driver.KeySet {
	if n := len(r.keyRooms); n > 0 {
		set := r.keyRooms[n-1]
		r.keyRooms[n-1] = nil
		r.keyRooms = r.keyRooms[:n-1]
		return set
	}
	return make(driver.KeySet, len(r.lastKeys))
}

// keepKeys keeps the keys of a share's frames once the share is cleared, for later frames (keysRoom): nothing else holds a
// frame's keys past its tick's sends (driver.Stream copies the keys a chunk keeps), and the share holds them until a snapshot
// settles. MEASURED 2026-12-19, e2e TestPerfFight at 60 s: the frames' new sets were 126 MB of the fight's allocation.
func (r *Replica) keepKeys(frames []sharedFrame) {
	for i := range frames {
		statescript.FreeFrame(frames[i].frame) // its chunks are copies (statescript.Chunk)
		if set := frames[i].keys; set != nil && len(r.keyRooms) < frameKeyRooms {
			clear(set)
			r.keyRooms = append(r.keyRooms, set)
		}
	}
}

// wire is the instance's wire, made on first use.
func (d *deltaFrame) wire(item int) *statescript.InstanceWire {
	if w, ok := d.wires[item]; ok {
		return w
	}
	info, ok := d.snap.Instances[item]
	if !ok {
		info, _ = d.knownInstance(item)
	}
	g := d.graphs[item]
	if g == nil {
		g = d.r.graphs.Graph(info.Graph)
	}
	w := d.r.wirePool.New(item, g, info.Parent)
	w.Owner = info.Owner
	w.IndexProxy = info.IndexProxy
	w.FrameEnd = d.end
	d.wires[item] = w
	return w
}

// instances adds the instances that appeared (their descriptors) and the ones that went.
func (d *deltaFrame) instances() {
	diff := d.changes()
	for _, item := range diff.added {
		d.wire(item).Descriptor = true
		d.keys[driver.Key{Kind: driver.KindInstance, A: item}] = true
	}
	gone := slices.Clone(diff.went)
	for key := range d.touched {
		if key.Kind != driver.KindInstance {
			continue
		}
		_, there := d.snap.Instances[key.A]
		_, acknowledged := d.base.Instances[key.A] // those went above
		if !there && !acknowledged {
			gone = append(gone, key.A)
		}
	}
	if len(gone) == 0 {
		return
	}
	for _, item := range gone {
		if _, ok := d.knownInstance(item); ok {
			d.retire(item)
		}
	}
	d.keepRetiringAncestors()
	for _, item := range gone {
		if _, kept := d.retired[item]; kept {
			continue
		}
		if _, ok := d.knownInstance(item); ok {
			d.wire(item).Gone = true
			d.keys[driver.Key{Kind: driver.KindInstance, A: item}] = true
		}
	}
}

// keepRetiringAncestors keeps the gone ancestors of an instance retired this chunk until its own Gone goes: the stock frame
// validator refuses a delta that names an instance, a gone one among them, whose parent the client no longer holds (to
// ), and the client then applies no later delta of the entity (decode.ClientBody). Its ancestors go with it in one
// chunk once its states are off: the validator runs before any instance is destroyed. MEASURED in a stock client's capture of
// an earlier attempt: Uprising's 0xE06 went a chunk before its wave 0xD1C, and the mode entity's later chunks (the hack's
// counter and its next terminal) were never applied.
func (d *deltaFrame) keepRetiringAncestors() {
	for _, info := range d.retired {
		for info.Parent != nil {
			parent := info.Parent[0]
			if _, there := d.snap.Instances[parent]; there {
				break
			}
			if _, kept := d.retired[parent]; kept {
				break
			}
			ancestor, ok := d.knownInstance(parent)
			if !ok {
				break
			}
			d.retired[parent] = ancestor
			info = ancestor
		}
	}
}

// changes are the keys that differ from the acknowledged snapshot.
func (d *deltaFrame) changes() *snapDiff {
	if d.diff == nil {
		d.diff = d.r.diffOf(d.snap, d.base)
	}
	return d.diff
}

// vars adds the variables whose value changed, or that a chunk since the acknowledged one carried.
func (d *deltaFrame) vars() {
	for _, key := range d.changes().vars {
		d.addVar(key)
	}
	for key := range d.touched {
		if key.Kind == driver.KindVar {
			d.addVar(driver.VarKey{key.A, key.B})
		}
	}
}

// addVar carries the variable as the snapshot has it (no value: it is gone), when its instance is there.
func (d *deltaFrame) addVar(key driver.VarKey) {
	owner, id := key[0], key[1]
	if _, listed := d.snap.Instances[owner]; owner != 0 && !listed {
		return
	}
	d.keys[driver.Key{Kind: driver.KindVar, A: owner, B: id}] = true
	now, _ := d.snap.Vars.Get(key)
	wireVar := statescript.VarWire{Value: now.Value, Bindings: now.Bindings, Remote: true}
	if owner == 0 {
		d.entity[id] = wireVar
	} else {
		d.wire(owner).Vars[id] = wireVar
	}
}

// states adds the states that changed, or that a chunk since the acknowledged one carried.
func (d *deltaFrame) states() {
	for _, key := range d.changes().states {
		d.addState(key)
	}
	for key := range d.touched {
		if key.Kind == driver.KindState {
			d.addState(driver.StateKey{key.A, key.B})
		}
	}
}

// addState carries the state as the snapshot has it (not there: off), when its instance is there.
func (d *deltaFrame) addState(key driver.StateKey) {
	owner, index := key[0], key[1]
	if _, listed := d.snap.Instances[owner]; !listed {
		return
	}
	now, nowOK := d.snap.States.Get(key)
	var state statescript.StateWire
	if !nowOK {
		class := d.graphs[owner].State(index).Class
		if d.r.encoder.Codecs.IsSTEC(class) {
			return // it never reached the client as on
		}
		state = statescript.StateWire{Class: class}
	} else {
		state = statescript.StateWire{Class: now.Class, Active: now.Active, Payload: driver.PayloadOf(&d.r.wirePool, now.Payload)}
	}
	d.keys[driver.Key{Kind: driver.KindState, A: owner, B: index}] = true
	d.wire(owner).States[index] = state
}

// owe carries on the states the client is owed (driver.Stream.Owed: every chunk that turned them on was lost, and they may be off by
// now) where the snapshot has them off, as the lost chunk had them, so the client begins them a round trip late rather than never
// (Baptiste's grenade's heal effect 18EB n4 lasts 0.35 s: lost three chunks in a row, it was over before the loss was known). The
// snapshot the chunk leaves the client with has them on (left), so once it arrives a later delta turns them off: the lazy one
// (LazyTicks), as nothing else changed, so the client holds them up to that much longer. An instance that
// went since is kept while it is retired (retire: the client still holds it) and its owed states go on over the retire's off; its
// Gone follows once a chunk with them on arrived. One the client holds no more is given up.
func (d *deltaFrame) owe(owed map[driver.StateKey]driver.StateInfo) {
	for key, info := range owed {
		_, there := d.snap.Instances[key[0]]
		if _, kept := d.retired[key[0]]; !there && !kept {
			d.stream.Forgive(key)
			continue
		}
		if now, ok := d.snap.States.Get(key); ok && now.Active {
			continue // on now: it goes as the snapshot has it
		}
		d.keys[driver.Key{Kind: driver.KindState, A: key[0], B: key[1]}] = true
		d.wire(key[0]).States[key[1]] = statescript.StateWire{Class: info.Class, Active: true, Payload: driver.PayloadOf(&d.r.wirePool, info.Payload)}
		if d.owedOn == nil {
			d.owedOn = map[driver.StateKey]driver.StateInfo{}
		}
		d.owedOn[key] = info
	}
}

// rm adds the effects that played (Play-effect actions: the client plays an effect only when told to, by an RM item naming the
// node by its place in the graph's remote-sync list), and the ones a chunk since the acknowledged one carried: the client
// may have missed them. An RM is a key like the states are, ("rm", instance, index, the chunk it first went in); each item
// goes in the frame group of that chunk, which the client runs only while it has not applied that chunk (statescript.RM's
// Frame), so an item carried again plays once and two plays of one effect in two chunks play twice. next is the number the
// chunk being built gets. After commit 01b2eea7.
func (d *deltaFrame) rm(plays []runtime.Play, next int) []statescript.RM {
	var found map[driver.Key]bool // nearly no frame has one
	add := func(key driver.Key) {
		if found == nil {
			found = map[driver.Key]bool{}
		}
		found[key] = true
	}
	for key := range d.touched {
		if key.Kind == driver.KindRM {
			add(key)
		}
	}
	for _, p := range plays {
		if g := d.graphs[p.Instance]; g != nil {
			if index := slices.Index(g.RemoteNodes, p.Node); index >= 0 {
				add(driver.Key{Kind: driver.KindRM, A: p.Instance, B: index, C: next})
			}
		}
	}
	var items []statescript.RM
	for key := range found {
		g := d.graphs[key.A]
		if g == nil || key.B >= len(g.RemoteNodes) {
			continue // its instance went
		}
		d.keys[key] = true
		items = append(items, statescript.RM{Instance: key.A, Node: g.RemoteNodes[key.B], Frame: key.C})
	}
	slices.SortFunc(items, func(a, b statescript.RM) int {
		if a.Frame != b.Frame {
			return a.Frame - b.Frame
		}
		if a.Instance != b.Instance {
			return a.Instance - b.Instance
		}
		return slices.Index(d.graphs[a.Instance].RemoteNodes, a.Node) - slices.Index(d.graphs[b.Instance].RemoteNodes, b.Node)
	})
	return items
}

// sortedWires are the instance wires in instance order.
func (d *deltaFrame) sortedWires() []*statescript.InstanceWire {
	ids := make([]int, 0, len(d.wires))
	for id := range d.wires {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	list := make([]*statescript.InstanceWire, len(ids))
	for i, id := range ids {
		list[i] = d.wires[id]
	}
	return list
}

// snapGraphs are the graphs of the snapshot's instances only: a for-each scope (Replica.Snapshot skips it) never reaches the
// client, so nothing may name it (a run item of an unknown instance makes the client refuse the chunk, decode/chunk.go).
func snapGraphs(src driver.Source, snap *driver.Snapshot) statescript.Graphs {
	instances := src.Comp.Instances()
	out := make(statescript.Graphs, len(instances))
	for _, inst := range instances {
		if _, ok := snap.Instances[inst.ID]; ok {
			out[inst.ID] = inst.Graph
		}
	}
	return out
}
