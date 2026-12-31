// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

// The whole match as one reel file, for the Replays tab (docs/DESIGN.md "Replays"), read from the match's reel views (Views)
// and nothing else: the records every viewer was given each tick, which the kill cam and the Play of the Game are cut from. The
// recording takes no hook in Views; Flush reads the ticks the views gained since its last call (the tail of each viewer's records and key frames)
// before they age out of Keep, and a viewer's ticks still unread when it leaves are taken from its views first (Leave).
//
// Each entity's records are those of one viewer (its source), so its creates, updates, statescript chunks and movement are one
// client's consistent stream. A player's body comes from that player's own views, as the Play of the Game's star and a kill
// cam's killer are cut: its create, its H = 0 frames (observers.ownReel, the frames a reel viewed from that body needs for its
// weapon and animation states) and its own movement. MEASURED 2026-11-12 on the two-player bench (one kill, one Play of the
// Game): taken from the other player's views, the star's body carried that client's remote chunk stream (other chunk numbers)
// where the Play of the Game carried his own. Every other entity (another player's player entity, the game mode, the map's
// objects, the bots) comes from the first viewer told of it, a viewer that does not own it before one that does (its own
// player entity's controller chunks are left out of its views: reelRecords).
//
// A frame also carries every player's own messages of its tick (the hit markers, the kill notices with the On Fire score they
// earned: Views.Messages), each in his player entity's record and his body's (RecordOptions.Carrier), the records a reel viewed
// from him carries them in (World.View). MEASURED 2026-11-12: a replay with no messages showed no ELIMINATED text, and a Play of
// the Game that held them on the body's record alone drew none.
//
// One frame a tick is encoded on the match's goroutine with the reel writer (framePayload), and every KeyEvery ticks a
// self-contained snapshot frame (Snapshot bit) is written after that tick's frame: Views.Cut's head over the recording's own
// views (every live entity's create, its changes since, and its statescript as a full chunk). The client applies a snapshot
// frame only as the first frame of what it plays (Snapshot), so a playback runs through the deltas and a seek starts at a
// snapshot; a snapshot tick keeps its own delta frame first, under its own frame number (two records with one number merge on
// the client, MEASURED on the 1.74 client's queue pre-parse: it appends a record whose number is not above the last
// queued one to that item). The encoded frames go to one writer goroutine through a bounded queue and never wait on the disk.
// A full queue or a failed write removes the file. The file cap stops capture and keeps the frames that fit.

// KeyEvery is the ticks between two snapshot frames: about a second, as the stock server's recording keeps them (GDC 2017,
// "Replay Technology in Overwatch": a full snapshot about once a second, a delta every tick).
const KeyEvery = 63

// The writer's bounds: the frames and the bytes it may lag behind the match before the recording is given up.
const (
	RecordQueue      = 1024
	RecordQueueBytes = 8 << 20
)

// spectator is the one viewer of a Recording's own views.
const spectator = ^uint32(0)

// FileSink is where a recording's file goes: an *os.File, or a test's.
type FileSink interface {
	Write(p []byte) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Sync() error
	Close() error
}

// RecordOptions say where a Recording writes and how it picks its sources.
type RecordOptions struct {
	// Dir and Name: the file is Dir/Name.prp, written as Dir/Name.prp.part until it is finished.
	Dir, Name string
	// MaxBytes caps the file at a complete frame (0: no cap).
	MaxBytes int64
	// Owner names the viewer whose own player or body the entity is (ok false: no viewer's): another viewer is its source.
	Owner func(entity uint32) (viewer uint32, ok bool)
	// Own names the viewer whose own views are the entity's source when they hold it (a player's body, ok false: none).
	Own func(entity uint32) (viewer uint32, ok bool)
	// Skip reports whether viewer's entity is a copy the recording leaves out: each client is sent its own copy of a shot,
	// and the shooter's own views hold the one his body's shot records name (match.replayCopy).
	Skip func(viewer, entity uint32) bool
	// Carrier names the records a viewer's messages go in: its player entity and body (ok false: its messages are not kept).
	// Encode makes a message the viewer was given into a notice (nil: the frames carry no messages). With both, a frame
	// carries every player's own messages (the hit markers, the kill notices with their On Fire score) in his own records, so
	// a playback that follows a player is given what his client was, as a Play of the Game cut from his views is.
	Carrier func(viewer uint32) (entity, body uint32, ok bool)
	Encode  func(Said) (Notice, bool)
	// Open makes the file (nil: os.OpenFile, a new file only).
	Open func(path string) (FileSink, error)
	// Queue and QueueBytes bound the writer's lag (0: RecordQueue, RecordQueueBytes).
	Queue, QueueBytes int
	Log               interface{ Warnf(string, ...any) }
}

