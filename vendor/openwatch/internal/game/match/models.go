// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"math"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// The bodies' models: a body's model is its 003's model component's (graph.Body.Model), read through package models
// (Deps.Models, made in LoadDeps from the graph data). After commit 3f81ba07 (internal/game/match/models.go).

// wireModels gives a statescript the models' nodes under the sets' clips (driver.BodyWorld.Animations): where a hard point of its
// body is under the clip an alias plays (the hook's hand).
func (m *Match) wireModels(script *driver.BodyScript) {
	if script == nil || m.deps.Models == nil {
		return
	}
	script.World.Animations = m.deps.Models
	script.World.HardPoint = func(entity uint32, node uint64) (expr.Vec3, bool) {
		at, ok := searchWorld{m}.HardPoint(entity, node)
		return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, ok
	}
	script.World.HardPointForward = func(entity uint32, node uint64) (expr.Vec3, bool) {
		f, ok := searchWorld{m}.HardPointForward(entity, node)
		return expr.Vec3{X: f[0], Y: f[1], Z: f[2]}, ok
	}
}

// entityScript is the statescript component of an entity of the match: a player's body's, a training bot's, a made entity's;
// nil for one it runs none for.
func (m *Match) entityScript(entity uint32) *runtime.Component {
	// A made entity's id is answered by the made set alone: no player's body or training bot has one of its range (entities.First
	// and Span: a player's are 0xA0000000 | (slot+1)<<8 | 1..255 with slot at most botSlotLast, 127, newPlayer and NewBody; a
	// training bot's count up from bots.Entity, 0xC0001000). The ground rays and solves ask it of each made entity (madeClip), some
	// 46 of them at about 70 scans a tick in a 12-player fight, and the walk of the players and bots was 0.37 s of a 60 s fight
	// bench's two runs.
	if entity-entities.First < entities.Span {
		if s := m.madeEntity(entity); s != nil {
			return s.Comp
		}
		return nil
	}
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity && p.bodyScript != nil {
			return p.bodyScript.Comp
		}
	}
	for _, b := range m.bots {
		if b.Entity != entity {
			continue // before the map lookup: asked per made entity per wall ray, every bot's lookup was a quarter of a training bot's way search
		}
		if g := m.guns[b]; g != nil && g.script != nil {
			return g.script.Comp
		}
	}
	if s := m.madeEntity(entity); s != nil {
		return s.Comp
	}
	return nil
}

// entityPose is what poses an entity's model now: alias and clip are the StateAnim that poses it, the last begun one on whose alias
// plays a clip that is a pose (nodes.PlayingAnims, Models.ClipAt, in the first of the entity's sets that answers it), at seconds
// into it; with none, alias 0 and the base clip (the set's own item 0 under the category the stacks hold, hk9/hk10, HYPOTHESIS:
// Models.BaseClip, nodes.StackCategory) at 0, its stance. A delta clip a StateAnim plays is no pose and does not reach the hit shapes
// (props.Clip.Delta: graph 0x2C5 n51's idle fidget, alias 0x43C, has the hips at the floor on its own). MEASURED on a standing Roadhog
// with the client's own shapes: through 5 windows of the server's fidget, 2.45 s each, they stayed within 1.1 cm of stance and idle
// while a pose StateAnim (alias 4) did show on both sides. No other delta alias has been measured. A StateAnim whose alias no set
// answers plays nothing. delta is the base tree's own layer over a standing body (Node.Layers), looping
// from its last input: MEASURED, 0x120B over the stance leaves 4 to 9 mm, against up to 11.6 cm without it, at most 2 frames of phase off.
type entityPose struct {
	alias, clip, delta    uint64
	set                   uint64 // the set the clip was resolved in, whose baked rig poses it
	seconds, deltaSeconds float64
	deltaWeight           float32
	moreDeltas            [models.MaxMoreDeltas]models.DeltaLayer // the delta layers the base tree plays with delta
	aims                  []animset.LayerAim                      // the aim grids the base tree plays over the clip (models.Library.BaseLayerAims)
	under                 models.UnderLayer                       // the clip a partition of the base tree lays over it: a crouched body's hips and legs
	// base says the clip is the base tree's, under category and in (its stride, stepStrides).
	base     bool
	category uint64
	in       animset.Inputs
	// strided says seconds is the body's stride phase (stepStrides): the skeleton the client draws, not its hit shapes (BodyVolumes).
	strided bool
}

// layers are the pose's layers, which a player's body's hit volumes and hard points are posed in (BodyVolumes, nodeFrame).
func (pose entityPose) layers() models.Layers {
	layers := models.LayersAt(pose.clip, pose.seconds, pose.delta, pose.deltaSeconds).Weighted(pose.deltaWeight).WithAims(pose.set, pose.aims)
	layers.Under, layers.More = pose.under, pose.moreDeltas
	return layers
}

