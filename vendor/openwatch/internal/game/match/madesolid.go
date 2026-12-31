// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// Made entities as obstacles to the bodies' moves. In the client an entity's model brings its physics shapes into the physics
// world when the entity is made (the scene registry's model collision kind, memory note client-physics-proxies: kind byte +582
// = 8 for a model collision mesh), and the character solve meets every shape whose mask holds the body's category (the pair
// filter the contacts package follows, contacts.CharacterBody: the body's category in the shape's mask). A turret, a teleporter,
// a pillar or a barrier is such a model: its shapes stop a hero by their own masks, as a map object's do (layer.go), so the
// match hands the movers the shapes of the made entities near them next to the objects'. Only the model's static parts count
// (collision.Library.EntityStaticShapes, cl3): the character filter gives a character category 8/0x10/0x18 and the
// include 0x1081 (0x1481 / 0x1499 with "collide with characters"), and the pair filter wants the shape's category in that include,
// which holds only the static builders' categories 1, 0x80, 0x400, 0x1000; a moving part (dynamic body 0x100, 0x800, another
// builder's body) is met by shots (madeBody, EntityShapes) but by no character. The masks then decide whom a static part stops.
// cl5 checked this against the disasm of and the pair test (cl4): a static part's category (1, 0x80 or 0x1000,
// props.staticPart; no static builder gives 0x400) is in the base include 0x1081, so the own-team bit the filter clears (0x1481 /
// 0x1499 path) never matters; the other half (the walker's team bit in the part's mask) is contacts' updatePairs with the mover's
// team category. Group (u16 mover+0x234): a walker meets the map's static parts, so its group is not positive, and a static part
// built like a map part is taken as group 0, which then passes. cl6 read the group's whole path: mover+0x234 is read only to
// copy it and into the mover's own body (which
// sets body+0x94 and has no other caller), and the dump has no literal store to mover+0x234 (word stores /
// and the dword/qword ones covering it belong to other structs). So no owner/pet group exists in the client:
// an owner meets its own pet's static part like anyone in the part's mask.
// HYPOTHESIS (cl1): a made body (entities.Entity.Body: a pet with a mover, B.O.B., a mech) is its character capsule in the
// world, not its model's shapes, as a hero's body is (combat's pet target); it is left out here.

// madeSolid is a made entity's shapes where they were last built, kept while it does not move.
type madeSolid struct {
	at         [3]float64
	yaw        float64
	definition uint64
	time       float64 // the time in its clip its bones were posed at (madePose)
	obstacles  []contacts.Obstacle
	body       collision.ObjectBody // the same shapes for the ground probe's ray (groundRay)
	low, high  [3]float64
}

// madeSolidNumber is the first obstacle number of the made entities' shapes (collision.ObjectObstacles numbers a solid's shapes
// 1<<29 + number*16 + k): above any map object's.
const madeSolidNumber = 1 << 20

// madePose is the pose a made entity's model has its bones in now, for its shapes: the clip of the alias its last begun StateAnim
// holds (graph.Store.ClipOf: the clip file's own frames, graphmap.playedClipsOf) at the time since it began scaled to the time
// the state plays it over, the last frame once it is over. Before a StateAnim begins, the first frame of the definition's clip.
// Nil, with time 0, for a definition that links no clip (its bind pose). CLIENT, Ice Wall's 0x932 (run 20261102-111241, bonepos):
// bone 105 stands 0.53 m above the model at the create, 3.19 at about 0.2 s and 4.40 at the end, and the model's frame stays
// where the server made it (x 23.878 z 2.497 for 23.88, 2.50), so the bones, not the entity, rise.
func (m *Match) madePose(e *entities.Entity) (map[uint32]props.BonePose, float64) {
	clip, at, ok := m.madeClip(e)
	if !ok {
		return nil, 0
	}
	return clip.Poses(at), at
}