// Saved is a finished recording, as its writer leaves it.
type Saved struct {
	// File is the finished file, empty when Broken says why the recording was given up.
	File   string
	Broken string
	Bytes  int64
	// FirstTick and LastTick are the ticks of the first and last frame; Frames counts the frames, Keys the snapshot frames.
	FirstTick, LastTick uint32
	Frames, Keys        int
	// Start is the wall clock of the first frame; Seconds the length from the first frame's tick to the last's.
	Start   time.Time
	Seconds float64
	// Index is every snapshot frame's place in the file, oldest first.
	Index []KeyPlace
}

// KeyPlace is a snapshot frame's place in the file: its frame number, tick and the offset of its record header.
type KeyPlace struct {
	Number, Tick uint32
	Offset       int64
}

type tapped struct {
	viewer uint32
	k      kept
	block  *block
}

type tappedKey struct {
	viewer, entity uint32
	tick, last     int
	full           KeyFrame
}

// Recording is a match's whole recording (Record).
type Recording struct {
	views *Views // the match's, whose viewers are the sources
	spec  *Views // the spectator's own: what it holds now, for the snapshot frames
	world World
	opts  RecordOptions

	tick     int               // the tick being made into a frame
	drained  int               // the newest tick read from the views (-1: none)
	parting  []gotRecord       // the records of viewers that left, of ticks not read yet (Leave)
	got      []gotRecord       // Flush's scratch: the records read, by tick
	partSaid []gotSaid         // the messages of viewers that left, of ticks not read yet (Leave)
	gotSaid  []gotSaid         // Flush's scratch: the messages read, by tick
	said     []gotSaid         // the messages of the tick being made into a frame
	breaks   []world.BreakByte // the breakable field's changes of that tick
	keyed    []tappedKey
	viewers  []uint32
	pending  []tapped
	keys     []tappedKey
	recs     []*world.EntityUpdate
	made     []*world.EntityUpdate // room for the records of one frame that are made of kept parts (frame): no one keeps them past it
	src      map[uint32]uint32     // entity -> the viewer its records are taken from
	orphans  []uint32              // entities whose source left (forget): taken up again by another viewer
	fresh    []uint32              // the entities given a source in this Flush
	reborn   map[uint32]uint32     // entity -> the viewer that gives it again in the next frame (after its destroy)

	begun, finished bool
	capped          bool
	broken          string
	frames, nkeys   int
	firstTick       int
	prevTick        int
	lastKey         int
	bytes           int64
	frameWriter     bits.Writer
	start           time.Time

	w     *spill
	saved chan struct{} // closed once the finish is done (Wait)
}

// spill is the writer goroutine's side.
type spill struct {
	frames   chan spilled
	inflight atomic.Int64
	failed   atomic.Pointer[string]
	done     chan struct{}
	free     sync.Pool // *[]byte: the frames written, for emit to fill again
	// set by the match before frames is closed
	final   []byte // the header with the recording's length, written over head at the end
	abandon string
	result  Saved
}

type spilled struct {
	data         *[]byte
	key          bool
	number, tick uint32
}

// Record starts the whole recording of the match whose viewers' reels v keeps. Nothing is written before Begin.
func Record(v *Views, w World, o RecordOptions) *Recording {
	if o.Queue <= 0 {
		o.Queue = RecordQueue
	}
	if o.QueueBytes <= 0 {
		o.QueueBytes = RecordQueueBytes
	}
	if w.Quanta == 0 {
		w.Quanta = 16
	}
	w.View, w.ViewBody = 0, 0       // a spectator has no one viewpoint: each player's messages go in his own records (Frame.Carried)
	v.keyed = map[uint32][]uint32{} // Flush reads the keys of these entities alone: the others gained none since it last read
	for viewer, set := range v.keys {
		for e := range set {
			v.keyed[viewer] = append(v.keyed[viewer], e)
		}
	}
	return &Recording{views: v, spec: NewViews(1), world: w, opts: o, src: map[uint32]uint32{}, reborn: map[uint32]uint32{}, drained: -1}
}