// nodeFrame is a node's frame in the entity's model as the entity is posed now, and the pose's clip: a player's body's in its hit
// volumes' layers (models.Library.LayeredNodeFrame: the client's hard points hang on the bones its hit shapes follow), any other
// entity's on its model's skeleton under its clip at the clip's time (a base clip's time is 0, its first frame). The client poses
// a hard point in the skeleton's current pose. The first frame alone put a respawned training bot's centre hard point
// 6.66 m over its feet for as long as its respawn clip 0xA000000000039D7 (2.67 s, a drop from above) played: the sight test saw
// that point, the slam's ground walk (0xB27 n95) started there and found no ground, and the slam missed the bot it landed on.
// The set's baked rig is left out: rig 0x5A8 holds that clip as one sample, its first frame.
func (m *Match) nodeFrame(entity uint32, node uint64) (props.Frame, uint64, bool) {
	pose := m.entityPose(entity)
	model := m.entityModel(entity)
	if m.isBody(entity) {
		f, ok := m.deps.Models.LayeredNodeFrame(model, node, pose.layers())
		return f, pose.clip, ok
	}
	f, ok := m.deps.Models.LayeredNodeFrame(model, node, models.LayersAt(pose.clip, pose.seconds, 0, 0))
	return f, pose.clip, ok
}

// isBody reports a player's body, whose hit volumes BodyVolumes poses.
func (m *Match) isBody(entity uint32) bool {
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity {
			return true
		}
	}
	return false
}

func (m *Match) entityPose(entity uint32) (pose entityPose) {
	if m.deps.Models == nil {
		return pose
	}
	script := m.entityScript(entity)
	playing, sets := nodes.PlayingAnims(script)
	// The model's set supplies locomotion. Override slots resolve the
	// StateAnim aliases above it, but their first tree may be unrelated
	// to locomotion (Archives Reinhardt's 721 supplies only alias 4CE).
	var base uint64
	if script != nil {
		base = script.AnimSets[0]
	}
	if base == 0 {
		if definition, known := m.tagDefinition(entity); known {
			base = m.deps.Models.ModelBlendSet(definition)
		}
	}
	var in animset.Inputs
	if facts, known := (searchWorld{m}).Facts(entity); known {
		in = animset.AimInputs(int(facts.Pitch))
		if motion, moves := m.motionOf(entity); moves {
			motion.Yaw = facts.Yaw
			if base != 0 {
				motion.Category = m.poseCategory(entity, m.movementCategory(entity, base))
			}
			in = animset.MoveInputs(in, motion)
		}
	}
	if len(playing) > 0 {
		for _, p := range playing {
			for _, set := range sets {
				clip, plays := m.deps.Models.ClipAt(set, p.Alias, p.Category, in)
				if !plays {
					continue
				}
				if m.deps.Models.IsPose(clip) {
					pose.alias, pose.clip, pose.seconds, pose.set = p.Alias, clip, p.Seconds, set
					return pose
				}
				break
			}
		}
	}
	if base != 0 {
		category := nodes.StackCategory(script)
		if clip, plays := m.deps.Models.BaseClipAt(base, category, in); plays {
			pose.clip, pose.set = clip, base
			pose.base, pose.category, pose.in = true, category, in
			phase := 0.0
			if p, _ := m.walker(entity); p != nil && p.strideBody == entity {
				phase = p.stride
				if node, _, _, at, stridden := m.deps.Models.BaseStride(base, category, in, p.stride); stridden && node == clip {
					pose.seconds, pose.strided = at, true // the clip's time is the body's stride phase (stepStrides), not its first frame
				}
			}
			pose.under = m.deps.Models.BaseUnder(base, category, in, phase)
			pose.aims = m.deps.Models.BaseLayerAims(base, category, in)
			if m.movementCategory(entity, base) == animset.CategoryStanding {
				stood, known := m.standingFor(entity)
				if known || m.heroMover(entity) != nil {
					pose.delta, pose.deltaSeconds, pose.deltaWeight, pose.moreDeltas = m.deps.Models.BaseLayerDelta(base, category, in, stood)
				}
				if !known && pose.delta != 0 {
					// no input since it was made: its client's idle phase is its own (standingFor), so the loop's middle pose stands for it
					if middle, ok := m.deps.Models.MiddleDeltaSeconds(pose.layers()); ok {
						pose.deltaSeconds = middle
					} else {
						pose.delta, pose.moreDeltas = 0, [models.MaxMoreDeltas]models.DeltaLayer{}
					}
				}
			} else if m.heroMover(entity) != nil {
				// A moving body takes the layer its tree plays there too (Sigma's 0x7099 at 0.6 over his move clip 0x70DB; Orisa and
				// Moira name one). MEASURED on the client's shapes of a strafing Sigma (run 20261208-150721): 15 of 17 capsules within
				// 7 mm with the layer, all 11 to 19 cm low without it; the layer's time moved none of them, so it plays from 0.
				pose.delta, pose.deltaSeconds, pose.deltaWeight, pose.moreDeltas = m.deps.Models.BaseLayerDelta(base, category, in, 0)
			}
		}
	}
	return pose
}

// bodyPlayer is the player whose body the entity is; nil for none.
func (m *Match) bodyPlayer(entity uint32) *Player {
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity {
			return p
		}
	}
	return nil
}

// strideOf is the body the player's stride is kept for, with its mover and definition: the pet the controls drive when it walks on a
// biped updater as a hero's body does (Echo's copy), else the player's own.
func (p *Player) strideOf() (uint32, *mover.Mover, uint64) {
	if d := p.driven(); d != nil && p.m.deps.Models != nil && p.m.deps.Models.HasBipedUpdater(d.definition) {
		return d.pet.ID, d.mover, d.definition
	}
	return p.body, p.mover, p.ownBodyGUID()
}

