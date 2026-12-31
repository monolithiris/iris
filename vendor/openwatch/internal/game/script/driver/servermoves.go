// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// ServerMoves reports whether a movement state that only the server runs is on in the body's script (a state of the role
// table's server_move family whose node the graph marks server-only: the client has no such state, so its own prediction of
// the body leaves the move out), a state during which the client holds its body for the server's states is on (the
// server_position family: the pin marker and the rewinder, server-only or not), or a node the client does not run moved the
// body since the last owner chunk was built (a TeleportTo: BodyWorld.Unpredicted), or an evaluation of the body read an
// undecided apply frame since then (BodyWorld.CorrectUndecided, D44). The owner's client then has to be told the body's state
// every frame (package correction).
//
// It holds after the state's end until the client acknowledged the chunk that carries the end: the client's copy of a
// movement it cannot start on its own ends on the server's frame too, so it runs the movement for the frames that chunk takes
// to arrive, and without records of those frames it keeps the extra ticks. MEASURED on a hover (graph 0x25) when the frames
// left out #417 and the client could not start the thrust itself, 2026-10-14 19:41 (body 0x32): the client's thrust n12 of
// graph 0x25 (state 6) ended 1 to 5 frames after its own n37 (state 24) at every one of 55 hovers, the lag varying as the
// network's does (a graph's own delay would be constant), so it ended on the server's chunk; the records stopped at the
// server's end and the client kept those thrust ticks uncorrected, which the next hover's first record pulled back by 10 to
// 30 cm. Since the frames carry #417 the hover is the client's own prediction; the wait is kept for the held body
// (server_position), whose release reaches the client on the same chunk (HYPOTHESIS: no recording of a records gap after a
// charge or a recall; gap-correction-per-state). After commit c6a7e5c6.
func (b *BodyScript) ServerMoves() bool {
	if b.serverMovesNow() || b.movedInChunk {
		return true
	}
	return b.Stream != nil && b.movedEndChunk > b.Stream.BaseLast()
}

// ServerMovedUntil is the command frame after the last one in which a server-moved state was on (ServerMoves), 0 before any:
// the owner's records go on until the record of that frame went (correction.Corrector.Correcting). A state's end runs its
// plugs in the frame it ends in, and a ChangeVelocity changes the velocity in the frame after the statescript's (
// the role table's change_velocity), so the end of a server-only state changes the body in a frame the client does not
// predict either: graph 0xD06's server-only movement mod (n76, state 42) launches the body on its m_onEndPlug (n125 -> n124, a
// vector add of 25 m/s along the ground and 5 up). Its ends were acknowledged before the server's tick reached that frame (the
// commands run about two frames ahead of the tick), so the records stopped at the frame before the launch: MEASURED,
// 2026-10-14 19:24 (the last record 8882, the end 8884, the launch 8885; the client left the flight at 6 m/s while the server's
// body flew 13 m on).
func (b *BodyScript) ServerMovedUntil() int { return b.movedUntil }

// noteServerMoves keeps, for the owner chunk just built (number last), whether it had a server-moved state on, and the chunk
// that carries its end (ServerMoves).
func (b *BodyScript) noteServerMoves(last int) {
	now := b.serverMovesNow()
	b.unpredicted, b.undecided = false, false
	if b.movedInChunk && !now {
		b.movedEndChunk = last
	}
	b.movedInChunk = now
	if eventlog.On {
		if held := b.heldState(); held != b.heldClass {
			eventlog.Held(b.heldClass, held, b.Frame)
			// an end a server-only node caused since the last chunk: the client ends the hold only when it applies a chunk
			// that carries it (EndedByServerIn, EndInFlight), so it predicts the frames before that with the pin on
			if b.heldClass != "" && (b.hasServerAbort && b.serverAbortFrame > b.heldNoted || b.hasEnd && b.endFrame > b.heldNoted) {
				eventlog.HeldEndUnpredicted(b.heldClass, b.Frame)
			}
			b.heldClass = held
		}
		b.heldNoted = b.Frame
	}
}

// ServerMovesNow is serverMovesNow for the match: a held or server-moved state is on now (no wait for the end's acknowledgement).
func (b *BodyScript) ServerMovesNow() bool { return b.serverMovesNow() }