// Begin writes frames from the next Flush on, the first a snapshot frame.
func (r *Recording) Begin() { r.begun = true }

// Begun reports whether Begin was called.
func (r *Recording) Begun() bool { return r.begun }

// Broken says why the recording was given up ("" while it records).
func (r *Recording) Broken() string { return r.broken }

// Bytes is what the file holds so far, its header included.
func (r *Recording) Bytes() int64 { return r.bytes }

func (r *Recording) off() bool { return r.finished || r.capped || r.broken != "" }

// Leave is the match letting viewer go, called before its views are forgotten: its ticks not read yet are kept for their
// frames, and its entities are taken up by another viewer at the next frame.
func (r *Recording) Leave(viewer uint32) {
	if r.off() {
		return
	}
	for _, f := range r.views.Entities.since(viewer, r.drained) {
		for _, u := range f.records {
			r.parting = append(r.parting, gotRecord{f.tick, tapped{viewer, u, f.block}})
		}
	}
	if r.carries() {
		for _, f := range r.views.Messages.since(viewer, r.drained) {
			for _, m := range f.records {
				r.partSaid = append(r.partSaid, gotSaid{f.tick, viewer, m})
			}
		}
	}
	for e, v := range r.src {
		if v == viewer {
			delete(r.src, e)
			r.orphans = append(r.orphans, e)
		}
	}
	slices.Sort(r.orphans)
}

// better reports whether viewer is a better source of entity than the one held (has): the viewer whose own views hold it
// (Own), else a viewer that does not own it.
func (r *Recording) better(entity, viewer, held uint32, has bool) bool {
	if r.opts.Own != nil {
		if o, ok := r.opts.Own(entity); ok {
			if viewer == o {
				return !has || held != o
			}
			if has && held == o {
				return false
			}
		}
	}
	if !has {
		return true
	}
	if r.opts.Owner == nil {
		return false
	}
	o, ok := r.opts.Owner(entity)
	return ok && o == held && o != viewer
}

// Flush makes the frames of the ticks the views gained since the last Flush: the match calls it once a tick, before the tick
// changes anything (the updates' Build closures read the match as it is then), and Finish once more.
func (r *Recording) Flush() {
	if r.off() {
		r.parting, r.partSaid = r.parting[:0], r.partSaid[:0]
		return
	}
	got := append(r.got[:0], r.parting...)
	r.parting = r.parting[:0]
	said := append(r.gotSaid[:0], r.partSaid...)
	r.partSaid = r.partSaid[:0]
	carries := r.carries()
	r.viewers = r.viewers[:0]
	for viewer := range r.views.live {
		r.viewers = append(r.viewers, viewer)
	}
	slices.Sort(r.viewers)
	keyed := r.keyed[:0]
	newest := r.drained
	for _, viewer := range r.viewers {
		for _, f := range r.views.Entities.since(viewer, r.drained) {
			for _, u := range f.records {
				got = append(got, gotRecord{f.tick, tapped{viewer, u, f.block}})
			}
			newest = max(newest, f.tick)
		}
		// an entity given no key since the last read holds none past r.drained: its keys were read then, or were older
		// (a list's order across entities does not matter: frame gives each entity's keys to its own list in r.spec)
		if fresh := r.views.keyed[viewer]; len(fresh) > 0 {
			slices.Sort(fresh)
			for _, entity := range slices.Compact(fresh) {
				list := r.views.keys[viewer][entity]
				for i := len(list.keys) - 1; i >= 0 && int(list.keys[i].tick) > r.drained; i-- {
					k := list.key(i)
					keyed = append(keyed, tappedKey{viewer, entity, k.Tick, k.Last, k.Frame})
					newest = max(newest, k.Tick)
				}
			}
			r.views.keyed[viewer] = fresh[:0]
		}
	}
	if carries { // every viewer's messages, a bot's among them: it has no views of records, but its messages are kept for its reels
		for _, viewer := range slices.Sorted(maps.Keys(r.views.Messages.views)) {
			for _, f := range r.views.Messages.since(viewer, r.drained) {
				for _, m := range f.records {
					said = append(said, gotSaid{f.tick, viewer, m})
				}
				newest = max(newest, f.tick)
			}
		}
	}
	slices.SortStableFunc(got, func(a, b gotRecord) int { return a.tick - b.tick })
	slices.SortStableFunc(keyed, func(a, b tappedKey) int { return a.tick - b.tick })
	slices.SortStableFunc(said, func(a, b gotSaid) int { return a.tick - b.tick })
	// a tick where only a prop broke also gets a frame
	byTick := r.views.breaksIn(r.drained, math.MaxInt)
	broke := slices.Sorted(maps.Keys(byTick))
	if len(broke) > 0 {
		newest = max(newest, broke[len(broke)-1])
	}
	for i, j, k, b := 0, 0, 0, 0; i < len(got) || j < len(keyed) || k < len(said) || b < len(broke); {
		t := math.MaxInt
		if b < len(broke) {
			t = broke[b]
		}
		if i < len(got) {
			t = min(t, got[i].tick)
		}
		if j < len(keyed) {
			t = min(t, keyed[j].tick)
		}
		if k < len(said) {
			t = min(t, said[k].tick)
		}
		r.tick, r.pending, r.keys, r.said, r.breaks = t, r.pending[:0], r.keys[:0], r.said[:0], byTick[t]
		for b < len(broke) && broke[b] == t {
			b++
		}
		for ; k < len(said) && said[k].tick == t; k++ {
			r.said = append(r.said, said[k])
		}
		for ; i < len(got) && got[i].tick == t; i++ {
			r.pending = append(r.pending, got[i].t)
		}
		for ; j < len(keyed) && keyed[j].tick == t; j++ {
			r.keys = append(r.keys, keyed[j])
		}
		r.frame()
	}
	clear(got)
	clear(keyed)
	clear(said)
	r.got, r.keyed, r.gotSaid = got[:0], keyed[:0], said[:0]
	r.drained = newest
}

