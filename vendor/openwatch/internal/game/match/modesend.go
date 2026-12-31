// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"slices"

	"openwatch/internal/game/guidname"
)

// modeRemote is what one client has of the mode entity's statescript when it comes from the running graph (modeFromGraph):
// the frames observers.Replica makes of the runner's component, numbered by a
// driver.Stream, as another player's body is sent to a client. It exists from the mode entity's create on. The hand-written
// frames (Combat.Spawned's and the countdown's, numbered by Player.modeScript) go only when the transport dropped the graph's
// full frame (handWrittenMode), so that the client is left with a frame; the graph's first chunk is numbered handWrittenRoom
// past the hand-written stream.
type modeRemote struct {
	stream *driver.Stream
	// Practice retains its compatibility owner frame and replicates the guide after that frame arrives.
	practice      bool
	practicePlays []runtime.Play
	// arrived: the client has confirmed the create of the mode entity. No frame goes before that.
	arrived bool
	// first is the chunk number of the graph's full frame.
	first int
	// gaveUp: the transport lost the full frame for good, and the hand-written frames go on.
	gaveUp bool
	// sent is what was active in the snapshot sent last; hasSent says that one was sent.
	sent    string
	hasSent bool
	// nextLazy is the tick from which a delta that has only new values may go.
	nextLazy int
}

// movieSkipListener records the first owner chunk arming 0x1194 for a particular movie on this client.
type movieSkipListener struct {
	movie       *runtime.Instance
	chunk       int
	deadline    float64
	cameraChunk int // first owner frame to hold 0xA31 before selection
}

func (p *Player) movieSkipListener(movie *runtime.Instance) *movieSkipListener {
	if p.movieSkip.movie != movie {
		p.movieSkip = movieSkipListener{movie: movie}
	}
	return &p.movieSkip
}

const maxMovieReadyWait = 2.0 // allow the movie transition if the owner chunk is never acknowledged

// The movie's client graph holds 0xA36 locally for the skip listener. The mode is replicated before the owner controller on
// each tick. Give each client's owner chunk time to arrive before the first mode chunk showing this movie.
func (m *Match) waitingForMovieSkip(p *Player) bool {
	if m.waves == nil || m.mode == nil || !p.canVoteSkip() {
		return false
	}
	movie := m.mode.Comp.Running(archives.MovieGraph)
	if movie == nil {
		return false
	}
	listener := p.movieSkipListener(movie)
	if listener.deadline == 0 {
		listener.deadline = m.now + maxMovieReadyWait
	}
	if p.controller != nil && movieSkipArmed(p.controller.Stream.Base()) {
		return false
	}
	return m.now < listener.deadline && (listener.chunk == 0 || p.script.Delivered() < listener.chunk)
}

// movieSkipArmed checks the acknowledged graph-driven controller for 0x1194 n50 (state 25), which starts the
// client-only listener of the movie's 0xA36. That controller never uses the hand-built owner chunk.
func movieSkipArmed(snap *driver.Snapshot) bool {
	if snap == nil {
		return false
	}
	for id, instance := range snap.Instances {
		if instance.Graph == statescript.SkipVote.Index {
			if state, ok := snap.States.Get(driver.StateKey{id, 25}); ok && state.Active {
				return true
			}
		}
	}
	return false
}

// reelChunk reports whether a chunk of the mode entity is the graph's, a remote frame a replay world can play: the graph's are
// numbered from first on, past every hand-written one. The mode's client graphs (0xCB6 and its 0x1FC0 notices, 0xDEA kill feed)
// run in the replay world only from these: the replayed 25005 becomes game message 0xF76 to them.
func (r *modeRemote) reelChunk(item *world.EntityUpdate) bool {
	return r != nil && r.first > 0 && item.ChunkLast >= r.first
}

// modeCreated hears from the transport that a client has the create of the mode entity.
type modeCreated struct{ remote *modeRemote }

func (c modeCreated) Arrived(int) { c.remote.arrived = true }