// serverMovesNow is ServerMoves of the states on now, without the wait for the end's acknowledgement; a move by a node the
// client does not run (a TeleportTo) counts until the owner chunk after it is built, or for its run alone in a script whose owner
// frames were never asked for (BodyScript.unpredicted).
func (b *BodyScript) serverMovesNow() bool {
	if b.unpredicted || b.undecided {
		return true
	}
	moves := b.Comp.Names().ServerMoveClasses()
	for _, inst := range b.moversNow().moves {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil && st.Node.ServerOnly && moves[st.Node.Class] {
				return true
			}
		}
	}
	return b.heldNow()
}

// movingClasses is what a graph's states can be of: a server-moved class on a server-only node, a server_position class.
type movingClasses struct{ moves, held bool }

// movingInstances are the instances of a component whose graphs have a state of either movingClasses, in the instances' order,
// while the component makes or loses none (runtime.Component.Structure).
type movingInstances struct {
	comp        *runtime.Component
	structure   uint64
	moves, held []*runtime.Instance
}

// moversNow is the body's movingInstances: nearly always none, where a look at every instance's graph loaded each of them several
// times per body per command.
func (b *BodyScript) moversNow() *movingInstances {
	m := &b.movers
	if m.comp == b.Comp && m.structure == b.Comp.Structure {
		return m
	}
	*m = movingInstances{comp: b.Comp, structure: b.Comp.Structure}
	for _, inst := range b.Comp.Instances() {
		found := b.movingClassesOf(inst.Graph)
		if found.moves {
			m.moves = append(m.moves, inst)
		}
		if found.held {
			m.held = append(m.held, inst)
		}
	}
	return m
}

// movingClassesOf answers for a graph once, as the graphs and the names do not change: serverMovesNow runs several times per body per
// tick over every instance, and nearly no graph has such a state. An instance's states are only ever its graph's m_states
// (runtime.Instance.State).
func (b *BodyScript) movingClassesOf(g *graph.Graph) movingClasses {
	if found, ok := b.moving[g]; ok {
		return found
	}
	if b.moving == nil {
		b.moving = map[*graph.Graph]movingClasses{}
	}
	found := movingClassesIn(g, b.Comp.Names().ServerMoveClasses(), b.Comp.Names().ServerPositionClasses())
	b.moving[g] = found
	return found
}

func movingClassesIn(g *graph.Graph, moves, held map[string]bool) movingClasses {
	var found movingClasses
	for _, node := range g.States {
		if node != nil {
			found.moves = found.moves || (node.ServerOnly && moves[node.Class])
			found.held = found.held || held[node.Class]
		}
	}
	return found
}

// heldNow reports whether a state of the role table's server_position family is on: the owner's client holds the body for the
// server's states and does not step its mover. The pin marker STUStatescriptStateSuppressMovementPrediction's begin puts the state on its possessor's
// pin list; the rewinder STUStatescriptStateHistoryRewinder's tick moves only the transform. With no owner record the client
// shows the body at the last state the server sent of it, the create's (2026-10-14 19:24).
func (b *BodyScript) heldNow() bool { return b.heldState() != "" }

// heldState is the class of the first server_position state on (heldNow), "" for none.
func (b *BodyScript) heldState() string {
	held := b.Comp.Names().ServerPositionClasses()
	for _, inst := range b.moversNow().held {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil && held[st.Node.Class] {
				return st.Node.Class
			}
		}
	}
	return ""
}

// correctUndecided has the owner corrected from frame on (ServerMoves, through serverMovesNow until the next owner chunk is
// built) because an evaluation of its body read an apply frame the client may have taken a frame later
// (BodyWorld.AppliedAt; the owner's decision D44, docs/DECISIONS.md), and logs it with its cause as a "[correct]" line. After
// commit 9dc94f71 (driver/body.go); its second consumer, the end of a state the client does not end
// itself, is EndInFlight's (TakeEndUndecided, CorrectUndecided).
func (b *BodyScript) correctUndecided(cause nodes.UndecidedCause, frame int) {
	b.undecided = true
	b.Comp.Warn().At(b.Comp.Entity, cause.Graph, cause.Node).Every("correct", "owner corrected, undecided apply frame of %s: %s, "+
		"corrected from command frame %d", cause.What, cause.Detail, frame)
}

