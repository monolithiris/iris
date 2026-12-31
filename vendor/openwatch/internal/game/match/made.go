// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/graph"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// madeCrew is the entities the heroes' graphs make (package entities): their set, made when a script first needs it.
type madeCrew struct {
	made         *entities.Set
	madeWireAim  map[*entities.Entity]world.AimPoints // movement aim shared by viewers of the completed tick
	madeAimSight map[uint32]aimSight
	// madeShown is what every viewer's record of a made entity shares in a round (madeShownOf), and madeShownRound the round the
	// gone entities were last let go in.
	madeShown      map[*entities.Entity]*madeShown
	madeShownRound int
	// rigidBodies are the bodies of the made entities with a rigid body, by entity (physprops.go).
	rigidBodies map[uint32]*rigidBody
	// madeSolids are the made entities' shapes as the movers' obstacles (madesolid.go), by entity.
	madeSolids map[uint32]*madeSolid
	// lateShown are the records for the others of the body pets a player with a client let go of, by entity (keepLate).
	lateShown map[uint32]*lateRecords
	madeCasts map[uint32]madeCast // made entities' shapes for casts in their pose (madeCastShapes)
	// peekMade is madeObstacleOf's answers while a fall's look-ahead steps (fallLeft), nil outside one
	peekMade map[uint32]peekMade
	peekRoom map[uint32]peekMade // peekMade's map, kept for its room
	// frozen is what a way search whose rays only answer keeps of the solids and made entities while it runs (freezeRays), nil
	// outside one.
	frozen *frozenRays
	// madeDrives are the body pets' drives their graphs hold (petdrive.go), by entity.
	madeDrives  map[uint32]*petDrive
	madeAIWalks map[uint32]*botDrive
	madeGoals   map[uint32]*madeGoal
	// capsules are capsuleOverride's answers by definition (the graph data's, fixed when it was read): the searches ask it of
	// every body they measure, every tick.
	capsules map[uint64]capsule
}

// lateRecords are a let-go pet's kept records: by let go of it and sees it as it is now, and ahead is how many frames past the tick the
// newest is (the commands that drove it ran ahead, or it stepped twice in the tick it was let go), so many more than shownDelay the others trail it;
// negative when the commands ran behind it.
type lateRecords struct {
	ring  []shownRecord
	by    *Player
	ahead int
}

// capsule is a definition's capsule override (capsuleOverride); ok false for none.
type capsule struct {
	base           [3]float64
	height, radius float64
	ok             bool
}

// capsuleOverrideClass is the component that gives an entity the capsule a search takes it as.
const capsuleOverrideClass = "STUTargetCapsuleOverrideComponent"

// capsuleOverride is the capsule a definition's STUTargetCapsuleOverrideComponent gives a search: the base's offset from the
// entity's place (m_basePositionPS, not turned), the height and the radius; false for a definition without one. CODE, PC
// , the TrackTargets candidate record: the override is asked first, and with it the record's radius is
// m_radius (+0x20 -> record +0x10), its height m_height (+0x24 -> +0x14) and its base the place plus m_basePositionPS (+0x10,
// addps), and the record is done; the character mover and the model's sphere come after. Five
// definitions of the data hold it: 0x090B, 0x0932, 0x187E (the Detonator: base 0.85 up, 2.1 x 0.9), 0x200B, 0x3D10.
func (m *Match) capsuleOverride(definition uint64) (base [3]float64, height, radius float64, ok bool) {
	c, kept := m.capsules[definition]
	if !kept {
		c.base, c.height, c.radius, c.ok = m.readCapsuleOverride(definition)
		if m.capsules == nil {
			m.capsules = map[uint64]capsule{}
		}
		m.capsules[definition] = c
	}
	return c.base, c.height, c.radius, c.ok
}

// readCapsuleOverride is capsuleOverride read from the graph data.
func (m *Match) readCapsuleOverride(definition uint64) (base [3]float64, height, radius float64, ok bool) {
	if m.deps.Graphs == nil {
		return base, 0, 0, false
	}
	def, known := m.deps.Graphs.Definition(definition)
	if !known {
		return base, 0, 0, false
	}
	fields, has := def.Body.ComponentFields[capsuleOverrideClass]
	if !has {
		return base, 0, 0, false
	}
	o := data.Obj(fields)
	at := data.Obj(o["m_basePositionPS"])
	base = [3]float64{data.Float(at["X"]), data.Float(at["Y"]), data.Float(at["Z"])}
	return base, data.Float(o["m_height"]), data.Float(o["m_radius"]), true
}

// withCapsuleOverride is a search's facts of an entity of the definition with its capsule override in place of its mover's
// or model's capsule, where the definition holds one (capsuleOverride: the record asks the override before the mover, for
// every entity it builds): the shape's base at the place plus m_basePositionPS, its height and radius. A player's body and
// a training bot's of a hero whose body holds one (Wrecking Ball's 0x200B), a driven pet and a made entity are searched so
// (searchWorld.entityFacts, drivenFacts): the one place the override is applied.
func (m *Match) withCapsuleOverride(definition uint64, f query.Facts) query.Facts {
	if base, height, radius, ok := m.capsuleOverride(definition); ok {
		f.Shape, f.Height, f.Radius = base, height, radius
	}
	return f
}

