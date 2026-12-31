// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"
	"maps"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// deltaBuild is one owner delta being put together: the wires of the instances that changed, the entity-scope
// variables that changed, and the keys the frame carries.
type deltaBuild struct {
	b      *BodyScript
	snap   *Snapshot
	base   *Snapshot
	graphs statescript.Graphs
	wires  map[int]*statescript.InstanceWire
	entity map[int]statescript.VarWire
	keys   KeySet
	failed error
	// retired are the instances only told their states are off this chunk; Gone follows once it is acknowledged
	retired map[int]InstanceInfo
	// carried: carryFinishes put a finish back on the frame
	carried bool
}

// Delta is an owner delta at CmFD from base; touched are the keys sent since base. It returns the frame, the keys it
// carries and the snapshot it leaves the client with.
func (b *BodyScript) Delta(base *Snapshot, touched Carried, cmfd int, correction bool) (*bits.Writer, KeySet, *Snapshot, error) {
	frame, keys, snap, _, err := b.delta(base, touched, cmfd, correction, false)
	return frame, keys, snap, err
}

// delta is Delta; with mayAck, a body's correction that would change nothing the newest chunk left the client with goes as an
// ack instead (ack true: C = 0 and no body, no keys, the snapshot the newest chunk left). The client's apply loop
// undoes every predicted record of a C = 1 frame and replays them: its state
// ends and begins then take the frame's time, 16 * CmFD, not the ms they had (the abort stamps the instance's clock,
// ), so a C = 1 at every frame moved every mid-frame end and begin of the owner's prediction to its frame's start
// (DD8 st3/st4 ended at 35528, the client took 35520; a slam begun at ms 13 as its cooldown ended went back to ms 0, and its
// damage chase gave 49.0 against the server's 47.6: autotest runs 2026-11-10). A frame with C = 0 undoes and replays nothing.
// Not for a controller (its rollback decides), nor while a finish is carried (carryFinishes counts on each chunk carrying it;
// the landing window's acks only not on a frame that queues a finish or puts one back), nor with an effect play to carry; within AckRun of the newest delta with data (mayAck). A frame near a change the client
// makes by itself goes as an ack too, though it changes something (windowAck: the landing window). After glorp-doom's
// Delta.
func (b *BodyScript) delta(base *Snapshot, touched Carried, cmfd int, correction, mayAck bool) (*bits.Writer, KeySet, *Snapshot, bool, error) {
	b.wirePool.Reset()
	if b.wireMap == nil {
		b.wireMap, b.entityMap, b.graphMap = map[int]*statescript.InstanceWire{}, map[int]statescript.VarWire{}, statescript.Graphs{}
	}
	clear(b.wireMap)
	clear(b.entityMap)
	clear(b.graphMap)
	for _, inst := range b.Comp.Instances() {
		b.graphMap[inst.ID] = inst.Graph
	}
	snap := b.Snapshot()
	room := max(len(b.lastKeys), snap.Vars.Len()+snap.States.Len()-base.Vars.Len()-base.States.Len()) // about as many keys as the last; the first gives all
	var keys KeySet
	if room <= maxKeyRoom {
		keys = takeKeyRoom()
	}
	if keys == nil {
		keys = make(KeySet, room)
	}
	d := &deltaBuild{
		b: b, snap: snap, base: base, graphs: b.graphMap,
		wires: b.wireMap, entity: b.entityMap, keys: keys,
	}
	b.lastKeys = d.keys
	d.carryFinishes(cmfd)
	d.instanceChanges(touched)
	d.varChanges(touched)
	if err := d.stateChanges(touched); err != nil {
		return nil, nil, nil, false, err
	}
	// the RM items of the owner chunks that never reached the client go first: no chunk carries an item again, and a lost one
	// took 0x1C7's hit sounds with it (a waiting delta a newer one replaced, one the next covered, a lost datagram; live 2026-11-28)
	var rm []statescript.RM
	for _, item := range b.Stream.takeLostRM() {
		if d.graphs[item.Instance] != nil {
			rm = append(rm, item)
		}
	}
	for _, play := range b.Comp.TakeOwnerPlays() {
		if d.graphs[play.Instance] != nil {
			rm = append(rm, statescript.RM{Instance: play.Instance, Node: play.Node})
		}
	}
	b.lastRM = rm
	s := b.Stream
	defer func() { b.begins = b.Comp.Begins() }()
	if mayAck && correction && d.failed == nil && b.rollback == nil && len(rm) == 0 && d.windowAck(cmfd) {
		for key, c := range s.finishes {
			delete(c.chunks, s.last+1) // the ack carries no finish (carryFinishes counted it as one that does)
			if len(c.chunks) == 0 {
				// no chunk carried it: a finish the client's class makes itself, as a server's goes with data (landing's newFinish)
				delete(s.finishes, key)
			}
		}
		// the written variables wait for the next correction, which the client's undo needs them in (Frames)
		if b.written == nil {
			b.written = b.giving
		} else {
			maps.Copy(b.written, b.giving)
		}
		b.giving = nil
		keepRoom(d.keys)
		// no empty set of its own: Frames would keep that as room (keyRooms), and each one grew again:
		// 7 KB a tick of a fight (MEASURED 2026-12-28, e2e TestPerfFight at 60 s)
		b.lastKeys = nil
		if d.snap.captured { // the ack holds the snapshot of the chunk before it, so no one holds this capture: the next one fills it
			b.spareCapture = d.snap
		}
		frame, err := b.encoder.OwnerDelta(cmfd, false, nil, nil, d.graphs, b.FrameMS, nil)
		return frame, b.lastKeys, s.LastSent(), true, err
	}
	d.writtenVars()
	if correction {
		d.unfilledVars()
		d.volleyOutputs()
	}
	for id := range d.snap.Instances { // a wire of each, kept by id: the order makes none of them differ
		w := d.wire(id)
		w.HasEvents = true
		w.Events = d.snap.Events[id]
	}
	if d.failed != nil {
		return nil, nil, nil, false, d.failed
	}
	list := b.deltaRoom.wires[:0]
	for _, w := range d.wires {
		list = append(list, w)
	}
	slices.SortFunc(list, func(a, b *statescript.InstanceWire) int { return a.ID - b.ID })
	b.deltaRoom.wires = list
	frame, err := b.encoder.OwnerDelta(cmfd, correction, list, d.entity, d.graphs, b.FrameMS, rm)
	return frame, d.keys, d.left(), false, err
}