// walker is the player whose own body, or driven pet with a stride (strideOf), the entity is, and its mover; nil for none.
func (m *Match) walker(entity uint32) (*Player, *mover.Mover) {
	for _, p := range m.players {
		if p.gone || !p.hasBody {
			continue
		}
		if p.body == entity {
			return p, p.mover
		}
		if id, mv, _ := p.strideOf(); id == entity {
			return p, mv
		}
	}
	return nil, nil
}

// stepStrides moves each body's stride phase on by the tick (animset.StrideStep) on the clip its base tree plays: by its ground
// speed over the clip's stride while it is in its moving category, else easing to 0. A body whose clip reads no stride keeps its
// phase easing as one that stands. The client's tracker keeps the last clip's stride while its clip has no speed tag; here such a
// clip eases the phase (NOT MEASURED).
func (m *Match) stepStrides() {
	if m.deps.Models == nil {
		return
	}
	for _, p := range m.players {
		if p.gone || !p.hasBody {
			continue
		}
		body, mv, _ := p.strideOf()
		if p.strideBody != body {
			p.stride, p.strideBody = 0, body
		}
		p.recordStride() // this tick's records and hit volumes keep the phase from before the step
		switch {
		case mv.Airborne():
			p.airTick = m.tick
		default:
			p.groundTick = m.tick
		}
		if mv.Throttles() == [2]int{} {
			p.stillTick = m.tick
		}
		if c := m.groundCategory(p); c != 0 {
			p.bipedCategory = c
		}
		pose := m.entityPose(body)
		var stride, tag float64
		ok := false
		if pose.base {
			_, stride, tag, _, ok = m.deps.Models.BaseStride(pose.set, pose.category, pose.in, p.stride)
		}
		moving := ok && m.movementCategory(body, pose.set) == animset.CategoryMoving
		tick, has := mv.InputTick()
		floored := animset.StrideFloored(m.deps.Models.StopTime(pose.set), float64(m.tick-tick)*world.TickSeconds, has)
		v := mv.Velocity
		p.stride = animset.StrideStep(p.stride, world.TickSeconds, math.Hypot(v[0], v[2]), stride, tag, moving, floored)
	}
}

// recordStride is the body's stride phase this tick's records and hit volumes carry: what it was before this tick's stepStrides moved
// it, whichever asks first.
func (p *Player) recordStride() float64 {
	if p.strideTick != p.m.tick {
		p.strideTick, p.strideShown = p.m.tick, p.stride
	}
	return p.strideShown
}

// groundCategory is the low word of the category the client's biped updater keeps at +0x30 for a body on the ground: 0x15 while it
// moves (movementCategory), 0x06 while it stands; 0 off the ground, where the updater keeps the last.
func (m *Match) groundCategory(p *Player) uint16 {
	body, _, definition := p.strideOf()
	switch m.movementCategory(body, m.deps.Models.ModelBlendSet(definition)) {
	case animset.CategoryMoving:
		return 0x15
	case animset.CategoryStanding:
		return 0x06
	}
	return 0
}

// bipedPose is the biped block the records of the body the player's stride is kept for (strideOf) carry (world.BipedPose), for a body
// whose set has the biped updater; none for any other. Written from the body's updater, which the server keeps only in
// part: the stride phase (recordStride), the category word (groundCategory), the stop time and the sub-state's ticks; the rest as the
// updater's reset.
func (m *Match) bipedPose(p *Player) world.BipedPose {
	_, mv, definition := p.strideOf()
	if m.deps.Models == nil || !m.deps.Models.HasBipedUpdater(definition) {
		return world.BipedPose{}
	}
	b := world.BipedPose{Present: true, Phase: float32(p.recordStride()), Input: mv.Throttles() != [2]int{}, Ground: !mv.Airborne()}
	b.Category = m.groundCategory(p)
	if b.Category == 0 {
		b.Category = cmp.Or(p.bipedCategory, 0x06)
	}
	last, has := mv.InputTick()
	if !has {
		last = 0
	}
	stop := m.deps.Models.StopTime(m.deps.Models.ModelBlendSet(definition))
	b.Stopping = stop > 0.00011920929 && has && float64(m.tick-last)*world.TickSeconds < stop
	b.Ticks[0] = uint32(last) // +4, +8: the one that is not now
	if b.Input {
		b.Ticks[0] = uint32(p.stillTick)
	}
	b.Ticks[1] = uint32(p.groundTick) // +12, +16
	if b.Ground {
		b.Ticks[1] = uint32(p.airTick)
	}
	return b
}

// movementCategory is the category the client's updater holds for a body on the ground: moving while its last
// input is under 0.1 s old, and for the set's stop time after it. 0 for a body with no input history or off the ground, left to the
// reading before (what the graphs hold). NOT MODELLED: a body pushing against a wall counts as not moving after 0.75 s.
func (m *Match) movementCategory(entity uint32, set uint64) uint64 {
	_, mv := m.walker(entity)
	if mv == nil || mv.Airborne() {
		return 0
	}
	tick, has := mv.InputTick()
	if mv.Throttles() != [2]int{} {
		return animset.CategoryMoving
	}
	if has {
		since := float64(m.tick-tick) * world.TickSeconds
		if since < 0.1 || since < m.deps.Models.StopTime(set) {
			return animset.CategoryMoving
		}
	}
	return animset.CategoryStanding
}