// madeSet is the match's made entities.
func (m *Match) madeSet() *entities.Set {
	if m.made == nil {
		cfg := entities.Config{
			Graphs: m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Registry: m.deps.nodes(), Encoder: m.deps.Encoder, Mode: m.maps.ModeGUID,
			Host: madeHost{m}, Rand: m.random, Log: m.deps.Log.Infof, NoAsked: m.deps.Settings.NoAskedClasses,
			Rules: m.rulesTable, Swaps: &m.graphSwaps, Kind: m.deps.MadeKind,
			Controllers: m.controlOf, BodyHero: m.madeBodyHero, Lasts: m.workshopMakes, ObjectWord: m.madeObjectWord,
		}
		if m.waves != nil {
			cfg.Difficulty = m.waves.mission.Identifier()
		}
		if m.maps.ModeGUID == guidname.ModeLucioball {
			cfg.Broadcast = func(message uint64, params *runtime.Params, sender uint32) {
				objectHost{m}.Broadcast(nil, message, params, sender)
				m.broadcastToBodies(message, params, sender)
			}
		}
		m.statusesOf(&cfg)
		m.made = entities.New(cfg, m.tick)
	}
	return m.made
}

// wireMade gives a statescript the made entities: its creating nodes make them and its graphs see them (deliver sends them
// game messages).
func (m *Match) wireMade(script *driver.BodyScript) {
	if script == nil || m.deps.Settings.NoMadeEntities {
		return
	}
	script.World.Made = m.madeSet()
}

// eliminatedMade reports whether the killer of a made entity is told its death as an elimination (combat.PetEliminated).
// DATA, from the listeners of the message: Mine Sweeper's (0x00FE n151: the kind 0x8000; n150: tag 0x41 or 0x2CC) asks it of
// Symmetra's Sentry Turret (004:2658, tag 0x41); Snowball Deathmatch's Breached (0x0CD4 n72 -> n149) asks it of a victim with
// tag 0x2CB, an Ice Wall pillar (004:0932, tags 0x2BD 0x2CB 0x2F1), whose caster (the pillar's #8117, n151) it then tracks;
// and the kill sound 0x01C7 (n130 -> n141) and 0x01CA n235 test the victim for 0x47F, 0x3A (a barrier) and 0x2CB before they
// play, so the engine tells the breaker of those as well. HYPOTHESIS that a made entity of none of these kinds and tags is not
// told (about 100 graphs listen to the message).
func (m *Match) eliminatedMade(e *entities.Entity) bool {
	tags := m.tagsOf(e.Definition)
	has := func(want ...uint64) bool {
		return slices.ContainsFunc(tags, func(tag uint64) bool { return slices.Contains(want, tag) })
	}
	if has(0x0D600000000002CB, 0x0D6000000000003A, 0x0D6000000000047F) {
		return true
	}
	return e.FilterWord()&0x8000 != 0 && has(0x0D60000000000041, 0x0D600000000002CC)
}

// stepMade runs one tick of the made entities. One whose health is used up dies, and the graphs are told; while a
// StateUnkillable is on it stays at zero, and they get DepletedFlag instead (combat.PetDepleted).
func (m *Match) stepMade(tick int) {
	if m.made == nil {
		return
	}
	m.made.Step(tick)
	m.trackVelocities() // what the mirror move mutator looks back at (mirror.go)
	for id := range m.madeAIWalks {
		if m.made.Get(id) == nil {
			delete(m.madeAIWalks, id)
		}
	}
	for id := range m.madeGoals {
		if m.made.Get(id) == nil {
			delete(m.madeGoals, id)
		}
	}
	for id := range m.madeAimSight {
		if m.made.Get(id) == nil {
			delete(m.madeAimSight, id)
		}
	}
	// the shape caches of gone entities: an id comes back only when the set's range wraps, and its entry is made again, the same
	for id := range m.madeSolids {
		if m.made.Get(id) == nil {
			delete(m.madeSolids, id)
		}
	}
	for id := range m.madeCasts {
		if m.made.Get(id) == nil {
			delete(m.madeCasts, id)
		}
	}
	for id := range m.lateShown {
		if m.made.Get(id) == nil {
			delete(m.lateShown, id)
		}
	}
	// a gone pet's drive (its script keeps its own: World.Drive) and a gone entity's break counter: every reader asks of one in
	// the set; an id comes back only when the set's range wraps, and starts fresh
	for id, d := range m.madeDrives {
		if m.made.Get(id) != d.e {
			delete(m.madeDrives, id)
		}
	}
	for id := range m.madeBreaks {
		if m.made.Get(id) == nil {
			delete(m.madeBreaks, id)
		}
	}
	m.combat.ForgetParts(m.madeGone)
	// a faulted script of a gone made entity: bodyTold's senders reach a made entity's script only through the set, or through the
	// mode's list while it is not retired, and its going retired it
	for s := range m.deaf {
		if m.madeGone(s.Comp.Entity) && s.Retired() {
			delete(m.deaf, s)
		}
	}
	m.plateMade()
	m.turnMadeHeads()
	m.madeShots(tick) // what their volleys fired this tick (madefire.go)
	for _, e := range m.made.Entities() {
		if !e.Died() {
			m.combat.PetDepleted(e.ID, e.Script())
		}
		if v := m.combat.Vitals(e.ID); v != nil && e.Doomed() && v.Total() > 0 {
			// the engine destroyed it (entities.Set.destroy): its pools go to nothing, which the clients read as its
			// death, and its graphs hear died (003E) without a killer, as from a lethal hit
			v.ZeroAll()
			m.combat.PetDied(e.ID, e.Master, e.Script())
		}
		if v := m.combat.Vitals(e.ID); v != nil && !e.Died() && v.NoHealthLeft() {
			if !m.combat.Unkillable(e.ID) || v.Slain { // a lethal package (m_evenIfInvincible) kills through the hold
				m.made.Died(e.ID)
				m.combat.PetDied(e.ID, e.Master, e.Script())
				if m.eliminatedMade(e) {
					m.combat.PetEliminated(e.ID)
				}
				// the engine sets the dead flag as the health runs out: the graphs waiting on it act in this tick (Torbjörn's
				// turret, 1688, tells him it is gone twice, n139 on its health and n2 on the flag, both while it counted as engaged)
				if s := e.Script(); s != nil {
					s.Comp.RunDue()
				}
			}
		}
	}
}

