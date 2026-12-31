// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"math"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
)

// posedShapes builds the shapes of a definition's model, and the frames of the nodes they hang on, with its bones put where poses say
// (collision.Library.ObjectShapesPosed, ObjectFramesPosed).
type posedShapes interface {
	ObjectShapesPosed(definition uint64, poses map[uint32]props.BonePose) []props.Shape
	ObjectFramesPosed(definition uint64, poses map[uint32]props.BonePose) map[uint32]props.Frame
}

// slide moves the hulls of an object that has clips for its animation aliases (graph.Store.ClipOf): the panels of a door, a
// gate's rubble. CODE, the client: the frame's entity update (0x1B0E280 -> 0x1AE7790) advances the model's animation by the scene's dt,
// poses its skeleton (+0x6F0) and hands it to the model's physics (0x1AC6B90 -> 0x1ABAC80), which gives each kinematic hull body
// (motion +0x1AC == 1, 0x1ABB17B) the velocity that takes it to its bone's pose in that dt (0xDEB240, 0xDEAEE0); the scene's next phase
// steps the world (0x1B5C070, then 0x1B5E820 -> 0xE15B60), so the hulls stand in the pose of the frame's animation. The clip of an
// Anim state plays over its m_playOverDuration: the rate is 1/duration of the clip (0xCC58AF). So the server poses the hulls by the
// clip of the last begun Anim state, at the time since it began scaled to the time it plays over (nodes.PlayingClock), as madePose does.
// INFERRED, the collision animation state (STUStatescriptStateScriptedPathdataInvalidate) does not pose them: what its alias stack feeds, 0xC01EF0 via 0xBD69E0, sets
// no body and poses the alias once at its end, for what looks like the navigation's obstacles. Graph 0xD32 begins it when the door's
// clip is a second from its end (n13, n19: the wait is the door's delay + its duration - #7039, which n14 sets to 1). A definition
// whose graphs play it with no Anim state of a linked alias (0x120E, 0x1BE5) keeps following its pushes: HYPOTHESIS, the client's path
// for those is not read. MEASURED: Moira's jump at the Practice Range's door (session user1102f, frame 2599): with the hulls on
// the collision animation's clock the server's code gives the live server's row to the printed digits, with the door open the client's.
type slide struct {
	definition uint64
	clips      *graph.Store
	library    posedShapes

	// rest are the shapes in the model's own pose, which the object is made with; restLow and restHigh are the box round them.
	rest              []props.Shape
	restLow, restHigh [3]float64

	// What the shapes were built for last: the alias, and the time in its clip.
	alias   uint64
	elapsed float64
	built   bool
	poses   map[uint32]props.BonePose // the clip's pose, in the map of the one before: nothing keeps it

	// played is whether an Anim state has posed the hulls: the collision animation's clock no longer counts
	played bool
}

// rootBone is the bone a clip's root track moves (bone 1: archives.RootTrack, models.rootBone).
const rootBone = 1

// stillness is how near, in metres, the box has to be to the rest box for the object to count as standing shut.
const stillness = 1e-3

