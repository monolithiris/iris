// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"openwatch/internal/bits"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Said is an ordered message a viewer was queued (the kill feed 25004 / 25005), kept as its fields: it is encoded when a reel
// is cut (Views.Cut), with the codec of the match's game link.
type Said struct {
	ID    uint32
	Value jamcodec.Message
}

// Notice is an encoded message for channel 0's entity part of the viewpoint's record (kill-cam-and-highlights.md
// 16.3): `[u8 wire index][u8 offset][fields]` as messages.Codec.Encode gives it, and TailBits the bits of its last byte that are
// on the wire (messages.Codec.TailBits; 0: all 8), which matters only for the last message of a part (16.3 item 5).
type Notice struct {
	Bytes    []byte
	TailBits int
}

// Views is what a match keeps per viewer to cut reels from: the entity records (creates, updates, chunks, movement) and the
// ordered messages of the last Keep ticks, and every entity create still alive (or destroyed within Keep ticks), so a window
// that starts mid-match can open with a snapshot that creates what the viewer holds (16.4).
type Views struct {
	Entities *Recorder[kept]
	Messages *Recorder[Said]
	live     map[uint32]map[uint32]*alive
	keys     map[uint32]map[uint32]keyList // viewer -> entity -> key frames
	scratch  []kept                        // Add's: a call's records in their kept form, before Entities copies them
	packer   packer                        // Add's
	keyed    map[uint32][]uint32           // viewer -> the entities given a key since the recording last read them (Record; nil: none)
	swept    map[uint32]int                // viewer -> the tick its destroyed entities were last let go
	dying    map[uint32][]dying            // viewer -> the destroys of its held entities, by tick destroyed
	froze    frozeAt                       // the creates of the tick
	breaks   []breakChange                 // every change of the breakable field since the match began, oldest first (not trimmed to Keep)
}

// kept is an entity record as the reels keep it for Keep ticks: what a reel's frame reads of it (framePayload), not the record
// the live send made, whose stream, fit marks and base state are the send's: MEASURED 2026-12-19, e2e TestPerfFight at 60 s, the
// reels held 401k records, 43 MB the collector scanned at every collection. Its parts are in the block of its tick, and it says where:
// no pointer is in it.
type kept struct {
	entity uint32
	op     int8
	form   uint8 // keptWhole, or keptMove and keptChunk for the parts it has
	at     int32 // its place in the block's whole, or its movement's in the block's moves
	chunk  int32 // its chunk's place in the block's chunks
}

const (
	keptMove = 1 << iota
	keptChunk
	keptWhole
)

// block holds the parts of a tick's records, of every viewer: a body's movement record and chunk are mostly the same ones for all. The
// collector reads none of moves and data. Nothing writes a place of it once a record is there.
type block struct {
	tick   int
	moves  []world.PackedMovement
	chunks []packedChunk
	data   []byte // the chunks' bits, each from a byte on
	// movements and streams are what moves and chunks were packed from, while the block is one of the newest two (packer.at): the match's
	// recording reads a tick's records once, before the next (Recording.Flush), and takes them as they are
	movements []*world.Movement
	streams   []*bits.Writer
	frames    int // the viewers' frames whose records are in it
	// whole are the records kept as they are: one with a Build (a create, an update of components), itself, as alive holds it too; of
	// one with a part that does not pack (a movement state with a block or a parent, a ch2, a chunk with places to pad), its parts
	whole []*world.EntityUpdate
}

// packedChunk is a chunk's bits: the first bits of the block's data[from:].
type packedChunk struct{ from, bits int32 }

// packer puts a tick's records into the tick's block, a part that several of them share once.
type packer struct {
	tick   int
	block  *block
	last   *block   // the block before it
	old    []*block // those before last, oldest first, for their room (spare)
	moves  map[*world.Movement]int32
	chunks map[*bits.Writer]int32
}

// at gives the packer the block of tick: held, the one the viewer's frame of that tick has its records in, or else the tick's: when the
// tick is new a spare one, or a new one with the last one's room. keep is how many ticks the reels keep.
func (p *packer) at(tick, keep int, held *block) *block {
	if p.block != nil && p.tick == tick && (held == nil || held == p.block) {
		return p.block
	}
	room := p.block
	if p.last != nil && p.last != held {
		p.last.movements, p.last.streams = nil, nil
		p.old = append(p.old, p.last)
	}
	p.tick, p.last, p.block = tick, room, held
	if held == nil {
		if p.block = p.spare(keep); p.block == nil && room != nil {
			p.block = &block{moves: make([]world.PackedMovement, 0, len(room.moves)+4), chunks: make([]packedChunk, 0, len(room.chunks)+4),
				data: make([]byte, 0, len(room.data)*9/8)}
		} else if p.block == nil {
			p.block = &block{}
		}
		p.block.tick = tick
	}
	if p.moves == nil {
		p.moves, p.chunks = map[*world.Movement]int32{}, map[*bits.Writer]int32{}
	}
	clear(p.moves)
	clear(p.chunks)
	return p.block
}