// poseCategory is the category (movementCategory's) as a body's animation state holds it as parameter 0x18 (animset.StanceParam).
// On the ground, while the movement word has the crouch bit (mover.Crouched), a body that counts as moving has
// guidname.AnimCategoryCrouchMoving for 0x05, and one that does not has AnimCategoryCrouchStill for 0x09. In the air it is
// the category the updater last kept on the ground (+0x20, groundCategory: 0x06, or 0x15 for a body that moved), and for a body that
// fell (mover.Fell) 0x22E, or 0x22F for one that moved; a crouch changes nothing there. MEASURED: the client's shapes of a jumping Sigma
// (run 20261223-230009) are his 0x06 clip 0x700E within 1 mm, 40 cm off his standing one at the legs. Only the pose reads it: the
// records' category word (groundCategory) keeps movementCategory's.
func (m *Match) poseCategory(entity uint32, category uint64) uint64 {
	mv := m.heroMover(entity)
	if mv == nil {
		return category
	}
	if mv.Airborne() {
		ground := uint64(0x06)
		if p, _ := m.walker(entity); p != nil && p.strideBody == entity && p.bipedCategory != 0 {
			ground = uint64(p.bipedCategory)
		}
		if !mv.Fell() {
			return ground
		}
		if ground == 0x15 {
			return 0x22F
		}
		return 0x22E
	}
	if !mv.Crouched() {
		return category
	}
	switch category {
	case animset.CategoryMoving:
		return guidname.AnimCategoryCrouchMoving & 0xFFFFFFFF
	case animset.CategoryStanding:
		return guidname.AnimCategoryCrouchStill & 0xFFFFFFFF
	}
	return category
}

// standingFor is the seconds a player's body has stood, from its last input; false for a body with no input since it was made, whose
// idle runs on a clock of the client's own: MEASURED on the client's shapes, the same standing body's phase differed by 22 frames of
// 52 between two runs while no input came, and followed the last input after a stop. Its idle still plays (entityPose takes the
// loop's middle pose): LIVE, Sombra's hack read a standing Roadhog bot's hard point 0x01 (#432) at 1.290 to 1.384 m over his feet in
// seven reads of three runs (20261114-131529 hack2, -182525 hp_sombra, -184552 hp_phase), the idle 0x120B's own swing here 1.289 to
// 1.384, against 1.373 without it; neither the time since it was made nor the match clock fit the reads' phases (4 to 6 cm off).
func (m *Match) standingFor(entity uint32) (float64, bool) {
	if p, mv := m.walker(entity); mv != nil {
		if tick, has := mv.InputTick(); has && (tick >= p.bodyTick || entity != p.body) {
			return float64(m.tick-tick) * world.TickSeconds, true
		}
	}
	return 0, false
}

// entityClip is the clip an entity's model is posed in (entityPose): 0, the bind pose, with none (no set answers: a model whose
// definition names no set, or a set whose base tree plays nothing under the category). The client reads a hard point in
// the skeleton instance's current pose; here a player's body's hard points and hit volumes are in its layers at the
// time (nodeFrame, BodyVolumes), any other entity's hard points at the clip's time (nodeFrame).
func (m *Match) entityClip(entity uint32) uint64 {
	return m.entityPose(entity).clip
}

// motionOf is the movement state of a player's body or a training bot, for the animation parameters it drives (no yaw).
func (m *Match) motionOf(entity uint32) (animset.Motion, bool) {
	if _, mv := m.walker(entity); mv != nil {
		return animset.Motion{Velocity: mv.Velocity, Throttles: mv.Throttles(), InputThrottles: mv.InputThrottles()}, true
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return animset.Motion{Velocity: b.Velocity, Throttles: b.Throttles(), InputThrottles: b.Throttles()}, true
		}
	}
	return animset.Motion{}, false
}

// nodePoint is a point of a node's frame (a bone or a hard point of the entity's model, posed as entityClip) in the world:
// offset turned by the node's rotation onto its place in the model, then by the entity's turn onto where it stands (modelToWorld). False as
// HardPoint.
func (w searchWorld) nodePoint(entity uint32, node uint64, offset expr.Vec3) ([3]float64, bool) {
	m := w.m
	if m.deps.Models == nil {
		return [3]float64{}, false
	}
	facts, ok := w.Facts(entity)
	if !ok {
		return [3]float64{}, false
	}
	clip := m.entityClip(facts.Entity)
	f, ok := m.deps.Models.NodeFrame(m.entityModel(facts.Entity), node, clip) // as aimedNodePoint, which holds an Attach's body on a bone
	if !ok {
		return [3]float64{}, false
	}
	at := f.Point(props.Vec{float32(offset.X), float32(offset.Y), float32(offset.Z)})
	p := w.modelToWorld(facts, [3]float64{float64(at[0]), float64(at[1]), float64(at[2])}, true)
	bone := f.Point(props.Vec{})
	b := w.modelToWorld(facts, [3]float64{float64(bone[0]), float64(bone[1]), float64(bone[2])}, true)
	eventlog.BonePoint(facts.Entity, node, clip, [3]float64{float64(bone[0]), float64(bone[1]), float64(bone[2])}, b)
	return p, true
}

