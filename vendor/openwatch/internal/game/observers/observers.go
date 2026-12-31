// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package observers is other players' bodies as the other clients see them: their statescript in plain (H = 0) frames.
//
// Why a remote body showed no weapon: the third-person weapon is the weapon script's CosmeticEntity state (a rifle hero:
// 0254 st11, remote index 5), and its shots, ability effects and animations are the body's other remote-synced
// states. A client runs them for another player's body only from that body's statescript frames, and only the owner
// got any (owner frames). So every other client now gets the body's statescript as an H = 0 frame
// (statescript.Encoder.RemoteFullFrame), after the body's create arrived, and then H = 0 deltas of what changed
// (RemoteDelta), from the owner's body script on the server (the same instances and values the owner's client has):
//
// - the instances: the client builds the body's initial graphs itself (1..N), the frame makes the server's (weapon
// manager, weapons, SubScript children) from their descriptors;
// - the variables, without bindings (a binding names a state with the owner frames' width);
// - every remote-synced state that is on (StEC states also while off, with their counters), with its H = 0 payload:
// the weapon cosmetic, the volleys (the client shoots a rifle volley itself from it: sync NONE), animations,
// effects, the kill feed's pulser (01CF st108), the HUD presenters (UXPresenter) and so on: every state the data marks
// remote-synced, as its sync flag says (user 2026-11-03: nothing stripped that stock would send). The client draws a
// presenter only where its context evaluates: an owner-HUD slot under a
// variable only the owner's client writes stays off on the others.
//
// A body whose hero's statescript the server does not run gets none: it still shows no weapon.
//
// Replica builds the frames, from a driver.Source: the statescript component of any entity, with its body's word on what the server keeps
// to itself. A driver.Stream, one for each entity and client, numbers them. The Observers do this for the bodies; the mode entity's runner
// is another user (package modescript), whose frames match/modesend.go sends and holds back by Activity and LazyTicks too.
//
// A viewer who controls another body, a pet's say, gets that body's frames as its owner (driver.BodyScript.Own), on the stream it already
// had. The observers leave the pair alone for that time and then go on with a plain delta from what was acknowledged: a second full frame
// is never sent.
//
// The package knows the match only through Roster, Viewer and Body.
package observers