// lag is how many ticks a viewer's newest frame can be behind the others' while its blocks are still waited for. One further behind (a
// viewer that is given nothing keeps its frames) has its blocks left to the collector.
const lag = 16

// spare is a block emptied to be used again, nil for none: one older than the keep ticks, so nothing reads it by its tick (the recording
// has read a leaving viewer's, Recording.Leave), and that no viewer's frame has records in.
func (p *packer) spare(keep int) *block {
	for len(p.old) > 0 {
		b := p.old[0]
		if age := p.tick - b.tick; age <= keep || b.frames > 0 && age <= keep+lag {
			return nil
		}
		p.old[0] = nil
		p.old = p.old[1:]
		if b.frames > 0 || b == p.last || slices.Contains(p.old, b) {
			continue
		}
		clear(b.whole)
		b.moves, b.chunks, b.data, b.whole = b.moves[:0], b.chunks[:0], b.data[:0], b.whole[:0]
		return b
	}
	return nil
}

// keep is the kept form of a record in the packer's block.
func (p *packer) keep(u *world.EntityUpdate) kept {
	b := p.block
	k := kept{entity: u.Entity, op: int8(u.Op)}
	whole := func(u *world.EntityUpdate) kept {
		k.form, k.at = keptWhole, int32(len(b.whole))
		b.whole = append(b.whole, u)
		return k
	}
	if u.Build != nil {
		return whole(u)
	}
	if u.Ch2 != nil || u.Chunk != nil && (u.Chunk.Marks() > 0 || u.Chunk.Err() != nil) {
		return whole(partsOf(u))
	}
	if u.Movement != nil {
		at, ok := p.moves[u.Movement]
		if !ok {
			packed, packs := u.Movement.Pack()
			if !packs {
				return whole(partsOf(u))
			}
			at = int32(len(b.moves))
			b.moves = append(b.moves, packed)
			if len(b.movements) == int(at) { // not one of an older tick, which has let them go
				b.movements = append(b.movements, u.Movement)
			}
			p.moves[u.Movement] = at
		}
		k.form, k.at = keptMove, at
	}
	if u.Chunk != nil {
		at, ok := p.chunks[u.Chunk]
		if !ok {
			at = int32(len(b.chunks))
			b.chunks = append(b.chunks, packedChunk{int32(len(b.data)), int32(u.Chunk.Len())})
			b.data, _ = u.Chunk.AppendBytes(b.data)
			if len(b.streams) == int(at) {
				b.streams = append(b.streams, u.Chunk)
			}
			p.chunks[u.Chunk] = at
		}
		k.form |= keptChunk
		k.chunk = at
	}
	return k
}

// partsOf is a record of u's parts alone.
func partsOf(u *world.EntityUpdate) *world.EntityUpdate {
	return &world.EntityUpdate{Entity: u.Entity, Op: u.Op, Movement: u.Movement, Chunk: u.Chunk, Ch2: u.Ch2, Resend: true}
}

// movement is a kept record's movement state, nil for none.
func (b *block) movement(k kept) *world.Movement {
	switch {
	case k.form == keptWhole:
		return b.whole[k.at].Movement
	case k.form&keptMove != 0:
		if int(k.at) < len(b.movements) {
			return b.movements[k.at]
		}
		return b.moves[k.at].Unpack(&world.UnpackedMovement{})
	}
	return nil
}

// hasMovement reports whether a kept record has a movement state.
func (b *block) hasMovement(k kept) bool {
	return k.form&keptMove != 0 || k.form == keptWhole && b.whole[k.at].Movement != nil
}

// Records are the records viewer was given in the ticks from..to, oldest first, as a frame holds them.
func (v *Views) Records(viewer uint32, from, to int) []*world.EntityUpdate {
	var out []*world.EntityUpdate
	for _, f := range v.Entities.window(viewer, from, to) {
		out = append(out, f.block.records(f.records)...)
	}
	return out
}

// record is a kept record as a frame holds it: the record itself, or one made of its parts, in u.
func (b *block) record(k kept, u *world.EntityUpdate) *world.EntityUpdate {
	if k.form == keptWhole {
		return b.whole[k.at]
	}
	if k.form&keptMove != 0 && int(k.at) >= len(b.movements) || k.form&keptChunk != 0 && int(k.chunk) >= len(b.streams) {
		return b.records([]kept{k})[0]
	}
	*u = world.EntityUpdate{Entity: k.entity, Op: int(k.op), Resend: true}
	if k.form&keptMove != 0 {
		u.Movement = b.movements[k.at]
	}
	if k.form&keptChunk != 0 {
		u.Chunk = b.streams[k.chunk]
	}
	return u
}