// since is viewer's frames after tick, oldest first: the tail of its ring, read from its end (a Flush a tick reads one frame).
func (r *Recorder[T]) since(viewer uint32, tick int) []ticked[T] {
	v := r.views[viewer]
	if v == nil {
		return nil
	}
	frames := v.kept()
	i := len(frames)
	for i > 0 && frames[i-1].tick > tick {
		i--
	}
	return frames[i:]
}

// gotSaid is a message read from a viewer's views (or kept from a viewer that left), at its tick.
type gotSaid struct {
	tick   int
	viewer uint32
	s      Said
}

// carries reports whether the frames carry the players' messages (RecordOptions.Carrier and Encode).
func (r *Recording) carries() bool { return r.opts.Carrier != nil && r.opts.Encode != nil }

// carried is the frame's messages, each viewer's in its own records (RecordOptions.Carrier), in the viewers' order.
func (r *Recording) carried() []Carried {
	var out []Carried
	for _, g := range r.said {
		entity, body, ok := r.opts.Carrier(g.viewer)
		if !ok {
			continue
		}
		n, ok := r.opts.Encode(g.s)
		if !ok {
			continue
		}
		if len(out) > 0 && out[len(out)-1].Entity == entity && out[len(out)-1].Body == body {
			out[len(out)-1].Notices = append(out[len(out)-1].Notices, n)
			continue
		}
		out = append(out, Carried{Entity: entity, Body: body, Notices: []Notice{n}})
	}
	return out
}

// gotRecord is a record read from a viewer's views (or kept from a viewer that left), at its tick.
type gotRecord struct {
	tick int
	t    tapped
}