// madeClip is the clip madePose poses a made entity's bones from and the time in it, without the poses: a cache that holds the
// shapes of that time needs no new poses. False where madePose gives no pose: a definition that links no clip, or none to what plays.
func (m *Match) madeClip(e *entities.Entity) (*graph.Clip, float64, bool) {
	// The script is asked what plays even for a definition that links no clip: PlayingClock evaluates a StateAnim's m_anim that
	// holds no literal alias, and a variable it reads can make a watched run told (Component.noteRead) or feed a link (noteLinkRead).
	if m.deps.Graphs == nil {
		return nil, 0, false
	}
	alias, elapsed, play, playing := nodes.PlayingClock(m.entityScript(e.ID))
	if !playing {
		clip, ok := m.deps.Graphs.OnlyClipOf(e.Definition)
		return clip, 0, ok
	}
	clip, ok := m.deps.Graphs.ClipOf(e.Definition, alias)
	if !ok {
		return nil, 0, false
	}
	at := float64(elapsed) / 1000
	if play > 0 {
		at *= clip.Seconds / (float64(play) / 1000)
	}
	return clip, math.Min(at, clip.Seconds), true
}

// madePoseBefore is madePose a tick earlier (the parent's velocity on a change of parent, carrierPose's before).
func (m *Match) madePoseBefore(e *entities.Entity) map[uint32]props.BonePose {
	pose, at := m.madePose(e)
	alias, _, play, playing := nodes.PlayingClock(m.entityScript(e.ID))
	if !playing || at <= 0 || m.deps.Graphs == nil {
		return pose
	}
	clip, ok := m.deps.Graphs.ClipOf(e.Definition, alias)
	if !ok {
		return pose
	}
	back := world.TickSeconds
	if play > 0 {
		back *= clip.Seconds / (float64(play) / 1000)
	}
	return clip.Poses(math.Max(0, at-back))
}

// madeCastShapes are all a made entity's shapes, moving parts too, for the casts that meet it (madeBody), its bones in the pose its
// shapes stop bodies in (madePose): a shot meets Ice Wall's pillar up to the height a body stands on it at. Kept while the pose holds.
func (m *Match) madeCastShapes(e *entities.Entity) []props.Shape {
	clip, time, posed := m.madeClip(e)
	if !posed {
		return m.deps.Collision.EntityShapes(e.Definition)
	}
	if c, ok := m.madeCasts[e.ID]; ok && c.time == time && c.definition == e.Definition {
		return c.shapes
	}
	c := madeCast{time: time, definition: e.Definition, shapes: m.deps.Collision.EntityRig(e.Definition).PosedAll(clip.Poses(time))}
	if m.madeCasts == nil {
		m.madeCasts = map[uint32]madeCast{}
	}
	m.madeCasts[e.ID] = c
	return c.shapes
}

// madeCastGeometries are the cached contact geometries matching madeCastShapes(e) at unit scale.
func (m *Match) madeCastGeometries(e *entities.Entity) []contacts.Geometry {
	clip, time, posed := m.madeClip(e)
	if !posed {
		return m.deps.Collision.EntityGeometries(e.Definition)
	}
	if c, ok := m.madeCasts[e.ID]; ok && c.time == time && c.definition == e.Definition {
		if len(c.geoms) == len(c.shapes) && (len(c.shapes) == 0 || c.geoms != nil) {
			return c.geoms
		}
		c.geoms = collision.ObjectGeometries(c.shapes, props.Vec{1, 1, 1})
		m.madeCasts[e.ID] = c
		return c.geoms
	}
	shapes := m.deps.Collision.EntityRig(e.Definition).PosedAll(clip.Poses(time))
	geoms := collision.ObjectGeometries(shapes, props.Vec{1, 1, 1})
	if m.madeCasts == nil {
		m.madeCasts = map[uint32]madeCast{}
	}
	m.madeCasts[e.ID] = madeCast{time: time, definition: e.Definition, shapes: shapes, geoms: geoms}
	return geoms
}