// records are kept records as a frame holds them, the ones kept by their parts made again, each kind of part in one allocation.
func (b *block) records(ks []kept) []*world.EntityUpdate {
	out := make([]*world.EntityUpdate, len(ks))
	made, moves, chunks := 0, 0, 0
	for _, k := range ks {
		if k.form != keptWhole {
			made++
		}
		if k.form&keptMove != 0 {
			moves++
		}
		if k.form&keptChunk != 0 {
			chunks++
		}
	}
	updates := make([]world.EntityUpdate, made)
	movements := make([]world.UnpackedMovement, moves)
	writers := make([]bits.Writer, chunks)
	for i, k := range ks {
		if k.form == keptWhole {
			out[i] = b.whole[k.at]
			continue
		}
		u := &updates[0]
		updates = updates[1:]
		u.Entity, u.Op, u.Resend = k.entity, int(k.op), true
		if k.form&keptMove != 0 {
			u.Movement = b.moves[k.at].Unpack(&movements[0])
			movements = movements[1:]
		}
		if k.form&keptChunk != 0 {
			u.Chunk = &writers[0]
			writers = writers[1:]
			at := b.chunks[k.chunk]
			u.Chunk.AppendFirst(b.data[at.from:], int(at.bits))
		}
		out[i] = u
	}
	return out
}

// recordsOf is records of each list, on up to 8 goroutines while the caller waits when there are many: a kept list is not
// written once kept (Recorder), and records reads only it. MEASURED 2026-12-19, e2e TestPerfFight: a Play of the Game's cut
// made the records of its 752 ticks in most of the 1.5 ms Frames took of its tick.
func recordsOf(lists []ticked[kept]) [][]*world.EntityUpdate {
	out := make([][]*world.EntityUpdate, len(lists))
	workers := min(runtime.GOMAXPROCS(0), 8, len(lists)/recordsPerWorker)
	if workers < 2 {
		for i, f := range lists {
			out[i] = f.block.records(f.records)
		}
		return out
	}
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := w; i < len(lists); i += workers {
				out[i] = lists[i].block.records(lists[i].records)
			}
		})
	}
	wg.Wait()
	return out
}

// recordsPerWorker is the fewest ticks recordsOf gives a goroutine of its own: below it, starting one costs more than it saves.
const recordsPerWorker = 64

// breakChange is a byte of the breakable field that got its value at tick.
type breakChange struct {
	tick int
	b    world.BreakByte
}

// dying is a destroy of a held entity (alive.destroyed), which the sweep lets go of from the front of the viewer's list, not
// by walking every entity the viewer holds; one whose entity was created again since stays held.
type dying struct {
	entity uint32
	a      *alive
}

// changed is an update of a held entity's components after its create, kept so a snapshot gives the replay world what the
// viewer's client was told since that create: a create's Build carries only its create components, and state told later as
// updates (another player's possession 44 and hero 75, showPossession) would be missing from a reel that starts after them.
// The replay player follows the viewpoint through such state: looks the named entity up in the replay world and
// / replace it with 's answer, so a player
// entity without its 44 leaves the camera on no body (live hl5: kill cam and Play of the Game both an orange close-up).
type changed struct {
	tick   int
	update *world.EntityUpdate
}

// keepChanges is how many old updates of one entity can wait before compaction.
const keepChanges = 32

// Key is what a viewer's client held of an entity's statescript after the chunk numbered Last, which it was sent at Tick:
// Full builds that as a full frame (observers.ReelKeyer). The reel's first frame carries, for every entity it creates, the
// newest key at or before its tick as a full chunk (first 0, span Last), so the replay world holds the entity's instances,
// states and vars as the viewer's client did, and takes the window's deltas after it: a delta goes from the acknowledged
// chunk, never past the newest sent, so first <= Last + 1 and the replay applies it (script/driver/stream.go).
type Key struct {
	Tick, Last int
	Frame      KeyFrame
}

// KeyFrame makes a key's full frame: observers' key node itself, so that a key costs no object of its own (MEASURED
// 2026-12-19, e2e TestPerfFight at 60 s: the reels held 288k keys, each with a closure).
type KeyFrame interface {
	Full() (*bits.Writer, error)
}

// KeyPart is a KeyFrame that is one place of a whole which holds many: the reels keep the place alone.
type KeyPart interface {
	KeyFrame
	Part() (KeyWhole, int)
}

// KeyWhole gives its frames by their places.
type KeyWhole interface{ Frame(at int) KeyFrame }

// keyList is a viewer's keys of an entity, oldest first. MEASURED 2026-12-28, e2e TestPerfFight at 40 s: a match held 100,000 keys, whose
// frames were 3 MB of pointers for each garbage collection to read, and nearly all of them parts of a few hundred wholes.
type keyList struct {
	keys   []keptKey
	wholes []any // a KeyWhole, or a KeyFrame that is no part
	gone   int32 // the wholes let go before the first of wholes
}

type keptKey struct{ tick, last, whole, at int32 }

func (l *keyList) add(tick, last int, full KeyFrame) {
	whole, at := any(full), 0
	part, ok := full.(KeyPart)
	if ok {
		whole, at = part.Part()
	}
	if n := len(l.wholes); !ok || n == 0 || l.wholes[n-1] != whole { // two that are no parts may not compare
		l.wholes = append(l.wholes, whole)
	}
	l.keys = append(l.keys, keptKey{int32(tick), int32(last), l.gone + int32(len(l.wholes)) - 1, int32(at)})
}