// showMade brings each client up to date with the made entities: the creates, their statescript once a create arrived
// (the observers), the destroys.
func (m *Match) showMade() {
	if m.made == nil {
		return
	}
	m.settleOwnHulls()
	m.made.Show(m.madeViewers(), m.combat.Observers())
}

// showBodyPets is showMade for the body pets alone. It comes ahead of the players' frames, so that no client reads a
// pilot's variable that names a pet before it has the pet's create.
func (m *Match) showBodyPets() {
	if m.made != nil {
		m.made.ShowBodies(m.madeViewers(), m.combat.Observers())
	}
}

// promoteMade counts the made entities whose creates went out in an earlier frame as seen, before combat sends the
// tick's health changes.
func (m *Match) promoteMade() {
	if m.made != nil {
		m.made.Promote(m.madeViewers())
	}
}

func (m *Match) madeViewers() []entities.Viewer {
	viewers := make([]entities.Viewer, len(m.players))
	for i, p := range m.players {
		viewers[i] = p
	}
	return viewers
}

// madeEntity is the statescript of a made entity, nil when it runs none or is none.
func (m *Match) madeEntity(entity uint32) *driver.BodyScript {
	if m.made == nil {
		return nil
	}
	if e := m.made.Get(entity); e != nil {
		return e.Script()
	}
	return nil
}

// madeGone reports whether the id is of a made entity that has gone: one of the set's range that the set no longer has.
func (m *Match) madeGone(id uint32) bool {
	return id-entities.First < entities.Span && m.made.Get(id) == nil
}

// madeHost is the match as the made entities see it.
type madeHost struct{ m *Match }

// AttachedPlace implements entities.Attacher: where an Attach of a made entity's own statescript holds it and the way it faces
// (radians about +Y): the client's modifier gives the held entity an identity rotation in its parent's frame, so
// it faces its parent's yaw (plus the attach's yaw); the parent's bone turns only the place (HYPOTHESIS: the server keeps a
// made entity's yaw alone). False when no Attach of it is on.
func (h madeHost) AttachedPlace(comp *runtime.Component) (expr.Vec3, float64, bool) {
	place, yaw, _, _, ok := h.m.attachment(comp)
	if !ok {
		return expr.Vec3{}, 0, false
	}
	return expr.Vec3{X: place[0], Y: place[1], Z: place[2]}, yaw * 2 * math.Pi / 65536, true
}

// AttachedTurn implements entities.AttachTurner (attachedTurn).
func (h madeHost) AttachedTurn(comp *runtime.Component) ([4]float32, bool) {
	return h.m.attachedTurn(comp)
}

// CastRay implements entities.RayHost: the cast a body's script makes (driver.BodyWorld.CastRay) on the match's collision
// with the install's filters.
func (h madeHost) CastRay(q nodes.RayQuery) nodes.RayResult {
	w := driver.BodyWorld{Collision: h.m.scriptCollision(), Filters: h.m.deps.RayFilters}
	return w.CastRay(q)
}

// RayEntities implements entities.RayHost (rayEntities).
func (h madeHost) RayEntities(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool) {
	return h.m.rayEntities(s, q, limit)
}

// HardPoint implements entities.HardPointHost: a node of any entity's model the match knows (searchWorld.HardPoint).
func (h madeHost) HardPoint(entity uint32, node uint64) (expr.Vec3, bool) {
	at, ok := searchWorld(h).HardPoint(entity, node)
	return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, ok
}

// HardPointForward implements entities.HardPointForwardHost (searchWorld.HardPointForward).
func (h madeHost) HardPointForward(entity uint32, node uint64) (expr.Vec3, bool) {
	f, ok := searchWorld(h).HardPointForward(entity, node)
	return expr.Vec3{X: f[0], Y: f[1], Z: f[2]}, ok
}