import (
	"fmt"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// LazyTicks is how often a delta of values only (no state on or off) goes at most (the ultimate's meter).
const LazyTicks = 8

// Logger is where the observers write what failed.
type Logger interface {
	Warnf(format string, args ...any)
}

// Viewer is a player whose client watches the others.
type Viewer interface {
	// Slot is the player's number in the match.
	Slot() int
	// Name is the player's name, for the log.
	Name() string
	// Ready reports whether the player's client is connected and the player has spawned.
	Ready() bool
	// Seen reports whether the player's client has the body, from an earlier frame (the body is tracked and its create
	// frame has passed).
	Seen(body uint32) bool
	// Tracks reports whether the match tracks the body for this client at all, even in the frame of its create.
	Tracks(body uint32) bool
	// SeenBodies lists every body the client has. The list may be the player's own: read it, do not keep or change it.
	SeenBodies() []uint32
	// Queue puts entity updates in the client's next datagram.
	Queue(updates ...*world.EntityUpdate)
}

// Body is a body other clients can see: a player's, or the ghost of a spent body.
type Body interface {
	// Entity is the body's entity id.
	Entity() uint32
	// Name is the body's name, for the log.
	Name() string
	// PlayerSlot is the slot of the player the body is, or -1 for a ghost.
	PlayerSlot() int
	// Script is the body's statescript; nil for a body that has none (no body yet, or a hero the VM does not run).
	Script() *driver.BodyScript
}

// VolleyHolder is a body whose weapon volleys are reported on past their end, through the frame after the one they ended in
// (volleyHeld). A server-shot body (a training bot) fires one shot an activation, so its volley is on and off inside one frame
// and a snapshot taken between frames would never name it; the client starts a shot record's projectile only while it holds
// that volley's context, which the volley's state being on makes, and the record goes the frame after its shot.
type VolleyHolder interface {
	HoldVolleys() bool
}

// EagerBody is a body whose changed values go to the clients the tick they change, not after the lazy wait (LazyTicks):
// a training bot, whose hit reaction's strength (0E8C #400) is on for a tenth of a second, less than the wait, so that
// one in nine of its flinches reached the clients.
type EagerBody interface {
	EagerValues() bool
}

// Driver is a viewer who can take over the controls of a body.
type Driver interface {
	// Drives says the viewer controls the body now.
	Drives(body uint32) bool
}

// PetMaster is a viewer that may master pets: the client of a pet's master sees an effect parented to the pet (playsFor).
type PetMaster interface {
	MastersPet(entity uint32) bool
}

// Roster is what the observers ask of the match, every tick.
type Roster interface {
	// Viewers are the players, in slot order.
	Viewers() []Viewer
	// Bodies are the players' bodies and the husks' ghosts, in the match's order.
	Bodies() []Body
	// Tick is the server's frame number.
	Tick() int
	// Label names the match for the log.
	Label() string
}

// SnapshotTracer is a body that logs which of its sent states changed (OW174_STATE_TRACE=on), once a tick however many viewers it has. It
// is for a body only others see, such as a map object: one with an owner is traced from the owner's frames (driver.BodyScript.Snapshot).
type SnapshotTracer interface {
	TraceSnapshot(snap *driver.Snapshot)
}

// Observers are the H = 0 statescript frames of every player's body for every other client.
type Observers struct {
	// Update's own, kept for their room
	ownLive       map[watchKey]bool
	pass          int // Update's count: a watch a viewer still sees takes it (Watch.seen)
	shareRoom     map[*driver.Snapshot]*snapShared
	snaps         []*driver.Snapshot
	chased        []bool // by the body's place: its snapshot holds a value an untold chase moves (Replica.chasing)
	plays, unseen [][]runtime.Play
	Replica
	roster     Roster
	log        Logger
	stateTrace bool // OW174_STATE_TRACE=on
	// watches are each body's watches, by its entity: Update looks a body's up once a tick (placed, by the body's place), not
	// once for every viewer (a match has some 200 bodies, its objects among them, and 12 viewers).
	watches map[uint32]*bodyWatches
	placed  []placedBody
	// seen is dropUnseen's last: each viewer's slot and the bodies it saw; watchesMoved says a watch was made or dropped since
	seen, seenRoom []uint32
	watchesMoved   bool
	// Silent leaves a viewer with the full frame it has: no delta is made once one has arrived. For tests that read the server
	// state only (the bodies' watches and their arrival still run, as the server's own rules read them).
	Silent bool
	own    map[watchKey]*Watch // each OwnReeler viewer's own body, as its reels hold it (ownReel)
	// keyHeads are each body's newest reel key node (keyNodeOf), by entity; keysSwept the tick they were last swept of the gone
	keyHeads  map[uint32]*keyHead
	keysSwept int
	// Parallel takes the snapshots and builds the frames of different bodies on other threads as well (flush; OW174_PARALLEL_SNAPSHOT=on,
	// which the match sets every tick): every client gets the bytes it gets without.
	Parallel bool
	// Spread counts the ticks whose jobs ran on more than one thread (flush), for tests.
	Spread int
	// Late counts those of them with a risky body built after the threads (flush), for tests.
	Late     int
	jobs     []frameJob                  // the tick's, while flush has them
	jobsHeld int                         // how many places of the room of jobs may still hold a job (put)
	order    []int                       // flush's: the jobs by the body's place
	starts   []int                       // flush's: where each place's jobs begin in order
	next     []int                       // flush's: by place, where its next job goes in order
	headed   []uint64                    // flush's: by place, the body whose reel key head it made sure of, plus 1
	spread   []int                       // flush's: the bodies (indexes of starts) the threads build
	late     []int                       // flush's: the risky bodies, built after them on the match's thread
	helpers  []*Replica                  // the rooms flush's helpers work in, one each
	entities map[uint64]bool             // distinct's room
	risks    map[*graph.Graph]*graphRisk // riskOf's, by graph
}

// watchKey has no padding, so that it hashes as one word: Update asks for every viewer and body, every tick.
type watchKey struct {
	viewer int32
	body   uint32
}

// placedBody is what Update asks of a body once for all of its viewers.
type placedBody struct {
	entity  uint32
	slot    int
	script  *driver.BodyScript
	watches *bodyWatches
}

// bodyWatches are one body's watches, one per viewer slot that has one.
type bodyWatches struct{ list []slotWatch }

type slotWatch struct {
	viewer int32
	w      *Watch
}

// of is the viewer slot's watch, nil for none (b nil too).
func (b *bodyWatches) of(viewer int32) *Watch {
	if b != nil {
		for _, s := range b.list {
			if s.viewer == viewer {
				return s.w
			}
		}
	}
	return nil
}

// watchOf is the watch of key, nil for none.
func (o *Observers) watchOf(key watchKey) *Watch { return o.watches[key.body].of(key.viewer) }

// setWatch makes w the watch of key.
func (o *Observers) setWatch(key watchKey, w *Watch) {
	o.watchesMoved = true
	b := o.watches[key.body]
	if b == nil {
		b = &bodyWatches{}
		o.watches[key.body] = b
	}
	for i := range b.list {
		if b.list[i].viewer == key.viewer {
			b.list[i].w = w
			return
		}
	}
	b.list = append(b.list, slotWatch{key.viewer, w})
}

// dropWatch lets the watch of key go.
func (o *Observers) dropWatch(key watchKey) {
	if b := o.watches[key.body]; b != nil {
		o.watchesMoved = true
		b.list = slices.DeleteFunc(b.list, func(s slotWatch) bool { return s.viewer == key.viewer })
	}
}

// New returns the observers of a match.
func New(roster Roster, graphs *graph.Store, encoder *statescript.Encoder, log Logger, stateTrace bool) *Observers {
	return &Observers{Replica: Replica{graphs: graphs, encoder: encoder, reuse: true}, roster: roster, log: log, stateTrace: stateTrace,
		watches: map[uint32]*bodyWatches{}, own: map[watchKey]*Watch{}, keyHeads: map[uint32]*keyHead{}}
}

// OthersSee reports whether a Play-effect action shows anything for a client that does not own its attachment, as the
// client decides it, after commit 76712d0a: an RM item makes the client run the action (CODE
// vt+0x50), which makes the effect on the entity's scene node, and an effect instance
// plays only the components whose viewer byte has the instance's viewer bit (props.EffectViewers). ViewOthers is the bit for
// that client. An action whose m_force1PViewedTargets or m_forceLocalViewedTargets list may
// name the viewer's own entity (it then sets 0x400 or 0x800 on the effect's node, and; the lists are not
// evaluated per viewer here) goes to every viewer. The same applies when the effect is dynamic or its viewers are unknown.
func (o *Observers) OthersSee(node *graph.Node) bool {
	if node == nil {
		return true
	}
	if node.Fields[stuname.M_force1PViewedTargets] != nil || node.Fields[stuname.M_forceLocalViewedTargets] != nil {
		return true
	}
	effect := data.GUID(node.Field("m_effect.m_effect"))
	if effect == 0 {
		return true
	}
	viewers, ok := o.graphs.EffectViewers(effect)
	return !ok || viewers&props.ViewOthers != 0
}

// Watch is one other player's body on one client: its create's arrival and the chunks it got.
type Watch struct {
	Body    uint32
	Arrived bool
	stream  *driver.Stream
	ready   func() bool // an optional dependency of the first frame
	// sent is the activity of the last snapshot sent.
	sent     string
	hasSent  bool
	nextLazy int    // the tick from which a values-only delta may go
	keyLast  int    // the chunk number the viewer's reels last got a key frame for (ReelKeyer)
	feedLine string // the kill feed's pulser as last logged (OW174_STATE_TRACE)
	seen     int    // the last Update whose viewer still saw the body (Observers.pass)
}

type createArrived struct{ watch *Watch }

// Arrived is the transport's ack of the body's create.
func (c createArrived) Arrived(int) { c.watch.Arrived = true }

// Created hooks another player's body create for the viewer's client: its frames go once the client has it.
func (o *Observers) Created(viewer Viewer, other Body, update *world.EntityUpdate) {
	o.CreatedAfter(viewer, other, update, nil)
}

// CreatedAfter also waits for ready before sending the first frame, if ready is set.
func (o *Observers) CreatedAfter(viewer Viewer, other Body, update *world.EntityUpdate, ready func() bool) {
	w := &Watch{Body: other.Entity(), stream: driver.NewStream(other.Entity()), ready: ready}
	o.setWatch(watchKey{int32(viewer.Slot()), other.Entity()}, w)
	update.Stream = createArrived{w}
}

// Has reports whether the viewer's client has the body's statescript (its first frame arrived).
func (o *Observers) Has(viewer Viewer, body uint32) bool {
	w := o.watchOf(watchKey{int32(viewer.Slot()), body})
	return w != nil && w.stream.Base() != nil
}

// Stream is the stream of the body's frames to the viewer; nil when it watches none. A viewer who takes the body's controls gets the
// owner's frames on it, so that the numbers and the base go on.
func (o *Observers) Stream(viewer Viewer, body uint32) *driver.Stream {
	if w := o.watchOf(watchKey{int32(viewer.Slot()), body}); w != nil {
		return w.stream
	}
	return nil
}

// Update sends this tick's frames: for every viewer, the bodies of the others whose create arrived.
func (o *Observers) Update() {
	if o.shareRoom == nil {
		o.shareRoom, o.ownLive = map[*driver.Snapshot]*snapShared{}, map[watchKey]bool{}
	}
	clear(o.shareRoom)
	o.setShared(o.shareRoom)
	defer o.setShared(nil) // what a tick's viewers share holds for that tick alone
	bodies := o.roster.Bodies()
	// by the body's place in bodies
	o.snaps = zeroed(o.snaps, len(bodies))   // its snapshot this tick, shared by every viewer
	o.chased = zeroed(o.chased, len(bodies)) // and whether an untold chase moves a value of it
	o.plays = zeroed(o.plays, len(bodies))   // the effects it played since the last tick, shared by every viewer
	o.unseen = zeroed(o.unseen, len(bodies)) // those no other client's view shows, for its owner's reels alone (ownReel)
	plays, unseen := o.plays, o.unseen
	othersSee := o.OthersSee // taken once: a method value allocates each time it is taken
	// Taken every tick, whoever watches, so that an effect plays when it happens. Every body the other clients are sent keeps
	// its Play-effect actions from here on, a player's own body too: its owner predicts them, but another client runs no node
	// of a remote instance itself and plays one only when an RM item names it; the owner is never sent its
	// own body's frames here (the viewer loop skips it), so it gets none of them. After commit
	// 01b2eea7, where RecordPlays was set only for the wrapped entities and no hero's effect reached another client.
	for i, body := range bodies {
		if script := body.Script(); script != nil {
			script.Comp.RecordPlays = true
			script.Comp.OthersSee = othersSee
			plays[i] = script.Comp.TakePlays()
			unseen[i] = script.Comp.TakeUnseenPlays()
		}
	}
	clear(o.ownLive)
	o.jobsHeld = max(o.jobsHeld, len(o.jobs)) // a tick that panicked leaves its jobs
	o.jobs = o.jobs[:0]
	// side by side only where no line of the state trace could change places and no two bodies share a watch or a snapshot's shares
	parallel := o.Parallel && !o.stateTrace && o.distinct(bodies)
	o.placed = zeroed(o.placed, len(bodies))
	for i, body := range bodies {
		row := &o.placed[i] // asked once, not by each viewer
		row.entity, row.slot, row.script = body.Entity(), body.PlayerSlot(), body.Script()
		row.watches = o.watches[row.entity] // a watch the loop lets go (finish) leaves its body's list, which this holds
	}
	seen := o.seen
	if o.watchesMoved {
		seen = nil
	}
	for _, viewer := range o.roster.Viewers() {
		slot := viewer.Slot()
		// with the viewer's list of bodies as dropUnseen left it, and no watch made since, it tracks the body of each of its watches
		tracks := false
		if list := viewer.SeenBodies(); len(seen) >= 2+len(list) && seen[0] == uint32(slot) && seen[1] == uint32(len(list)) {
			tracks, seen = slices.Equal(seen[2:2+len(list)], list), seen[2+len(list):]
		} else {
			seen = nil
		}
		if !viewer.Ready() {
			continue
		}
		for i, other := range bodies {
			row := &o.placed[i]
			if row.slot == slot {
				o.ownReel(viewer, other, i, append(slices.Clone(playsFor(viewer, plays[i])), unseen[i]...), parallel)
				continue
			}
			script := row.script
			if script == nil || script.Retired() {
				continue
			}
			key := watchKey{int32(slot), row.entity}
			w := row.watches.of(key.viewer)
			if w == nil || !w.Arrived || !tracks && !viewer.Tracks(row.entity) {
				continue
			}
			if driver.SnapCheck() && !viewer.Tracks(row.entity) {
				panic(fmt.Sprintf("OW_SNAP_CHECK: viewer %d has a watch of %X, which it does not track", slot, row.entity))
			}
			if w.ready != nil {
				if !w.ready() {
					continue
				}
				w.ready = nil
			}
			if d, ok := viewer.(Driver); ok && d.Drives(row.entity) {
				continue // the owner's frames it gets go on this stream
			}
			if o.Silent && w.stream.Last() != 0 {
				continue
			}
			o.put(viewer, viewer, other, script, w, key, i, playsFor(viewer, plays[i]), eagerOf(other), false)
			o.take(parallel)
		}
	}
	if parallel {
		o.flush()
	}
	o.dropUnseen()
	ownLive := o.ownLive
	for key := range o.own {
		if !ownLive[key] {
			delete(o.own, key)
		}
	}
	if o.roster.Tick()%60 == 0 { // about once a second: what a gone body's last snapshot links to holds its whole script
		for entity := range o.kept {
			if !slices.ContainsFunc(bodies, func(b Body) bool { s := b.Script(); return s != nil && s.Comp.Entity == entity }) {
				delete(o.kept, entity)
			}
		}
	}
}

// dropUnseen lets the watches go whose viewer no longer sees the body. With no watch made or dropped and every viewer's list of bodies
// as at the last call, each watch left then stays.
func (o *Observers) dropUnseen() {
	seen := o.seenRoom[:0]
	for _, viewer := range o.roster.Viewers() {
		bodies := viewer.SeenBodies()
		seen = append(append(seen, uint32(viewer.Slot()), uint32(len(bodies))), bodies...)
	}
	same := !o.watchesMoved && slices.Equal(seen, o.seen)
	o.seen, o.seenRoom, o.watchesMoved = seen, o.seen, false
	if same {
		return
	}
	o.pass++ // each watch has a key of its own, so a stamp through its key marks that key alone
	for _, viewer := range o.roster.Viewers() {
		slot := int32(viewer.Slot())
		for _, body := range viewer.SeenBodies() {
			if w := o.watches[body].of(slot); w != nil {
				w.seen = o.pass
			}
		}
	}
	for body, b := range o.watches {
		kept := b.list[:0]
		for _, s := range b.list {
			if s.w.seen == o.pass {
				kept = append(kept, s)
			}
		}
		clear(b.list[len(kept):])
		if b.list = kept; len(kept) == 0 {
			delete(o.watches, body)
		}
	}
}

// playsFor keeps a private effect (runtime.Play.PrivateTo: no ViewOthers component, parented to another entity) for the
// viewers whose client sees it. CODE: the client's Play effect resolves its parent from m_parentEntity (+0xB8),
// or from m_offset (+0xE0) when m_autoParentIfOffsetIsEntity (+0xA0) is set, and hangs the effect's scene node
// under the parent's; a child node takes 0x800000 / 0x1000000 from a parent carrying 0x800400 /
// 0x1000800, so on the client whose own body (or the pet it drives) is the parent it plays its ViewOwn and
// ViewOwnWorld components. A pet parent gives the node 0x1000000 (ViewOwnWorld,
// /) when world_is_local_player_id holds for the pet's master id (pet
// runtime +0xD8): its master's client sees it too. HYPOTHESIS: that pet branch is gated by the pet's runtime bytes
// +280 / +281 (+281 when m_treatAsImpact, +0x138, is true), likely from STUPetComponent's m_petMasterView (+0x1C), not
// traced; the master is always given it here. Refuted by a pet effect the master's client does not play.
func playsFor(viewer Viewer, plays []runtime.Play) []runtime.Play {
	hidden := func(p runtime.Play) bool {
		if p.PrivateTo == 0 {
			return false
		}
		if owner, ok := viewer.(interface{ Body() uint32 }); ok && p.PrivateTo == owner.Body() {
			return false
		}
		if m, ok := viewer.(PetMaster); ok && m.MastersPet(p.PrivateTo) {
			return false
		}
		d, ok := viewer.(Driver)
		return !ok || !d.Drives(p.PrivateTo)
	}
	if slices.ContainsFunc(plays, hidden) {
		return slices.DeleteFunc(slices.Clone(plays), hidden)
	}
	return plays
}

// zeroed is s at length n with nothing in it.
func zeroed[T any](s []T, n int) []T {
	s = slices.Grow(s[:0], n)[:n]
	clear(s)
	return s
}

// snapshotOnce is the body's snapshot this tick, taken once for every viewer (o.snaps[i], with o.chased[i]), in r: the Observers' own
// Replica, or the helper whose thread has the body (flush).
func (o *Observers) snapshotOnce(r *Replica, body Body, script *driver.BodyScript, i int) *driver.Snapshot {
	held := &o.snaps[i]
	if *held != nil {
		return *held
	}
	hold := false
	if h, ok := body.(VolleyHolder); ok {
		hold = h.HoldVolleys()
	}
	snap := r.Draft(script.Source(), hold)
	*held, o.chased[i] = snap, r.chasing
	if t, ok := body.(SnapshotTracer); ok {
		t.TraceSnapshot(snap)
	}
	return snap
}

func eagerOf(body Body) bool {
	e, ok := body.(EagerBody)
	return ok && e.EagerValues()
}

// OwnReeler is a viewer whose reels (match reel.Views) view from its own body: a kill cam of its kills, its Play of the
// Game. Its client is never sent its own body's H = 0 frames (it gets owner frames, which the reels leave out: a replay
// world runs no commands and has no local owner), so without these a replay showed the viewer's own hero with none of its
// remote-synced states: no weapon (the weapon script's CosmeticEntity state, the package comment) and no animation states,
// the default pose (live playtest 2026-11-01 on 2f8c4b7e; kill-cam-and-highlights.md 17.1: the recorder sees
// every player as another player, its statescript as remote packets). ReelOwn records the frames for the reels only.
type OwnReeler interface {
	ReelOwn(updates ...*world.EntityUpdate)
}

// reelSink is a viewer whose queued frames go to its reels (OwnReeler), not to its client.
type reelSink struct {
	Viewer
	out OwnReeler
}

func (s reelSink) Queue(updates ...*world.EntityUpdate) { s.out.ReelOwn(updates...) }

// ownReel builds the viewer's own body's H = 0 frames, as any other client is sent them, for its reels: a full frame first,
// then deltas, each taken as arrived at once (a reel holds every chunk the recorder made, in order: none is lost), plus the
// key frames a reel's first frame starts from (reelKey). The viewer keeps such a stream for the body while ownLive has it. plays
// are all the effects the body ran, OthersSee's refusals too: a replay viewed from the body shows its own view's effects (the
// hit and kill sounds of 0x1C7, which live go to the owner alone), and nothing predicts them there.
func (o *Observers) ownReel(viewer Viewer, own Body, i int, plays []runtime.Play, parallel bool) {
	r, ok := viewer.(OwnReeler)
	script := own.Script()
	if !ok || script == nil || script.Retired() {
		return
	}
	key := watchKey{int32(viewer.Slot()), own.Entity()}
	w := o.own[key]
	if w == nil {
		w = &Watch{Body: own.Entity(), Arrived: true, stream: driver.NewStream(own.Entity())}
		o.own[key] = w
	}
	if o.Silent && w.stream.Last() != 0 {
		o.ownLive[key] = true
		return
	}
	o.put(viewer, reelSink{viewer, r}, own, script, w, key, i, plays, eagerOf(own), true)
	o.take(parallel)
}

// traceFeed logs the kill feed's pulser (01CF st108) and its killer as each viewer's frames carry them, when they change
// (OW174_STATE_TRACE=on): to find which client is not sent the line.
func (o *Observers) traceFeed(viewer Viewer, other Body, w *Watch, snap *driver.Snapshot) {
	if !o.stateTrace {
		return
	}
	for id, info := range snap.Instances {
		if info.Graph != driver.FeedGraph {
			continue
		}
		pulser, on := snap.States.Get(driver.StateKey{id, 108})
		killer, _ := snap.Vars.Get(driver.VarKey{id, 392})
		line := fmt.Sprintf("%v %v %v", on, pulser.Payload, killer.Value)
		if line == w.feedLine {
			return
		}
		w.feedLine = line
		o.log.Warnf("[game] %s: kill feed of %s's body, as %s's frames carry it: pulser on %v %v, killer %v", o.roster.Label(), other.Name(), viewer.Name(), on, pulser.Payload, killer.Value)
		return
	}
}

// ReelKeyer is a viewer that keeps reels (match reel.Views): it is told, after every chunk of a body it is sent, what its client
// holds of the body then, as a full frame built on demand. A reel's first frame has to give the replay world each body's
// statescript in full, because a replay applies a delta only when first <= applied + 1 (Stream), and a reel window starts long
// after the body's full frame.
type ReelKeyer interface {
	ReelKey(body uint32, last int, full interface{ Full() (*bits.Writer, error) })
}

// reelKey tells a ReelKeyer viewer the snapshot the body's newest chunk leaves its client with, numbered as that chunk, once
// per chunk. The graphs are taken now: the body's instances can be gone by the time a reel is cut.
// node is keyNodeOf of the newest chunk's snapshot when flush made it already (keyAhead), else nil.
func (o *Observers) reelKey(viewer Viewer, script *driver.BodyScript, w *Watch, node *keyNode) {
	k, ok := viewer.(ReelKeyer)
	s := w.stream
	if !ok || s.Last() == 0 || s.Last() == w.keyLast {
		return
	}
	snap := s.LastSent()
	if snap == nil {
		return
	}
	w.keyLast = s.Last()
	if node == nil {
		node = o.keyNodeOf(w.Body, snap) // the key keeps the node, not the snapshot (reelkeys.go)
	}
	// the frame the chunk went at, which a reel that starts from the key replays it at
	end := frameEndOf(script.Source())
	set := &node.block.sets[node.set]
	if set.graphs == nil { // the first key of the instances: their graphs, the same for each node and viewer that holds them
		if _, ours := o.shared[snap]; ours { // this tick's snapshot, whose graphs its viewers share; a left copy is in no share
			set.graphs = o.graphsOf(script.Source(), snap)
		} else {
			set.graphs = snapGraphs(script.Source(), snap)
		}
	}
	if !node.keyed {
		node.end, node.keyed = end, true
	}
	if end != node.end { // a later key of the node, at another frame
		if again := node.again(end); again != nil {
			k.ReelKey(w.Body, s.Last(), again)
			return
		}
		graphs := set.graphs
		k.ReelKey(w.Body, s.Last(), keyFunc(func() (*bits.Writer, error) { return o.fullFrame(graphs, node.snapshot(), end) }))
		return
	}
	k.ReelKey(w.Body, s.Last(), node)
}

// keyFunc is a func as a key's frame maker (ReelKeyer).
type keyFunc func() (*bits.Writer, error)

// Full calls f.
func (f keyFunc) Full() (*bits.Writer, error) { return f() }

// frameJob is one viewer's frames of one body in a tick: build takes the body's snapshot if no job did yet (snapshotOnce), makes the
// frames and puts them on the pair's stream; finish queues them, keys the viewer's reels and logs. What a build reads and writes is
// the body's and the pair's alone, unless the tick is risky (parallel.go), so flush runs different bodies' builds side by side.
type frameJob struct {
	viewer, sink Viewer // sink: where the frames go, the viewer or its own body's reels (reelSink)
	body         Body
	script       *driver.BodyScript
	w            *Watch
	key          watchKey
	place        int // the body's place in the tick's bodies
	plays        []runtime.Play
	eager, own   bool             // eager: an EagerBody's (build adds a chase's); own: the viewer's own body, for its reels (ownReel)
	snap         *driver.Snapshot // build's: the body's snapshot
	keyNode      *keyNode         // flush's thread's: the reel key node of the newest chunk (keyAhead), nil for finish to make
	// what build made
	update *world.EntityUpdate
	keys   driver.KeySet // a delta's
	err    error
	panic  any // flush's: raised once the other jobs are finished
}

// put puts a job last on jobs. Its place still holds the job of the last tick, most often of the same viewer and body, and only
// what differs is written: while the garbage collector marks, each pointer written costs about 0.1 us (the old and the new object are
// marked). MEASURED 2026-12-28, e2e TestLoadMatches with 16 matches on 8 cores: writing and clearing whole jobs took 0.35 of the
// 13.8 ms a match worked a tick in the mark.
func (o *Observers) put(viewer, sink Viewer, body Body, script *driver.BodyScript, w *Watch, key watchKey, place int, plays []runtime.Play, eager, own bool) {
	n := len(o.jobs)
	if n < cap(o.jobs) {
		o.jobs = o.jobs[:n+1]
	} else {
		o.jobs = append(o.jobs, frameJob{})
	}
	j := &o.jobs[n]
	if j.viewer != viewer {
		j.viewer = viewer
	}
	if j.sink != sink {
		j.sink = sink
	}
	if j.body != body {
		j.body = body
	}
	if j.script != script {
		j.script = script
	}
	if j.w != w {
		j.w = w
	}
	if j.plays != nil || plays != nil {
		j.plays = plays
	}
	if j.keyNode != nil {
		j.keyNode = nil
	}
	if j.update != nil {
		j.update = nil
	}
	if j.keys != nil {
		j.keys = nil
	}
	if j.err != nil {
		j.err = nil
	}
	if j.panic != nil {
		j.panic = nil
	}
	j.key, j.place, j.eager, j.own = key, place, eager, own // snap is build's
}

// take builds and finishes the job just put last on jobs here, or keeps it for flush.
func (o *Observers) take(parallel bool) {
	if parallel {
		return
	}
	last := &o.jobs[len(o.jobs)-1]
	o.build(&o.Replica, last, o.roster.Tick())
	o.finish(last)
	*last = frameJob{}
	o.jobs = o.jobs[:len(o.jobs)-1]
}

// build makes the job's frame in r, if any, and puts it on the stream; the viewer's own body's chunks are taken as arrived at once.
func (o *Observers) build(r *Replica, j *frameJob, tick int) {
	if snap := o.snapshotOnce(r, j.body, j.script, j.place); j.snap != snap {
		j.snap = snap
	}
	j.eager = j.eager || o.chased[j.place]
	if err := r.frames(j, tick); err != nil {
		j.err = err
	}
	o.snaps[j.place] = j.snap // kept by now, when the frames hold it
	if s := j.w.stream; j.own && j.err == nil && s.Last() > s.BaseLast() {
		s.Arrived(s.Last())
	}
}

func (r *Replica) frames(j *frameJob, tick int) error {
	s, w, snap := j.w.stream, j.w, j.snap
	if s.Last() == 0 {
		snap = r.Keep(j.script.Source(), snap)
		j.snap = snap
		frame, err := r.FullFrame(j.script.Source(), snap)
		if err != nil {
			return err
		}
		j.update = s.Full(frame, snap)
		w.sent, w.hasSent, w.nextLazy = r.Activity(snap), true, tick+LazyTicks
		return nil
	}
	if s.Base() == nil {
		return nil // the full frame is still on its way
	}
	act := r.Activity(snap)
	s.ExpireOwed(tick)
	// an eager body's values that changed since its last chunk send it at once: compared only when nothing else does (most pairs).
	// A lost newest chunk goes again at once: what it began (Baptiste's grenade's heal effect 18EB n4, 0.35 s) can end before the
	// lazy delta, and the viewer never sees it; so does a state the client is owed that no chunk on its way carries (Owed).
	if w.hasSent && act == w.sent && tick < w.nextLazy && len(j.plays) == 0 && (!j.eager || r.sameValuesOf(snap, s.LastSent())) && !s.NewestLost() &&
		!s.OwesUnsent() {
		return nil
	}
	snap = r.Keep(j.script.Source(), snap)
	j.snap = snap
	frame, keys, left, err := r.DeltaSnap(j.script.Source(), s, snap, j.plays)
	if err != nil {
		return err
	}
	if frame != nil {
		j.keys, j.update = keys, s.DeltaTwin(frame, left, keys, r.twinOf(snap, frame))
		j.update.Late = true
		w.sent, w.hasSent, w.nextLazy = act, true, tick+LazyTicks
	}
	return nil
}

// finish queues what the job built, keys the viewer's reels with it and logs, as the viewer loop has the job.
func (o *Observers) finish(j *frameJob) {
	if j.err != nil {
		if j.own {
			o.log.Warnf("[game] %s: %s's own body frames for its reels failed: %v", o.roster.Label(), j.viewer.Name(), j.err)
			delete(o.own, j.key)
		} else {
			o.log.Warnf("[game] %s: %s's body frames for %s failed: %v", o.roster.Label(), j.body.Name(), j.viewer.Name(), j.err)
			o.dropWatch(j.key)
		}
		return
	}
	if j.update != nil {
		j.script.TraceFeedFrame(j.keys, j.viewer.Name(), j.update.ChunkLast) // a full frame has no keys: it logs nothing
		j.sink.Queue(j.update)
	}
	o.reelKey(j.viewer, j.script, j.w, j.keyNode)
	if j.own {
		o.ownLive[j.key] = true
		return
	}
	o.traceFeed(j.viewer, j.body, j.w, j.snap)
}

// SnapshotOf is the body as the clients would have it now (for tests and diagnostics; from main).
func (o *Observers) SnapshotOf(body Body) *driver.Snapshot {
	script := body.Script()
	if script == nil {
		return &driver.Snapshot{Instances: map[int]driver.InstanceInfo{}}
	}
	return o.Snapshot(script.Source(), false)
}