// repose builds the shapes again when the collision animation has another pose than it had a tick ago. number is the
// solid's place in the match, which numbers its obstacles; lag is how many seconds the client's copy of the object is behind the
// server's (Match.viewLag). An object whose graphs have played no collision animation keeps the shapes it was made with.
//
// The clip time is the client's: the door's graph is the server's, and the client plays its Anim state from when the state comes
// to it, on its own clock (MEASURED, stock run 20261107-135851: Lijiang's spawn-door leaf follows its opening from the server's
// control tick within 10 ms); its entity update (0x1B0E280 -> 0x1AE7790) poses the hull bodies by that animation and the mover of
// its own hero (0xC3B1D0) meets them in that pose. A command's step meets the leaf where it stood when the client ran the command,
// about the server's time of its arrival (Match.leafLag), not the end of the server's frame.
//
// A clip holds its last pose while its Anim state is on, and the hulls stand in the model's own pose again once none is. CODE: the
// state's end (0xCBDD70 -> 0xCC6BB0 -> 0xCC1480) takes the clip off the object's anim component. DATA: the rubble of Eichenwalde's
// gate (0x19D3, graph 0xE41) is raised by n2 and has no clip that lowers it: a round's reset (message 0x664) ends the state. Held
// up, it stopped the payload's riders in the second round (#754). The maps' doors keep their state on (m_keepActiveOnAnimEnd).
func (s *solid) repose(number int, lag float64) {
	if s.slide == nil || s.runner == nil || s.runner.Gone {
		return
	}
	alias, elapsedMS, playMS, loop, playing := nodes.PlayingLayer(s.runner.Comp)
	if playing {
		if clip, linked := s.slide.clips.ClipOf(s.slide.definition, alias); linked {
			start, fraction := nodes.PlayingStart(s.runner.Comp)
			at := clipTime(elapsedMS, playMS, clip.Seconds, lag) + startTime(start, fraction, playMS, clip.Seconds)
			if loop && clip.Seconds > 0 {
				at = loopTime(at, clip.Seconds)
			}
			s.slide.played = true
			s.poseAt(alias, at, number)
			return
		}
	}
	if s.slide.played {
		if !playing && s.slide.built {
			s.shapes, s.geoms, s.posed, s.slide.built = s.slide.rest, nil, nil, false
			s.buildAt(s.at, s.rotation, number)
		}
		return
	}
	if alias, elapsed, played := s.runner.CollisionClip(); played {
		s.poseAt(alias, elapsed-max(lag, 0), number)
	}
}

// clipTime is the time in a clip of seconds that an Anim state begun elapsedMS ago on the server, playing it over playMS (0: the
// clip's own length), has reached on a client lag seconds behind (solid.repose); before 0 while the client has not begun it.
func clipTime(elapsedMS, playMS int, seconds, lag float64) float64 {
	at := float64(elapsedMS)/1000 - max(lag, 0)
	if playMS > 0 {
		at *= seconds / (float64(playMS) / 1000)
	}
	return at
}

// startTime is the time in a clip of seconds where an Anim state that plays it over playMS (0: the clip's own length) begins it:
// its m_startTime, in seconds of that play, or with fraction (m_startTimeIsUnitTime) a fraction of it (nodes.PlayingStart). Horizon's
// airlock door closes with 0 and the byte set (0xF24 n3), so from the close clip's first key.
func startTime(start float64, fraction bool, playMS int, seconds float64) float64 {
	switch {
	case fraction:
		return start * seconds
	case playMS > 0:
		return start * seconds / (float64(playMS) / 1000)
	}
	return start
}

// loopTime is the time in a looping clip (an Anim state with m_looping: a payload cart's wait) of a time that has gone round it.
func loopTime(at, seconds float64) float64 {
	if at <= 0 {
		return at // not begun on the client yet: poseAt holds the first frame
	}
	return math.Mod(at, seconds)
}

// poseAt gives the object the shapes that the alias's clip has at a time. A clip that has ended keeps its last pose, and
// costs nothing more.
func (s *solid) poseAt(alias uint64, elapsed float64, number int) {
	clip, ok := s.slide.clips.ClipOf(s.slide.definition, alias)
	if !ok {
		return
	}
	elapsed = min(max(elapsed, 0), clip.Seconds)
	if s.slide.built && s.slide.alias == alias && s.slide.elapsed == elapsed {
		return
	}
	s.slide.poses = clip.PosesInto(s.slide.poses, elapsed)
	poses := s.slide.poses
	if _, has := poses[rootBone]; has && s.runner != nil && nodes.PlayingMovesEntity(s.runner.Comp, alias) {
		// The clip moves the entity (the escape dropship: stepDropship puts it on the root track), so the root bone keeps its bind
		// pose: the hulls hang on it (props.structured.nodes) and would take the track twice, 136 m off at the landing's start.
		// INFERRED: live, with the ship's records at its placement, the landing clip reached the client and the ship stood still
		// (docs/RETRIBUTION.md, round 46), so its skeleton's root does not take the track. HYPOTHESIS, not changed: Storm Rising's
		// truck (0x2D91) plays a clip with a 19 m root track (alias 0x5E9, 0x1A52 n172) as a plain Anim state.
		poses = maps.Clone(poses)
		delete(poses, rootBone)
		if alias == uint64(guidname.AnimDropshipLiftOff) {
			poses[archives.DropshipGate] = props.BonePose{Rotation: archives.DropshipGateAt(elapsed), HasRotation: true, Stored: true}
		}
	}
	shapes := s.slide.library.ObjectShapesPosed(s.slide.definition, poses)
	if len(shapes) == 0 {
		return // the model cannot be read again: the old shapes stay
	}
	s.slide.alias, s.slide.elapsed, s.slide.built = alias, elapsed, true
	s.shapes, s.geoms = shapes, nil
	// The hulls' bodies and a hero standing on them take the node frames where the clip has them now (solid.nodeFrames): an open
	// leaf of the spawn doors 0x1D0E (its hull on node 137) lies turned 101 degrees about x from its bind frame at the end of its
	// 0.33 s opening clip 0x0C80...11 (MEASURED, the install; the closing clips ...12 and ...15 turn it back). A rider stays in the
	// bind frame (CLIENT, s39: layer.go tagObstacles).
	s.posed = s.slide.library.ObjectFramesPosed(s.slide.definition, poses)
	s.buildAt(s.at, s.rotation, number)
}