// modeFromGraph reports whether the frames the clients see of the mode are the graph's: there is a runner, it has not
// stopped, and this is not the Practice Range. The Range's 0x13C0 runs too, but a remote frame of it cannot turn on state
// 21, and the clients would have no elimination UX; the hand-built owner's frame (combat.ModeFrame) also has state 6 on,
// the branch that permits the scoreboard (gap-modes in KNOWN-GAPS).
func (m *Match) modeFromGraph() bool {
	return !m.controller.IsPractice() && m.modePlay.mode != nil && m.modePlay.replica != nil
}

// modeRuns says whether the mode's graph runs on the server for the graphs of other entities: whenever its frames come from it
// (modeFromGraph), and in the Practice Range, whose graph 0x13C0 runs for its objects and its players' controllers 0x13C1 (their
// spawn request 0x685 and its answer 0x687) while its clients keep the hand-built mode frame.
func (m *Match) modeRuns() bool {
	return m.modeFromGraph() || m.controller.IsPractice() && m.modePlay.mode != nil
}

// handWrittenRoom is how many chunk numbers are left for the hand-written frames, one a second for the countdown, while the
// graph's full frame is on its way: the graph's chunks are numbered from above it.
const handWrittenRoom = 1024

// ModeFromGraph is an optional hook of combat.Combatant: the client has confirmed the graph's full frame, so no
// hand-written one is made for it.
func (p *Player) ModeFromGraph() bool {
	return p.modeRemote != nil && !p.modeRemote.practice && p.modeRemote.stream.Base() != nil
}

// handWrittenMode reports whether this client gets the mode entity by hand-written frames: it does when its frames do
// not come from the graph, and for good when the transport dropped the graph's full frame. While the graph's full frame is on its
// way none goes: a hand-written frame (combat.ModeFrame, the UI graph of the mode's kind: 0xF4A, Assault's, for the Tutorial)
// that reached the client before the graph's full frame left it running that graph in instance 1, where the full frame's
// instance 1 (the Tutorial's 0x13A3) is taken as the same instance (a repeated descriptor): live 2026-11-03 (4aa790d2, a remote
// player, whose acknowledgement of the mode's create came after combat.Spawned had queued one) the Tutorial's intro showed
// 0xF4A's objective HUD ("0.0 DEFEND OBJECTIVE A", the lock) and its banner, and none of the Tutorial's own mode UX. One sent after
// the full frame, numbered below it, was the client's last chunk in the client view (TestTheTutorialsHeroComesAfterTheModesFrame
// ThatHidesItsHUD). A near client never got one: its acknowledgement came back before the controller's start.
func (p *Player) handWrittenMode() bool {
	mr := p.modeRemote
	return mr == nil || mr.gaveUp
}

// modeFrameWait is how long past sendController a player's controller waits for its client to acknowledge the mode entity's
// create (modeFrameQueued) when no acknowledgement comes: then it starts all the same, as before.
const modeFrameWait = 2.0

// modeFrameQueued reports whether the mode entity's graph frame is on its way to the player's client ahead of anything its
// controller makes: its frames do not come from the graph (no modeRemote, or the hand-written ones for good), or the client
// acknowledged the create, after which sendModeFrames queues the full frame in the same tick. The controller (and with it the
// hero's body, which the client asks for once it has its controller) waits for it, so the body reaches the client a round trip
// after the mode's full frame at least, as the stock client has the mode's state from the world before any hero.
// Why: the hero's HUD graph 0x1CF decides on the mode entity's variables as its body begins: n1 (client-only BooleanSwitch,
// STUConfigVarIsInTutorialMode && STUConfigVarGetMasterEntity.id(0x171B); the settings are the first entity with component 114, client /
// ) keeps the HUD branch n78 (ammo, abilities, the objective HUD, TutorialHighlight) off while the Tutorial's mode holds
// 0x171B (0xB41 n42, true from the start). Live 2026-11-03 (4aa790d2, a remote player): the controller started 0.1 s past the
// world, before the create's acknowledgement could come back, the body went 176 ms after the mode's create, and the intro
// showed the HUD, the "DEFEND OBJECTIVE A" banner and 30/30; locally (16 ms) the same build showed none (run 20261103-121541).
// INFERRED: that the client's 1CF n1 kept its first answer (its re-check on the settings' variable is not read).
func (p *Player) modeFrameQueued() bool {
	mr := p.modeRemote
	return mr == nil || mr.gaveUp || mr.arrived
}