// Sees reports whether the sight ray from the point to the target's middle is clear (searchWorld.Clear), as a filler bot's
// engage asks (visibleFoe): a made pawn's line of sight goal (PathGoal_LOS, made_ai_goal.go). A target hidden from the caster
// (hiddenFrom, as botSight) is not seen, before the ray. The ray ends where it meets the target's own solid (lineReaches): a map
// object's hull is the target, not a wall before it. Ended at its middle, every line to Uprising's payload met the payload's own box
// first, so a Slicer's required line of sight goal (its controller's envelope 4 to 10 m round the payload) refused every point
// and the Slicers stood where they were made for the whole escort.
func (h madeHost) Sees(caster uint32, from expr.Vec3, target uint32) bool {
	if hidden, _ := h.m.hiddenFrom(target, caster); hidden {
		return false
	}
	w := searchWorld(h)
	facts, ok := w.Facts(target)
	if !ok {
		return false
	}
	to := facts.Position
	if f, framed := h.m.objectFrame(target); framed {
		// a map object's search facts stand at the foot of the sphere it is searched by (objectFacts: the payload's health solid,
		// centre 0.9 m up, radius 3, so 2.1 m under its floor): the line goes to its frame's place, as SeesPastBarriers' does
		to = [3]float64{f.Origin.X, f.Origin.Y, f.Origin.Z}
	}
	middle := [3]float64{to[0], to[1] + zoneHeight, to[2]}
	category := h.m.deps.castCategory(h.m.deps.Names.SightFilter())
	end, reached := h.m.lineReaches([3]float64{from.X, from.Y, from.Z}, middle, target, category)
	if !reached {
		return false
	}
	ray := query.SightRay{From: [3]float64{from.X, from.Y, from.Z}, To: end, Caster: caster, Target: target}
	return w.Clear(ray) && h.muzzlesClear(caster, middle, target, category)
}

// lineReaches reports whether a line from a point reaches a target's point with nothing of the map's collision of the category
// before it but the target's own solid (insideSolid), and where it reaches the target: the point, or just short of where it
// meets that solid.
func (m *Match) lineReaches(from, to [3]float64, target uint32, category int) ([3]float64, bool) {
	gap := vec.Sub(to, from)
	size := vec.Length(gap)
	if size <= 1e-9 {
		return to, true
	}
	way := [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}
	distance, hit := combat.RayWorldIn(m.combatCollision(), from, way, size, category)
	if !hit {
		return to, true
	}
	at := [3]float64{from[0] + way[0]*distance, from[1] + way[1]*distance, from[2] + way[2]*distance}
	if target == 0 || !m.insideSolid(target, at) {
		return at, false
	}
	short := max(0, distance-hullGap)
	return [3]float64{from[0] + way[0]*short, from[1] + way[1]*short, from[2] + way[2]*short}, true
}

// hullGap is how far short of a target's solid a line that meets it is ended, so that the line no longer meets the solid.
const hullGap = 0.01

// SeesPastBarriers implements entities.MapSightHost: the map alone between a point and the middle of whatever the host places. A
// target hidden from the caster (hiddenFrom, as botSight) is not seen, before the ray: a made unit's perception (entities.Set.perceive)
// takes no concealed body, as no bot does.
func (h madeHost) SeesPastBarriers(caster uint32, from expr.Vec3, target uint32) bool {
	if hidden, _ := h.m.hiddenFrom(target, caster); hidden {
		return false
	}
	at, _, ok := h.Place(target)
	if !ok {
		return false
	}
	start, end := [3]float64{from.X, from.Y, from.Z}, [3]float64{at.X, at.Y + zoneHeight, at.Z}
	gap := vec.Sub(end, start)
	size := vec.Length(gap)
	if size <= 1e-9 {
		return true
	}
	way := [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}
	category := h.m.deps.castCategory(h.m.deps.Names.SightFilter())
	distance, hit := combat.RayWorldIn(h.m.combatCollision(), start, way, size, category)
	if !hit {
		return h.muzzlesClear(caster, end, target, category)
	}
	return h.m.insideSolid(target, [3]float64{start[0] + way[0]*distance, start[1] + way[1]*distance, start[2] + way[2]*distance})
}

// muzzlesClear reports whether each muzzle of the caster reaches a target's point (lineReaches: the target's own solid apart).
func (h madeHost) muzzlesClear(caster uint32, to [3]float64, target uint32, category int) bool {
	if h.m.made == nil {
		return true
	}
	shooter := h.m.made.Get(caster)
	if shooter == nil {
		return true
	}
	// The elevated sight ray can clear a ledge that blocks a barrel.
	w := searchWorld(h)
	for _, point := range combatProfile(shooter.Definition).muzzles {
		if at, ok := w.HardPoint(caster, point); ok {
			if _, reached := h.m.lineReaches(at, to, target, category); !reached {
				return false
			}
		}
	}
	return true
}

// insideSolid reports whether a point lies in the box of a map object's solid: a ray to a payload ends on the payload's own hull.
func (m *Match) insideSolid(entity uint32, point [3]float64) bool {
	const slack = 0.02
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Entity() != entity {
			continue
		}
		s.settle(i)
		inside := true
		for k := range 3 {
			inside = inside && point[k] >= s.low[k]-slack && point[k] <= s.high[k]+slack
		}
		return inside
	}
	return false
}