// closedSlack is how far from the rest box the last pose of a clip that has played out may leave the hulls and the object still stand
// shut (metres): a closing clip's last key is not the model's own pose to the bit. MEASURED, the install: Horizon's airlock door
// (definition 1BB6) ends its close clip 0x0C80...15 (graph 0xF24 n3) with its hulls' box 1.29 mm off the rest box in z (open, the
// open clip 0x0C80...11 leaves it 6.4 m off).
const closedSlack = 0.01

// shut reports whether the object's hulls are where it stands shut: the box round them is the one of the model's own pose, or the
// hulls hold the last pose of a clip that has played out and that pose is within closedSlack of it (a door's close clip). A door that
// has slid its panels apart is not; one that has come back is. A clip still playing counts only to stillness, so a door that begins
// to open leaves the shut place on the tick its hulls first move.
func (s *solid) shut() bool {
	if s.slide == nil {
		return true
	}
	within := func(d float64) bool {
		for k := range 3 {
			if math.Abs(s.low[k]-s.slide.restLow[k]) > d || math.Abs(s.high[k]-s.slide.restHigh[k]) > d {
				return false
			}
		}
		return true
	}
	if within(stillness) {
		return true
	}
	if !s.slide.built {
		return false
	}
	clip, linked := s.slide.clips.ClipOf(s.slide.definition, s.slide.alias)
	return linked && s.slide.elapsed >= clip.Seconds && within(closedSlack)
}

// idleLoop is the idle animation the client loops on the hull bones of an object that carries riders (graph.Store.IdleClipOf), on its
// own clock, and the rider keeps its place in the frame of the node it stands on as the loop has it (carrierPose). DATA: Volskaya's
// pit platforms (definition 0x516) bob 12 cm and tilt 2.3 degrees on node 1 over 2 s. MEASURED, dm3 move dump 2026-11-26 (run
// 20261126-141047, OW174_MOVEDUMP 6185:6245, platform 8000048A node 1): the client's node frame follows the loop at frame * 0.016 s
// less 0.08 s, the command's view delay (Match.clock), to 3.5 mm RMS; held at the mean pose (graph.Store.IdlePose) the server's deck
// stood still and the rider's spring row (+0x34, +0x3C) came back for 31 frames each time the deck tilted.
type idleLoop struct {
	clip    *graph.Clip
	library posedShapes
	rate    float64 // the placeable's m_playbackRate
	start   float64 // the clip time at clock 0, seconds: the placeable's m_startFrame at the file's frame rate
	at      float64 // the clip time the frames were last posed at
	posed   bool
	poses   map[uint32]props.BonePose // the clip's poses at the last idleAt, kept for the next one to write over
}