// drop lets the first n keys go, never all. The kept ones stay where they are (a body is keyed about every tick for Keep ticks: moving them
// all down cost a copy of the whole list per key); the next append that grows the list copies only those.
func (l *keyList) drop(n int) {
	l.keys = l.keys[n:]
	if whole := l.keys[0].whole; whole > l.gone {
		clear(l.wholes[:whole-l.gone])
		l.wholes, l.gone = l.wholes[whole-l.gone:], whole
	}
}

func (l *keyList) key(i int) Key {
	k := l.keys[i]
	out := Key{Tick: int(k.tick), Last: int(k.last)}
	switch whole := l.wholes[k.whole-l.gone].(type) {
	case KeyWhole:
		out.Frame = whole.Frame(int(k.at))
	case KeyFrame:
		out.Frame = whole
	}
	return out
}

// FullFunc is a func as a KeyFrame.
type FullFunc func() (*bits.Writer, error)

// Full calls f.
func (f FullFunc) Full() (*bits.Writer, error) { return f() }

// Full is the key's full frame (Frame).
func (k Key) Full() (*bits.Writer, error) { return k.Frame.Full() }

type alive struct {
	tick, destroyed int // destroyed 0: still alive
	seq             int // creation order
	create          *world.EntityUpdate
	changes         []changed // updates since the create, oldest first
	moves           [2]moved  // the newest two movement records the viewer was given since the create, newest first
}

// moved is a movement record a viewer was given at tick (nil state: none).
type moved struct {
	tick  int
	state *world.Movement
}

func (a *alive) change(tick, keep int, u *world.EntityUpdate) {
	a.changes = append(a.changes, changed{tick, u})
	if len(a.changes) <= keepChanges {
		return
	}
	// A snapshot can start anywhere in the retained window. Only fold updates before its first possible tick.
	old := 0
	for old < len(a.changes) && a.changes[old].tick <= tick-keep {
		old++
	}
	if old <= keepChanges {
		return
	}
	seen := map[string]bool{}
	start := old
	for i := old - 1; i >= 0; i-- {
		key := updateShape(a.changes[i].update)
		if key != "" && seen[key] {
			continue
		}
		seen[key] = true
		start--
		a.changes[start] = a.changes[i]
	}
	kept := copy(a.changes, a.changes[start:])
	clear(a.changes[kept:])
	a.changes = a.changes[:kept]
}

func updateShape(u *world.EntityUpdate) string {
	if u.Build == nil || u.Chunk != nil || u.Ch2 != nil || u.Movement != nil {
		return ""
	}
	r, err := u.Build(0)
	if err != nil || r == nil {
		return ""
	}
	return r.UpdateShape()
}

// NewViews keeps keep ticks per viewer.
func NewViews(keep int) *Views {
	entities := NewRecorder[kept](keep)
	entities.dropped = func(f ticked[kept]) {
		if f.block != nil {
			f.block.frames--
		}
	}
	return &Views{Entities: entities, Messages: NewRecorder[Said](keep), live: map[uint32]map[uint32]*alive{},
		keys: map[uint32]map[uint32]keyList{}}
}

// Key records viewer's key frame of entity at tick (Key). Keys older than Keep ticks go, except the newest of them: a window
// can start in the ticks after it.
func (v *Views) Key(viewer uint32, tick int, entity uint32, last int, full KeyFrame) {
	set := v.keys[viewer]
	if set == nil {
		set = map[uint32]keyList{}
		v.keys[viewer] = set
	}
	list := set[entity]
	list.add(tick, last, full)
	drop := 0
	for drop+1 < len(list.keys) && int(list.keys[drop+1].tick) <= tick-v.Entities.Keep {
		drop++
	}
	list.drop(drop)
	set[entity] = list
	if v.keyed != nil {
		v.keyed[viewer] = append(v.keyed[viewer], entity)
	}
}

// keyAt is viewer's newest key frame of entity at or before tick.
func (v *Views) keyAt(viewer, entity uint32, tick int) (Key, bool) {
	list := v.keys[viewer][entity]
	for i := len(list.keys) - 1; i >= 0; i-- {
		if int(list.keys[i].tick) <= tick {
			return list.key(i), true
		}
	}
	return Key{}, false
}