// startModeRemote hooks the mode entity's create for clients that take its graph frames or Practice guide.
func (m *Match) startModeRemote(viewer *Player, create *world.EntityUpdate) {
	practice := m.maps.ModeGUID == guidname.ModePracticeRange && m.controller.IsPractice() && viewer.untrained && m.modeRuns()
	if !m.modeFromGraph() && !practice {
		viewer.modeRemote = nil
		return
	}
	viewer.modeRemote = &modeRemote{stream: driver.NewStream(GameModeEntity), practice: practice}
	create.Stream = modeCreated{viewer.modeRemote}
}

// sendModeFrames sends the mode entity's frames of this tick, after stepMode, to every client that has confirmed its
// create: the full one first, then a delta whenever the instances, the active states or a payload changed, or when a value
// did and LazyTicks have gone by (the seconds of the phase change every frame). A client keeps the last frame when the
// runner ends. A full frame that cannot be sent, not even in parts, is an error: that client stays on the hand-written
// frames and is sent none of the graph's.
func (m *Match) sendModeFrames() {
	r := m.modePlay.mode
	if r == nil || m.modePlay.replica == nil {
		return
	}
	plays := r.Comp.TakePlays() // on every tick, so that an effect plays when it happens
	if !m.sends() {
		m.modePlay.heldPlays = append(m.modePlay.heldPlays, plays...) // they go in the next datagram's frame
		return
	}
	if len(m.modePlay.heldPlays) > 0 {
		plays = append(m.modePlay.heldPlays, plays...)
		m.modePlay.heldPlays = nil
	}
	m.reapStoppedModeChildren(r.Comp, plays)
	practice := m.controller.IsPractice()
	if practice {
		plays = practiceGuidePlays(r.Comp, plays)
	}
	// What the mode entity presents, the fades of the end for one, is for every screen and no owner's HUD: the source names no
	// owner.
	src := driver.Source{Comp: r.Comp, Frame: m.modePlay.frame}
	rep := m.modePlay.replica
	snap := (*driver.Snapshot)(nil)
	var act string
	for _, p := range m.players {
		mr := p.modeRemote
		if p.out == nil || mr == nil {
			continue
		}
		s := mr.stream
		if mr.arrived && s.FullLost() && !mr.gaveUp {
			mr.gaveUp = true
			if mr.practice {
				mr.practicePlays = nil
				m.combat.Spawned(p) // the compatibility frame goes by the fallback stream
			}
			m.warnf("error: the full frame of the mode entity for %s was lost: the client stays on the hand-written frames", p.name)
		}
		if mr.gaveUp || !mr.arrived || (s.Last() > 0 || mr.practice) && s.Base() == nil {
			if mr.practice && !mr.gaveUp && s.Base() == nil {
				mr.practicePlays = append(mr.practicePlays, plays...)
			}
			// The full frame is still on its way, or it will never arrive.
			continue
		}
		if m.waitingForMovieSkip(p) {
			continue
		}
		playerPlays := plays
		if mr.practice {
			if len(mr.practicePlays) != 0 {
				playerPlays = append(mr.practicePlays, plays...)
			}
			if len(playerPlays) == 0 && len(s.LastSent().Instances) == 0 && r.Comp.Running(practiceGuideGraph) == nil {
				continue
			}
		}
		if snap == nil {
			snap = rep.Draft(src, false)
			if practice {
				snap = practiceGuideSnapshot(snap, r.Comp.Graphs().Graph(practiceGuideGraph))
			} else {
				publishModeCountdown(snap, r.Comp)
				modeAdjustFor(m.maps.ModeGUID, snap)
				if err := checkSnapshotScopes(m.deps.Graphs, snap); err != nil {
					m.warnf("error: the mode entity's frame: %s: %v", stockcheck.ScopeRule, err)
				}
			}
			m.modeTrace().Note(src.Frame, snap)
			act = rep.Activity(snap)
		}
		// a frame is made only past the lazy wait below, and what it is made of is kept (Replica.Keep)
		if s.Last() == 0 {
			snap = rep.Keep(src, snap)
			frame, err := rep.FullFrame(src, snap)
			if err != nil {
				m.warnf("the mode entity's full frame for %s cannot be made: %v", p.name, err)
				mr.arrived = false // nothing more goes to it: the client keeps what it has
				continue
			}
			s.NumberAfter(p.modeScript.Last() + handWrittenRoom)
			full := s.Full(frame, snap)
			mr.first = full.ChunkLast
			p.out.QueueEntities([]*world.EntityUpdate{full})
			p.modeReelKey(rep, src, s, snap)
			mr.sent, mr.hasSent, mr.nextLazy = act, true, m.tick+observers.LazyTicks
			continue
		}
		s.ExpireOwed(m.tick) // a state a lost chunk had on goes in every chunk until one with it arrives (Observers.frames)
		if mr.hasSent && act == mr.sent && m.tick < mr.nextLazy && len(playerPlays) == 0 && !s.OwesUnsent() {
			continue
		}
		// the chunk leaves the client with left, not snap: an instance it retires (its synced states told off first) stays in
		// what the client holds until a later chunk carries its Gone, as a body's chunk does (Observers.frames). Recorded as
		// snap, the retired instance was in no snapshot the stream knew, so its Gone never went and the client kept it: the round
		// results 0xC35 that Control's 0xEC2 n220 (state 86, under the 10.9 s Wait n148) runs at a round's end stayed on the
		// mode entity, its client-only presenters held "ROUND 1 COMPLETE" for the rest of the match (p110, Nepal: DLL scriptsync
		// started 0xC35 inst 9 and never stopped it).
		snap = rep.Keep(src, snap)
		frame, keys, left, err := rep.DeltaSnap(src, s, snap, playerPlays)
		if err != nil {
			m.warnf("the mode entity's frame for %s cannot be made: %v", p.name, err)
			mr.arrived = false
			continue
		}
		mr.practicePlays = nil
		if frame != nil {
			p.out.QueueEntities([]*world.EntityUpdate{s.Delta(frame, left, keys)})
			if !mr.practice {
				p.modeReelKey(rep, src, s, snap)
			}
			mr.sent, mr.hasSent, mr.nextLazy = act, true, m.tick+observers.LazyTicks
		}
	}
}