// wire is the instance's wire, made on first use.
func (d *deltaBuild) wire(id int) *statescript.InstanceWire {
	if w, ok := d.wires[id]; ok {
		return w
	}
	info, ok := d.snap.Instances[id]
	if !ok {
		info, ok = d.base.Instances[id]
	}
	if !ok {
		d.failed = fmt.Errorf("driver: instance %d is neither in the snapshot nor in the base", id)
	}
	g := d.graphs[id]
	if g == nil {
		g = d.b.graphs.Graph(info.Graph)
	}
	w := d.b.wirePool.New(id, g, info.Parent)
	w.Owner = info.Owner
	w.IndexProxy = info.IndexProxy
	d.wires[id] = w
	return w
}

// instanceChanges marks the instances that appeared since the base as descriptors and the ones that went as gone.
func (d *deltaBuild) instanceChanges(touched Carried) {
	for id := range d.snap.Instances {
		if _, known := d.base.Instances[id]; !known { // new (a repeated descriptor is taken as the same instance)
			d.wire(id).Descriptor = true
			d.keys[Key{Kind: KindInstance, A: id, B: 0}] = true
		}
	}
	var gone []int // gone, or made and gone again since the base; nearly no frame has one
	for id := range d.base.Instances {
		if _, live := d.snap.Instances[id]; !live {
			gone = append(gone, id)
		}
	}
	for key := range touched {
		if key.Kind == KindInstance {
			_, live := d.snap.Instances[key.A]
			_, known := d.base.Instances[key.A]
			if !live && !known {
				gone = append(gone, key.A) // once: the key set holds an instance once
			}
		}
	}
	slices.Sort(gone)
	for _, id := range gone {
		if _, known := d.base.Instances[id]; !known {
			if d.retireUnacknowledged(id) {
				continue
			}
			// made, sent in a chunk nobody acknowledged and gone again: no snapshot tells its graph, so its entry holds the id
			// alone, which is right whether the client applied that chunk or not
			d.wires[id] = d.b.wirePool.New(id, nil, nil)
		}
		if d.retire(id) {
			continue
		}
		if _, known := d.base.Instances[id]; known && d.held(id) {
			d.keep(id, touched)
			continue
		}
		d.wire(id).Gone = true
		d.keys[Key{Kind: KindInstance, A: id, B: 0}] = true
	}
}