var (
	_ entities.Host         = madeHost{}
	_ entities.RelationHost = madeHost{}
	_ entities.BodiesHost   = madeHost{}
	_ entities.AimHost      = madeHost{}
)

// AimAgreement implements entities.AimHost: the dot product of a made pawn's head direction with the way it wants to aim this
// frame (the head less what it is late by: toward its lead's point or its target's, madeHead); false for a pawn with no head
// (its controller never named aim rates).
func (h madeHost) AimAgreement(pawn uint32) (float64, bool) {
	head := h.m.madeHeads[pawn]
	if head == nil {
		return 0, false
	}
	aim, want := headAim(head.yaw, head.pitch), headAim(head.yaw-head.lateYaw, head.pitch-head.latePitch)
	return float64(float32(float32(aim[0]*want[0])+float32(aim[1]*want[1])) + float32(aim[2]*want[2])), true
}

// PlayerBodies is STUConfigVarGameParticipantsBodyList in a made entity's script, as the mode script answers it (modeFacts.PlayerBodies).
// Listeners implements entities.ListenerHost: the match's "everyone" (Match.listeners), as the bodies' graphs get it.
func (h madeHost) Listeners() []uint32 { return h.m.listeners() }

func (h madeHost) PlayerBodies(hero bool) []uint32 { return modeFacts(h).seatedBodies(hero) }

// Master is the player whose body, or whose own entity, the maker is.
func (h madeHost) Master(maker uint32) (uint32, uint64, bool) {
	for _, p := range h.m.players {
		if !p.gone && (p.entity == maker || (p.hasBody && p.body == maker)) {
			return p.entity, p.hero.GUID, true
		}
	}
	return 0, 0, false
}

// Pawn implements entities.PawnHost: the body a player's entity possesses. Bodies and bots are known and possess nothing.
func (h madeHost) Pawn(entity uint32) (uint32, bool) {
	for _, p := range h.m.players {
		switch {
		case p.gone:
		case p.entity == entity:
			return h.m.pawnOf(p), true
		case p.hasBody && p.body == entity:
			return 0, true
		}
	}
	for _, b := range h.m.bots {
		if b.Entity == entity {
			return 0, true
		}
		if b.NoticeEntity != 0 && b.NoticeEntity == entity {
			// a bot's controller possesses its body, as a player's entity its pawn: a bot's
			// turret asked STUConfigVarGetPrimaryPossessedEntity of its master, the controller (25B4 n4), and read null (nl1 census)
			return b.Entity, true
		}
	}
	if h.m.made != nil {
		if e := h.m.made.Get(entity); e != nil {
			return e.Pawn, true
		}
	}
	return 0, false
}

// Present is false for a player who left.
func (h madeHost) Present(master uint32) bool {
	for _, p := range h.m.players {
		if p.entity == master {
			return !p.gone
		}
	}
	return true
}

// Runs reports whether the component is the script of a player's present body or of a pad.
func (h madeHost) Runs(comp *runtime.Component) bool {
	for _, p := range h.m.players {
		if s := p.bodyScript; s != nil && s.Comp == comp && !s.Retired() {
			return true
		}
	}
	for _, b := range h.m.bodies {
		if b.script.Comp == comp {
			return true
		}
	}
	// the mode entity's statescript: an entity its graphs keep (the tutorial's guide, 0xB55 n5) stays for as long as the
	// keeping state does (tu5: it was dropped the step after it was made, "its maker's script stopped")
	return h.m.mode != nil && h.m.mode.Comp != nil && h.m.mode.Comp == comp
}

// Place gives the position and yaw of a player, bot, made entity, or map object.
func (h madeHost) Place(entity uint32) (expr.Vec3, float64, bool) {
	for _, p := range h.m.players {
		if p.gone || !p.hasBody || (p.body != entity && p.entity != entity) {
			continue
		}
		f := p.mover.Position
		return expr.Vec3{X: expr.F32(f[0]), Y: expr.F32(f[1]), Z: expr.F32(f[2])}, radians(float64(p.mover.Yaw)), true
	}
	for _, b := range h.m.bots {
		if b.Entity == entity {
			return expr.Vec3{X: expr.F32(b.Position[0]), Y: expr.F32(b.Position[1]), Z: expr.F32(b.Position[2])}, radians(b.Yaw), true
		}
	}
	if h.m.made != nil {
		if e := h.m.made.Get(entity); e != nil && !e.Gone() {
			return e.Position, e.Yaw, true
		}
	}
	if f, ok := h.m.objectFrame(entity); ok { // a map object with shapes: the parent a moving platform is of what is made on it
		return f.Origin, quatYaw(f.Rotation), true
	}
	if point, ok := h.m.modePlay.points[entity]; ok {
		at := point.Position
		return expr.Vec3{X: expr.F32(at.X), Y: expr.F32(at.Y), Z: expr.F32(at.Z)}, quatYaw(point.Rotation), true
	}
	return expr.Vec3{}, 0, false
}

// ParentFrame implements entities.ParentFramer: a map object's whole frame (objectFrame), which a made entity riding it keeps
// its place in.
func (h madeHost) ParentFrame(parent uint32) (expr.Frame, bool) { return h.m.objectFrame(parent) }