// aimedNodePoint is nodePoint with the node posed for the entity's aim pitch by its sets' aim sheets (models.Library
// NodeFrameAimed: Reinhardt's bone 0x8C, which holds his barrier, follows his aim up and down as the client draws it), and the
// node's rotation in the model. False as nodePoint.
func (w searchWorld) aimedNodePoint(entity uint32, node uint64, offset expr.Vec3) ([3]float64, [4]float32, bool) {
	m := w.m
	if m.deps.Models == nil {
		return [3]float64{}, [4]float32{}, false
	}
	facts, ok := w.Facts(entity)
	if !ok {
		return [3]float64{}, [4]float32{}, false
	}
	posed := m.entityPose(facts.Entity)
	alias, clip := posed.alias, posed.clip
	pitch := -math.Remainder(facts.Pitch, 65536) * 2 * math.Pi / 65536 // s16, down positive -> radians, up positive
	var f props.Frame
	aimed := false
	for _, set := range m.entitySets(facts.Entity) {
		sheets := m.deps.AimSheets.Sheets(set, alias, clip)
		if len(sheets) == 0 {
			continue
		}
		if f, aimed = m.deps.Models.NodeFrameAimed(m.entityModel(facts.Entity), node, clip, sheets, pitch); aimed {
			break
		}
	}
	if !aimed {
		if f, aimed = m.deps.Models.NodeFrame(m.entityModel(facts.Entity), node, clip); !aimed {
			return [3]float64{}, [4]float32{}, false
		}
	}
	at := f.Point(props.Vec{float32(offset.X), float32(offset.Y), float32(offset.Z)})
	return w.modelToWorld(facts, [3]float64{float64(at[0]), float64(at[1]), float64(at[2])}, true), [4]float32(f.Q), true
}

// entitySets are the blend-tree sets an entity's model plays from: the ones its playing StateAnim names, else its base sets
// (entityClip's order).
func (m *Match) entitySets(entity uint32) []uint64 {
	script := m.entityScript(entity)
	if _, _, sets, ok := nodes.PlayingAnim(script); ok && len(sets) > 0 {
		return sets
	}
	return nodes.BaseSets(script)
}

// HardPointForward is the way a hard point of the entity's model points in the world: its +z axis in the skeleton's current
// pose (entityClip), turned by the entity's yaw (STUConfigVarGetEntityHardPointZAxis, row 2 of the hard point's world matrix from
// , whose poses it). False as HardPoint.
func (w searchWorld) HardPointForward(entity uint32, node uint64) ([3]float64, bool) {
	m := w.m
	if m.deps.Models == nil {
		return [3]float64{}, false
	}
	facts, ok := w.Facts(entity)
	if !ok {
		return [3]float64{}, false
	}
	nf, _, ok := m.nodeFrame(facts.Entity, node)
	if !ok {
		return [3]float64{}, false
	}
	f := nf.Point(props.Vec{0, 0, 1}) // its +z axis (props.Skeleton.Hardpoint)
	return w.modelToWorld(facts, [3]float64{float64(f[0] - nf.T[0]), float64(f[1] - nf.T[1]), float64(f[2] - nf.T[2])}, false), true
}

// entityModel is the model of an entity of the match. A made entity
// whose definition has no model entry can still have a character body record
// with one, just as a player or training bot can.
func (m *Match) entityModel(entity uint32) uint64 {
	if m.deps.Graphs == nil {
		return 0
	}
	for _, p := range m.players {
		if !p.gone && p.hasBody && p.body == entity {
			return m.deps.Graphs.Bodies()[p.ownBodyGUID()].Model
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return m.deps.Graphs.Bodies()[b.Body].Model
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil {
			if model, ok := m.deps.Graphs.ModelOf(e.Definition); ok && model.GUID != 0 {
				return model.GUID
			}
			return m.deps.Graphs.Bodies()[e.Definition].Model
		}
	}
	return 0
}

var _ query.HardPoints = searchWorld{}

// HardPoint is where a hard point of the entity's model is (its skeleton's current pose, nodeFrame, where the entity stands,
// turned by its yaw); false for an entity the match has no facts or model of, or a node its model lacks. The client poses the
// skeleton instance's; the clip is entityClip's HYPOTHESIS. After
// commit f10286ad (match/statuses.go).
func (w searchWorld) HardPoint(entity uint32, node uint64) ([3]float64, bool) {
	m := w.m
	if m.deps.Models == nil {
		return [3]float64{}, false
	}
	if at, ok := w.objectHardPoint(entity, node); ok {
		return at, true
	}
	facts, ok := w.Facts(entity)
	if !ok {
		return [3]float64{}, false
	}
	f, _, ok := m.nodeFrame(facts.Entity, node)
	if !ok {
		return [3]float64{}, false
	}
	return w.modelToWorld(facts, [3]float64{float64(f.T[0]), float64(f.T[1]), float64(f.T[2])}, true), true
}

// modelToWorld turns a point (at: moved to where the entity stands) or a direction of an entity's model into the world: by its
// rotation when it stands on a surface that is not level (surfaceTurn), else by its yaw (the facts' s16 turn units).
func (w searchWorld) modelToWorld(facts query.Facts, v [3]float64, at bool) [3]float64 {
	var feet [3]float64
	if at {
		feet = facts.Position
	}
	if q, turned := w.surfaceTurn(facts.Entity); turned {
		return placeLocal(feet, q, [3]float64{}, v)
	}
	yaw := facts.Yaw * 2 * math.Pi / 65536
	p := nodes.ModelToWorld(expr.Vec3{X: feet[0], Y: feet[1], Z: feet[2]}, math.Sin(yaw), math.Cos(yaw), expr.Vec3{X: v[0], Y: v[1], Z: v[2]})
	return [3]float64{p.X, p.Y, p.Z}
}

// surfaceTurn is the rotation of a made entity that stands on a surface that is not level (entities.Entity.HasUp: a Sentry
// Turret stuck to a wall or a ceiling, its up axis along the surface's normal), as its records give it to the clients, which
// pose its skeleton under the whole transform; false for any other entity, which turns about +Y by its yaw alone.
// With the yaw alone a wall turret's barrel 0x06 (0.18 m ahead of its root, 0.22 m up) stood 0.18 m inside the wall, and its
// beam 0x1590 n9 (TrackRay from 0x06) met the wall and never its target (live 1103).
func (w searchWorld) surfaceTurn(entity uint32) ([4]float64, bool) {
	if w.m.made == nil {
		return [4]float64{}, false
	}
	e := w.m.made.Get(entity)
	if e == nil || !e.HasUp {
		return [4]float64{}, false
	}
	q := e.Rotation()
	return [4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])}, true
}