// retire tells the client an instance that is going has its states off, in a chunk of its own: the client destroys an instance
// before it reads the chunk's states, so a Gone alone never ends the states and the
// client-only effect states under them (STUStatescriptStateEffect stops when its state exits) play on (the same gap observers fixed for
// the other clients). It reports whether it did: the Gone then waits for the next chunk.
func (d *deltaBuild) retire(id int) bool {
	info, known := d.base.Instances[id]
	if !known {
		return false
	}
	on := map[int]StateInfo{}
	if d.b.Stream != nil { // on in the base or in a chunk since, which the client may have applied (s180)
		_, on, _ = d.b.Stream.MayHaveOnOf(id)
	}
	for _, entry := range d.base.States.Flat() {
		if entry.Key[0] == id && entry.Value.Active {
			on[entry.Key[1]] = entry.Value
		}
	}
	any := false
	for index, was := range on {
		any = true
		d.keys[Key{Kind: KindState, A: id, B: index}] = true
		d.wire(id).States[index] = statescript.StateWire{Class: was.Class}
	}
	if any {
		d.setRetired(id, info)
		d.keys[Key{Kind: KindInstance, A: id, B: 0}] = true
	}
	return any
}

// retireUnacknowledged is retire for an instance an unacknowledged chunk made with states on and that is gone again before
// any chunk with it was acknowledged (s180: a play made and destroyed within a round trip). A client that applied that chunk
// has the states on and would destroy the instance on a bare Gone without ending them; one that did not has no record of it
// and refuses states named without a descriptor. So the instance goes with its descriptor again (the one that has it keeps it:
// same id, graph and parent) and its states off; the Gone follows once this is acknowledged. False when no chunk left the
// client with a state of it on and it need not wait (held), or none held it.
func (d *deltaBuild) retireUnacknowledged(id int) bool {
	if d.b.Stream == nil {
		return false
	}
	info, on, held := d.b.Stream.MayHaveOnOf(id)
	g := d.b.graphs.Graph(info.Graph)
	if !held || len(on) == 0 && !d.held(id) || g == nil {
		return false
	}
	w := d.b.wirePool.New(id, g, info.Parent)
	w.Owner = info.Owner
	w.IndexProxy = info.IndexProxy
	w.Descriptor = true
	d.wires[id] = w
	for index, was := range on {
		d.keys[Key{Kind: KindState, A: id, B: index}] = true
		w.States[index] = statescript.StateWire{Class: was.Class}
	}
	d.setRetired(id, info)
	d.keys[Key{Kind: KindInstance, A: id, B: 0}] = true
	return true
}

func (d *deltaBuild) setRetired(id int, info InstanceInfo) {
	if d.retired == nil {
		d.retired = map[int]InstanceInfo{}
	}
	d.retired[id] = info
}

// held reports whether a controller's ended instance must not go yet (rollback.holds).
func (d *deltaBuild) held(id int) bool { return d.b.rollback != nil && d.b.rollback.holds(id) }