// madeCast is a made entity's shapes for casts in one pose (madeCastShapes).
type madeCast struct {
	time       float64
	definition uint64
	shapes     []props.Shape
	geoms      []contacts.Geometry
}

// madeObstacleOf is a made entity's shapes as obstacles where it stands and faces now, its bones in their pose (madePose); false
// for one that stops nothing.
func (m *Match) madeObstacleOf(e *entities.Entity) (*madeSolid, bool) {
	if e.Gone() || e.Died() || e.Body {
		return nil, false
	}
	if p, ok := m.peekMade[e.ID]; ok {
		return p.solid, p.ok
	}
	s, ok := m.madeObstacleNow(e)
	if m.peekMade != nil && !nodes.PlayingClockEvaluates(m.entityScript(e.ID)) {
		m.peekMade[e.ID] = peekMade{s, ok}
	}
	return s, ok
}

// peekMade is an answer of madeObstacleOf in a fall's look-ahead.
type peekMade struct {
	solid *madeSolid
	ok    bool
}

// fallLeft is the mover's FallFramesLeft with the made entities' obstacles kept from the look-ahead's first step to its last: no
// script runs while it steps, and a made entity stands, faces and plays as it did (raysOnlyAnswer's reasoning). An entity whose
// script would evaluate what plays (madeClip) is asked at every step, as a read there may be noted (Component.noteRead).
//
// It answers as FallFramesIn(within, sure), with fewer steps, when the steps that leaves out could have done nothing outside the
// mover, which puts itself back after each peek: no made entity's script evaluates (raysOnlyAnswer: their answers only read), no
// rope is on (its anchor poses any object, objectFrame), and the shorter look-ahead left every object a step could pose anew posed
// at this clock (posedNow), which the clock keeps while the peeks step. Its steps are the first ones of the whole look-ahead's
// peeks, so when an object is left unposed the whole look-ahead runs after it, as before, and leaves the objects as it did. On the
// same grounds, with every object posed before any step, it answers none without a step where no landing changes the caller's
// answer (matters).
func (m *Match) fallLeft(mv *mover.Mover) func(int, int, int, func() bool) (int, bool) {
	return func(most, within, sure int, matters func() bool) (int, bool) {
		if !mv.Falling() {
			return 0, false // as FallFramesLeft answers, with no peek
		}
		if m.peekRoom == nil {
			m.peekRoom = map[uint32]peekMade{}
		}
		clear(m.peekRoom)
		m.peekMade = m.peekRoom
		defer func() { m.peekMade = nil }()
		if !mv.Roped() && m.raysOnlyAnswer() {
			posed := m.posedNow(mv.Parent())
			if posed && !matters() {
				return 0, false
			}
			// posed before the steps, a refresh of theirs writes what an object holds, so it is posed after them too
			if left, ok := mv.FallFramesIn(within, sure); posed || m.posedNow(mv.Parent()) {
				return left, ok
			}
		}
		return mv.FallFramesLeft(most)
	}
}

// posedNow reports whether every map object a mover's step could pose anew (Match.refresh) is posed at the clock with the lags it
// would set, so that a refresh of it now writes what it holds: each one that moves and stands (every scan poses them all), and the
// carrier the body rides (carrierPose poses it by its entity, standing or not; the others a step rides are ones a scan met). A fixed
// object's pose changes nothing that is read (solid.fixed).
func (m *Match) posedNow(parent uint32) bool {
	for i := range m.solids {
		s := &m.solids[i]
		if s.fixed() || !s.standing() && !(s.carries && parent != 0 && s.object.Entity() == parent) {
			continue
		}
		if !m.posedHere(s) {
			return false
		}
	}
	return true
}

