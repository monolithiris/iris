// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// The landing window: the owner frames near a change the owner's client makes by itself (a flight's arrival, an ability's begin
// a timer frees) go as acks, though they change something, so that no C = 1 frame the client applies after that change undoes
// it. After glorp-doom's driver/delta.go (landing, window, begin and holds), on main's ack path (BodyScript.delta).

// windowAck reports whether a correction at cmfd goes as an ack by the landing's rule or the plain one, and holds the changes of
// one that goes as an ack only by the landing's (Stream.hold).
//
// glorp-doom's HoldShot (the frame at an own-pellet shot's CmFD held as an ack) is not taken: main's WriteNextFrame begins the
// Hand Cannon's watcher st41 in the shot's own frame (runtime.Instance.WriteNextFrame, MEASURED live 2026-11-08, 34 of 34), so that
// frame carries st41 on, and holding it would hold the begin back.
func (d *deltaBuild) windowAck(cmfd int) bool {
	s := d.b.Stream
	lead := s.ApplyLead()
	plain := len(s.finishes) == 0 && s.mayAck(cmfd) && s.ownerUnchanged(d.snap, d.keys)
	// A landing can only override a plain ack by forcing a refresh. Even the last frame
	// in the look-ahead fits when this bound holds.
	if plain && cmfd-s.dataCMFD <= landingGap(lead)-(lead+1) {
		return true
	}
	hold, refresh := d.landing(cmfd, lead, plain)
	if refresh || !(hold || plain) {
		return false
	}
	if hold && !plain {
		changed := s.changesInRoom(s.LastSent(), d.snap, d.keys)
		s.hold(changed)
		keepList(changed) // hold copies them
	}
	return true
}

// landing is the rule for the frames before the arrival A of a flight the owner's client runs itself (a MoveTo: FramesLeft; a fall: fallArrival), with
// L the most command frames after its CmFD a frame reaches the client's step (Stream.ApplyLead). The client undoes every
// predicted record at a C = 1 frame and its replay steps no mover, so a C = 1
// frame with a CmFD before A that it applies after its own arrival takes the landing back, and the next frame with data begins it
// again (glorp-doom, 2026-10-31 19:26 under OW174_FRAME_BURST 4: the landing on at A and A + 1, the flight again at A + 2). A
// timed switch of the flight's own states makes such a frame: the dive's st25 turns into st26 five frames before it lands. So a
// frame with a CmFD in [A - L, A - 1] goes as an ack (hold), though it changes something, while the frame at A, which carries
// the landing, still reaches the client before the records of the last frame with data are undoAge frames old (landingGap).
// refresh: the frame at A - L - 1 goes as data when the last frame with data is too old for that. Above L = 19 (about 300 ms)
// no refresh makes room, and the plain rule holds. That retail sent no C = 1 frame there is INFERRED: no 1.74 capture shows it,
// and nothing else in the client keeps a landing (gap-air-slam-late-landing). plain is windowAck's plain rule, which tells the
// fall's look-ahead whether its answer can change what windowAck does (fallMatters).
func (d *deltaBuild) landing(cmfd, lead int, plain bool) (hold, refresh bool) {
	s := d.b.Stream
	prev := s.LastSent()
	if s.NoLandingHold || prev == nil || lead+1 > landingGap(lead) {
		return false, false
	}
	in := false
	if left, ok := d.b.arrival(prev); ok {
		in, refresh = d.window(cmfd, left, lead)
	} else {
		within, sure := d.fallBins(cmfd, lead)
		matters := func() bool { return d.fallMatters(cmfd, lead, within, sure, prev, plain) }
		if left, ok := d.b.fallArrival(lead+1, within, sure, matters); ok {
			in, refresh = d.window(cmfd, left, lead)
		}
	}
	if !in && !refresh {
		in, refresh = d.beginWindow(cmfd, lead, prev)
	}
	return in && d.holds(prev), refresh
}

// beginWindow is landing's rule where no flight or fall lands in the window: the begins a timer frees (begin).
func (d *deltaBuild) beginWindow(cmfd, lead int, prev *Snapshot) (in, refresh bool) {
	if d.b.pressWaits() {
		in, refresh = d.begin(cmfd, lead, nil)
		in = in && !d.b.flightBegan(prev)
	}
	if !in && !refresh {
		// a frame that begins a state there still goes as data: the shot's own frame carries its fire states (s120)
		in, refresh = d.begin(cmfd, lead, d.b.watchesMade)
		in = in && !d.b.begunIn(prev, d.b.watchesMade)
	}
	return in, refresh
}

// fallMatters reports whether the fall's landing can change what windowAck does with the frame (ack it, and hold its changes):
// the landings of the bins (fallBins) and none give one answer where they agree (landingsAgree). It only reads the stream, the
// snapshots and the component, as landing and windowAck do.
func (d *deltaBuild) fallMatters(cmfd, lead, within, sure int, prev *Snapshot, plain bool) bool {
	in, refresh := d.beginWindow(cmfd, lead, prev)
	return !landingsAgree(within, sure, plain, in, refresh, func() bool { return d.holds(prev) })
}