// keep leaves an ended instance on the client, and gives its touched states again as off: an undo may have begun them again.
func (d *deltaBuild) keep(id int, touched Carried) {
	d.setRetired(id, d.base.Instances[id])
	for key := range touched {
		if key.Kind != KindState || key.A != id {
			continue
		}
		if was, ok := d.base.States.Get(StateKey{id, key.B}); ok {
			d.keys[key] = true
			d.wire(id).States[key.B] = statescript.StateWire{Class: was.Class}
		}
	}
}

// left is the snapshot this chunk leaves the client with: the retired instances stay in it with their states off.
func (d *deltaBuild) left() *Snapshot {
	if len(d.retired) == 0 {
		return d.snap
	}
	out := d.snap
	if !d.snap.captured || d.b.rollback != nil { // else no one but this frame holds the capture: it is changed itself (Stream.release)
		copied := *d.snap
		out = &copied
		out.captured = false
		out.Instances = maps.Clone(d.snap.Instances)
		out.States = TableOf(slices.Clone(d.snap.States.Flat()))
	}
	for id, info := range d.retired {
		out.Instances[id] = info
		for _, entry := range d.base.States.Flat() {
			if entry.Key[0] == id {
				was := entry.Value
				was.Active = false
				out.States.Set(entry.Key, was)
			}
		}
	}
	return out
}

// liveness says whether an instance is in the snapshot. Keys come in order, so it looks an instance up once for all of its keys.
func (d *deltaBuild) liveness() func(int) bool {
	last, known, live := 0, false, false
	return func(id int) bool {
		if !known || id != last {
			_, live = d.snap.Instances[id]
			last, known = id, true
		}
		return live
	}
}

// varChanges puts every variable that differs from the base, or was touched since, on its instance's wire (owner 0:
// the entity-scope variables).
func (d *deltaBuild) varChanges(touched Carried) {
	live := d.liveness()
	changed := func(key VarKey, now, was *SnapVar, touched bool) bool {
		if key[0] != 0 && !live(key[0]) {
			return false
		}
		if touched {
			return true
		}
		// sameVar was called with absent values as zero ones: nil and no bindings
		var zero SnapVar
		if now == nil {
			now = &zero
		}
		if was == nil {
			was = &zero
		}
		return !sameVar(now, was)
	}
	for _, key := range sortedChanged(d.snap.Vars.Flat(), d.base.Vars.Flat(), touchedOf(touched, KindVar, &d.b.deltaRoom.vars), &d.b.deltaRoom.vars, changed) {
		owner, id := key[0], key[1]
		now, _ := d.snap.Vars.Get(key)
		d.keys[Key{Kind: KindVar, A: owner, B: id}] = true
		if owner == 0 {
			d.entity[id] = varWire(now)
		} else {
			d.wire(owner).Vars[id] = varWire(now)
		}
	}
}

// writtenVars puts the variables the frames this correction confirms wrote (BodyScript.giving) on their wires, changed or not,
// those the snapshot holds (one it does not hold has no value and no binding to give, which the client's undo leaves anyway).
func (d *deltaBuild) writtenVars() {
	giving := d.b.giving
	d.b.giving = nil
	if giving == nil {
		return
	}
	defer func() {
		clear(giving)
		d.b.writtenRoom = giving
	}()
	if len(giving) == 0 {
		return
	}
	live := d.liveness()
	for key := range giving {
		if d.keys[key] {
			d.b.noteGiven(key)
			continue
		}
		vk := VarKey{key.A, key.B}
		now, ok := d.snap.Vars.Get(vk)
		if !ok || (key.A != 0 && !live(key.A)) {
			continue
		}
		d.keys[key] = true
		d.b.noteGiven(key)
		if key.A == 0 {
			d.entity[key.B] = varWire(now)
		} else {
			d.wire(key.A).Vars[key.B] = varWire(now)
		}
	}
}

// readsAsNone reports whether a value is what the client reads in a variable its undo left at none: a zero number or a false
// (LIVE 2026-11-18, DVa_boost_matrix_underfire: 0x2CC n104 chased the charge #87 left at none from 0), so carrying it puts
// nothing right.
func readsAsNone(v SnapVar) bool {
	if len(v.Bindings) > 0 {
		return false
	}
	switch x := v.Value.(type) {
	case float64:
		return x == 0
	case int:
		return x == 0
	case bool:
		return !x
	}
	return false
}