// frame makes the frame of tick r.tick from its records and key frames (pending, keys).
func (r *Recording) frame() {
	if r.off() {
		r.pending, r.keys = r.pending[:0], r.keys[:0]
		return
	}
	breaks := r.breaks
	if len(r.pending) == 0 && len(r.keys) == 0 && len(r.said) == 0 && len(r.orphans) == 0 && len(r.reborn) == 0 && len(breaks) == 0 {
		return
	}
	tick := r.tick
	recs := r.recs[:0]
	// an entity taken up again: its create, its changes and its statescript as the new source's client holds them (Cut's head)
	for e, viewer := range r.reborn {
		a := r.views.live[viewer][e]
		delete(r.reborn, e)
		if a == nil || a.destroyed != 0 {
			continue
		}
		r.src[e] = viewer
		recs = append(recs, a.create)
		for _, c := range a.changes {
			recs = append(recs, c.update)
		}
		if k, ok := r.views.keyAt(viewer, e, tick); ok && k.Tick >= a.tick {
			full := builtOnce(k.Frame)
			if frame, err := full.Full(); err == nil && frame != nil {
				u := world.NewEntityUpdate(e)
				u.Chunk, u.ChunkLast = statescript.Chunk(frame, 0, k.Last), k.Last
				recs = append(recs, u)
				r.spec.Key(spectator, tick, e, k.Last, full)
			}
		}
	}
	// a source that left: another viewer that holds the entity gives it again from the next frame; the spectator's copy goes now
	for _, e := range r.orphans {
		if a := r.spec.live[spectator][e]; a == nil || a.destroyed != 0 {
			continue
		}
		destroy := world.NewEntityUpdate(e)
		destroy.Op = world.OpDestroy
		recs = append(recs, destroy)
		var pick uint32
		found := false
		for _, viewer := range slices.Sorted(maps.Keys(r.views.live)) {
			if a := r.views.live[viewer][e]; a == nil || a.destroyed != 0 {
				continue
			}
			if r.better(e, viewer, pick, found) {
				pick, found = viewer, true
			}
		}
		if found {
			r.reborn[e] = pick
		}
	}
	r.orphans = r.orphans[:0]
	// the sources of the entities created this tick: the first viewer told, or a later one of the same tick that does not own it
	fresh := r.fresh[:0]
	for _, t := range r.pending {
		e := t.k.entity
		if t.k.op != world.OpCreate {
			continue
		}
		if _, ok := r.reborn[e]; ok {
			continue
		}
		if r.opts.Skip != nil && r.opts.Skip(t.viewer, e) {
			continue // a copy the recording takes from another viewer's views (RecordOptions.Skip)
		}
		held, has := r.src[e]
		switch {
		case !has:
			r.src[e] = t.viewer
			fresh = append(fresh, e)
		case slices.Contains(fresh, e) && r.better(e, t.viewer, held, true):
			r.src[e] = t.viewer
		}
	}
	r.fresh = fresh[:0]
	var gone []uint32
	for len(r.made) < len(r.pending) {
		r.made = append(r.made, new(world.EntityUpdate))
	}
	for i, t := range r.pending {
		if v, ok := r.src[t.k.entity]; !ok || v != t.viewer {
			continue
		}
		switch t.k.op {
		case world.OpDestroy:
			gone = append(gone, t.k.entity)
		case world.OpCreate:
			gone = slices.DeleteFunc(gone, func(e uint32) bool { return e == t.k.entity })
		}
		recs = append(recs, t.block.record(t.k, r.made[i]))
	}
	for _, k := range r.keys {
		if v, ok := r.src[k.entity]; ok && v == k.viewer {
			r.spec.Key(spectator, k.tick, k.entity, k.last, builtOnce(k.full))
		}
	}
	for _, e := range gone {
		delete(r.src, e)
	}
	clear(r.pending)
	clear(r.keys)
	r.pending, r.keys = r.pending[:0], r.keys[:0]
	r.spec.Add(spectator, tick, recs...)
	r.recs = recs[:0]
	if !r.begun {
		clear(recs)
		return
	}
	keyDue := r.frames == 0 || tick-r.lastKey >= KeyEvery
	var carried []Carried
	if r.frames > 0 && len(r.said) > 0 {
		carried = r.carried()
	}
	clear(r.said)
	r.said = r.said[:0]
	if r.frames > 0 && (len(recs) > 0 || len(carried) > 0 || len(breaks) > 0) {
		r.emit(Frame{Tick: uint32(tick), Records: recs, Carried: carried, Breaks: breaks}, false)
	}
	if keyDue && !r.off() {
		if frames := r.spec.Cut(spectator, tick, tick, nil); len(frames) > 0 {
			frames[0].Breaks = r.views.breaksAt(tick) // a seek to a key frame needs the whole field
			r.emit(frames[0], true)
			r.lastKey = tick
		}
	}
	clear(recs)
}

// builtOnce is full called at most once: a snapshot frame (KeyEvery) asks every held entity's key for its full frame, mostly
// the same key as the snapshot before, and a key's full frame is made from what the key captured alone (observers.reelKey: its
// snapshot node and graphs, which nothing writes once made). The frame is only read (statescript.Chunk).
func builtOnce(full KeyFrame) KeyFrame { return &once{full: full} }