// Add records entity updates viewer was given at tick.
func (v *Views) Add(viewer uint32, tick int, updates ...*world.EntityUpdate) {
	if len(updates) == 0 {
		return
	}
	updates = v.frozenCreates(tick, updates)
	if last := v.Entities.newest(viewer); last == nil || last.tick <= tick { // the recorder takes none of an earlier tick
		var held *block
		if last != nil && last.tick == tick {
			held = last.block
		}
		in := v.packer.at(tick, v.Entities.Keep, held)
		ks := v.scratch[:0]
		for _, u := range updates {
			ks = append(ks, v.packer.keep(u))
		}
		v.Entities.Add(viewer, tick, ks...) // copies them
		if last = v.Entities.newest(viewer); last != nil && last.block == nil {
			last.block = in
			in.frames++
		}
		v.scratch = ks[:0]
	}
	set := v.live[viewer]
	if set == nil {
		set = map[uint32]*alive{}
		v.live[viewer] = set
	}
	for _, u := range updates {
		switch u.Op {
		case world.OpCreate:
			set[u.Entity] = &alive{tick: tick, seq: len(set) + tick<<16, create: u}
		case world.OpDestroy:
			if a := set[u.Entity]; a != nil && a.destroyed == 0 {
				a.destroyed = tick
				if tick != 0 { // destroyed 0 is alive
					if v.dying == nil {
						v.dying = map[uint32][]dying{}
					}
					list := v.dying[viewer]
					at := sort.Search(len(list), func(i int) bool { return list[i].a.destroyed > tick }) // the end, as ticks go forward
					v.dying[viewer] = slices.Insert(list, at, dying{u.Entity, a})
				}
			}
		case world.OpUpdate:
			if a := set[u.Entity]; a != nil && a.destroyed == 0 && u.Build != nil {
				a.change(tick, v.Entities.Keep, u)
			}
		}
		if u.Movement != nil && u.Op != world.OpDestroy {
			if a := set[u.Entity]; a != nil && a.destroyed == 0 {
				if a.moves[0].state != nil && a.moves[0].tick == tick {
					a.moves[0].state = u.Movement // the tick's newest
				} else {
					a.moves[1], a.moves[0] = a.moves[0], moved{tick, u.Movement}
				}
			}
		}
	}
	// Once per tick: nothing more can be old enough until the tick moves on, and a viewer is given records many times a tick.
	if v.Entities.Keep > 0 && v.swept[viewer] == tick {
		return
	}
	list, n := v.dying[viewer], 0
	for ; n < len(list) && list[n].a.destroyed <= tick-v.Entities.Keep; n++ {
		if d := list[n]; set[d.entity] == d.a {
			delete(set, d.entity)
			delete(v.keys[viewer], d.entity)
		}
	}
	if n > 0 {
		clear(list[:n])
		v.dying[viewer] = list[n:]
	}
	if v.swept == nil {
		v.swept = map[uint32]int{}
	}
	v.swept[viewer] = tick
}

// Break records that byte index of the breakable field (1 bit per prop, 1 intact) has value from tick on.
// All clients get the same field, so it is kept once for the match.
func (v *Views) Break(tick int, index, value uint8) {
	v.breaks = append(v.breaks, breakChange{tick, world.BreakByte{Index: index, Value: value}})
}

// breaksAt is the field at tick as its broken bytes, in byte order.
func (v *Views) breaksAt(tick int) []world.BreakByte {
	var field [256]byte
	for i := range field {
		field[i] = 0xFF
	}
	for _, c := range v.breaks {
		if c.tick > tick {
			break
		}
		field[c.b.Index] = c.b.Value
	}
	var out []world.BreakByte
	for i, value := range field {
		if value != 0xFF {
			out = append(out, world.BreakByte{Index: uint8(i), Value: value})
		}
	}
	return out
}

// breaksIn are the changes in ticks after+1..to, by tick.
func (v *Views) breaksIn(after, to int) map[int][]world.BreakByte {
	var out map[int][]world.BreakByte
	for _, c := range v.breaks {
		if c.tick <= after {
			continue
		}
		if c.tick > to {
			break
		}
		if out == nil {
			out = map[int][]world.BreakByte{}
		}
		out[c.tick] = append(out[c.tick], c.b)
	}
	return out
}

// Say records an ordered message viewer was queued at tick.
func (v *Views) Say(viewer uint32, tick int, s Said) { v.Messages.Add(viewer, tick, s) }

// Forget drops a viewer.
func (v *Views) Forget(viewer uint32) {
	v.Entities.Forget(viewer)
	v.Messages.Forget(viewer)
	delete(v.live, viewer)
	delete(v.keys, viewer)
	delete(v.keyed, viewer)
	delete(v.swept, viewer)
	delete(v.dying, viewer)
}

// Cut returns viewer's frames of the ticks from..to, one per tick that holds records or messages, oldest first. The first
// frame is the snapshot: before its own records it creates every entity viewer held at its tick that was created earlier
// (in creation order), then the updates each was given since its create up to that tick (alive.changes: a create's Build
// holds its create components only), in place of those entities' update records of that frame. encode turns a recorded message into its notice; a message it refuses
// (ok false) is left out.
func (v *Views) Cut(viewer uint32, from, to int, encode func(Said) (Notice, bool)) []Frame {
	return v.CutSaid(viewer, viewer, from, to, encode, nil)
}