// rideable is the map object a made entity that ended on it rides (Combat's Rocket.On), 0 for none: one with a frame (objectFrame).
func (m *Match) rideable(object uint32) uint32 {
	if _, ok := m.objectFrame(object); object == 0 || !ok {
		return 0
	}
	return object
}

// quatYaw is a rotation's turn about +Y in radians: the heading of the forward axis (0, 0, 1) it turns (sin, 0, cos), after
// commit 58b6b68a (match/others.go).
func quatYaw(q [4]float64) float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return math.Atan2(2*(x*z+w*y), 1-2*(x*x+y*y))
}

// radians is a yaw in the commands' s16 units.
func radians(yaw float64) float64 { return yaw * 2 * math.Pi / 65536 }

// Valid is a player's entity or body in the world, or a training bot.
func (h madeHost) Valid(entity uint32) bool {
	for _, p := range h.m.players {
		if p.inWorld() && (p.entity == entity || (p.hasBody && p.body == entity)) {
			return true
		}
	}
	for _, b := range h.m.bots {
		if b.Entity == entity {
			return true
		}
	}
	return modeHosted(h).Hosts(entity) // a map object a unit is told to go for: the Slicers' payload (0xD79 n4)
}

// Deliver gives a game message to a pad, to a player by entity or body, or to a pet.
func (h madeHost) Deliver(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	return h.m.deliver(target, message, params, sender)
}

// Hold implements entities.HoldHost.
func (h madeHost) Hold(target uint32, d runtime.Delivery, on bool) bool {
	return h.m.hold(target, d, on)
}

// Refresh gives a message held on an entity's statescript new parameters (entities.RefreshHost).
func (h madeHost) Refresh(target uint32, d runtime.Delivery) { h.m.refreshHold(target, d) }

// Health is combat's record of an entity's pools.
func (h madeHost) Health(entity uint32) ([3]float64, bool) {
	if v := h.m.combat.Vitals(entity); v != nil {
		return v.Now, true
	}
	return [3]float64{}, false
}

// HeldHealth implements entities.HeldHealthHost.
func (h madeHost) HeldHealth(entity uint32) (float64, bool) { return h.m.combat.HeldHealth(entity) }

// SetPools is combat's record of a made entity's pools, kept as a pet's.
func (h madeHost) SetPools(entity uint32, most, gained [3]float64) ([3]float64, bool) {
	return h.m.combat.SetPools(entity, most, gained), true
}

// WeaponSound implements entities.WeaponSoundHost.
func (h madeHost) WeaponSound(entity uint32) (expr.Vec3, int, bool) {
	at, tick, ok := h.m.combat.LastWeaponSound(entity)
	return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, tick, ok
}

// DamageFrom implements entities.PainHost.
func (h madeHost) DamageFrom(pawn, foe uint32) float64 { return h.m.combat.DamageFrom(pawn, foe) }

// TeamPainFrom implements entities.PainHost.
func (h madeHost) TeamPainFrom(foe uint32) float64 { return h.m.combat.TeamPainFrom(foe) }

// HealthShare implements entities.PainHost.
func (h madeHost) HealthShare(foe uint32) (float64, bool) {
	v := h.m.combat.Vitals(foe)
	if v == nil || v.MostTotal() <= 0 {
		return 0, false
	}
	return v.Total() / v.MostTotal(), true
}

// Foes uses the player's team word and controller root. A made pawn uses its authored team.
func (h madeHost) Foes(entity uint32) []uint32 {
	self, team, ok := h.partyOf(entity)
	if !ok {
		return nil
	}
	alive := func(e uint32) bool { v := h.m.combat.Vitals(e); return v == nil || v.Now[0]+v.Now[1]+v.Now[2] > 0 }
	var out []uint32
	for _, p := range h.m.players {
		if p.inWorld() && p.hasBody && driver.IsHostile(self, driver.WordParty(p.entity, p.teamBit())) && alive(p.body) && !phasedBody(searchWorld(h), p) {
			out = append(out, p.body)
		}
	}
	for _, b := range h.m.bots {
		if driver.IsHostile(self, driver.WordParty(b.Entity, uint64(teamBit)<<uint(b.Team))) && !b.Dead && alive(b.Entity) && !h.m.botSpawning(b) {
			out = append(out, b.Entity)
		}
	}
	if h.m.made != nil {
		for e := range h.m.made.Each() {
			// Some destructible deployments are mission targets without
			// being character bodies.
			deployment := h.m.waves != nil && team == 1 && combatProfile(e.Definition).missionTarget
			if e.ID != entity && (e.Body || deployment) && !e.Died() && h.m.madeTeam(e) >= 0 && h.m.madeTeam(e) != team && alive(e.ID) {
				out = append(out, e.ID)
			}
		}
	}
	return out
}