// madeObstacleNow is madeObstacleOf's answer, worked out.
func (m *Match) madeObstacleNow(e *entities.Entity) (*madeSolid, bool) {
	at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	clip, time, posed := m.madeClip(e)
	if s, ok := m.madeSolids[e.ID]; ok && s.at == at && s.yaw == e.Yaw && s.definition == e.Definition && s.time == time {
		return s, len(s.obstacles) > 0
	}
	s := &madeSolid{at: at, yaw: e.Yaw, definition: e.Definition, time: time}
	shapes := m.deps.Collision.EntityStaticShapes(e.Definition)
	var pose map[uint32]props.BonePose
	if posed {
		pose = clip.Poses(time)
		shapes = m.deps.Collision.EntityRig(e.Definition).Posed(pose)
	}
	if len(shapes) > 0 {
		half := e.Yaw / 2
		rotation := props.Quat{0, float32(math.Sin(half)), 0, float32(math.Cos(half))}
		s.obstacles = collision.ObjectObstacles(shapes, props.Vec{float32(at[0]), float32(at[1]), float32(at[2])}, props.Vec{1, 1, 1}, rotation, madeSolidNumber+int(e.ID&0xFFFFF))
		s.body = collision.ObjectBody{Shapes: shapes, Translation: props.Vec{float32(at[0]), float32(at[1]), float32(at[2])}, Scale: props.Vec{1, 1, 1}, Rotation: rotation}
		if m.deps.Objects.Carries(e.Definition) {
			for k := range s.obstacles {
				s.obstacles[k].Shape.Owner, s.obstacles[k].Shape.Node = e.ID, shapes[k].Node
			}
		}
		frames := m.deps.Collision.EntityRig(e.Definition).NodeFrames(pose)
		for k := range s.obstacles {
			s.obstacles[k].Shape.Body = nodeBody(rotation, frames, shapes[k].Node)
		}
	}
	s.low, s.high = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, o := range s.obstacles {
		for k := 0; k < 3; k++ {
			s.low[k] = min(s.low[k], float64(o.Shape.FatLow[k]))
			s.high[k] = max(s.high[k], float64(o.Shape.FatHigh[k]))
		}
	}
	if m.madeSolids == nil {
		m.madeSolids = map[uint32]*madeSolid{}
	}
	m.madeSolids[e.ID] = s
	return s, len(s.obstacles) > 0
}

// characterMoverClass is the component of a made entity that moves as a character. Of the install's 29 definitions with it, B.O.B.
// and the other bodies have no static part (e.Body, static 0); two have one: Cryo-Freeze's block 0x90B (mask 0x558, both team
// bits) and 0x3D10 (mask 0x1FDF).
const characterMoverClass = "STUCharacterMoverComponent"

// ownCharacter reports whether a made entity is a character made by the body self. The server does not meet such a part: HYPOTHESIS
// kept for want of the client's rule, and contradicted as a statement of what the client does. CLIENT, DEFAULT mode (cf1, runs
// 20261102-135611, -141014): in Cryo her mover has filter {8, 0x1081, 0} (mod 22 = 0, 0x5FE, gives +0x4C6 = 0), parent 0, and asks to move
// nothing (v 0), yet camera and block slide up to 47 m/s and bounce off the map. The block's mover has parent Mei, sub 1, category 0x18,
// and mostly filter 0 (mod 23 = 0, 0x623, gives +0x4D0 = 0). Under a rewind her bone 1 stands at the server's place. What pushes her is not read.
func ownCharacter(e *entities.Entity, self uint32) bool {
	return self != 0 && (e.Maker == self || e.Master == self) && slices.Contains(e.Record.Components, characterMoverClass)
}