// objectHardPoint is where a hard point of a map object's model is: its definition's model (graph.Store.ModelOf) in the bind
// pose, turned by the object's placement rotation (a quaternion) and scaled, at the object's place now (Runner.Pose). The client
// poses the object's skeleton instance as for any entity; the bind pose for an object (no StateAnim the server
// plays on it) and the scale in the entity's world rows are HYPOTHESIS. 0C2C asks it of the objects it carries (nl6).
func (w searchWorld) objectHardPoint(entity uint32, node uint64) ([3]float64, bool) {
	m := w.m
	if m.objects == nil || m.deps.Graphs == nil {
		return [3]float64{}, false
	}
	r := m.objects.Runner(entity)
	if r == nil || r.Gone {
		return [3]float64{}, false
	}
	model, _ := m.deps.Graphs.ModelOf(r.Definition)
	if model.GUID == 0 {
		return [3]float64{}, false
	}
	at, _, ok := m.deps.Models.Node(model.GUID, node, 0)
	if !ok {
		return [3]float64{}, false
	}
	pos, _, _ := r.Pose()
	return placeLocal(pos, r.Rotation, r.Scale, [3]float64{float64(at[0]), float64(at[1]), float64(at[2])}), true
}

// placeLocal is a model-local point in the world: scaled per axis (a zero scale counts as 1), turned by the quaternion
// (x, y, z, w; all zero counts as none) and moved to pos.
func placeLocal(pos [3]float64, q [4]float64, scale [3]float64, v [3]float64) [3]float64 {
	for k := range v {
		if scale[k] != 0 {
			v[k] *= scale[k]
		}
	}
	x, y, z, s := q[0], q[1], q[2], q[3]
	if x == 0 && y == 0 && z == 0 && s == 0 {
		s = 1
	}
	// v' = v + 2s(u x v) + 2u x (u x v), u = (x, y, z)
	cx := y*v[2] - z*v[1]
	cy := z*v[0] - x*v[2]
	cz := x*v[1] - y*v[0]
	ccx := y*cz - z*cy
	ccy := z*cx - x*cz
	ccz := x*cy - y*cx
	return [3]float64{pos[0] + v[0] + 2*(s*cx+ccx), pos[1] + v[1] + 2*(s*cy+ccy), pos[2] + v[2] + 2*(s*cz+ccz)}
}

// botPose is the clip a training bot stands in: its presentation graph's armed flag (expr.Names.BotPoses: the graph 0xBA8's
// #1BE7, true by the graph's public schema, which its script's instance holds from its create, and false on the unarmed
// Friendly Bot's body) picks the armed or the unarmed pose (bots.pose_armed 0x3A08, bots.pose_unarmed 0x3990: HYPOTHESIS, the
// clips the bots' set 0x5A8 plays under the weapon category 0x7F and otherwise, training-bots.md 22.1). A bot with no
// script (none yet, or a failed one) stands in its model's set's base clip (entityPose), not the bind pose 0.87 m off it. After
// commit 3f81ba07.
// A bot whose script runs no such graph stands in the base clip of its body's set, as any body with no pose StateAnim does
// (entityPose): the Tutorial's training bots (bodies 0x14D2 and 0x14A9 list 0x33, 0xBE2, 0xA5B or 0xB4E and 0x2206, no 0xBA8)
// play the set 0x5A8's base clip 0x3920 (MEASURED on the server's set reading: head volume 1.98 m over the feet, as under 0x3A08
// and 0x3990). In the bind pose the model's root sits 0.5 m lower (head 1.48 m, torso 0.87 against 1.37), so the server's
// volumes stood half a metre under the bots the client drew (user playtest 2026-11-03, cd4161a4: "the hitboxes don't match
// where I shoot"). HYPOTHESIS for the client's clip (the base tree's own pick is not yet verified in client runs): a bot shot at the head
// as drawn that the server counts as a body hit would refute it.
func (m *Match) botPose(b *bots.Bot) uint64 {
	g := m.guns[b]
	if g == nil || g.script == nil || m.deps.Names == nil {
		return m.entityClip(b.Entity)
	}
	poses := m.deps.Names.BotPoses()
	for _, inst := range g.script.Comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != poses.Graph {
			continue
		}
		var armed expr.Value
		if v := inst.FindVar(expr.InstanceScope, poses.Armed, false); v != nil {
			armed = v.Value()
		}
		if expr.Truthy(armed) {
			return poses.ArmedClip
		}
		return poses.UnarmedClip
	}
	return m.entityClip(b.Entity)
}