// EndInFlight reports whether a state of the body that the owner's client does not end itself (nodes.UnpredictedEnder) has
// ended on the server and the client has not yet applied a chunk that carries the end. The client's sync manager applies a
// chunk before the command frame it predicts next (the applier; it undoes and re-runs the graphs' button edges, never a
// mover step), so up to the command whose datagram acknowledges that chunk the client predicts its body with the state still on
// and none of the states its end begins, and the server's mover keeps the mods it had (match Player.TakeCommands). The end is
// applied when BodyWorld.AppliedAt answers for its frame (the chunk-applied clock). A body whose
// owner gets no owner frames (a bot, or before the full frame arrived) has nothing in flight. After
// commits 085b1968 and 6cd3d1ce; MEASURED there in the 2026-10-16 07:19 session (body 0x22's stopwatch, nodes.timed): the
// client applied the end's chunk at the command whose datagram acknowledged it, 2 and 11 frames after the server's end, and the
// session replay of 3740..3830 agreed with the client to 0 before a moving platform and 4.7 cm after it (7.2 m before).
//
// Since s178 the chunks carry the stopwatch's finish queued at its due time from its begin on (nodes.timed), so the end is the
// client's as soon as it applied a chunk from the begin's frame on (endFrom): an earlier one finishes the state at its due time,
// a later one at once. LIVE 2026-11-14 (Reaper 0x20 n2, Reinhardt 0x7D n89, Zenyatta 0x17B n26): the client took the end's mods
// in the frame after the server's end while the server held them to the end chunk's apply, 1-2 move_mismatch rows each.
func (b *BodyScript) EndInFlight() bool {
	if !b.hasEnd || b.Stream == nil || b.Stream.base == nil {
		return false
	}
	if a, applied := b.World.AppliedAt(b.endFrom); applied {
		b.hasEnd, b.endApplied = false, a.Frame
		b.Comp.Warn().At(b.Comp.Entity, b.endGraph, b.endNode).Every("endinflight", "unpredicted end of command frame %d "+
			"applied by the owner's client at %d: the mover lets the held mods go", b.endFrame, a.Frame)
		if a.Undecided && a.Frame >= b.endFrame {
			// the client may have applied the end after this datagram's commands and kept the mods it had a frame longer
			// (TakeEndUndecided)
			b.endUndecided = &nodes.UndecidedCause{What: "a state's end", Graph: -1, Node: -1,
				Detail: fmt.Sprintf("ended at %d, applied at %d or %d", b.endFrame, a.Frame, a.Frame+1)}
		}
		return false
	}
	return true
}

// EndApplied is the frame the owner's client applied the last unpredicted end's chunk at (EndInFlight), false before it did.
func (b *BodyScript) EndApplied() (int, bool) { return b.endApplied, b.endApplied != 0 }

// endHold is what the mover holds while an unpredicted end is in flight (HoldEndMods): the mods and state operations the end
// took off (kept as they were) and those it put on (left off), by key; last and lastPushes are the script's sets of the
// frame before, the base of the next end's difference.
type endHold struct {
	spare      map[mover.ModKey]mover.ModSpec // ModRoom
	kept       map[mover.ModKey]mover.ModSpec
	left       map[mover.ModKey]bool
	keptPushes map[[4]int]mover.StatePush
	leftPushes map[[4]int]bool
	last       map[mover.ModKey]mover.ModSpec
	lastPushes []mover.StatePush
	// the view (HoldEndView): whether this frame's HoldEndMods found an end in flight and its frame, the turn state and lock
	// of the frame before, and the ones held as they were before the end's frame
	viewFlight, viewBegun bool
	lastSteer, keptSteer  *mover.Steer
	lastLock, keptLock    *mover.ViewLock
	holdSteer, holdLock   bool
}

// ModRoom is an empty map for the mods of the next HoldEndMods: the one of the call before the last, which nothing reads any more
// (a mover copies the specs it tracks, mover.TrackMods). A body with a mod on made a new map every command.
func (b *BodyScript) ModRoom() map[mover.ModKey]mover.ModSpec {
	if b.endHold == nil || b.endHold.spare == nil {
		return map[mover.ModKey]mover.ModSpec{}
	}
	room := b.endHold.spare
	b.endHold.spare = nil
	clear(room)
	return room
}