// madeObstaclesNear are the shapes of the made entities within reach of a place (obstaclesNear's test, per shape), for the body self
// (0: for none in particular).
func (m *Match) madeObstaclesNear(at [3]float64, reach float64, self uint32) []contacts.Obstacle {
	if m.made == nil || m.deps.Collision == nil {
		return nil
	}
	var out []contacts.Obstacle
	within := func(low, high [3]float64) bool {
		for k := 0; k < 3; k++ {
			if low[k]-reach > at[k] || at[k] > high[k]+reach {
				return false
			}
		}
		return true
	}
	for e := range m.made.Each() {
		if ownCharacter(e, self) {
			continue
		}
		s, ok := m.madeObstacleOf(e)
		if !ok || !within(s.low, s.high) {
			continue
		}
		for _, o := range s.obstacles {
			low, high := o.Shape.FatLow, o.Shape.FatHigh
			if within([3]float64{float64(low[0]), float64(low[1]), float64(low[2])}, [3]float64{float64(high[0]), float64(high[1]), float64(high[2])}) {
				out = append(out, o)
			}
		}
	}
	return out
}

// madeGroundRay is the first top of a made entity's static parts along the ground probe's ray. The client's probe meets
// the character's scene, of which a made entity's static parts are part as the solve's (madeObstaclesNear): without it a body the
// hull rose under was only pushed, in the air, until its lower sphere's centre cleared the top (3.93 m on Ice Wall's 4.42 m pillar,
// where the client stands in the bone's frame on the top).
func (m *Match) madeGroundRay(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	best, tri, found := 0.0, collision.TriInfo{}, false
	if !m.hasMade() || m.deps.Collision == nil {
		return best, tri, false
	}
	if fr := m.frozen; fr != nil && fr.madeAsked { // the entities below that stop something, with the shapes madeObstacleOf gives (freezeRays)
		for _, x := range fr.made {
			e, s := x.e, x.s
			if slices.Contains(e.Record.Components, characterMoverClass) || m.waves != nil && m.seekingShore && m.isVehicle(e.ID) {
				continue
			}
			if origin[0] < s.low[0] || origin[0] > s.high[0] || origin[2] < s.low[2] || origin[2] > s.high[2] {
				continue
			}
			d, t, hit := s.body.GroundRay(origin, direction, length, category)
			if !hit || (found && d >= best) {
				continue
			}
			if m.deps.Objects.Carries(e.Definition) {
				t.Owner = e.ID
			}
			t.Object = e.ID
			best, tri, found = d, t, true
		}
		return best, tri, found
	}
	for e := range m.made.Each() {
		if slices.Contains(e.Record.Components, characterMoverClass) {
			continue // a mover's static part: Cryo-Freeze's block (ownCharacter)
		}
		if m.waves != nil && m.seekingShore && m.isVehicle(e.ID) {
			continue
		}
		s, ok := m.madeObstacleOf(e)
		if !ok || origin[0] < s.low[0] || origin[0] > s.high[0] || origin[2] < s.low[2] || origin[2] > s.high[2] {
			continue
		}
		d, t, hit := s.body.GroundRay(origin, direction, length, category)
		if !hit || (found && d >= best) {
			continue
		}
		if m.deps.Objects.Carries(e.Definition) {
			t.Owner = e.ID
		}
		t.Object = e.ID
		best, tri, found = d, t, true
	}
	return best, tri, found
}

// madeWallRay is the first of the made entities' static parts along a ray that stops a mover, for the training bots' walks, which
// are not solved against shapes (bots.Bot.advance holds them off walls by rays). Client: the same parts a character's solve meets
// (madeObstaclesNear).
func (m *Match) madeWallRay(origin, direction [3]float64, reach float64) (float64, bool) {
	best, found := 0.0, false
	if !m.hasMade() {
		return best, false
	}
	if fr := m.frozen; fr != nil { // the entities below that stop something, with the shapes madeObstacleOf gives (freezeRays)
		if !fr.madeAsked {
			for e := range m.made.Each() {
				if s, ok := m.madeObstacleOf(e); ok {
					fr.made = append(fr.made, frozenMade{e, s})
				}
			}
			fr.madeAsked = true
		}
		for _, x := range fr.made {
			s := x.s
			off := false
			for k := 0; k < 3; k++ {
				end := origin[k] + direction[k]*reach
				off = off || max(origin[k], end) < s.low[k] || min(origin[k], end) > s.high[k]
			}
			if off {
				continue
			}
			if d, _, hit := s.body.Ray(origin, direction, reach, collision.Mover); hit && (!found || d < best) {
				best, found = d, true
			}
		}
		return best, found
	}
	for e := range m.made.Each() {
		s, ok := m.madeObstacleOf(e)
		if !ok {
			continue
		}
		off := false
		for k := 0; k < 3; k++ {
			end := origin[k] + direction[k]*reach
			off = off || max(origin[k], end) < s.low[k] || min(origin[k], end) > s.high[k]
		}
		if off {
			continue
		}
		if d, _, hit := s.body.Ray(origin, direction, reach, collision.Mover); hit && (!found || d < best) {
			best, found = d, true
		}
	}
	return best, found
}