// landingsAgree reports whether windowAck acks and holds alike for a fall landing in [1, sure] (window: in), in (sure, within]
// (refresh) and none (the begin windows' in and refresh), with plain its plain rule and holds deltaBuild.holds, asked only when
// the answer needs it.
func landingsAgree(within, sure int, plain, in, refresh bool, holds func() bool) bool {
	answer := func(hold, refresh bool) [2]bool {
		ack := !refresh && (hold || plain)
		return [2]bool{ack, ack && hold && !plain}
	}
	none := answer(in && holds(), refresh)
	return (within <= sure || none == answer(false, true)) && (sure < 1 || none == answer(holds(), false))
}

// window is the landing's rule for one change the client makes by itself, left frames on: the frame is in its window (in: an ack
// if holds), or it goes as data to make room for the window (refresh).
func (d *deltaBuild) window(cmfd, left, lead int) (in, refresh bool) {
	switch gap := cmfd + left - d.b.Stream.dataCMFD; {
	case left <= lead && gap <= landingGap(lead):
		return true, false
	case left <= lead+1 && gap > landingGap(lead):
		return false, true
	}
	return false, false
}

// fallBins are the landings that give window one answer, for the fall's look-ahead (World.FallLeft): with t the landingGap less
// the frames since the last data, a landing at left is in for left <= min(lead, t) and refresh for t < left <= lead+1. So for t > lead
// a landing at lead + 1 is none (within lead), and else every landing at max(t, 0) or sooner is in and every later one refresh (sure).
func (d *deltaBuild) fallBins(cmfd, lead int) (within, sure int) {
	t := landingGap(lead) - (cmfd - d.b.Stream.dataCMFD)
	if t > lead {
		return lead, lead
	}
	return lead + 1, max(t, 0)
}

// begin is the landing's rule for the begin of an ability whose button is down while something keeps it from starting
// (nodes.Ability.Waiting: a slam held through the uppercut, a press through a cooldown). The owner's client begins it itself at
// the update that finds it free, and what frees it is the end of a timer it runs (due): 0DD8 st21's end ends the uppercut, so
// 0B27 begins and its dive with it (MEASURED in a replay of glorp-doom's 2026-11-02 22:44 run). Which timer frees it is not
// foreseen, so the frames within L of each timer's end are in a window, and a frame goes as data where any of those windows needs
// room. A C = 1 frame with a CmFD before the begin that the client applies after it undoes the begin and puts
// the instance's queue back, the timer still due, and the client runs the stale timer at its next update: the slam
// began again from st6, with st6's push (MEASURED). A frame that begins a flight goes as data, so that the flight's own window,
// which needs it in the newest chunk, opens (flightBegan).
func (d *deltaBuild) begin(cmfd, lead int, only func(*runtime.Instance) bool) (in, refresh bool) {
	b := d.b
	for _, inst := range b.Comp.Instances() {
		if b.Comp.LaunchedByOther(inst.ID) || only != nil && !only(inst) {
			continue
		}
		for _, e := range d.snap.Events[inst.ID] {
			left := e.Time/b.FrameMS - b.Frame
			if left <= 0 || left > lead+1 {
				continue
			}
			inside, refresh := d.window(cmfd, left, lead)
			if refresh {
				return false, true
			}
			in = in || inside
		}
	}
	return in, false
}

// holds reports whether a frame in a landing's window may go as an ack though it changes something: not with a chunk with data
// lost, a finish queued that the newest chunk did not have (newFinish) or put back (carryFinishes), an instance added or gone, a
// state begun in a node the client does not run (serverOnlyBegan) or a change of an instance another entity launched on the
// body (otherChanged).
func (d *deltaBuild) holds(prev *Snapshot) bool {
	return !d.b.Stream.lost() && !d.carried && !d.newFinish(prev) && sameInstances(prev, d.snap) && !d.serverOnlyBegan(prev) &&
		!d.otherChanged(prev)
}

// newFinish reports whether the frame queues a finish that is the server's to send (runtime.Event.Server) the newest chunk did
// not: the owner's client takes such a finish only from a chunk's events, so it must ride (glorp-doom's newRequest). A finish
// the client's class makes itself (a VoiceLine's) holds no frame back.
func (d *deltaBuild) newFinish(prev *Snapshot) bool {
	for _, inst := range d.b.Comp.Instances() {
		for e := range inst.Timers {
			if e.Kind != runtime.StateOp || !e.Server {
				continue
			}
			wire := statescript.EventWire{Time: e.Time, State: e.State.Index, Finish: true, Param: e.Param}
			if slices.Contains(d.snap.Events[inst.ID], wire) && !slices.Contains(prev.Events[inst.ID], wire) {
				return true
			}
		}
	}
	return false
}

// flightBegan reports whether a flight (arrival) of the body's own is on that prev has off.
func (b *BodyScript) flightBegan(prev *Snapshot) bool {
	for _, st := range b.flights() {
		if st.Active && !b.Comp.LaunchedByOther(st.Inst.ID) && !stateOn(prev, st.Inst.ID, st.Index) {
			return true
		}
	}
	return false
}