// once is builtOnce's KeyFrame.
type once struct {
	full  KeyFrame
	frame *bits.Writer
	err   error
	done  bool
}

func (o *once) Full() (*bits.Writer, error) {
	if !o.done {
		o.frame, o.err = o.full.Full()
		o.done = true
	}
	return o.frame, o.err
}

// emit encodes a frame and hands it to the writer if it fits.
func (r *Recording) emit(f Frame, key bool) {
	if p := r.w.failedWhy(); p != "" {
		r.giveUp(p)
		return
	}
	payload, count, err := framePayload(&r.frameWriter, f, 0, 0, nil)
	if err != nil {
		r.giveUp(fmt.Sprintf("the frame of tick %d could not be made: %v", f.Tick, err))
		return
	}
	nextBytes := r.bytes + int64(FrameHeaderSize+len(payload))
	if r.w == nil {
		nextBytes += recordingHeaderSize
	}
	if r.opts.MaxBytes > 0 && nextBytes > r.opts.MaxBytes {
		if r.frames == 0 {
			r.giveUp(fmt.Sprintf("the first snapshot would pass the file cap of %d bytes", r.opts.MaxBytes))
			return
		}
		r.capped = true
		r.spec, r.src, r.reborn, r.frameWriter = nil, nil, nil, bits.Writer{}
		if r.opts.Log != nil {
			r.opts.Log.Warnf("[reel] the recording of match %s stopped at its cap of %d bytes", r.opts.Name, r.opts.MaxBytes)
		}
		return
	}
	step := float32(0)
	if r.frames > 0 {
		step = float32(int(f.Tick)-r.prevTick) * TickSeconds
	}
	number := uint32(r.frames + 1)
	if key {
		number |= Snapshot
	}
	if r.w == nil {
		r.startWriter()
		r.firstTick, r.start = int(f.Tick), time.Now()
	}
	room, _ := r.w.free.Get().(*[]byte)
	if room == nil {
		room = new([]byte)
	}
	data := slices.Grow((*room)[:0], FrameHeaderSize+len(payload))
	data = binary.LittleEndian.AppendUint32(data, number)
	data = binary.LittleEndian.AppendUint32(data, f.Tick)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(payload)))
	data = binary.LittleEndian.AppendUint32(data, uint32(count))
	data = binary.LittleEndian.AppendUint32(data, math.Float32bits(step))
	data = append(data, payload...)
	*room = data
	if r.w.inflight.Load()+int64(len(data)) > int64(r.opts.QueueBytes) {
		r.giveUp("the writer fell behind the match")
		return
	}
	r.w.inflight.Add(int64(len(data)))
	select {
	case r.w.frames <- spilled{room, key, number &^ Snapshot, f.Tick}:
	default:
		r.w.inflight.Add(-int64(len(data)))
		r.giveUp("the writer fell behind the match")
		return
	}
	r.bytes = nextBytes
	r.frames++
	if key {
		r.nkeys++
	}
	r.prevTick = int(f.Tick)
}

// giveUp ends a recording that cannot go on: its file goes, the match plays on.
func (r *Recording) giveUp(why string) {
	if r.off() {
		return
	}
	r.broken = why
	r.spec, r.src, r.reborn, r.views.keyed, r.frameWriter = nil, nil, nil, nil, bits.Writer{}
	if r.w != nil {
		r.w.abandon = why
		close(r.w.frames)
	}
	if r.opts.Log != nil {
		r.opts.Log.Warnf("[reel] the recording of match %s is given up: %s", r.opts.Name, why)
	}
}

