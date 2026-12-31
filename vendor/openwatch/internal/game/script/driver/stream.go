// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"openwatch/internal/bits"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

// Stream is one entity's chunks to one client: their numbers, their acknowledgements and the snapshot each leaves the client
// with. A delta goes from the newest acknowledged chunk; the client takes a chunk whose first is at most one past the last it
// applied and whose last is past that. The owner has one (BodyScript.Stream, whose deltas also name a CmFD) and so has every
// other client that watches an entity (package observers: a body, the mode entity). Whoever drives a pet gets the owner deltas
// on the stream its plain frames went on (Own), and plain ones there again once he let go.
type Stream struct {
	// first what every viewer's look at every body reads each tick, mostly to send nothing (observers' frames), in one cache line
	Entity   uint32
	carrying int32     // len(carried): the map and its head are two lines more
	last     int       // the last frame number sent
	base     *Snapshot // what the client has after the chunk ending at baseLast
	// owed are the states the client of an observer's stream never had on though a chunk turned them on: every chunk that had them
	// on was lost (oweLost), and the acknowledged snapshot has them off. Its deltas carry them on (Owed) until a chunk that had them
	// on arrives, so a state that began and ended while its chunks were lost still begins on the client, a round trip late.
	owed       map[StateKey]owedState
	pending    chunks // the chunks not acknowledged, with their snapshots and keys, oldest first
	baseLast   int
	cmfd       int
	carried    Carried             // the keys of pending, each with how many chunks carry it
	fullUpdate *world.EntityUpdate // the full frame's record (sent again when lost)
	fullLost   bool                // the full frame was dropped before the client had acknowledged one (FullLost)
	// applied are the owner chunks' acknowledgements the body's script has not taken yet, oldest first (takeApplied)
	applied []Arrival
	// watched are the chunks whose own fate a caller waits for (Watch), by last frame number.
	watched map[int]Fate
	// room are captures no chunk holds any more (release), for the next capture of the body that sends on this stream.
	room        []*Snapshot
	carriedRoom int // the keys carried was made for (delta)
	// finishes are the finishes queued on the owner's chunks that no acknowledged chunk holds yet (deltaBuild.carryFinishes).
	finishes map[StateKey]*finishCarry
	// acked is the newest chunk the client acknowledged, of any kind; data the newest chunk with data (a full frame or a
	// delta that is no ack) and dataCMFD the CmFD of the newest owner delta with data; lead the stream's newest CmFD less
	// that of the chunk the client last acknowledged (mayAck). After glorp-doom's BodyStream.
	acked, data, dataCMFD, lead int
	// confirmed is the CmFD of the newest owner chunk the client acknowledged (0: none yet); lags are frame - confirmed of the
	// client's newest datagrams (Commanded), the next going in slot lagNext.
	confirmed int
	lags      [lagDatagrams]int
	lagNext   int
	// held are the keys the frames in a landing's window changed though they went as acks (hold), heldLast the chunk of the
	// newest of them; each counts once in carried until a data chunk after heldLast is acknowledged.
	held     KeySet
	heldLast int
	// NoLandingHold turns the landing window off (OW174_LANDING_HOLD 0, a test switch for an A/B in the game): the frames
	// before a flight's arrival go by the plain rule (mayAck, ownerUnchanged), as before the window (deltaBuild.landing).
	NoLandingHold bool
	// joined is the first frame of the newest delta that waits to go with the next one (Join), 0 for none; early are the
	// acknowledged chunks that begin past what the client was known to have (Arrived).
	// joins counts the deltas joined since the last datagram (Went).
	joined, joins int
	early         []int
	// plainSent is the newest packet frame whose datagram carried a plain chunk of the stream (SentIn): an owner chunk must
	// have a CmFD past it (BodyScript.Frames).
	plainSent int
	// lostRM are the RM items of owner chunks that never reached the client (Lost), for the next owner delta (BodyScript.delta).
	lostRM []statescript.RM
	// told is what was found of instances in the pending chunks while toldFrom, the oldest of them, is the oldest (toldOf).
	told     map[int]*toldInstance
	toldFrom int
}

// owedState is a state the client is owed (Stream.owed): as the lost chunk had it, and the tick it was first owed at (ExpireOwed;
// -1 until then).
type owedState struct {
	info  StateInfo
	since int
}

// maxOwedTicks is how many ticks a state is owed at most (about a second): a begin later than that would show what is long over.
const maxOwedTicks = 60

// maxRoom bounds the captures a stream keeps as room: an acknowledgement frees about one per chunk sent, and a burst more.
const maxRoom = 8

// release gives up a snapshot the stream held. Every capture goes in one chunk at most (BodyScript.Frames), and it is older than the
// newest chunk by now, so the rollback's sentHeld and seen, which are that chunk's or newer, do not hold it.
func (s *Stream) release(snap *Snapshot) {
	if snap != nil && snap.captured && len(s.room) < maxRoom && !slices.Contains(s.room, snap) { // acks share their snapshot
		s.room = append(s.room, snap)
	}
}

// takeRoom is a snapshot to capture into, nil for none.
func (s *Stream) takeRoom() *Snapshot {
	n := len(s.room)
	if n == 0 {
		return nil
	}
	snap := s.room[n-1]
	s.room[n-1] = nil
	s.room = s.room[:n-1]
	return snap
}

// Fate is what became of one chunk: still on its way, acknowledged itself, or never to reach the client.
type Fate int8

const (
	FateOnItsWay Fate = iota
	FateArrived       // the transport acknowledged the datagram that carried it (every part)
	FateLost          // its datagram was lost and it goes no more, it was dropped, or a newer delta took its place in the queue
)