// otherChanged reports whether the frame changes a key or the events of an instance another entity launched on the body
// (runtime.Component.LaunchedByOther): its owner's client has nothing to predict it from.
func (d *deltaBuild) otherChanged(prev *Snapshot) bool {
	other := d.b.Comp.LaunchedByOther
	changed := d.b.Stream.changesInRoom(prev, d.snap, d.keys)
	defer keepList(changed)
	for _, key := range changed.keys {
		if other(key.A) {
			return true
		}
	}
	for id, events := range d.snap.Events {
		if other(id) && !slices.Equal(prev.Events[id], events) {
			return true
		}
	}
	return false
}

// flight is a state that flies the body to a point and knows when it arrives (the nodes' MoveTo).
type flight interface {
	FramesLeft() (int, bool)
}

// flights are the networked states that fly the body (flight), asked for every owner frame.
func (b *BodyScript) flights() []*runtime.State {
	return b.Comp.StatesWhere("flights", func(st *runtime.State) bool {
		_, ok := st.H.(flight)
		return ok && st.Node.IsNetworked()
	})
}

// stateOn reports whether snap holds the instance's state on.
func stateOn(snap *Snapshot, id, index int) bool {
	st, ok := snap.States.Get(StateKey{id, index})
	return ok && st.Active
}

// arrival is how many frames on the soonest flight the owner's client runs arrives: a flight on in prev (the client has its
// begin), in a node the client runs, of an instance of the body's own.
func (b *BodyScript) arrival(prev *Snapshot) (int, bool) {
	soonest, found := 0, false
	for _, st := range b.flights() {
		if !st.Active || b.Comp.LaunchedByOther(st.Inst.ID) || !stateOn(prev, st.Inst.ID, st.Index) {
			continue
		}
		if left, ok := st.H.(flight).FramesLeft(); ok && (!found || left < soonest) {
			soonest, found = left, true
		}
	}
	return soonest, found
}

// fallArrival is how many frames on the body's fall lands, at most most (World.FallLeft): a landing the owner's client steps
// itself like a flight's arrival. Its records of the landing frame (0x1C7's TrackMovement n7: IsInAir, IsOnGround) were undone by a
// C = 1 frame at the CmFD before, and its replay steps no mover, so the landing came a frame late. LIVE 2026-11-22: a hooked
// Soldier thrown by OW174_KEEP_CUT_PULL, whose 0x254 #53 and 0x2C5 n7 made every frame of the fall a data frame (one real row
// at each landing; a plain fall sends acks there and had none).
func (b *BodyScript) fallArrival(most, within, sure int, matters func() bool) (int, bool) {
	if b.World == nil || b.World.FallLeft == nil {
		return 0, false
	}
	return b.World.FallLeft(most, within, sure, matters)
}

// pressWaits reports whether an ability of the body's own waits with its button down (nodes.Ability.Waiting).
func (b *BodyScript) pressWaits() bool {
	abilities := b.Comp.StatesWhere("abilities", func(st *runtime.State) bool { _, ok := st.H.(*nodes.Ability); return ok })
	for _, st := range abilities {
		if st.Active && !b.Comp.LaunchedByOther(st.Inst.ID) && st.H.(*nodes.Ability).Waiting() {
			return true
		}
	}
	return false
}

// begunIn reports whether a networked state of an instance of the body's own that only is true of is on that prev has off.
func (b *BodyScript) begunIn(prev *Snapshot, only func(*runtime.Instance) bool) bool {
	for _, inst := range b.Comp.Instances() {
		if b.Comp.LaunchedByOther(inst.ID) || !only(inst) {
			continue
		}
		for _, st := range inst.States() {
			if st.Active && st.Node.IsNetworked() && !stateOn(prev, inst.ID, st.Index) {
				return true
			}
		}
	}
	return false
}

// sameInstances reports whether two snapshots have the same instances.
func sameInstances(a, b *Snapshot) bool {
	if len(a.Instances) != len(b.Instances) {
		return false
	}
	for id := range b.Instances {
		if _, ok := a.Instances[id]; !ok {
			return false
		}
	}
	return true
}

// serverOnlyBegan reports whether a state of a server-only node began since the last delta in an instance the frame changes
// against prev: the client, which does not run that node, cannot predict what it changed. A server-only timer that begins with
// nothing of its instance changed holds no frame back: the bodies run them in loops (01CA st0 and st6, 0B8B st1 began inside the
// dive's last frames).
func (d *deltaBuild) serverOnlyBegan(prev *Snapshot) bool {
	changed, keys := map[int]bool{}, d.b.Stream.changesInRoom(prev, d.snap, d.keys)
	defer keepList(keys)
	for _, key := range keys.keys {
		if key.Kind != KindInstance {
			changed[key.A] = true
		}
	}
	for _, inst := range d.b.Comp.Instances() {
		if !changed[inst.ID] {
			continue
		}
		for _, st := range inst.States() {
			if st.Node.ServerOnly && st.Begun > d.b.begins {
				return true
			}
		}
	}
	return false
}