// partyOf is the querying entity's party for Foes and Allies, with its team; false for an entity of no team.
func (h madeHost) partyOf(entity uint32) (driver.Party, int, bool) {
	team := -1
	var own *Player
	for _, p := range h.m.players {
		if (p.entity == entity || p.hasBody && p.body == entity) && !p.gone {
			team, own = p.Team(), p
		}
	}
	if h.m.made != nil {
		if e := h.m.made.Get(entity); e != nil {
			team, own = h.m.madeTeam(e), nil
			if _, given := e.TeamIndex(); !given { // a pet with no authored team is its master's party (driver.Party: its root)
				for _, p := range h.m.players {
					if p.entity == e.Master && !p.gone {
						own = p
					}
				}
			}
		}
	}
	if team < 0 {
		return driver.Party{}, -1, false
	}
	self := driver.WordParty(entity, uint64(teamBit)<<uint(team))
	if own != nil {
		// a player's party is its filter word (teamBit: the free-for-all team in a free-for-all, not its seat) with its entity as the
		// root of its body too (Player.hostileTo): built from the seat, a free-for-all bot's own body was its nearest foe (s101)
		self = driver.WordParty(own.entity, own.teamBit())
	}
	return self, team, true
}

// Allies are the living bodies of the querying entity's team, itself left out, as Foes are its foes (entities.AllyHost): the
// players' bodies, the bots and the made bodies; an ally a PhaseOut state of m_type ENEMY_AND_FRIENDLY keeps out of its allies'
// reach is none (combat's rule, the same as for its heals).
func (h madeHost) Allies(entity uint32) []uint32 {
	self, team, ok := h.partyOf(entity)
	if !ok {
		return nil
	}
	// Entity_TeamsFriendly with neither side neutral: not hostile. By the seat, every seat-0
	// player of a free-for-all was an ally of the others, and a bot perceived each foe a second time as an ally (botengage)
	friend := func(q driver.Party) bool { return !self.Neutral && !q.Neutral && !driver.IsHostile(self, q) }
	alive := func(e uint32) bool { v := h.m.combat.Vitals(e); return v == nil || v.Now[0]+v.Now[1]+v.Now[2] > 0 }
	var out []uint32
	for _, p := range h.m.players {
		if p.inWorld() && p.hasBody && p.body != entity && friend(driver.WordParty(p.entity, p.teamBit())) && alive(p.body) && !phasedFromAllies(p, h.m.deps.Names) {
			out = append(out, p.body)
		}
	}
	for _, b := range h.m.bots {
		if b.Entity != entity && friend(driver.WordParty(b.Entity, uint64(teamBit)<<uint(b.Team))) && !b.Dead && alive(b.Entity) && !h.m.botSpawning(b) {
			out = append(out, b.Entity)
		}
	}
	if h.m.made != nil {
		for e := range h.m.made.Each() {
			if e.ID != entity && e.Body && !e.Died() && h.m.madeTeam(e) == team && alive(e.ID) {
				out = append(out, e.ID)
			}
		}
	}
	return out
}

// phasedFromAllies is nodes.PhasedOut's second answer for a player's body.
func phasedFromAllies(p *Player, names *expr.Names) bool {
	if p.bodyScript == nil {
		return false
	}
	_, all := nodes.PhasedOut(p.bodyScript.Comp, names)
	return all
}

// Kind implements entities.KindHost: a player's body and a bot are characters and game participants, a made body a character.
func (h madeHost) Kind(entity uint32) (character, participant bool) {
	for _, p := range h.m.players {
		if p.hasBody && p.body == entity && !p.gone {
			return true, true
		}
	}
	for _, b := range h.m.bots {
		if b.Entity == entity {
			return true, true
		}
	}
	if h.m.made != nil {
		if e := h.m.made.Get(entity); e != nil {
			return e.Body, false
		}
	}
	return false, false
}

// botSpawning reports whether a training bot is still playing its spawn clip (ids bots.spawn_clip, 0BA8 n2/n3 on the engine's
// spawned): its model drops in from 6.66 m above its feet (the clip's hard points) over the clip's 2.3 s, and nothing stands where
// its target hard point says until it ends. No AI takes it as a target until then. HYPOTHESIS for the rule: the AI's search is
// not in the client (AI states are stubs) and no filter fact marks a spawning bot; user report w170 on the turret, the data
// says only what the clip holds.
func (m *Match) botSpawning(b *bots.Bot) bool {
	alias, _, _, playing := nodes.PlayingAnim(m.entityScript(b.Entity))
	return playing && alias == m.deps.Names.AI().SpawnClip
}

// Filter is the team bit of the player whose entity the master is, as a body's filter word has it.
func (h madeHost) Filter(master uint32) (uint64, bool) {
	for _, p := range h.m.players {
		if p.entity == master && !p.gone {
			return p.teamBit(), true
		}
	}
	return 0, false
}

// SkinOf implements entities.SkinHost: the skin theme of the master player's hero, none for a master that is no player.
func (h madeHost) SkinOf(master uint32) (uint32, bool) {
	if p := h.m.masterOf(master); p != nil {
		return uint32(p.skin.Theme), p.skin.Golden
	}
	return 0, false
}

// Component implements entities.ComponentHost: the statescript of a body, bot or map object the match runs (componentOf).
func (h madeHost) Component(entity uint32) *runtime.Component { return h.m.componentOf(entity) }

// OtherVar implements entities.VarHost (otherVar).
func (h madeHost) OtherVar(entity uint32, id int) expr.Value { return h.m.otherVar(entity, id) }

func (h madeHost) ModeSettings() uint32 { return h.m.modeSettings() }