// Watch keeps the fate of the chunk ending at last (Fate) until Unwatch: for a chunk whose own content matters, not only what a
// later chunk's acknowledgement covers (BaseLast): a controller's C = 1 (rollback.go), which no C = 0 after it carries.
func (s *Stream) Watch(last int) {
	if s.watched == nil {
		s.watched = map[int]Fate{}
	}
	s.watched[last] = FateOnItsWay
}

// Fate is the fate of a watched chunk (FateOnItsWay for one not watched).
func (s *Stream) Fate(last int) Fate { return s.watched[last] }

// Unwatch forgets a watched chunk.
func (s *Stream) Unwatch(last int) { delete(s.watched, last) }

// Lost is the transport's hook for a chunk that never reaches the client although it was queued: its datagram was lost and it
// goes no more (no Resend), or a newer delta of the stream took its place while it waited. What it carried the next delta
// carries again (Touched), and its RM items go in the next owner delta (lostRM); only a watched chunk's fate changes.
func (s *Stream) Lost(last int) {
	s.loseFinishes(last)
	if f, ok := s.watched[last]; ok && f == FateOnItsWay {
		s.watched[last] = FateLost
	}
	if p, ok := s.pending.get(last); ok {
		p.lost = true
		s.lostRM = append(s.lostRM, p.rm...)
		p.rm = nil
		s.pending.put(last, p)
		s.oweLost(p)
	}
}

// oweLost owes the client the states a lost chunk had on that no other chunk on its way has on and the acknowledged snapshot has
// off (owed). Only an observer's stream: an owner client runs its own states (no owner chunk was sent: cmfd 0).
func (s *Stream) oweLost(p pendingChunk) {
	if s.cmfd != 0 || p.snapshot == nil || p.dropped {
		return
	}
	for e := range p.snapshot.States.All() {
		if !e.Value.Active {
			continue
		}
		if _, owed := s.owed[e.Key]; owed || s.onWithClient(e.Key) {
			continue
		}
		if s.owed == nil {
			s.owed = map[StateKey]owedState{}
		}
		info := e.Value
		info.Payload, info.Join = slices.Clone(info.Payload), slices.Clone(info.Join) // the snapshot may be captured into again
		s.owed[e.Key] = owedState{info: info, since: -1}
	}
}

// onWithClient says the client has the state on or may still have it: on in the acknowledged snapshot or in a chunk on its way.
func (s *Stream) onWithClient(key StateKey) bool {
	if s.base != nil {
		if was, ok := s.base.States.Get(key); ok && was.Active {
			return true
		}
	}
	for _, e := range s.pending.list {
		p := e.p
		if p.lost {
			continue
		}
		if was, ok := p.snapshot.States.Get(key); ok && was.Active {
			return true
		}
	}
	return false
}

// ExpireOwed gives up the states owed (owed) for more than maxOwedTicks at tick, and starts the count of the newly owed ones.
func (s *Stream) ExpireOwed(tick int) {
	if len(s.owed) == 0 {
		return // most streams, asked for every viewer and body each tick: a range over an empty map still starts an iterator
	}
	for key, o := range s.owed {
		switch {
		case o.since < 0:
			o.since = tick
			s.owed[key] = o
		case tick-o.since > maxOwedTicks:
			delete(s.owed, key)
		}
	}
}

// Owed are the states the client is owed (owed), each as the lost chunk had it; nil for none.
func (s *Stream) Owed() map[StateKey]StateInfo {
	if len(s.owed) == 0 {
		return nil
	}
	out := make(map[StateKey]StateInfo, len(s.owed))
	for key, o := range s.owed {
		out[key] = o.info
	}
	return out
}

// OwesUnsent says a state is owed (Owed) that no chunk on its way carries on: a delta must go for it.
func (s *Stream) OwesUnsent() bool {
	for key := range s.owed {
		if !s.onWithClient(key) {
			return true
		}
	}
	return false
}

// Forgive gives up an owed state the client cannot be sent: its instance is gone and the client holds it no more.
func (s *Stream) Forgive(key StateKey) { delete(s.owed, key) }

// takeLostRM are the RM items of the owner chunks lost since the last call (Lost).
func (s *Stream) takeLostRM() []statescript.RM {
	rm := s.lostRM
	s.lostRM = nil
	return rm
}

// Sent is the transport's hook for a chunk that went in a datagram (a chunk in parts does not tell it: chainOn never takes it).
func (s *Stream) Sent(last int) {
	if p, ok := s.pending.get(last); ok {
		p.sent = true
		s.pending.put(last, p)
	}
}

// SentIn is the transport's hook for a chunk that went in the datagram of packet frame tick. The client stamps a plain chunk
// with that frame (writes it at the chunk's +0x44; the header read sets it only for an owner chunk, from its
// CmFD), keeps the stamp of each chunk it applies and skips an owner chunk whose CmFD is not past
// it. An owner chunk that begins past this one and whose CmFD is not past tick was built before this chunk went: a new
// body's first owner frame behind its full frame's resend (Frames). The client applies this one first and skips that one, though
// its datagram is acknowledged: it never arrives (Lost).
func (s *Stream) SentIn(last, tick int) {
	p, ok := s.pending.get(last)
	if !ok || p.cmfd != 0 || p.ack { // an owner chunk names its CmFD
		return
	}
	s.plainSent = max(s.plainSent, tick)
	if s.cmfd == 0 {
		return // no owner chunk was sent on the stream (an observer's)
	}
	for i := range s.pending.list { // Lost changes the entry alone
		if q := s.pending.list[i].p; q.first > last && q.cmfd > 0 && q.cmfd <= tick && !q.lost {
			s.Lost(s.pending.list[i].last)
		}
	}
}

// NewestLost reports whether the newest chunk of the stream never reaches the client (Lost): no chunk after it carries again what it
// carried, so a viewer whose body has not changed since must still be sent a delta (observers' frames). A dropped chunk (Dropped)
// is not: the delta built again at once would not fit either, and it would be built and dropped every tick.
func (s *Stream) NewestLost() bool { p, ok := s.pending.get(s.last); return ok && p.lost && !p.dropped }