// madeNearBox says whether a made entity's parts that madeWallRay meets stand in the box.
func (m *Match) madeNearBox(low, high [3]float64) bool {
	if !m.hasMade() {
		return false
	}
	if fr := m.frozen; fr != nil && fr.madeAsked { // the entities below that stop something, with the shapes madeObstacleOf gives (freezeRays)
		for _, x := range fr.made {
			s := x.s
			off := false
			for k := 0; k < 3; k++ {
				off = off || high[k] < s.low[k] || low[k] > s.high[k]
			}
			if !off {
				return true
			}
		}
		return false
	}
	for e := range m.made.Each() {
		s, ok := m.madeObstacleOf(e)
		if !ok {
			continue
		}
		off := false
		for k := 0; k < 3; k++ {
			off = off || high[k] < s.low[k] || low[k] > s.high[k]
		}
		if !off {
			return true
		}
	}
	return false
}

// frozenRays is what freezeRays keeps: the solids that stand, in their order, and the made entities whose shapes stop something,
// in the set's order, with those shapes (madeObstacleOf). Each list is made at the search's first ray that asks them all, as that
// ray asks them unfrozen (objectLayer.Ray, madeWallRay); until then the rays ask as they do unfrozen.
type frozenRays struct {
	solids      []int
	made        []frozenMade
	solidsAsked bool
	madeAsked   bool
	level       map[float64][]int // along's lists, by the height of the level rays they are for
	recent      [2]levelList      // the last two along gave: a passage's rays take turns at two heights (floor.passage)
	next        int
}

type levelList struct {
	y  float64
	at []int // nil: none yet
}

// along is the frozen solids a ray asks (objectLayer.Ray): for a level ray, mayHit's flat axis y, only those whose box with mayHit's
// margin holds its height, in their order; mayHit's first test fails the others whatever else it reads. Kept by height.
func (fr *frozenRays) along(m *Match, origin, direction [3]float64) []int {
	y := origin[1]
	if math.Abs(direction[1]) >= 1e-12 || y != y {
		return fr.solids
	}
	for k := range fr.recent {
		if r := fr.recent[k]; r.at != nil && r.y == y {
			return r.at
		}
	}
	at, ok := fr.level[y]
	if !ok {
		at = []int{}
		for _, i := range fr.solids {
			if s := &m.solids[i]; !(y < s.low[1]-hitMargin || y > s.high[1]+hitMargin) {
				at = append(at, i)
			}
		}
		if fr.level == nil {
			fr.level = map[float64][]int{}
		}
		fr.level[y] = at
	}
	fr.recent[fr.next], fr.next = levelList{y, at}, 1-fr.next
	return at
}

type frozenMade struct {
	e *entities.Entity
	s *madeSolid
}