// StopScript finishes a child and releases the parent SubScript's reference to it. Remove the stopped child from the
// mode snapshot after its last remote actions have gone out. Keeping the record lets pending chunks resend the actions
// with their original frame number. Without a subsequent Gone, the client's local states can keep running.
func (m *Match) reapStoppedModeChildren(comp *runtime.Component, plays []runtime.Play) {
	for _, inst := range comp.Instances() {
		if !inst.Stopped || !inst.Teardown || inst.Parent == nil || inst.Scope {
			continue
		}
		if comp.PlayedWithin(inst.ID, int(modeFrameWait*1000)) && m.modeChildHasPendingPlays(inst.ID, plays) {
			continue
		}
		comp.Destroy(inst)
	}
}

func (m *Match) modeChildHasPendingPlays(id int, plays []runtime.Play) bool {
	if slices.ContainsFunc(plays, func(play runtime.Play) bool { return play.Instance == id }) {
		return true
	}
	for _, p := range m.players {
		mr := p.modeRemote
		if p.gone || p.out == nil || mr == nil || mr.gaveUp {
			continue
		}
		if slices.ContainsFunc(mr.practicePlays, func(play runtime.Play) bool { return play.Instance == id }) {
			return true
		}
		for key := range mr.stream.Touched() {
			if key.Kind == driver.KindRM && key.A == id {
				return true
			}
		}
	}
	return false
}