// Finish flushes the last tick. The writer patches the header, syncs and closes the file off the match's goroutine.
// The callback runs once for a finished file or a recording failure.
func (r *Recording) Finish(done func(Saved)) {
	if r.finished {
		return
	}
	r.Flush()
	broken := r.broken
	r.finished = true
	r.spec, r.src, r.reborn, r.pending, r.keys, r.recs, r.made, r.views.keyed, r.frameWriter = nil, nil, nil, nil, nil, nil, nil, nil, bits.Writer{}
	r.saved = make(chan struct{})
	w := r.w
	if w == nil && broken == "" {
		close(r.saved)
		return
	}
	if w != nil && broken == "" {
		last := uint32(r.prevTick)
		ms := uint64(math.Round(float64(last-uint32(r.firstTick)+1) * TickSeconds * 1000))
		w.final = fileHead(r.world, ms, uint32(r.firstTick), last, uint32(r.frames), 0)
		w.result = Saved{FirstTick: uint32(r.firstTick), LastTick: last, Frames: r.frames, Keys: r.nkeys, Start: r.start,
			Seconds: float64(last-uint32(r.firstTick)+1) * TickSeconds}
		close(w.frames)
	}
	go func() {
		result := Saved{Broken: broken}
		if w != nil {
			<-w.done
			result = w.result
		}
		if done != nil {
			done(result)
		}
		close(r.saved)
	}()
}

// Discard ends the recording and removes its file. Nothing is saved.
func (r *Recording) Discard() {
	if r.finished {
		return
	}
	if r.broken == "" {
		r.broken = "it was discarded"
		if r.w != nil {
			r.w.abandon = r.broken
			close(r.w.frames)
		}
	}
	r.Finish(nil)
}

// Wait waits up to d for a finished recording's file to be done; false when it is not by then.
func (r *Recording) Wait(d time.Duration) bool {
	if r.saved == nil {
		return true
	}
	select {
	case <-r.saved:
		return true
	case <-time.After(d):
		return false
	}
}

func (w *spill) failedWhy() string {
	if w == nil {
		return ""
	}
	if p := w.failed.Load(); p != nil {
		return *p
	}
	return ""
}

func (r *Recording) startWriter() {
	w := &spill{frames: make(chan spilled, r.opts.Queue), done: make(chan struct{})}
	r.w = w
	open := r.opts.Open
	if open == nil {
		open = func(path string) (FileSink, error) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, err
			}
			return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		}
	}
	final := filepath.Join(r.opts.Dir, r.opts.Name+".prp")
	go w.run(open, final, final+".part", fileHead(r.world, 0, 0, 0, 0, 0))
}

// run is the writer goroutine: it appends the frames as they come and, at the end, patches the header, syncs and closes the file.
func (w *spill) run(open func(string) (FileSink, error), final, part string, head []byte) {
	defer close(w.done)
	fail := func(why string) {
		w.failed.CompareAndSwap(nil, &why)
	}
	f, err := open(part)
	if err != nil {
		fail(fmt.Sprintf("the file could not be made: %v", err))
	}
	var out *bufio.Writer
	offset := int64(len(head))
	if f != nil {
		out = bufio.NewWriterSize(f, 64<<10)
		if _, err := out.Write(head); err != nil {
			fail(fmt.Sprintf("the file could not be written: %v", err))
		}
	}
	var index []KeyPlace
	for s := range w.frames {
		data := *s.data
		w.inflight.Add(-int64(len(data)))
		if w.failedWhy() != "" {
			continue
		}
		if _, err := out.Write(data); err != nil {
			fail(fmt.Sprintf("the file could not be written: %v", err))
			continue
		}
		if s.key {
			index = append(index, KeyPlace{s.number, s.tick, offset})
		}
		offset += int64(len(data))
		w.free.Put(s.data) // written: the buffer before the file has a copy
	}
	why := w.abandon
	if why == "" {
		why = w.failedWhy()
	}
	if why == "" && f != nil {
		if err := out.Flush(); err != nil {
			why = fmt.Sprintf("the file could not be written: %v", err)
		} else if _, err := f.WriteAt(w.final, 0); err != nil {
			why = fmt.Sprintf("the file's header could not be written: %v", err)
		} else if err := f.Sync(); err != nil {
			why = fmt.Sprintf("the file could not be synced: %v", err)
		}
	}
	if f != nil {
		if err := f.Close(); err != nil && why == "" {
			why = fmt.Sprintf("the file could not be closed: %v", err)
		}
	}
	if why == "" {
		if err := os.Rename(part, final); err != nil && !errors.Is(err, os.ErrNotExist) {
			why = fmt.Sprintf("the file could not be renamed: %v", err)
		}
	}
	if why != "" {
		os.Remove(part)
		w.result = Saved{Broken: why}
		return
	}
	w.result.File, w.result.Bytes, w.result.Index = final, offset, index
}