// BotVolumes implements combat.VolumeArena: the hit volumes of the bot's body's model under its pose, the heads the volumes of
// the regions the body's crit table names (combat.CritTableOf).
func (a arena) BotVolumes(b *bots.Bot) []combat.Volume {
	m := a.m
	if m.deps.Models == nil || m.deps.Graphs == nil || m.deps.Names == nil {
		return nil
	}
	key := [2]uint64{b.Body, m.botPose(b)} // the body, not its model alone: two bodies of one model may name different crit regions
	volumes, kept := m.botVolumes[key]     // one slice for a body in a pose, however many ticks of however many bots keep it (combat's history)
	if !kept {
		volumes = combat.VolumesOf(m.deps.Models.HitVolumes(m.deps.Graphs.Bodies()[b.Body].Model, key[1]), combat.CritTableOf(m.deps.Graphs, b.Body))
		if m.botVolumes == nil {
			m.botVolumes = map[[2]uint64][]combat.Volume{}
		}
		m.botVolumes[key] = volumes
	}
	return volumes
}

// posedKeep is how many of a model's posed volumes a match keeps: an aim's blend weights are part of the key, so a fight makes new keys
// for as long as it lasts (models.layeredKeep).
const posedKeep = 1024

// posedKey is a body's model under layers (BodyVolumes): the body too, whose crit table marks the heads.
type posedKey struct {
	body, model uint64
	layers      models.Layers
}

// BodyVolumes implements combat.VolumeArena: the hit volumes of a player's body or a body pet (D.Va's mech: 20 volumes, the crit
// the one capsule on its front, region 0x0DA000000000000D) under what its graphs pose it in at this tick (entityPose: a clip at its
// time, a delta clip over it), the bind pose with none; combat's history keeps each tick's, so a shot meets the pose of its rewound
// time. A tick's casts ask often and the pose is a scan of the body's states, so the answer is kept for the tick.
// freshVolumes makes BodyVolumes pose a body's volumes at each ask, not at the first of its tick: for tests that compare two ways of playing a match
// whose only difference is when in a tick something first asked.
var freshVolumes bool

func (a arena) BodyVolumes(entity uint32, body uint64) []combat.Volume {
	m := a.m
	if m.deps.Models == nil || m.deps.Graphs == nil || m.deps.Names == nil {
		return nil
	}
	if m.bodyVolumes == nil {
		m.bodyVolumes, m.bodyVolumesTick = map[uint32][]combat.Volume{}, m.tick
	} else if m.bodyVolumesTick != m.tick || freshVolumes {
		clear(m.bodyVolumes) // only looked up: the tick's map emptied, not made again
		m.bodyVolumesTick = m.tick
	}
	volumes, kept := m.bodyVolumes[entity]
	if !kept {
		definition, known := m.deps.Graphs.Bodies()[body]
		if !known {
			return nil
		}
		pose := m.entityPose(entity)
		if pose.strided {
			// the client's rewind poses a walking body's clip at the stride phase its record carries (bipedPose), at its first frame
			// with none: LIVE, its hit test posed the legs at phase 0 while the records had no block (stride_hit_volumes_test.go)
			pose.seconds = 0
			if p, _ := m.walker(entity); p != nil && p.strideBody == entity && m.deps.Models.HasBipedUpdater(body) {
				phase := float64(world.StridePhase(p.recordStride()))
				_, _, _, pose.seconds, _ = m.deps.Models.BaseStride(pose.set, pose.category, pose.in, phase)
				pose.under = m.deps.Models.BaseUnder(pose.set, pose.category, pose.in, phase)
			}
		}
		layers := pose.layers()
		key := posedKey{body, definition.Model, layers}
		// One slice for a model under its layers, however many ticks of however many bodies keep it (combat's history).
		if volumes, kept = m.posedVolumes[key]; !kept {
			volumes = combat.VolumesOf(m.deps.Models.LayeredHitVolumes(definition.Model, layers), combat.CritTableOf(m.deps.Graphs, body))
			if m.posedVolumes == nil {
				m.posedVolumes = map[posedKey][]combat.Volume{}
			}
			if len(m.posedVolumes) >= posedKeep {
				clear(m.posedVolumes) // what combat's history holds stays with it
			}
			m.posedVolumes[key] = volumes
		}
		if m.waves != nil && m.volumesOnTheFloor(volumes, body) {
			volumes = nil // the body's capsule (combat.Target.Volumes)
		}
		if mv := m.heroMover(entity); mv != nil && mv.Crouched() && (!pose.base || pose.under.Unmasked()) {
			// a whole StateAnim over the crouch: how the client lays the two together is not read; or data without the crouch's bone mask,
			// where the base clip alone is the standing one
			if data, sized := m.deps.Movers.Find(body, nil); sized {
				volumes = a.sunkVolumes(body, data.Eye-data.EyeCrouched)
			}
		}
		m.bodyVolumes[entity] = volumes
	}
	return volumes
}