// freezeRays keeps, for a way search whose rays do nothing but answer (raysOnlyAnswer), what its rays would ask the solids and the
// made entities again after its first ray that asks them all, and thaw lets it go. While the search runs no script runs and nothing
// moves: a solid stands or not as it did (solid.standing reads its graphs' states), a refresh at the match's clock after the first
// keeps the pose that one built (solid.refresh's stamp), and a made entity stands, faces and plays as it did, so that madeObstacleOf
// answers every later ray from its cache (madeSolids) with the same shapes, and its script reads (madeClip) only read. The rays
// (objectLayer, madeWallRay, madeNearBox, madeGroundRay) then go through the same solids and entities in the same order with the
// same shapes, without asking, and no ask is made that the search would not make.
// MEASURED (2026-11-28, replays of Practice Range matches D3DD and 615E): a training bot's leg there looked at 1006 voxels and cast
// 25573 wall rays, and the asks were half its time; its tick took 25-30 ms on the bench, 45-56 ms live.
func (m *Match) freezeRays() (thaw func()) {
	if m.frozen != nil {
		return func() {}
	}
	m.frozen = &frozenRays{}
	return func() { m.frozen = nil }
}

// madeCarrierPose is carrierPose for a made entity the client makes a parent (mapobjs.Table.Carries, the carry marker and
// the movement component, as Ice Wall's 0x932 "MVSTC"): the entity's frame, or with a node that node's frame in the pose its shapes
// stand in now (madePose), so the place kept in it rises with the hull. CLIENT (run 20261102-120744-wall_under): Mei's +0x360 names
// the piece, her local place (-0.003, 0.0156, -0.022) stays constant through the rise, and it fits bone 105's frame turned by the
// piece: the bone stands at (22.436, y, 0.024) (bonepos), she at (22.458, y', 0.024), and hull 6 on that bone tops at 0.016.
func (m *Match) madeCarrierPose(entity, node uint32, before bool) (at [3]float64, rotation props.Quat, ok bool) {
	if m.made == nil || m.deps.Collision == nil {
		return at, rotation, false
	}
	e := m.made.Get(entity)
	if e == nil || e.Gone() || e.Died() || !m.deps.Objects.Carries(e.Definition) {
		return at, rotation, false
	}
	at = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	half := e.Yaw / 2
	rotation = props.Quat{0, float32(math.Sin(half)), 0, float32(math.Cos(half))}
	if node == 0 {
		return at, rotation, true
	}
	var pose map[uint32]props.BonePose
	if before {
		pose = m.madePoseBefore(e)
	} else {
		pose, _ = m.madePose(e)
	}
	frame, has := m.deps.Collision.EntityRig(e.Definition).NodeFrames(pose)[node]
	return nodeFramePoseOf(at, rotation, frame, has)
}

// nodeFramePoseOf is nodeFramePose for an unscaled made entity.
func nodeFramePoseOf(at [3]float64, rotation props.Quat, frame props.Frame, has bool) ([3]float64, props.Quat, bool) {
	return nodeFramePose(at, rotation, [3]float64{1, 1, 1}, frame, has)
}

// madeCarries reports whether a made entity the client makes a parent stands (carrierFunc).
func (m *Match) madeCarries() bool {
	if !m.hasMade() {
		return false
	}
	for e := range m.made.Each() {
		if !e.Gone() && m.deps.Objects.Carries(e.Definition) {
			return true
		}
	}
	return false
}

// hasMade reports whether the match has made entities standing (objectsFunc hands the movers the obstacles then).
func (m *Match) hasMade() bool {
	return m.made != nil && m.deps.Collision != nil && m.made.Len() > 0
}

// raysOnlyAnswer is floor.answersOnly for the match's own world: its rays evaluate nothing while no made entity's script would
// evaluate what plays (madeClip, the one place a ray asks a script). The made entities' shapes they cache (madeObstacleOf) are
// the same at every ray of a search, whose first wall ray (madeWallRay) has asked every made entity.
func (m *Match) raysOnlyAnswer() bool {
	if !m.hasMade() {
		return true
	}
	for e := range m.made.Each() {
		if nodes.PlayingClockEvaluates(m.entityScript(e.ID)) {
			return false
		}
	}
	return true
}