// NeverArrives reports whether the chunk ending at last is known never to reach the client's script (Lost); false once a chunk
// at or past it was acknowledged.
func (s *Stream) NeverArrives(last int) bool { p, ok := s.pending.get(last); return ok && p.lost }

type pendingChunk struct {
	snapshot *Snapshot
	first    int          // the chunk's first frame (0: a full frame)
	keys     *changedKeys // nil: none
	ownKeys  bool         // keys is a list only this chunk holds (Delta): room for a later one once it is past
	shared   *keyShare    // keys is a twin's list, which the chunks of the entity's other streams hold too (DeltaTwin)
	cmfd     int          // the command frame an owner chunk was built after (0: another chunk)
	ack      bool         // an owner ack (C = 0, no body): its acknowledgement does not show that the chunks before it arrived
	sent     bool         // it went in a datagram (Sent)
	lost     bool         // it never reaches the client (Lost)
	dropped  bool         // it could not be sent at all (Dropped): too big for a datagram, so a delta built again at once would be too
	// rm are an owner chunk's RM items, loose (statescript.RM.Frame 0): no later chunk carries them, so Lost hands them on
	rm []statescript.RM
}

// Arrival is an acknowledgement of a chunk: its last frame number and, for an owner chunk, the command frame it was built
// after (0 for another chunk).
type Arrival struct{ Last, CMFD int }

// maxArrivals bounds the acknowledgements a stream keeps for its body's script.
const maxArrivals = 64

// takeApplied are the acknowledgements since the last call, oldest first: the body's script takes them before the commands of
// the datagram that carried them run (BodyScript.Run). Each counts: a datagram that acknowledged two chunks applied the older
// one in its own time, which can be decided where the newer one's is not (BodyWorld.AppliedAt). After
// commits f57464cb and 9dc94f71 (driver/stream.go).
func (s *Stream) takeApplied() []Arrival {
	a := s.applied
	s.applied = nil
	return a
}

// NewStream is the stream of an entity to a client that was sent nothing of it yet.
func NewStream(entity uint32) *Stream {
	return &Stream{Entity: entity, carried: Carried{}}
}

// Last is the last frame number sent.
func (s *Stream) Last() int { return s.last }

// BaseLast is the last chunk the client acknowledged (0 before the first).
func (s *Stream) BaseLast() int { return s.baseLast }

// CMFD is the CmFD of the last owner frame.
func (s *Stream) CMFD() int { return s.cmfd }

// update is the record of a frame as the chunk from first to the stream's last number.
func (s *Stream) update(frame *bits.Writer, first int, resend bool) *world.EntityUpdate {
	return s.record(statescript.Chunk(frame, first, s.last-first), first, resend)
}

// record is the record of chunk, the stream's newest.
func (s *Stream) record(chunk *bits.Writer, first int, resend bool) *world.EntityUpdate {
	update := world.NewEntityUpdate(s.Entity)
	update.Chunk = chunk
	update.ChunkLast, update.ChunkFirst = s.last, first
	update.Stream = s
	update.Resend = resend
	return update
}

// Full makes the full frame the stream's next chunk, after which the client has snapshot, and returns its record (Resend:
// it goes again when its datagram is lost).
func (s *Stream) Full(frame *bits.Writer, snapshot *Snapshot) *world.EntityUpdate {
	s.last++
	s.data = s.last
	s.pending.put(s.last, pendingChunk{snapshot: snapshot})
	s.finishes = nil // the full frame holds no events
	s.releaseHeld()  // the full frame holds every change
	s.fullUpdate = s.update(frame, 0, true)
	return s.fullUpdate
}

// Delta makes the frame the stream's next chunk, with the snapshot it leaves and the keys it carries, and returns its record:
// it goes from the last chunk the client acknowledged, or begins one past the first of a delta it goes with (Join).
//
// The chunk counts among the carried keys (Touched) only those of its keys that it changes (changes): a key whose value no chunk
// since the acknowledged one changed is the same in every snapshot the client may hold, so it needs no carrying. Counting every
// key a chunk carried made a key, once touched, carried forever whenever a chunk went before the last one was acknowledged (any
// round trip longer than the gap between chunks): each new chunk carried it again because the unacknowledged ones did. At 230 ms
// an owner delta grew with every key the body ever changed, to 9.5 kbit a tick (Mei, live 2026-11-03), and the mode entity's to
// 15 kbit.
//
// A plain delta after an owner delta the client has not acknowledged (the controls left a pet in a command, match's
// releasedPetFrames) begins one past it even while it waits unsent: covering it, it took its place in the transport or the
// client's queue, and with it the CmFD of the command the client had predicted, so the client undid its record of that command
// (kit_dva 2026-11-13, the Self-Destruct's press).
func (s *Stream) Delta(frame *bits.Writer, snapshot *Snapshot, keys KeySet) *world.EntityUpdate {
	return s.delta(frame, snapshot, keys, s.chainOn(false), nil)
}

// Twin is a frame's chunk as a stream of the entity last recorded it (DeltaTwin), for the entity's other streams that are sent the
// same frame in the same tick (a body's viewers, package observers): one that stands where that stream stood (the same snapshot sent
// last, chunk number and first frame) changes the same keys and is sent the same chunk, so neither is worked out again. The zero
// Twin holds none.
type Twin struct {
	frame          *bits.Writer
	prev, snapshot *Snapshot
	last, first    int
	changed        *changedKeys
	share          *keyShare // changed's holders
	chunk          *bits.Writer
}