// Frames are viewer's frames of ticks from..to as CutSaid has them before its first frame takes the snapshot: each tick's
// records, messages (said's) and breakable changes; nil when there are none. A frame of a tick past a window's first is the
// cut's frame of that tick (reel.Prepare makes its payload before the cut).
func (v *Views) Frames(viewer, said uint32, from, to int, encode func(Said) (Notice, bool)) []Frame {
	byTick := map[int]*Frame{}
	given := v.Entities.window(viewer, from, to)
	made := recordsOf(given)
	for i, f := range given {
		byTick[f.tick] = &Frame{Tick: uint32(f.tick), Records: made[i]}
	}
	if encode != nil {
		mt, told := v.Messages.Window(said, from, to)
		for i, t := range mt {
			for _, s := range told[i] {
				n, ok := encode(s)
				if !ok {
					continue
				}
				f := byTick[t]
				if f == nil {
					f = &Frame{Tick: uint32(t)}
					byTick[t] = f
				}
				f.Notices = append(f.Notices, n)
			}
		}
	}
	if len(byTick) == 0 {
		return nil
	}
	// each change on its tick; the first frame gets the whole field below
	for t, list := range v.breaksIn(from-1, to) {
		f := byTick[t]
		if f == nil {
			f = &Frame{Tick: uint32(t)}
			byTick[t] = f
		}
		f.Breaks = list
	}
	order := make([]int, 0, len(byTick))
	for t := range byTick {
		order = append(order, t)
	}
	sort.Ints(order)
	frames := make([]Frame, len(order))
	for i, t := range order {
		frames[i] = *byTick[t]
	}
	return frames
}

// CutSaid is Cut with the messages of another viewer, said: the player the reel is seen from when its records are another's (a
// bot's kill cam is cut from its victim's views, and shows the bot's hit markers and kill notice, not the victim's).
func (v *Views) CutSaid(viewer, said uint32, from, to int, encode func(Said) (Notice, bool), keys map[uint32]ReadyKey) []Frame {
	frames := v.Frames(viewer, said, from, to, encode)
	if len(frames) == 0 {
		return nil
	}
	first := int(frames[0].Tick)
	var held []*alive
	for _, a := range v.live[viewer] {
		if a.tick < first && (a.destroyed == 0 || a.destroyed >= first) {
			held = append(held, a)
		}
	}
	sort.Slice(held, func(i, j int) bool { return held[i].seq < held[j].seq })
	snap := make(map[uint32]bool, len(held))
	head := make([]*world.EntityUpdate, 0, len(held)+len(frames[0].Records))
	for _, a := range held {
		snap[a.Entity()] = true
		head = append(head, a.create)
	}
	// then what each was told since its create, up to the snapshot's tick (its updates in the snapshot's own records go here)
	for _, a := range held {
		for _, c := range a.changes {
			if c.tick <= first {
				head = append(head, c.update)
			}
		}
	}
	// the key frames go after every create (a record reads its statescript part before its entities part, 13.3)
	var keyed []keyOf
	var todo []int // keyed's frames to make: those keys holds no frame of
	for _, a := range held {
		k, ok := v.keyAt(viewer, a.Entity(), first)
		if !ok || k.Tick < a.tick {
			continue // none since this create: its full frame is in the window, or it has no statescript for the viewer
		}
		if r, ok := keys[a.Entity()]; ok && sameKey(r.key, k) {
			keyed = append(keyed, keyOf{entity: a.Entity(), key: k, frame: r.frame, err: r.err})
			continue
		}
		todo = append(todo, len(keyed))
		keyed = append(keyed, keyOf{entity: a.Entity(), key: k})
	}
	if len(todo) == len(keyed) {
		keyed = fullFrames(keyed)
	} else if len(todo) > 0 {
		made := make([]keyOf, len(todo))
		for j, i := range todo {
			made[j] = keyed[i]
		}
		for j, f := range fullFrames(made) {
			keyed[todo[j]] = f
		}
	}
	for _, f := range keyed {
		if f.err != nil || f.frame == nil {
			continue
		}
		u := world.NewEntityUpdate(f.entity)
		u.Chunk = statescript.Chunk(f.frame, 0, f.key.Last)
		u.ChunkLast = f.key.Last
		head = append(head, u)
	}
	for _, u := range frames[0].Records {
		if snap[u.Entity] && u.Op == world.OpUpdate {
			continue
		}
		head = append(head, u)
	}
	frames[0].Records = head
	frames[0].Breaks = v.breaksAt(first)
	if lead := v.leadIn(viewer, held, first); len(lead) > 0 {
		frames = slices.Insert(frames, 1, Frame{Tick: uint32(first), Records: lead})
	}
	return frames
}

// keyOf is a held entity's key frame for a cut's first frame (CutSaid), and what fullFrames made of it.
type keyOf struct {
	entity uint32
	key    Key
	frame  *bits.Writer
	err    error
}

// ReadyKey is a held entity's full key frame made before its cut (PrepareKeys), with the key it was made from.
type ReadyKey struct {
	key   Key
	frame *bits.Writer
	err   error
}