var (
	_ entities.MadeMover    = madeHost{}
	_ entities.MovementHost = madeHost{}
)

// BodyMovement implements entities.MovementHost: a body pet's mover read as a player's body's is for its TrackMovement
// (bodyMovement).
func (h madeHost) BodyMovement(e *entities.Entity) (nodes.Movement, bool) {
	m := bodyMovement(e.Mover())
	if m == nil {
		return nodes.Movement{}, false
	}
	return *m, true
}

// MoveMade implements entities.MadeMover: a made entity a graph teleports (a turret Symmetra's teleporter takes to its exit,
// 0x15F5 n3/n19 then 0x1647 pos1) keeps the height it had over the ground below it: the destination lifts a body 0.51 m (0x15F5
// n3) for it to fall from, and a turret at rest stood on its sphere, so it settles onto the ground below the place (within
// settleDepth) at its old height over the ground. Each client gets its movement record every frame again from now
// (standingTurn's first second), as after its create, with its break counter raised (mover.Discontinue's rule). INFERRED as main's combat.MoveThrown: the client's copy's settle is not read.
func (h madeHost) MoveMade(e *entities.Entity, to expr.Vec3) (expr.Vec3, bool) {
	m := h.m
	to = h.settle(e, to)
	for _, p := range m.placed {
		delete(p.first, e.ID)
	}
	if m.madeBreaks == nil {
		m.madeBreaks = map[uint32]int{}
	}
	m.madeBreaks[e.ID]++ // a jump: each client starts the entity's place over there, as a body's after a TeleportTo
	return to, true
}

var _ entities.MadeFlier = madeHost{}

// FlyMade implements entities.MadeFlier: a step of a flight with no hover height settles as MoveMade's move does, with no
// jump, so the clients blend the entity's records (the client samples the two records around its render time,
// MoveRing_sample_at_time, and a changed break counter starts that history over).
func (h madeHost) FlyMade(e *entities.Entity, to expr.Vec3) expr.Vec3 { return h.settle(e, to) }

// settle keeps a made entity moved to a place at its height over the ground below it (within settleDepth), as MoveMade says.
func (h madeHost) settle(e *entities.Entity, to expr.Vec3) expr.Vec3 {
	m := h.m
	if floor := m.collisionWorld(); floor != nil {
		down := [3]float64{0, -1, 0}
		old := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		if d0, _, hit := floor.RayHit(old, down, settleDepth, collision.Shots, nil); hit {
			if d1, _, hit := floor.RayHit([3]float64{to.X, to.Y, to.Z}, down, settleDepth, collision.Shots, nil); hit {
				to.Y += d0 - d1
			}
		}
	}
	return to
}

var _ entities.Faller = madeHost{}

// FloorBelow implements entities.Faller: the map's floor below a point (the shot-blocking collision, as MoveMade settles on),
// within fallReach, with the object to ride there.
func (h madeHost) FloorBelow(at expr.Vec3) (float64, uint32, bool) {
	floor := h.m.collisionWorld()
	if floor == nil {
		return 0, 0, false
	}
	d, face, hit := floor.RayHit([3]float64{at.X, at.Y, at.Z}, [3]float64{0, -1, 0}, fallReach, collision.Shots, nil)
	return at.Y - d, h.m.rideable(face.Object), hit
}

// Gravity implements entities.Faller: the world's gravity (mover.world_gravity).
func (h madeHost) Gravity() float64 {
	if h.m.deps == nil {
		return 0
	}
	return h.m.deps.Flights.Gravity
}

// fallReach is how far below a falling made entity FloorBelow looks for the floor, m: the height of a map.
const fallReach = 1000.0

// settleDepth is how far below its new place a teleported made entity looks for the ground it settles onto, m (main's value).
const settleDepth = 2.0

// HeroBody implements runtime.HeroRoster for the made entities' graphs (objectHost.HeroBody: the record's m_gameplayEntity).
func (h madeHost) HeroBody(hero uint64) (uint64, bool) { return objectHost(h).HeroBody(hero) }

// RosterHeroes implements runtime.HeroRoster for the made entities' graphs (objectHost.RosterHeroes).
func (h madeHost) RosterHeroes() (expr.Array, bool) { return objectHost(h).RosterHeroes() }

// HiddenFrom answers the hidden-from relation (STUConfigVarIsEntityInvisible) for a made entity's graphs as for the bodies' (Match.hiddenFrom):
// the sentry's 0191 n34 asks it of its candidate.
func (h madeHost) HiddenFrom(a, b uint32) (bool, bool) { return h.m.hiddenFrom(a, b) }

// Volume implements entities.VolumeHost: the boxes of the map area a placed entity names (searchWorld.Volume).
func (h madeHost) Volume(entity uint32) []graph.Box { return searchWorld(h).Volume(entity) }

// FirstTagged implements entities.TagHost: the entity of a tag as the mode's world finds it (Match.firstTagged).
func (h madeHost) FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	return h.m.firstTagged(anyOf, allOf, noneOf)
}

// MadeEye implements entities.EyeHost: a body pet's mover's eye (madeMover).
func (h madeHost) MadeEye(e *entities.Entity) (float64, bool) {
	d, ok := h.m.madeMover(e)
	return d.Eye, ok
}