// keyShare counts the chunks that hold a twin's changed keys: the stream whose acknowledgement lets the last go keeps the list as
// room (listRooms). MEASURED 2026-12-19, e2e TestPerfFight at 60 s: the twins' new sets were 151 MB of the fight's allocation.
type keyShare struct {
	holders atomic.Int32
	spent   atomic.Bool // the list went back as room: the twin is past (a share a quiet snapshot keeps can hold it into a later tick)
}

// DeltaTwin is Delta for a frame that other streams of the entity may be sent this tick, with the same keys (keys go with the
// frame): the chunk's changed keys and its record's bits come from twin when the stream stands as twin's did, and are worked out
// and left in twin otherwise.
func (s *Stream) DeltaTwin(frame *bits.Writer, snapshot *Snapshot, keys KeySet, twin *Twin) *world.EntityUpdate {
	return s.delta(frame, snapshot, keys, s.chainOn(false), twin)
}

// delta is Delta, begun one past chain when that is past the base and what Join left (chainOn), with twin's work if there is one
// (DeltaTwin).
func (s *Stream) delta(frame *bits.Writer, snapshot *Snapshot, keys KeySet, chain int, twin *Twin) *world.EntityUpdate {
	prev := s.LastSent()
	first := max(s.baseLast, s.joined, chain, s.awaitedFull()) + 1
	var changed *changedKeys
	own := twin == nil
	var share *keyShare
	if twin == nil {
		changed = s.changesInRoom(prev, snapshot, keys)
	} else {
		if twin.frame != frame || twin.prev != prev || twin.snapshot != snapshot || twin.last != s.last+1 || twin.first != first ||
			twin.share != nil && twin.share.spent.Load() {
			*twin = Twin{frame: frame, prev: prev, snapshot: snapshot, last: s.last + 1, first: first, chunk: statescript.Chunk(frame, first, s.last+1-first)}
			twin.changed, twin.share = s.changesInRoom(prev, snapshot, keys), &keyShare{}
		}
		changed, share = twin.changed, twin.share
		share.holders.Add(1)
	}
	s.last++
	s.data = s.last
	s.pending.put(s.last, pendingChunk{snapshot: snapshot, first: first, keys: changed, ownKeys: own, shared: share})
	// a body's first frame gives every value: grown key by key it was made again seven times. Emptied it is room for the next, but not
	// for far fewer keys: Touched's readers walk all of its room
	if n := len(changed.keys); len(s.carried) == 0 && n > 8 && (n > s.carriedRoom || 8*n < s.carriedRoom) {
		s.carried, s.carriedRoom = make(Carried, n), n
	}
	for _, key := range changed.keys {
		s.carried[key]++
	}
	s.carrying = int32(len(s.carried))
	if twin != nil {
		return s.record(twin.chunk, first, false)
	}
	return s.update(frame, first, false)
}

// Join tells the stream that its newest delta waits to go in one datagram with the next one: a frame built between two sends
// (match's flushBodyFrame). The next delta then begins one past that one's first. Both from the base, the newer covered the
// older (first at or before, last after), and the client's enqueue deleted it, as the transport did while it
// waited: the client applied only the second frame's chunk and stamped every state the first one began or ended with the
// second's time, 16 ms late (kit sweep 2026-11-13, a dozen rows at cframe = frame + 1). Not covered, the older one goes
// first; the client applies one C = 1 chunk a step, the newer one at the next.
//
// Past maxJoins a delta that begins or ends no state and no instance is not joined: the next one covers it, and only the
// variables and payloads it changed, which the newer one gives again, go with that one's CmFD. Past maxStateJoins none is.
// The client applies a chain of N chunks over N steps, and the datagram after a server stall carried one per command of the
// stall, with a C = 1 frame every tick after it: the client's queue never got shorter, each chunk applied 15 steps after its
// CmFD (TestAServerStallLeavesTheClientNoBacklogOfItsBodysFrames). A begin or end covered there takes the cover's time, once.
func (s *Stream) Join() {
	p, ok := s.pending.get(s.last)
	if !ok || p.ack || p.first == 0 {
		return
	}
	prev := s.base
	if q, ok := s.pending.get(s.last - 1); ok {
		prev = q.snapshot
	}
	if s.joins >= maxStateJoins || s.joins >= maxJoins && !beginsOrEnds(prev, p.snapshot, p.keys) {
		return
	}
	s.joined = p.first
	s.joins++
}

// maxJoins is how many deltas Join chains in one datagram before it lets those that begin or end nothing be covered: two
// commands between two ticks (one join) go as they did. maxStateJoins bounds the chain for the rest: the steps a stall's
// datagram leaves its chunks behind for good, until frames go as acks (C = 0, which the pick takes with no replay).
const maxJoins, maxStateJoins = 1, 3