// idleLoopOf is the idle loop of a map object, with its placeable's playback (STUMirroredIdleAnimComponentInstanceData); nil for an
// object whose definition has none. MEASURED, the d116 graph data: 416 of the maps' 428 such instances play at rate 1, the others
// at 0.05 to 0.2, and 50 start on a frame other than 0.
// shortcut: only carriers loop (addSolid); an object that carries no one keeps its mean pose, since posing every one at each command's
// clock costs a rebuild each; loop those too when a row shows a body standing on one.
func (m *Match) idleLoopOf(o mapobjs.Object) *idleLoop {
	clip, ok := m.deps.Graphs.IdleClipOf(o.Definition)
	if !ok || clip.Seconds <= 0 {
		return nil
	}
	if !m.idleNearMean(o.Definition, clip) {
		return nil
	}
	l := &idleLoop{clip: clip, library: m.deps.Collision, rate: 1}
	index := o.Placeable - m.firstEntity()
	for _, p := range m.deps.Graphs.Placeables(m.maps.MapGUID) {
		if p.Index != index {
			continue
		}
		if inst := p.Instance("STUMirroredIdleAnimComponentInstanceData"); inst != nil {
			if rate, ok := inst["m_playbackRate"]; ok {
				l.rate = data.Float(rate)
			}
			if clip.FPS > 0 {
				l.start = data.Float(inst["m_startFrame"]) / clip.FPS // INFERRED: the start frame counts the file's frames
			}
		}
		break
	}
	return l
}

// idleNearMean reports whether the loop keeps the node frames near the mean pose's (collision.Library.ObjectFrames), which the client's
// bodies were measured at (MAP-OBJECTS.md, "What the client builds for a model"): every frame of up to 64 samples within twice the
// loop's own sway of it, and 2 cm. A loop read with the wrong kind (bind offsets taken as the bones' own values, props.pose) stands
// apart. MEASURED, the install (2026-12-06, over every map's carriers): 24 of 64 pass (0x516: 6 cm from the mean, sway 12 cm); the
// 40 that fail are bakes of 30 samples (most cars and trucks: 0.3 to 2.1 m from it) and one of 801 (3.4 cm, a sway of 0), and keep
// the mean pose.
func (m *Match) idleNearMean(definition uint64, clip *graph.Clip) bool {
	if ok, seen := m.idleNear[definition]; seen {
		return ok
	}
	mean, n := m.deps.Collision.ObjectFrames(definition), clip.Samples()
	at := func(k int) map[uint32]props.Frame {
		return m.deps.Collision.ObjectFramesPosed(definition, clip.Poses(float64(k)*clip.Seconds/float64(max(n-1, 1))))
	}
	gap := func(a, b props.Frame) float64 {
		return math.Sqrt(float64((a.T[0]-b.T[0])*(a.T[0]-b.T[0]) + (a.T[1]-b.T[1])*(a.T[1]-b.T[1]) + (a.T[2]-b.T[2])*(a.T[2]-b.T[2])))
	}
	// A node at its bind pose has no frame (props.Rig.NodeFrames), so first lacks it where the loop starts there, and its zero frame
	// stands in: Junkertown's ring (definition 0x1B63) starts its turn at the bind pose and was held still for it.
	first, far, sway, posed := at(0), 0.0, 0.0, false
	for j := 0; j < min(n, 64); j++ {
		frames := at(j * max(n-1, 1) / max(min(n, 64)-1, 1))
		posed = posed || len(frames) > 0
		for node, f := range frames {
			if g, ok := mean[node]; ok {
				far = math.Max(far, gap(f, g))
			}
			sway = math.Max(sway, gap(f, first[node]))
		}
	}
	ok := posed && far <= 2*sway+0.02
	if m.idleNear == nil {
		m.idleNear = map[uint64]bool{}
	}
	m.idleNear[definition] = ok
	return ok
}

// idleAt puts the frames of the nodes the hulls hang on where the idle loop has them at the clock now; true when they moved. Only the
// frames move: the hulls on those nodes take them (obstaclesAt, bodyOf) and so does a rider (nodeFrames). A shape on no node, or one
// local does not hold, stays where the mean pose has it.
func (s *solid) idleAt(now float64) bool {
	l := s.idle
	if l == nil {
		return false
	}
	t := math.Mod(now*l.rate+l.start, l.clip.Seconds)
	if t < 0 {
		t += l.clip.Seconds
	}
	if l.posed && t == l.at {
		return false
	}
	l.poses = l.clip.PosesInto(l.poses, t)
	frames := l.library.ObjectFramesPosed(s.object.Definition, l.poses)
	if len(frames) == 0 {
		return false
	}
	l.at, l.posed, s.posed, s.idleStale = t, true, frames, true
	return true
}

// buildIdle builds the obstacles with the frames idleAt put, where the solid stands, unless refresh built them since.
func (s *solid) buildIdle(number int) {
	if s.idleStale {
		s.buildAt(s.at, s.rotation, number)
	}
}