// The selection HUD reads the mode's countdown from its own controller.
// The remote chase binding leaves that reader on the chase's initial value
// in Uprising (live: 7, then 5, then play). Publish the current mode value
// through the ordinary mode deltas. The authored chase still controls play.
func publishModeCountdown(snap *driver.Snapshot, comp *runtime.Component) {
	key := driver.VarKey{0, countdownVar}
	if told, known := snap.Vars.Get(key); !known || len(told.Bindings) == 0 {
		return
	}
	if countdown := comp.EntityVar(countdownVar, false); countdown != nil {
		snap.Vars.Set(key, driver.SnapVar{Value: countdown.Value()})
		snap.VarRuns = slices.DeleteFunc(snap.VarRuns, func(run driver.RunStamp) bool { return run.Owner == 0 })
	}
}

// modeReelKey gives the player's reels what the chunk just queued leaves its client with, as a body's chunk does
// (observers.reelKey): a reel's first frame opens the mode entity with it in full. It is built only if a reel is cut.
func (p *Player) modeReelKey(rep *observers.Replica, src driver.Source, s *driver.Stream, snap *driver.Snapshot) {
	p.ReelKey(GameModeEntity, s.Last(), reel.FullFunc(func() (*bits.Writer, error) { return rep.FullFrame(src, snap) }))
}

// modeTrace is the state trace of the mode entity, nil unless OW174_STATE_TRACE is on. The match has one for all its
// clients: they get the same frames, and each snapshot is noted once.
func (m *Match) modeTrace() *driver.StateTrace {
	if !m.deps.Settings.StateTrace {
		return nil
	}
	if m.modePlay.trace == nil {
		m.modePlay.trace = &driver.StateTrace{Entity: GameModeEntity, Log: m.modeTraceLog}
	}
	return m.modePlay.trace
}

func (m *Match) modeTraceLog(format string, args ...any) { m.deps.Log.Infof("[mode] "+format, args...) }

// checkSnapshotScopes is stockcheck.CheckWireParents over a snapshot's instances (a for-each scope crashes the stock client).
func checkSnapshotScopes(graphs *graph.Store, snap *driver.Snapshot) error {
	if graphs == nil || snap == nil {
		return nil
	}
	ids, parents := map[int]int{}, map[int]*[2]int{}
	for id, info := range snap.Instances {
		ids[id], parents[id] = info.Graph, info.Parent
	}
	return stockcheck.CheckWireParents(graphs, ids, parents)
}

// modeAdjustFor applies modeAdjust in the Tutorial only: main's rule, with no client or data reason for the other modes, whose
// mode entity keeps every replicated variable the scope rule passes, lists too (as w135 sent them; gv1).
func modeAdjustFor(mode uint64, snap *driver.Snapshot) {
	if mode == guidname.ModeTutorial {
		modeAdjust(snap)
	}
}

// modeAdjust (the Tutorial only: the other modes send every replicated variable the scope rule passes, lists too, as w135 did;
// the cut is main's datagram workaround with no client or data reason behind it, gv1) leaves the graph's lists out of what the clients are told of the mode entity (they would not fit a datagram, and the
// HUD reads numbers and flags); an entity is kept: the client's own nodes of the mode graph send to the entities it holds (the
// tutorial's 0xB55 pos 180: 0x5BD to the player its 0xB41 keeps in 0xC6B, which starts the player graph's client-only countdown
// 0xB40 pos 491). From main (match/mode.go modeEntity.Adjust); the 0x03F2 graph keeps its first ten.
func modeAdjust(snap *driver.Snapshot) {
	snap.VarRuns = nil // its variables change: no run is a segment's any more
	vars := snap.Vars.Edit()
	*vars = slices.DeleteFunc(*vars, func(entry driver.Entry[driver.VarKey, driver.SnapVar]) bool {
		switch entry.Value.Value.(type) {
		case bool, int, int32, int64, uint32, float32, float64, expr.Asset, expr.Entity, expr.Color:
			return false
		case expr.Array:
			info, ok := snap.Instances[entry.Key[0]]
			return !ok || info.Graph != 0x03F2
		default:
			return true
		}
	})
	for i, entry := range *vars {
		if x, ok := entry.Value.Value.(expr.Array); ok && len(x) > 10 {
			(*vars)[i].Value.Value = x[:10]
		}
	}
}