// volumesOnTheFloor reports hit volumes that all lie under half the body's height. DATA (the bench, every unit of the mission scanned from 8 m):
// under the Enforcer's walking clip 0x5190 every volume sat within 0.3 m of its feet, so shots through its chest passed: the user's "bullets
// sometimes don't register". INFERRED: the clip is a layer the client adds to another, which this reading does not pose.
// shortcut: its capsule stands in; pose that clip as the client does when its layer is read.
func (m *Match) volumesOnTheFloor(volumes []combat.Volume, body uint64) bool {
	data, known := m.deps.Movers.Find(body, nil)
	if !known || len(volumes) == 0 {
		return false
	}
	top := math.Inf(-1)
	for _, v := range volumes {
		top = max(top, v.A[1]+v.Radius, v.B[1]+v.Radius)
		for _, p := range v.Vertices {
			top = max(top, p[1])
		}
	}
	return top < data.StandHeight/2
}

// CrouchedVolumes implements combat.VolumeArena: the volumes of a crouched hero's body as it is posed (BodyVolumes: its base tree lays the
// crouch over it, animset.Partition). MEASURED on the client's shapes of a crouched Reaper and Widowmaker (run 20261223-230009): within
// 1 cm, where sunkVolumes was up to 85 cm off and the head 12 to 20 cm low. sunkVolumes for any other body.
func (a arena) CrouchedVolumes(entity uint32, body uint64, drop float64) []combat.Volume {
	if a.m.heroMover(entity) != nil {
		if volumes := a.BodyVolumes(entity, body); len(volumes) > 0 {
			return volumes
		}
	}
	return a.sunkVolumes(body, drop)
}

// sunkVolumes are the volumes of a crouched body of the definition with no pose of its own (models.Library.CrouchedHitVolumes), whose base
// stance is its standing tree's (the crouch poses the whole body, whatever StateAnim its upper body plays: HYPOTHESIS).
func (a arena) sunkVolumes(body uint64, drop float64) []combat.Volume {
	m := a.m
	if m.deps.Models == nil || m.deps.Graphs == nil || m.deps.Names == nil {
		return nil
	}
	if volumes, kept := m.crouchedVolumes[body]; kept {
		return volumes
	}
	definition, known := m.deps.Graphs.Bodies()[body]
	if !known {
		return nil
	}
	standing, _ := m.deps.Models.BaseClip(m.deps.Models.ModelBlendSet(body), 0)
	volumes := combat.VolumesOf(m.deps.Models.CrouchedHitVolumes(body, definition.Model, standing, drop, m.deps.Names.CriticalRegion()),
		combat.CritTableOf(m.deps.Graphs, body))
	if m.crouchedVolumes == nil {
		m.crouchedVolumes = map[uint64][]combat.Volume{}
	}
	m.crouchedVolumes[body] = volumes
	return volumes
}

// botNode is where a node (a hard point) of a training bot's model is in the model's frame under its pose; false when the
// model or the node is not known.
func (m *Match) botNode(b *bots.Bot, node uint64) (props.Vec, bool) {
	if m.deps.Models == nil || m.deps.Graphs == nil {
		return props.Vec{}, false
	}
	at, _, ok := m.deps.Models.Node(m.deps.Graphs.Bodies()[b.Body].Model, node, m.botPose(b))
	return at, ok
}

// bodyMiddle is how far above its feet a body's middle is: half the height of its capsule as it stands now.
func (m *Match) bodyMiddle(entity uint32) float64 {
	f, _ := searchWorld{m}.Facts(entity)
	return f.Height / 2
}

// madeSize is a made entity's place and size as a target when its definition has no character mover: the TrackTargets
// candidate record (CODE, tu8 + s100) takes, for an entity with a model (component 4), the model's bounding sphere
// : the centre times
// the scale, rotated and moved by the entity's transform; radius = r times the largest scale component, height 2r,
// the base at the centre less r in y. An entity without a model is 0.5 by 1.0 at its place. Before (
// commit 3f81ba07, then s93) it was the top and reach of the model's shapes that stop a character or a shot, and a point for a
// model with none: Junkrat's trap 0x103A (no blocking shapes) was a point at its feet that Brigitte's flail search (0x1248
// #375) never held while the client's did (s98, playtest 6). The server makes every entity at scale 1.
func (m *Match) madeSize(e *entities.Entity) (at [3]float64, height, radius float64) {
	at = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	if m.deps.Collision == nil || e.Definition == 0 {
		return at, 1.0, 0.5
	}
	sphere := m.deps.Collision.EntityRig(e.Definition).Sphere
	if sphere == nil {
		return at, 1.0, 0.5
	}
	s, c := math.Sin(e.Yaw), math.Cos(e.Yaw) // the rotation about +Y (yawQuat)
	x, y, z := float64(sphere.Centre[0]), float64(sphere.Centre[1]), float64(sphere.Centre[2])
	r := float64(sphere.Radius)
	at = [3]float64{at[0] + x*c + z*s, at[1] + y - r, at[2] - x*s + z*c}
	return at, 2 * r, r
}