// PrepareKeys makes, for a later cut of viewer's views whose first frame is at first, up to most of the full key frames that
// frame asks (CutSaid) that ready holds no frame of, into ready; it reports whether ready then holds them all. A key's frame is
// made from what the key captured alone (fullFrames), so it is the one the cut makes; the cut takes it only for the same key
// (sameKey), and makes any other, and one whose making panicked here, itself.
func (v *Views) PrepareKeys(viewer uint32, first, most int, ready map[uint32]ReadyKey) bool {
	var keyed []keyOf
	all := true
	for _, a := range v.live[viewer] { // the held entities, as CutSaid takes them
		if a.tick >= first || a.destroyed != 0 && a.destroyed < first {
			continue
		}
		k, ok := v.keyAt(viewer, a.Entity(), first)
		if !ok || k.Tick < a.tick {
			continue
		}
		if r, ok := ready[a.Entity()]; ok && sameKey(r.key, k) {
			continue
		}
		if len(keyed) == most {
			all = false
			break
		}
		keyed = append(keyed, keyOf{entity: a.Entity(), key: k})
	}
	done := fullFramesOn(keyed)
	for i, f := range keyed {
		if done[i] {
			ready[f.entity] = ReadyKey{key: f.key, frame: f.frame, err: f.err}
		}
	}
	return all
}

// sameKey reports whether a and b are one key: the same tick, last frame and frame maker (false for makers that do not compare,
// as a FullFunc).
func sameKey(a, b Key) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a.Tick == b.Tick && a.Last == b.Last && a.Frame == b.Frame
}

// fullFrames makes the keys' full frames, on up to 8 goroutines while the caller waits: a cut's first frame asks every held
// entity's key (a Play of the Game of 12 players: some 2 ms of its tick, 2026-12-19), and a key's frame is made from what the
// key captured alone, which nothing writes once made (builtOnce), by the statescript encoder the observers' helpers share. A key
// that panics is asked again here, on the caller's goroutine, as CutSaid did.
func fullFrames(keyed []keyOf) []keyOf {
	done := fullFramesOn(keyed)
	for i := range keyed {
		if !done[i] {
			keyed[i].frame, keyed[i].err = keyed[i].key.Full()
		}
	}
	return keyed
}

// fullFramesOn is fullFrames without the second ask: done says which keys' frames were made, not those that panicked. The caller
// makes keys too, and waits only for those a helper has begun: with every thread busy (12 matches in fights) helpers that had not
// begun held a match's tick for up to 33 ms.
func fullFramesOn(keyed []keyOf) (done []bool) {
	done = make([]bool, len(keyed))
	if len(keyed) == 0 {
		return done
	}
	var next, left atomic.Int32
	left.Store(int32(len(keyed)))
	made := make(chan struct{})
	work := func() {
		for i := int(next.Add(1)) - 1; i < len(keyed); i = int(next.Add(1)) - 1 {
			func() {
				defer func() { recover() }()
				keyed[i].frame, keyed[i].err = keyed[i].key.Full()
				done[i] = true
			}()
			if left.Add(-1) == 0 {
				close(made)
			}
		}
	}
	for range min(runtime.GOMAXPROCS(0), 8, len(keyed)) - 1 {
		go work()
	}
	work()
	<-made // a helper that comes late finds no key left and touches nothing
	return done
}

// leadIn is the frame after the snapshot, at its tick: for every entity the snapshot creates from before the window, the newest
// movement record the viewer was given at or before that tick. A create carries its movement state as it was when the viewer
// was told it (frozenCreates), and the reel can carry no movement part in the frame that creates the entity (the client reads
// the part's length only for an entity that already holds its snapshot component, kill-cam 17.2), so
// without it the replay world drew a held entity where it was made until its next record: a standing made entity gets one
// once a second (match.madeMovements), and Sigma's Experimental Barrier pet 0x2D25, made at him when he spawned and held on him
// (records against parent Sigma) until he threw it, stood at his spawn, its create's place, in a Play of the Game whose window
// began after the throw (user 2026-11-09: drawn on Sigma). The record is the one the live client took last, so the replay
// world starts each such entity in the state (place, parent, pose) its client had at the window's start.
func (v *Views) leadIn(viewer uint32, held []*alive, first int) []*world.EntityUpdate {
	if len(held) == 0 {
		return nil
	}
	type last struct {
		tick  int
		block *block
		k     kept
	}
	newest := make(map[uint32]last, len(held))
	for _, f := range v.Entities.window(viewer, first-v.Entities.Keep, first) {
		for _, k := range f.records {
			if k.op != world.OpDestroy && f.block.hasMovement(k) {
				newest[k.entity] = last{f.tick, f.block, k}
			}
		}
	}
	var lead []*world.EntityUpdate
	for _, a := range held {
		var m moved
		n, ok := newest[a.Entity()]
		if ok {
			m = moved{n.tick, n.block.movement(n.k)}
		} else { // older than what the recorder keeps: the entity's own last records
			for _, c := range a.moves {
				if c.state != nil && c.tick <= first {
					m, ok = c, true
					break
				}
			}
		}
		if !ok || m.tick < a.tick || m.state.Frame != nil && *m.state.Frame > first {
			continue
		}
		u := world.NewEntityUpdate(a.Entity())
		u.Movement = m.state
		lead = append(lead, u)
	}
	return lead
}

func (a *alive) Entity() uint32 { return a.create.Entity }