// beginsOrEnds reports whether a chunk that leaves the client with now after prev, changing keys, begins or ends a state or
// an instance (a covering chunk would stamp it with its own time, Join); true when either snapshot is missing.
func beginsOrEnds(prev, now *Snapshot, keys *changedKeys) bool {
	if prev == nil || now == nil {
		return true
	}
	for _, key := range keys.all() {
		switch key.Kind {
		case KindVar:
		case KindState:
			a, aOK := prev.States.Get(StateKey{key.A, key.B})
			b, bOK := now.States.Get(StateKey{key.A, key.B})
			if (aOK && a.Active) != (bOK && b.Active) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// Went tells the stream that its chunks went (the tick's datagram): the next delta goes from the base again, or past the one
// it chains on (chainOn).
func (s *Stream) Went() { s.joined, s.joins = 0, 0 }

// chainOn is the first frame of the newest owner delta that went and is not acknowledged, for the next owner delta to begin one
// past: 0 when there is none, or when one that went is lost (the next then goes from the base and covers the ones after it,
// which the client cannot take, as a delta always did). From the base, the next delta covered the one on its way, and a client
// that read both in one step (a hitch: both acknowledged in one datagram, 20 ms after the first went) deleted it at its enqueue
// , so every state the first one
// began or ended took the second one's time, 16 ms late (LIVE chunk trace, 3 kit_dva runs 2026-11-13: all 3 rows at cframe =
// frame + 1, with no delta replaced while it waited). Begun past it, it waits in the client's queue until the first is applied
// . A delta that
// waits unsent is not chained on (sentOnly, an owner delta): a newer one still covers it and takes its place
// (server.Client.takesWaitingPlace).
func (s *Stream) chainOn(sentOnly bool) int {
	if s.lost() {
		return 0
	}
	newest, first := 0, 0
	for _, e := range s.pending.list {
		last, p := e.last, e.p
		if p.ack || p.first == 0 || p.cmfd == 0 || sentOnly && !p.sent {
			continue
		}
		if p.lost {
			return 0
		}
		if last > newest {
			newest, first = last, p.first
		}
	}
	return first
}

// changedKeys is the keys a chunk changes, each once: they are only ever gone over, and a map's walk goes over all of its room.
type changedKeys struct{ keys []Key }

// all is the list's keys, none for a nil list.
func (l *changedKeys) all() []Key {
	if l == nil {
		return nil
	}
	return l.keys
}

// listRooms are key lists nothing holds any more, for later chunks, of all bodies and streams: a list the viewers of a body share goes
// back at the last one's acknowledgement, so rooms of each stream's own were full in some and empty in others. MEASURED 2026-12-19,
// e2e TestPerfFight at 60 s: a new set for each chunk was 157 MB of the fight's allocation, 2026-12-28 with rooms in each stream still
// 10 KB a tick.
var listRooms = sync.Pool{New: func() any { return &changedKeys{} }}

// keepList keeps a list nothing holds any more.
func keepList(l *changedKeys) {
	if l != nil {
		l.keys = l.keys[:0]
		listRooms.Put(l)
	}
}

// keyRooms are empty key sets nothing holds any more, for later owner frames of all bodies.
var keyRooms sync.Pool

// maxKeyRoom is the most keys a set that is kept held: walking a map takes as long as its room is.
const maxKeyRoom = 256

// takeKeyRoom is an empty key set, nil for none.
func takeKeyRoom() KeySet {
	set, _ := keyRooms.Get().(KeySet)
	return set
}

// keepRoom keeps a set nothing holds any more, cleared (keyRooms).
func keepRoom(set KeySet) {
	if set != nil && len(set) <= maxKeyRoom {
		clear(set)
		keyRooms.Put(set)
	}
}

// changesInRoom is changes in a list of listRooms, which the caller gives back (keepList).
func (s *Stream) changesInRoom(prev, now *Snapshot, keys KeySet) *changedKeys {
	out := listRooms.Get().(*changedKeys)
	out.keys = changes(out.keys[:0], prev, now, keys, s.last+1)
	return out
}

// changes adds to out the keys of a chunk numbered next, leaving the client with now, that hold something the snapshot of the chunk
// before it (prev) does not: a variable or state that differs or is there in one only, an instance that came, went or is another, an
// effect play first sent in this chunk (an "rm" key names its chunk). A chunk with no snapshot before it changes all its keys.
func changes(out []Key, prev, now *Snapshot, keys KeySet, next int) []Key {
	all := prev == nil || now == nil
	for key := range keys {
		if all || changesKey(prev, now, key, next) {
			out = append(out, key)
		}
	}
	return out
}

func changesKey(prev, now *Snapshot, key Key, next int) bool {
	switch key.Kind {
	case KindVar:
		a, aOK := prev.Vars.Get(VarKey{key.A, key.B})
		b, bOK := now.Vars.Get(VarKey{key.A, key.B})
		return aOK != bOK || (aOK && !sameVar(&a, &b))
	case KindState:
		a, aOK := prev.States.Get(StateKey{key.A, key.B})
		b, bOK := now.States.Get(StateKey{key.A, key.B})
		return aOK != bOK || (aOK && !sameState(&a, &b))
	case KindInstance:
		a, aOK := prev.Instances[key.A]
		b, bOK := now.Instances[key.A]
		return aOK != bOK || (aOK && !sameInstance(a, b))
	case KindRM:
		return key.C >= next
	}
	return true
}

func sameInstance(a, b InstanceInfo) bool {
	return a.Graph == b.Graph && a.Owner == b.Owner &&
		(a.Parent == b.Parent || a.Parent != nil && b.Parent != nil && *a.Parent == *b.Parent) &&
		(a.IndexProxy == b.IndexProxy || a.IndexProxy != nil && b.IndexProxy != nil && *a.IndexProxy == *b.IndexProxy)
}

// ownerDelta is Delta for the owner's frame, which also names the command frame it answers and the RM items it carries.
func (s *Stream) ownerDelta(frame *bits.Writer, snapshot *Snapshot, keys KeySet, cmfd int, rm []statescript.RM) *world.EntityUpdate {
	s.cmfd = cmfd
	update := s.delta(frame, snapshot, keys, s.chainOn(true), nil)
	p, _ := s.pending.get(s.last)
	p.cmfd, p.rm = cmfd, rm
	s.pending.put(s.last, p)
	s.dataCMFD = cmfd
	return update
}

// ownerAck numbers an owner ack (C = 0, no body: the frame would change nothing, ownerUnchanged) as the next chunk. It leaves
// the client with what the chunk before it did and carries nothing, so it starts after the newest chunk with data: the client
// drops a chunk that ends at or below the newest it applied, and an ack that began at the base was taken before the data chunk
// that came in the same update, which was then dropped (glorp-doom, 2026-10-31 22:21: the uppercut's end lost that way).
func (s *Stream) ownerAck(frame *bits.Writer, cmfd int) *world.EntityUpdate {
	prev := s.LastSent()
	s.cmfd = cmfd
	first := max(s.baseLast, s.data) + 1
	s.last++
	s.pending.put(s.last, pendingChunk{snapshot: prev, first: first, cmfd: cmfd, ack: true})
	return s.update(frame, first, false)
}

// AckRun is the most owner frames after the newest delta with data that go as acks. The client keeps every record of its
// prediction until a C = 1 frame undoes and replays them; once the oldest is undoAge command frames old it undoes them all and
// predicts again by itself, which writes each variable back and restarts an Ability's cooldown bound to one
// from the value of the last frame with data (glorp-doom, 2026-11-01 00:25: uppercut cooldowns went back up 0.66 s 42 frames
// after each frame with data). 20 leaves a frame 20 command frames (320 ms) of round trip to arrive in.
const AckRun = 20

// undoAge is the age, in command frames, of the client's oldest record at which it undoes them all by itself.
const undoAge = 40

// mayAck reports whether an owner frame at cmfd may still go as an ack: within AckRun of the newest delta with data, and early
// enough that the data frame after the run, if it is lost, goes again before the client's oldest record is undoAge frames old
// (the loss shows a lead later, the data take another lead to arrive, 6 frames to spare).
func (s *Stream) mayAck(cmfd int) bool { return cmfd-s.dataCMFD < min(AckRun, undoAge-6-2*s.lead) }

// lagDatagrams is how many of the client's newest datagrams ApplyLead takes frame - Confirmed over: about half a second of them.
const lagDatagrams = 32

// Confirmed is the CmFD of the newest owner chunk the client acknowledged: the newest of its commands whose result it has from
// the server (0: none yet).
func (s *Stream) Confirmed() int { return s.confirmed }

// Commanded is the transport's: a datagram of the client's commands came, the newest of them at frame, after its
// acknowledgements (Arrived). The client acknowledges a chunk in the datagram of the command steps it applied the chunk before
// (match.Player.TakeCommands), so frame - Confirmed is how many frames after its CmFD the newest chunk the client had reached
// its step, or more. After glorp-doom's BodyStream.Commanded.
func (s *Stream) Commanded(frame int) {
	if s.confirmed > 0 {
		s.lags[s.lagNext%lagDatagrams] = frame - s.confirmed
		s.lagNext++
	}
}

// Lag is frame - Confirmed of the client's newest datagram (Commanded): how many frames after the newest owner chunk it had the
// client stepped that datagram's newest command, 0 before any.
func (s *Stream) Lag() int {
	if s.lagNext == 0 {
		return 0
	}
	return s.lags[(s.lagNext-1)%lagDatagrams]
}

// ApplyLead is how many command frames after its CmFD an owner frame reaches the client's step, at most: the most frame -
// Confirmed of the client's newest datagrams (Commanded), and never under lead + 2. The lead, a round trip from the chunk's
// send, reads low while frames wait to go: frame - Confirmed was mostly 4 to 5 against a lead of 0 to 1 under
// OW174_FRAME_BURST (glorp-doom, 2026-10-31 23:45 run). Too high is the safe side of a landing's window (deltaBuild.landing).
func (s *Stream) ApplyLead() int { return max(s.lead+2, slices.Max(s.lags[:])) }

// landingGap is the most command frames from the CmFD of a C = 1 frame to that of the next while the client applies them lead
// frames after their CmFD: the second must come before the records the first left are undoAge frames old (the check runs after
// the pick), the records after a C = 1 frame at c stamped from c + 1 (LIKELY: the clock the
// frame leaves, CmFD + 1), 2 to spare.
func landingGap(lead int) int { return undoAge - 1 - lead }

// hold keeps the changes of a frame in a landing's window that goes as an ack (deltaBuild.landing): the deltas carry their keys
// (Touched) until a chunk with data made after it is acknowledged, so a change held back reaches the client late, not never. An
// ack's own keys are none, and its acknowledgement, which comes before the landing's frame inside a window of more than a round
// trip, would drop them.
func (s *Stream) hold(keys *changedKeys) {
	if len(keys.keys) == 0 {
		return
	}
	if s.held == nil {
		s.held = KeySet{}
	}
	for _, key := range keys.keys {
		if !s.held[key] {
			s.held[key] = true
			s.carried[key]++
		}
	}
	s.carrying = int32(len(s.carried))
	s.heldLast = s.last + 1 // the chunk the frame goes as (ownerAck)
}

// releaseHeld drops the held keys' count in carried.
func (s *Stream) releaseHeld() {
	for key := range s.held {
		s.uncarryKey(key)
	}
	s.held = nil
}

// ownerUnchanged reports whether an owner frame of snap, whose delta carries keys, would change nothing the newest chunk left the
// client with (no instance, state, variable or queued event), while no chunk with data is lost: such a frame goes as an ack.
func (s *Stream) ownerUnchanged(snap *Snapshot, keys KeySet) bool {
	prev := s.LastSent()
	if prev == nil || snap == nil || s.lost() || len(prev.Events) != len(snap.Events) {
		return false
	}
	for id, events := range snap.Events {
		if was, ok := prev.Events[id]; !ok || !slices.Equal(was, events) {
			return false
		}
	}
	for key := range keys {
		if changesKey(prev, snap, key, s.last+1) {
			return false
		}
	}
	return true
}

// lost reports whether a chunk with data is still unacknowledged while a later one was acknowledged: its datagram is taken as
// lost, and the next frame carries its data again.
func (s *Stream) lost() bool {
	for _, e := range s.pending.list {
		if !e.p.ack && e.last < s.acked {
			return true
		}
	}
	return false
}

// AckOnly reports whether the chunk ending at last is an owner ack (ownerAck): it carries nothing, and the client takes it only
// after the newest chunk with data before it.
func (s *Stream) AckOnly(last int) bool { p, ok := s.pending.get(last); return ok && p.ack }

// NumberAfter makes the next chunk's number come past last: the client compares it with the last chunk it applied for the
// entity, whichever stream that came on.
func (s *Stream) NumberAfter(last int) { s.last = max(s.last, last) }

// Dropped is the transport's word that it could not send the chunk that ends at last. Without the full frame, and none
// acknowledged, the deltas have nothing to go from (FullLost). A delta's keys stay pending, and so
// the next delta carries them. It owes nothing (oweLost): a delta that forced its states on would be as big and dropped again.
func (s *Stream) Dropped(last int) {
	if p, ok := s.pending.get(last); ok {
		p.dropped = true
		s.pending.put(last, p)
	}
	s.Lost(last)
	if s.base == nil && s.fullUpdate != nil && s.fullUpdate.ChunkLast == last {
		s.fullLost = true
	}
}

// FullLost reports whether the client is without a full frame because the transport dropped it.
func (s *Stream) FullLost() bool { return s.fullLost && s.base == nil }

// arriveEarly takes the early acknowledgements (Arrived) that the base now reaches, and forgets the ones it is past.
func (s *Stream) arriveEarly() {
	for i := 0; i < len(s.early); {
		last := s.early[i]
		p, ok := s.pending.get(last)
		switch {
		case !ok || last <= s.baseLast || p.lost: // a lost one: the client skipped it (SentIn)
			s.early = slices.Delete(s.early, i, i+1)
		case p.first-1 <= s.baseLast:
			s.early = slices.Delete(s.early, i, i+1)
			s.Arrived(last) // it runs arriveEarly again for the rest
			return
		default:
			i++
		}
	}
}

// Base is what the client has by its last acknowledgement, nil before it has the full frame.
func (s *Stream) Base() *Snapshot { return s.base }

// From is what an owner delta goes from: the acknowledged snapshot, or, before the full frame's acknowledgement, the full
// frame's, which the client applies before any chunk that begins past it (awaitedFull); nil with neither, and nil once the
// full frame is lost or dropped (Lost, Dropped).
func (s *Stream) From() *Snapshot {
	if s.base != nil || s.fullUpdate == nil {
		return s.base
	}
	if p, ok := s.pending.get(s.fullUpdate.ChunkLast); ok && !p.lost && !s.fullLost {
		return p.snapshot
	}
	return nil
}

// forget drops every chunk the client did not acknowledge, with the acknowledgements that wait for one (early): the client had
// no entity for them (BodyScript.Created). Their snapshots are not given back as room: the rollback may still hold the newest.
func (s *Stream) forget() {
	for _, e := range s.pending.list {
		s.uncarry(e.p.keys)
	}
	s.pending.reset()
	s.early = nil
}

// uncarry drops one count of each key in carried.
func (s *Stream) uncarry(keys *changedKeys) {
	for _, key := range keys.all() {
		s.uncarryKey(key)
	}
}

func (s *Stream) uncarryKey(key Key) {
	if n := s.carried[key]; n <= 1 {
		delete(s.carried, key)
		s.carrying = int32(len(s.carried))
	} else {
		s.carried[key] = n - 1
	}
}

// awaitedFull is the full frame's number while the client has acknowledged no chunk, which a delta begins past (From): the
// client takes it only once it applied the full frame, and its acknowledgement waits for that one's
// (Arrived, early). 0 once the base is set.
func (s *Stream) awaitedFull() int {
	if s.base != nil || s.fullUpdate == nil {
		return 0
	}
	return s.fullUpdate.ChunkLast
}

// Carried are the keys of the chunks the client has not acknowledged, each with how many carry it.
type Carried map[Key]int32

// and is the keys with others, in a set of their own.
func (c Carried) and(others map[Key]int) Carried {
	out := make(Carried, len(c)+len(others))
	for key, n := range c {
		out[key] = n
	}
	for key := range others {
		out[key]++
	}
	return out
}

// Touched are the keys the chunks the client has not acknowledged changed (Delta): it may have applied any of them, so a delta
// carries them again. Kept as chunks go and arrive, not gathered when asked: every viewer asks of every entity it is sent, every tick,
// and with a 40 ms ping that went over each key once per chunk on its way. To read until the next chunk is sent or acknowledged.
func (s *Stream) Touched() Carried {
	if s.carrying == 0 {
		return nil
	}
	return s.carried
}

// toldInstance is what KnownInstance and MayHaveOnStates found of an instance in the oldest chunks of pending: infoTo and onTo are how
// many each has looked through.
type toldInstance struct {
	info         InstanceInfo
	known        bool
	on           map[int]StateInfo
	infoTo, onTo int
}

// toldOf is what was found of an instance so far. It holds while the client acknowledges nothing: chunks then only come behind those
// looked through, and pending's oldest stays. A client that is silent for seconds has hundreds of chunks pending, and looking through
// all of them for each instance that went, every tick, took more than the rest of the match's tick (live 2026-12-29).
func (s *Stream) toldOf(id int) *toldInstance {
	if oldest := s.pending.list[0].last; s.toldFrom != oldest || s.told == nil {
		s.toldFrom, s.told = oldest, map[int]*toldInstance{}
	}
	t := s.told[id]
	if t == nil {
		t = &toldInstance{}
		s.told[id] = t
	}
	return t
}

// KnownInstance is an instance the client may have: as the newest chunk since the acknowledged one that has it left it, else as the
// acknowledged snapshot has it; false when none does.
func (s *Stream) KnownInstance(id int) (InstanceInfo, bool) {
	if n := len(s.pending.list); n > 0 {
		t := s.toldOf(id)
		for i := n - 1; i >= t.infoTo; i-- {
			if info, ok := s.pending.list[i].p.snapshot.Instances[id]; ok {
				t.info, t.known = info, true
				break
			}
		}
		t.infoTo = n
		if t.known {
			return t.info, true
		}
	}
	if s.base == nil {
		return InstanceInfo{}, false
	}
	info, ok := s.base.Instances[id]
	return info, ok
}

// MayHaveOn is the state of an instance that the client may have on: on in the acknowledged snapshot or in a snapshot a
// chunk since left it with (that chunk may have arrived); false when none is.
func (s *Stream) MayHaveOn(key StateKey) (StateInfo, bool) {
	if s.base != nil {
		if was, ok := s.base.States.Get(key); ok && was.Active {
			return was, true
		}
	}
	for i := len(s.pending.list) - 1; i >= 0; i-- { // the newest chunk first: its state is the one the client most likely holds
		if was, ok := s.pending.list[i].p.snapshot.States.Get(key); ok && was.Active {
			return was, true
		}
	}
	return StateInfo{}, false
}

// MayHaveOnStates is MayHaveOn of every state of an instance at once, by its index; nil when none is on. Each snapshot is searched
// once for the instance, not once for each of its states: an instance that goes is asked of every tick until its chunk is
// acknowledged, and with many of them and a long round trip that search took most of the tick. The answer is the stream's (toldOf): to
// read until the next chunk is sent or acknowledged.
func (s *Stream) MayHaveOnStates(id int) map[int]StateInfo {
	var on map[int]StateInfo
	look := func(snap *Snapshot) {
		for c := snap.States.CursorAt(StateKey{id, math.MinInt}); !c.Done() && c.At().Key[0] == id; c.Next() {
			if e := c.At(); e.Value.Active {
				if on == nil {
					on = map[int]StateInfo{}
				}
				on[e.Key[1]] = e.Value
			}
		}
	}
	var t *toldInstance
	if len(s.pending.list) > 0 {
		t = s.toldOf(id)
		on = t.on
		var last *Snapshot
		for _, e := range s.pending.list[t.onTo:] { // the oldest first, the base last: the later one writes over, as MayHaveOn picks
			if e.p.snapshot != last { // an ack holds the snapshot of the chunk before it
				last = e.p.snapshot
				look(last)
			}
		}
	}
	if s.base != nil {
		look(s.base)
	}
	if t != nil {
		t.on, t.onTo = on, len(s.pending.list)
	}
	return on
}

// MayHaveOnOf is every state of an instance the client may have on (MayHaveOn), by its index, with the instance as the newest
// snapshot that holds it gives it; false when the client cannot hold the instance.
func (s *Stream) MayHaveOnOf(id int) (InstanceInfo, map[int]StateInfo, bool) {
	var info InstanceInfo
	found, newest := false, -1
	on := map[int]StateInfo{}
	look := func(snap *Snapshot, last int) {
		if snap == nil {
			return
		}
		if i, ok := snap.Instances[id]; ok && last > newest {
			info, found, newest = i, true, last
		}
		for _, entry := range snap.States.Flat() {
			if entry.Key[0] == id && entry.Value.Active {
				on[entry.Key[1]] = entry.Value
			}
		}
	}
	look(s.base, s.baseLast)
	for _, e := range s.pending.list {
		look(e.p.snapshot, e.last)
	}
	return info, on, found
}

// LastSent is the snapshot the newest chunk leaves; with no chunk on its way, the acknowledged one.
func (s *Stream) LastSent() *Snapshot {
	if p, ok := s.pending.get(s.last); ok {
		return p.snapshot
	}
	return s.base
}

// Arrived is the transport's ack: the client acknowledged the datagram with the chunk that ends at last.
func (s *Stream) Arrived(last int) {
	p, ok := s.pending.get(last)
	if ok && p.lost {
		return // the client skipped it (SentIn): its datagram came, the chunk did not apply
	}
	if _, ok := s.watched[last]; ok {
		s.watched[last] = FateArrived
	}
	s.acked = max(s.acked, last)
	if ok && p.cmfd > 0 {
		s.lead = max(0, s.cmfd-p.cmfd)
	}
	if last <= s.baseLast || !ok || p.ack && s.lost() {
		return
	}
	if !p.ack && p.first-1 > s.baseLast {
		// a joined delta (Join): the client takes it only once it has a chunk up to first - 1, and that one's datagram may be lost
		s.early = append(s.early, last)
		return
	}
	defer s.arriveEarly()
	if s.base != p.snapshot { // an ack holds the snapshot of the chunk before it
		s.release(s.base)
	}
	s.base = p.snapshot
	s.baseLast = last
	for key := range s.owed {
		if was, ok := p.snapshot.States.Get(key); ok && was.Active {
			delete(s.owed, key) // the client has it on now
		}
	}
	s.confirmed = max(s.confirmed, p.cmfd)
	if !p.ack && last > s.heldLast {
		s.releaseHeld() // the base has what the window held back (hold)
	}
	if p.cmfd > 0 {
		if s.applied = append(s.applied, Arrival{Last: last, CMFD: p.cmfd}); len(s.applied) > maxArrivals {
			s.applied = s.applied[len(s.applied)-maxArrivals:]
		}
	}
	gone := 0 // the chunks at or before last: the oldest
	for _, e := range s.pending.list {
		if e.last > last {
			break
		}
		gone++
		k, chunk := e.last, e.p
		if k < last && chunk.snapshot != p.snapshot {
			s.release(chunk.snapshot)
		}
		s.uncarry(chunk.keys)
		if chunk.shared != nil && chunk.shared.holders.Add(-1) == 0 {
			chunk.shared.spent.Store(true)
			keepList(chunk.keys)
		} else if chunk.ownKeys {
			keepList(chunk.keys)
		}
	}
	s.pending.dropOldest(gone)
}