// unfilledVars puts on a correction the instance variables the client's shadow tables lack since the entity turned local
// (BodyScript.Own), changed or not: the correction's undo may take back a first write the client predicted past it, which only
// the packet's value puts right. A variable leaves the list once a correction gave it for a write (given); the carry alone does
// not fill the table.
func (d *deltaBuild) unfilledVars() {
	b := d.b
	live := d.liveness()
	for key := range b.unfilled {
		vk := VarKey{key.A, key.B}
		now, ok := d.snap.Vars.Get(vk)
		if b.given[key] || !ok || !live(key.A) {
			delete(b.unfilled, key)
			eventlog.Filled(b.Frame, key.A, key.B)
			continue
		}
		if d.keys[key] || readsAsNone(now) {
			continue
		}
		d.keys[key] = true
		d.wire(key.A).Vars[key.B] = varWire(now)
	}
}

// volleyOutputs puts the outputs of the instances' volleys on a correction, changed or not. The client's begin of a volley
// writes them, and its first predicted write of one since the entity turned local undoes to no value (runtime.WriteLog). With
// ping, a correction from before the server saw that shot arrives after the write and cannot carry it for the write
// (writtenVars): the client re-ran the frame with no ammunition, asked for a reload and left the volley while the server fired
// (Soldier's #53, #51 and graph 0x254 n23, autotest fight_check at 80 ms, 2026-11-06, first shot of a life: #53 no value, then 0,
// then 30 about a round trip later). Other variables blank the same way, with no effect measured: carrying every held one took
// 67 KB per client per second against 43 and filled the datagrams (TestPerfFight), and the real rows stayed about the same.
func (d *deltaBuild) volleyOutputs() {
	for id := range d.snap.Instances {
		g := d.graphs[id]
		if g == nil {
			continue
		}
		for _, ref := range volleyOutputsOf(g) {
			owner := id
			if ref.Scope != expr.InstanceScope {
				owner = 0
			}
			now, ok := d.snap.Vars.Get(VarKey{owner, ref.ID})
			if !ok {
				continue // no value to give: the client's undo leaves what the server holds
			}
			d.keys[Key{Kind: KindVar, A: owner, B: ref.ID}] = true
			if owner == 0 {
				d.entity[ref.ID] = varWire(now)
			} else {
				d.wire(owner).Vars[ref.ID] = varWire(now)
			}
		}
	}
}

// stateChanges puts every state that differs from the base, or was touched since, on its instance's wire.
func (d *deltaBuild) stateChanges(touched Carried) error {
	live := d.liveness()
	changed := func(key StateKey, now, was *StateInfo, touched bool) bool {
		if !live(key[0]) {
			return false
		}
		return touched || !((now == nil && was == nil) || (now != nil && was != nil && sameState(now, was)))
	}
	for _, key := range sortedChanged(d.snap.States.Flat(), d.base.States.Flat(), touchedOf(touched, KindState, &d.b.deltaRoom.states), &d.b.deltaRoom.states, changed) {
		owner, index := key[0], key[1]
		now, nowOK := d.snap.States.Get(key)
		var state statescript.StateWire
		if !nowOK {
			g := d.graphs[owner]
			if index >= len(g.States) || g.States[index] == nil {
				return fmt.Errorf("driver: instance %d has no state %d", owner, index)
			}
			class := g.States[index].Class
			if d.b.encoder.Codecs.IsSTEC(class) {
				continue // it never reached the client as on
			}
			state = statescript.StateWire{Class: class}
		} else {
			state = statescript.StateWire{Class: now.Class, Active: now.Active, Payload: PayloadOf(&d.b.wirePool, now.Payload)}
		}
		d.keys[Key{Kind: KindState, A: owner, B: index}] = true
		d.wire(owner).States[index] = state
	}
	return nil
}