// frozenCreates gives each create of updates a Build that returns the record as it was built now, at the tick the viewer was
// told it: a create's Build reads the match's state when it runs (its movement block's frame is world.CreateFrameBack of the
// match's tick then, its place and facing the body's then), and a reel builds it at the cut, after the whole window. Built
// late, a body's create in the reel carried the window's LAST tick as its movement frame, newer than every movement record
// of the window, so the replay world's body took none of them (client: a record is taken into component
// 0x1C's ring A only when its frame is above the newest entry's, the create's) and the replay camera sampled a body with no
// state at the replay clock (live hl5/hl6: kill cam and Play of the Game both an orange close-up). A record's bits depend on
// its origin only through the byte padding of its component data (world.Record: (origin+len) mod 8), so the record is built
// once, with the padding left open (world.AnyOrigin), and the reel pads it for its origin. A record that cannot be padded later
// (world.Record.Movable) is built at the eight origins 0..7. The live updates are not changed: copies.
func (v *Views) frozenCreates(tick int, updates []*world.EntityUpdate) []*world.EntityUpdate {
	var out []*world.EntityUpdate
	for i, u := range updates {
		if u.Op != world.OpCreate || u.Build == nil {
			continue
		}
		build := v.froze.build(tick, u)
		if build == nil {
			continue // built at the cut as before; the live send reports the error
		}
		if out == nil {
			out = append([]*world.EntityUpdate(nil), updates...)
		}
		frozen := *u
		frozen.Build = build
		// what the live send tells of the create's arrival, which no reel reads: a body's own create held its statescript with it, so
		// the reels held every body of their window whole. MEASURED 2026-12-27, e2e TestPerfFight at 40 s: 16 MB of a match.
		frozen.Stream = nil
		out[i] = &frozen
	}
	if out == nil {
		return updates
	}
	return out
}

// frozenBuild is a Build of the record build makes now; nil when it fails.
func frozenBuild(build func(origin int) (*world.Record, error)) func(origin int) (*world.Record, error) {
	return (&frozeAt{}).build(0, &world.EntityUpdate{Build: build})
}

// frozeAt is a tick's frozen creates by entity: most viewers are told a new entity in the same tick with the same record, and hold one.
// MEASURED 2026-12-28, e2e TestPerfFight at 40 s: the creates the reels held were 18,000 objects, 26,000 with
// one record each.
type frozeAt struct {
	tick int
	made map[uint32]frozeOne
}

type frozeOne struct {
	record *world.Record
	build  func(origin int) (*world.Record, error)
}

func (f *frozeAt) build(tick int, u *world.EntityUpdate) func(origin int) (*world.Record, error) {
	build := u.Build
	one, err := build(world.AnyOrigin)
	if err != nil || one == nil {
		return nil
	}
	if one.Movable() {
		if f.tick != tick {
			clear(f.made)
			f.tick = tick
		}
		if was, ok := f.made[u.Entity]; ok && was.record.Definition == one.Definition && slices.Equal(was.record.Declared, one.Declared) && was.record.Equal(&one.Writer) {
			return was.build
		}
		made := func(origin int) (*world.Record, error) {
			r := one.CopyAt(origin)
			return r, r.Err()
		}
		if f.made == nil {
			f.made = map[uint32]frozeOne{}
		}
		f.made[u.Entity] = frozeOne{one, made}
		return made
	}
	built := &frozenCreate{}
	if !built.freeze(build) {
		return nil
	}
	return built.build
}

// frozenCreate is a create's record at each of the origins 0..7 (frozenCreates), its bits in one block with no pointer in it. The
// eight records themselves were some 24 objects a create, one create of every body for every viewer. MEASURED 2026-12-27, e2e
// TestPerfFight at 40 s: 67,000 objects of a match fewer for the collector to mark.
type frozenCreate struct {
	data []byte // the records' bits, each record's from a byte on
	at   [8]frozenRecord
}

// frozenRecord is the record of one origin: its bits are the first bits of data[from:].
type frozenRecord struct {
	declared   []int
	definition uint64
	from, bits int32
}

// freeze builds the record at every origin, and answers false when one does not build.
func (f *frozenCreate) freeze(build func(origin int) (*world.Record, error)) bool {
	var data []byte
	var w bits.Writer
	for o := range f.at {
		r, err := build(o)
		if err != nil || r == nil {
			return false
		}
		declared := r.Declared
		if o > 0 && slices.Equal(declared, f.at[o-1].declared) {
			declared = f.at[o-1].declared
		}
		w.Reset()
		w.Append(&r.Writer)
		f.at[o] = frozenRecord{declared, r.Definition, int32(len(data)), int32(w.Len())}
		data, _ = w.AppendBytes(data)
	}
	f.data = slices.Clone(data)
	return true
}

// build is the create's Build: a new record each time, as a caller may write after it.
func (f *frozenCreate) build(origin int) (*world.Record, error) {
	if origin == world.AnyOrigin {
		origin = 0 // its padding is written: a record frozen again is not one to pad later
	}
	b := &f.at[origin&7]
	r := &world.Record{Origin: origin, Declared: b.declared, Definition: b.definition}
	r.AppendFirst(f.data[b.from:], int(b.bits))
	return r, r.Err()
}