// HoldEndMods is the mover's movement mods and state operations for this frame from the script's (statescriptMovement after
// the run): while an unpredicted end is in flight (EndInFlight) the owner's client still runs the ended state and has not
// begun the states its end begins, but it runs every other state of the body itself. A MovementMod's begin hangs
// its operations on the mover and its end takes them off, each for its own state, so the
// client changes the other states' mods as it predicts them. The mover holds only what the end changed: the difference
// between the sets before and after the run of the end's frame (an end in flight that another follows adds the second's).
// A change in the end's own frame from a state the client runs itself counts with the end. Call it every command frame,
// before TrackMods; it calls EndInFlight.
func (b *BodyScript) HoldEndMods(mods map[mover.ModKey]mover.ModSpec, pushes []mover.StatePush) (map[mover.ModKey]mover.ModSpec, []mover.StatePush) {
	h := b.endHold
	if h == nil {
		h = &endHold{}
		b.endHold = h
	}
	last, lastPushes := h.last, h.lastPushes
	h.last, h.lastPushes, h.spare = mods, pushes, last
	begun := b.endBegun
	b.endBegun = false
	h.viewFlight, h.viewBegun = false, false
	if b.unseenNow() {
		return nil, nil
	}
	if !b.EndInFlight() {
		h.kept, h.left, h.keptPushes, h.leftPushes = nil, nil, nil, nil
		return mods, pushes
	}
	h.viewFlight, h.viewBegun = true, begun
	if begun {
		if h.kept == nil {
			h.kept, h.left = map[mover.ModKey]mover.ModSpec{}, map[mover.ModKey]bool{}
			h.keptPushes, h.leftPushes = map[[4]int]mover.StatePush{}, map[[4]int]bool{}
		}
		for key, spec := range last {
			if _, on := mods[key]; !on && !h.left[key] {
				h.kept[key] = spec
			}
		}
		for key := range mods {
			if _, was := last[key]; !was {
				h.left[key] = true
			}
		}
		now := map[[4]int]bool{}
		for _, s := range pushes {
			now[s.Entry.ID] = true
		}
		was := map[[4]int]bool{}
		for _, s := range lastPushes {
			was[s.Entry.ID] = true
			if !now[s.Entry.ID] && !h.leftPushes[s.Entry.ID] {
				h.keptPushes[s.Entry.ID] = s
			}
		}
		for id := range now {
			if !was[id] {
				h.leftPushes[id] = true
			}
		}
	}
	if h.kept == nil { // in flight from before this hold was kept (none to hold)
		return mods, pushes
	}
	held := make(map[mover.ModKey]mover.ModSpec, len(mods)+len(h.kept))
	for key, spec := range mods {
		if !h.left[key] {
			held[key] = spec
		}
	}
	for key, spec := range h.kept {
		if _, on := held[key]; !on {
			held[key] = spec
		}
	}
	var heldPushes []mover.StatePush
	on := map[[4]int]bool{}
	for _, s := range pushes {
		if !h.leftPushes[s.Entry.ID] {
			heldPushes = append(heldPushes, s)
			on[s.Entry.ID] = true
		}
	}
	for id, s := range h.keptPushes {
		if !on[id] {
			heldPushes = append(heldPushes, s)
		}
	}
	return held, heldPushes
}

// HoldEndView is the mover's turn state and view lock for this frame from the script's (match trackView), held as HoldEndMods
// holds the mods: a lock or turn state that the end's frame began, ended or changed stays as it was the frame before until the
// owner's client applied the end, which begins the end's states only then and takes their view from the frame after.
// shortcut: the whole lock is held (it is the intersection of every lock on), so a lock that one of the client's own states
// changes during the flight waits with it; hold per state if such a row shows. Call it after HoldEndMods in the same frame.
// LIVE 2026-11-15 (run 20261115-093037-Reinhardt_ability1): 0x7D n89's end (server 2520, applied 2521) begins n158 -> n87 ->
// the lock n97 (pitch 0..0); the server took it from 2521, the client from 2522 (move_mismatch +0x42 at 2521, pitch 937 / 0).
func (b *BodyScript) HoldEndView(steer *mover.Steer, lock *mover.ViewLock) (*mover.Steer, *mover.ViewLock) {
	h := b.endHold
	if h == nil {
		return steer, lock
	}
	lastSteer, lastLock := h.lastSteer, h.lastLock
	h.lastSteer, h.lastLock = steer, lock
	if !h.viewFlight {
		h.holdSteer, h.holdLock = false, false
		return steer, lock
	}
	if h.viewBegun && !h.holdSteer && !sameView(lastSteer, steer) {
		h.holdSteer, h.keptSteer = true, lastSteer
	}
	if h.viewBegun && !h.holdLock && !sameView(lastLock, lock) {
		h.holdLock, h.keptLock = true, lastLock
	}
	if h.holdSteer {
		steer = h.keptSteer
	}
	if h.holdLock {
		lock = h.keptLock
	}
	return steer, lock
}

// sameView reports whether two turn states or view locks (nil: none) hold the same values.
func sameView[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// unseenNow reports whether the owner's client has the body with none of its states: it acknowledged the body's create
// (createArrived) but no chunk of the stream then (a new body, a new hero's script), and has applied no chunk since that
// carries the frame that began (AppliedAt; the full frame has no command frame, so the first owner chunk). Until then the
// client predicts the body with no state of the script, so the mover takes none of its mods or pushes; from the apply A they
// act from A+2, as the states an unpredicted end begins (EndInFlight). Before the create arrived the client predicts no body
// at all. A body whose create no client acknowledges (a bot's) or one owned on a stream the client already holds (Own) is
// never unseen.
// LIVE 2026-11-15 (run 20261115-013133-dvsp, three D.Va spawns): her pilot's riding mods (0x26A: character collision 0,
// gravity 0) were on from her first frame on the server; her client stepped her standing with gravity 1.75 (+0x18) and met
// the mech (touch 0x20000) up to the apply of the chunk of n84's end (1638, 2286, 2676), and took the mods from 1640, 2288
// (A+2) and 2677 (A+1, an undecided apply), the frames its Attach hold began.
//
// A new body of a client that acknowledges creates (WaitForCreate) is unseen from its create on, up to preAckFrames frames:
// the client predicts it with no state from the frame it got the create, and the server learns of the ack a datagram later
// (live 2026-11-18 DVa_boost_matrix_underfire: the pick at 2386, the ack learned at 2388, her pilot's riding mods on the
// server at 2388 against her standing client, a visible move_mismatch; the 2026-11-15 note's "first predicted frame").
func (b *BodyScript) unseenNow() bool {
	if !b.unseen {
		if b.seen || b.Stream == nil || b.retired {
			return false
		}
		if !b.createArrived {
			return b.waitCreate && b.Frame-b.createFrame < preAckFrames
		}
		if b.Stream.base != nil && !b.createHooked { // a script on a stream the client had (Own, AssumeCreated)
			b.seen = true
			return false
		}
		b.unseen, b.unseenFrom = true, b.Frame
	}
	if b.Stream.base == nil {
		return true
	}
	from := b.unseenFrom
	if b.createHooked && b.hasFirstOwner {
		// a new body's first owner frame goes before its create's acknowledgement is known (Frames): its states are the client's first
		from = min(from, b.firstOwnerFrame)
	}
	a, applied := b.World.AppliedAt(from)
	if !applied {
		return true
	}
	b.unseen, b.seen = false, true
	if a.Undecided {
		b.endUndecided = &nodes.UndecidedCause{What: "the body's first states", Graph: -1, Node: -1,
			Detail: fmt.Sprintf("first asked at %d, applied at %d or %d", b.unseenFrom, a.Frame, a.Frame+1)}
	}
	return false
}

// preAckFrames caps how long a new body waits for its create's ack with no mods (WaitForCreate): live acks come within a
// few frames, so a longer wait is a lost ack, not a slow one.
const preAckFrames = 30

// WaitForCreate says the body's client acknowledges creates (an earlier body of its player had its create acknowledged): the
// body takes no mods or pushes from now until the ack, at most preAckFrames frames (unseenNow).
func (b *BodyScript) WaitForCreate() { b.waitCreate, b.createFrame = true, b.Frame }

// TakeEndUndecided is the cause, once, when EndInFlight let an end go on an undecided apply frame (BodyWorld.AppliedAt): the
// client may have kept the ended state's mods for a frame more. The caller has the owner corrected (CorrectUndecided) when the
// mods the mover takes now differ from those it had; with the same mods both frames move the body alike (D44).
func (b *BodyScript) TakeEndUndecided() (nodes.UndecidedCause, bool) {
	c := b.endUndecided
	b.endUndecided = nil
	if c == nil {
		return nodes.UndecidedCause{}, false
	}
	return *c, true
}

// CorrectUndecided has the owner corrected from the frame after the last command run (ServerMoves), for an evaluation of the
// body after it that read an undecided apply frame (TakeEndUndecided).
func (b *BodyScript) CorrectUndecided(cause nodes.UndecidedCause) {
	b.correctUndecided(cause, b.Frame+1)
	b.movedUntil = max(b.movedUntil, b.Frame+2)
}

// EndedByServerIn reports whether a server-only node ended or set what the clients run in the statescript of command frame
// frame (runtime.Component.TakeServerCause): an end the owner's client does not run itself in that frame, so its hold of the
// body (a server_position state under the aborted one) goes on there (match restepAtHoldEnd).
func (b *BodyScript) EndedByServerIn(frame int) bool {
	return b.hasServerAbort && b.serverAbortFrame == frame
}
