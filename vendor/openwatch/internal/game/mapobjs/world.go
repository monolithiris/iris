// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// world is what an object's graphs ask outside their entity. It is a runtime.World of nothing but the object: its place, the
// mode's settings, and the host for what the graphs make, destroy, heal and send.
type world struct {
	runtime.BaseWorld
	r *Runner
}

var (
	_ runtime.World           = (*world)(nil)
	_ nodes.PickupWorld       = (*world)(nil)
	_ nodes.EntitySpawner     = (*world)(nil)
	_ nodes.EntityMaker       = (*world)(nil)
	_ nodes.HealthModifier    = (*world)(nil)
	_ nodes.EntityDestroyer   = (*world)(nil)
	_ runtime.Tagger          = (*world)(nil)
	_ nodes.Signals           = (*world)(nil)
	_ runtime.EntryFilterer   = (*world)(nil)
	_ runtime.PawnFinder      = (*world)(nil)
	_ runtime.MapEntityFinder = (*world)(nil)
	_ runtime.SetVersioned    = (*world)(nil)
	_ nodes.NavigationWorld   = (*world)(nil)
	_ runtime.RouteWorld      = (*world)(nil)
	_ runtime.Directory       = (*world)(nil)
	_ nodes.Broadcaster       = (*world)(nil)
	_ nodes.Launcher          = (*world)(nil)
	_ nodes.AuraWorld         = (*world)(nil)
	_ nodes.Speaker           = (*world)(nil)
	_ nodes.StatEventAdder    = (*world)(nil)
	_ nodes.TeamIndexWorld    = (*world)(nil)
	_ nodes.OrderWorld        = (*world)(nil)
	_ nodes.PackageModifier   = (*world)(nil)
	_ nodes.PvESpawnWorld     = (*world)(nil)
	_ nodes.AFKResetter       = (*world)(nil)
)

// ResetAFKTimer implements nodes.AFKResetter through the host.
func (w *world) ResetAFKTimer(player uint32) {
	if h, ok := w.r.host.(nodes.AFKResetter); ok {
		h.ResetAFKTimer(player)
	}
}

// PvESpawnState implements nodes.PvESpawnWorld through the host, when it runs the PvE spawning system (nodes.PvESpawnWorld): an
// object's graphs register spawn requests too (a map director's fight graph 0x128A, DATA). Without one they are plain states.
func (w *world) PvESpawnState(s *runtime.State, on bool) {
	if h, ok := w.r.host.(nodes.PvESpawnWorld); ok {
		h.PvESpawnState(s, on)
	}
}

// OrderHost is a host that takes the engine orders of an object's server-only actions. Without one none is taken.
type OrderHost interface {
	Order(o nodes.Order)
}

// Order implements nodes.OrderWorld through the host.
func (w *world) Order(o nodes.Order) bool {
	h, ok := w.r.host.(OrderHost)
	if ok {
		h.Order(o)
	}
	return ok
}

// TeamIndexHost is a host that keeps the team indices an object's graphs give the entities (STUStatescriptActionSetTeamIndex: a map object's own).
// Without one none is kept.
type TeamIndexHost interface {
	SetTeamIndex(entity uint32, team int) bool
}

// SetTeamIndex implements nodes.TeamIndexWorld through the host.
func (w *world) SetTeamIndex(entity uint32, team int) bool {
	h, ok := w.r.host.(TeamIndexHost)
	return ok && h.SetTeamIndex(entity, team)
}

// StatEventHost is a host that counts the stat events an object's graphs raise for the players: the payload's 0x1225 raises 22,
// 41 and 42 for its pushers while they push and 23 and 24 once. Without one the events are not counted.
type StatEventHost interface {
	AddStatEvent(entity uint32, event int, amount float64) bool
}

// AddStatEvent implements nodes.StatEventAdder through the host.
func (w *world) AddStatEvent(entity uint32, event int, amount float64) bool {
	h, ok := w.r.host.(StatEventHost)
	return ok && h.AddStatEvent(entity, event, amount)
}

// PackageHost is a host that gives the health change of an object's ModifyHealth state as the state's package whole, to each
// target, once or over time (nodes.PackageModifier), as a hero body's world does: the payload's 0x1225 n12 heals the attackers by
// its cart (#6815 ++ #16227) m_amount 10 every m_overTimeSeconds 1 s while it is on, a lasting rate (m_loopModification set). Without one a
// state gives its amount once at its begin (ModifyHealth, the health pack's path before), and the cart's heal gave nothing more.
type PackageHost interface {
	ModifyPackage(r *Runner, s *runtime.State, modify data.Object, target uint32, scale float64)
}

// ModifyPackage implements nodes.PackageModifier through the host.
func (w *world) ModifyPackage(s *runtime.State, modify data.Object, target uint32, scale float64) {
	if h, ok := w.r.host.(PackageHost); ok {
		h.ModifyPackage(w.r, s, modify, target, scale)
	}
}

// ModifiesPackages implements nodes.PackageModifier: only through a host that gives packages.
func (w *world) ModifiesPackages() bool {
	_, ok := w.r.host.(PackageHost)
	return ok
}

// BlastHost is a host whose physics takes an object's PhysicsExplosion blast (nodes.Exploder): the physics props it pushes and the
// breakable props it breaks in its radius, the same path the bodies' and the mode entity's blasts take. Without one the blast
// goes nowhere (the node warns): Storm Rising's arrival gates' kick (0x1CB7 n30: magnitude 100, radius 3, class 10) and its
// truck's blast at the win (0x1A52 n100: 120 over 15 m).
type BlastHost interface {
	Blast(r *Runner, e nodes.Explosion)
}

var _ nodes.Exploder = (*world)(nil)

// Explode implements nodes.Exploder through the host; false without a BlastHost.
func (w *world) Explode(e nodes.Explosion) bool {
	h, ok := w.r.host.(BlastHost)
	if ok {
		h.Blast(w.r, e)
	}
	return ok
}

// SpeechHost is a host that voices the lines an object's Criteria actions and VoiceLine states ask for (the payload's line at a
// checkpoint, which the players' bodies say): it picks the line and sends it. Without one the ask is dropped.
type SpeechHost interface {
	Speak(s nodes.Speech)
}

// Speak implements nodes.Speaker through the host, which takes the asks of the mode entity and of the bodies the same way.
func (w *world) Speak(s nodes.Speech) {
	if h, ok := w.r.host.(SpeechHost); ok {
		h.Speak(s)
	}
}

// SpeakFor implements nodes.TimedSpeaker through a host that is one: a VoiceLine state of an object's graph with a speaker pool
// (m_conversationParticipants: a director's fight's 0x128A n41) is asked of the pool and lasts as long as the line said, as the
// mode entity's and the bodies' do. A host that is no TimedSpeaker takes the ask as Speak, and no line is said.
func (w *world) SpeakFor(s nodes.Speech) (float64, bool) {
	if h, ok := w.r.host.(nodes.TimedSpeaker); ok {
		return h.SpeakFor(s)
	}
	w.Speak(s)
	return 0, false
}

// AuraHost is a host that puts the auras an object's ApplyAura states ask for on their targets: AuraOn is the statescript component it
// runs for an entity (a body's), nil for none. Without one an object's
// ApplyAura is a state that does nothing more than be on.
type AuraHost interface {
	AuraOn(r *Runner, entity uint32) *runtime.Component
}

// AuraOn implements nodes.AuraWorld.
func (w *world) AuraOn(entity uint32) *runtime.Component {
	if h, ok := w.r.host.(AuraHost); ok {
		return h.AuraOn(w.r, entity)
	}
	return nil
}

// LaunchOn implements nodes.Launcher: a PlayScript whose target is the object's own entity runs the graph it names as an
// instance of the object's component (a pad's root graph plays the pack's graph); on another entity the script is the
// client's to play (a pack's graph plays its visible body's), and no component here runs it, unless the host runs one there
// (LaunchHost).
func (w *world) LaunchOn(entity uint32) *runtime.Component {
	if entity == w.r.Comp.Entity {
		return w.r.Comp
	}
	if h, ok := w.r.host.(LaunchHost); ok {
		return h.LaunchOn(w.r, entity)
	}
	return nil
}

// LaunchHost is a host that runs statescript components on entities other than the objects': a per-target state (STUStatescriptStateForEachTarget)
// or a PlayScript of an object's graph aimed at a player makes its instance there, as the client's per-target state makes one on
// the target's own component (RVA 0xD412E0: nodes/pertarget.go). The Practice Range computer 0x265F n2 runs its interact button
// and its hero gallery that way in the context of each player at it (the C++ server's docs/ training-partner.md 3): without it no player
// got the instance, the client never showed the gallery and never sent 0x1213 (live 2026-10-29 06:13, serve_w59.log "per-target
// state: A0000102 runs no statescript here"). nil for an entity the host runs none on.
type LaunchHost interface {
	LaunchOn(r *Runner, entity uint32) *runtime.Component
}

// PlacedObjects marks the world as a map's placed objects' (runtime.PlacedWorld: their graphs' parentEntityN).
func (w *world) PlacedObjects() {}

// DefinedHost is a host that knows the definition an entity was made from (runtime.Defined): STUConfigVarGetEntityDefinition of a
// made entity (the spawn room's table button 0x23B0 n2 keeps its ball's to make the next one).
type DefinedHost interface {
	DefinitionOf(entity uint32) (uint64, bool)
}

// DefinitionOf implements runtime.Defined through the host.
func (w *world) DefinitionOf(entity uint32) (uint64, bool) {
	if h, ok := w.r.host.(DefinedHost); ok {
		return h.DefinitionOf(entity)
	}
	return 0, false
}

// BreakableHost is a host that knows the zones of the breakable props the server breaks: whether one took no damage
// (STUConfigVarIsBreakableAtFullHealth); known is false for an entity that is no such prop.
type BreakableHost interface {
	AtFullHealth(entity uint32) (full, known bool)
}

// FacingHost is a host that knows how a placed entity of the map is turned (a spawn point, a static object): its rotation, a
// quaternion x y z w, from the map's placeables; false for one it does not place.
type FacingHost interface {
	FacingOf(entity uint32) ([4]float64, bool)
}

// facingOf is STUConfigVarGetEntityFacingVector (an entity's facing as a direction) for a placed entity: its rotation's forward axis, +z turned by the
// quaternion (the axis the spawn table measured its yaw by: match.yawOfRotation, and the bodies' (sin yaw, 0, cos yaw)). false
// for an entity that is not placed (a body: the query world's view).
func (w *world) facingOf(entity uint32) (expr.Vec3, bool) {
	q, ok := w.rotationOf(entity)
	if !ok {
		return expr.Vec3{}, false
	}
	return forwardOf(q), true
}

// rotationOf is how a placed entity is turned now: the object itself as Runner.Turned (its route's frame while one orients it),
// another through the host (FacingHost); false for an entity that is not placed (a body: the query world's view answers it).
func (w *world) rotationOf(entity uint32) ([4]float64, bool) {
	q, ok := [4]float64{}, entity == w.r.Entity()
	if ok {
		q = w.r.Turned()
	} else if h, isHost := w.r.host.(FacingHost); isHost {
		q, ok = h.FacingOf(entity)
	}
	return q, ok && q != ([4]float64{})
}

// RotationOf is how a placed entity is turned now (rotationOf), for a search's offset (nodes.pawnTargets).
func (w *world) RotationOf(entity uint32) ([4]float64, bool) { return w.rotationOf(entity) }

// yawOf is STUConfigVarGetEntityYaw of a placed entity (CODE 0xcf3510 -> 0xd23300, entities.World yawClass: the transform's forward as
// atan2f(x, z) * 57.29578), float32 degrees.
func (w *world) yawOf(entity uint32) (expr.Value, bool) {
	q, ok := w.rotationOf(entity)
	if !ok {
		return nil, false
	}
	return yawOfRotation(q), true
}

// forwardOf is a rotation's forward axis: +z turned by the quaternion x y z w.
func forwardOf(q [4]float64) expr.Vec3 {
	x, y, z, s := q[0], q[1], q[2], q[3]
	return expr.Vec3{X: 2 * (x*z + s*y), Y: 2 * (y*z - s*x), Z: 1 - 2*(x*x+y*y)}
}

// yawOfRotation is STUConfigVarGetEntityYaw of a rotation: its forward's atan2f(x, z) * 57.29578.
func yawOfRotation(q [4]float64) expr.Value { return expr.YawOfForward(forwardOf(q)) }

// pitchOfRotation is STUConfigVarGetEntityPitch of a rotation with no view component (0xd1c220): row 2's y through the client's asin polynomial.
func pitchOfRotation(q [4]float64) expr.Value {
	x, y, z, s := q[0], q[1], q[2], q[3]
	m := expr.F32(expr.F32(y*expr.F32(z+z)) - expr.F32(s*expr.F32(x+x)))
	return expr.F32(float64(clientmath.AsinPoly(float32(m))) * float64(float32(57.29578)))
}

// pitchOf is STUConfigVarGetEntityPitch of a placed entity, which has no view component (evaluator body 0xd1c220, entities.World pitchClass:
// the world rotation's row 2 y = 2(yz - wx) through the client's asin polynomial 0x5c7970 times 57.29578), float32 degrees: the
// cart's climb along its route, 0 for a yaw-only placement.
func (w *world) pitchOf(entity uint32) (expr.Value, bool) {
	q, ok := w.rotationOf(entity)
	if !ok {
		return nil, false
	}
	return pitchOfRotation(q), true
}

// BroadcastHost is a host that brings an object's broadcast to every entity that listens: the objects, the sender among them, and the mode (an event
// waypoint tells the mode with one).
type BroadcastHost interface {
	Broadcast(r *Runner, message uint64, params *runtime.Params, sender uint32)
}

// Broadcast gives a game message to every entity of the match, through the host.
func (w *world) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	if h, ok := w.r.host.(BroadcastHost); ok {
		h.Broadcast(w.r, message, params, sender)
	}
}

// PawnHost is a host that knows the bodies of the match: the target searches of an object's graph (a payload's pushers) use it.
type PawnHost interface {
	Pawns() []runtime.Pawn
}

var _ nodes.TeamWorld = (*world)(nil)

// TeamOf implements nodes.TeamWorld: an entity's team as the match's facts give it (a map object's is the team index its graph
// gave it); false for an entity of no team. After LeSqueed's vm-casc-parser commit ecebf592 (mapobjs/world.go TeamOf).
func (w *world) TeamOf(entity uint32) (int, bool) {
	if h, ok := w.r.host.(QueryHost); ok {
		if f, known := h.Query().Facts(entity); known && f.Team != query.NoTeam {
			return f.Team, true
		}
	}
	return 0, false
}

// RayHost is a host that casts an object's rays as it casts a made entity's (entities.RayHost): the map, and with a filter
// asset the entities, along the line (nodes.RayCaster). The snowball pile spawner 0xCD5 checks its spot with four sideways casts
// (n23-n26) and finds the ground with one down (n9); without a cast it never hit the ground and made its pile at no place.
type RayHost interface {
	CastRay(q nodes.RayQuery) nodes.RayResult
}

// CastRay implements nodes.RayCaster through the host (RayHost); Ran false when it casts none.
func (w *world) CastRay(q nodes.RayQuery) nodes.RayResult {
	if h, ok := w.r.host.(RayHost); ok {
		return h.CastRay(q)
	}
	return nodes.RayResult{}
}

// QueryHost is a host whose world of target searches the objects' graphs ask about entities: a filter's conditions on a body (its team,
// its place, whether it is in a volume) are answered from it. The volumes need a world that is query.Volumes as well.
type QueryHost interface {
	Query() query.World
}

// DirectoryHost is a host that knows the objects by their target tags (the Set does).
type DirectoryHost interface {
	Tagged(tag uint64) []uint32
	TagsOf(entity uint32) (map[uint64]bool, bool)
}

// Fact answers STUConfigVarGetPrimaryAndCurrentPossessedEntities (stock 0xcf2ee0) for the objects' graphs: the object, which has no component 44, lists nothing;
// another entity as the host's facts say (driver.PossessionFacts, driver.PossessionList); else not settled. The rest is the base
// world's.
func (w *world) Fact(class string, entity uint32, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if class == controllerClass {
		return w.controller(entity)
	}
	if class == expr.PawnClass {
		return w.pawn(entity)
	}
	if class != expr.PossessionListClass {
		return w.BaseWorld.Fact(class, entity, cfg, instance)
	}
	if entity == w.r.Entity() {
		return expr.Array{}, true
	}
	if h, ok := w.r.host.(driver.PossessionFacts); ok {
		if facts, known := h.EntityFacts(entity); known {
			return driver.PossessionList(facts), true
		}
	}
	return nil, false
}

// controllerClass is STUConfigVarGetPrimaryPossessorEntity {m_entity}: the entity whose component 44 possesses the entity (CODE 0xcd1940: the entity's
// component 44, else the mapped one, writes its owner's id; an entity with neither, or one the world does not hold, writes the
// invalid id, and the evaluator always answers). The cart's 1225 n302 plays its script on DB742151(param 142), the controller of
// each body n205 hands it (a pusher's player).
const controllerClass = "STUConfigVarGetPrimaryPossessorEntity"

// controller answers controllerClass for the objects' graphs: the object itself has no component 44 (the null entity); another
// entity is its controller as the host's facts say (driver.EntityFacts.Controller, the null entity for none); else not settled.
func (w *world) controller(entity uint32) (expr.Value, bool) {
	if entity == w.r.Entity() {
		return expr.Entity{}, true
	}
	if h, ok := w.r.host.(driver.PossessionFacts); ok {
		if facts, known := h.EntityFacts(entity); known {
			return expr.Entity{ID: facts.Controller}, true
		}
	}
	return nil, false
}

// ControllerOf implements runtime.Controlled, for STUConfigVarGetEntityController: the same controller; false for none. The hack's
// status (0x0B1F n137) keeps the hacker's in #21709 on a health pack, and each client tells the pack's side from the body it plays (n54).
func (w *world) ControllerOf(entity uint32) (uint32, bool) {
	v, _ := w.controller(entity)
	id := expr.ToEntity(v)
	return id, expr.ValidEntity(id)
}

var _ runtime.Controlled = (*world)(nil)

// pawn answers expr.PawnClass (STUConfigVarGetPrimaryPossessedEntity, stock 0xcedbd0: the primary possessable, slot 2, of the entity's component 44) for
// the objects' graphs: a player's entity its body as the host's facts say (driver.EntityFacts.Pawn); the object itself and
// any other entity the host knows have no component 44 (the null entity); else not settled. Capture the Flag's 0xCDE n117/n118
// read 0AC15F78(DB742151(carrier)) as the carrier: unanswered, it was null and n374 dropped the flag on its pickup.
func (w *world) pawn(entity uint32) (expr.Value, bool) {
	if entity == w.r.Entity() {
		return expr.Entity{}, true
	}
	if h, ok := w.r.host.(driver.PossessionFacts); ok {
		if facts, known := h.EntityFacts(entity); known {
			if facts.Player {
				return expr.Entity{ID: facts.Pawn}, true
			}
			return expr.Entity{}, true
		}
	}
	return nil, false
}

// EntityValid reports whether an entity exists: the object itself, and what the host's query world knows (the players' bodies, the
// bots, the made entities, the pads). A hacked pack's status asks it of its hacker (0x0B1F pos 19 to 140): for one it holds invalid it
// takes the hacker to be missing and ends after 3 s.
func (w *world) EntityValid(entity uint32) bool {
	if entity == w.r.Entity() {
		return true
	}
	if h, ok := w.r.host.(QueryHost); ok {
		_, known := h.Query().Facts(entity)
		return known
	}
	return w.BaseWorld.EntityValid(entity)
}

// SetVersionHost is a host whose entities come and go while the objects' graphs run, and counts the changes (runtime.SetVersioned):
// a state of an object's graph that asks whether an entity exists (EntityValid) is re-evaluated once per change. Without it no
// such state ever saw its entity go: the snowball pile spawner's 0xCD5 n8 BooleanSwitch(GetEntityExists(v38)) stayed true after
// its pile was taken or went, so n7 and n3 never ran again and no pile was ever made a second time (live 2026-11-21 20:27:58).
// A host that is not one has a set that never changes under the graphs.
type SetVersionHost interface {
	EntitySetVersion() uint64
}

// EntitySetVersion implements runtime.SetVersioned with the host's count (SetVersionHost); 0, never changing, for another host.
func (w *world) EntitySetVersion() uint64 {
	if h, ok := w.r.host.(SetVersionHost); ok {
		return h.EntitySetVersion()
	}
	return 0
}

// NavigationHost is a host with the map's navigation: the walkable point nearest p (nodes.NavigationWorld).
type NavigationHost interface {
	OnNavigation(p expr.Vec3) (expr.Vec3, bool)
}

// OnNavigation implements nodes.NavigationWorld through the host (NavigationHost); false for another host.
func (w *world) OnNavigation(p expr.Vec3) (expr.Vec3, bool) {
	if h, ok := w.r.host.(NavigationHost); ok {
		return h.OnNavigation(p)
	}
	return expr.Vec3{}, false
}

// Pawns are the bodies of the match.
// PlayersHost is a host that lists the match's players who have not left, as their entities (the controllers), in the order
// they joined: STUConfigVarGameParticipantsList in a map object's graph (the gallery 265F n25 targets them), as the mode's world answers it. A host
// that is not one leaves the class null.
type PlayersHost interface {
	Players() []uint32
}

// BodiesHost is a host that lists the bodies of the match's players (STUConfigVarGameParticipantsBodyList in a map object's
// graph, stock 0xce2e40 walks the player-info components), as the mode's world and a body's graphs answer it (modescript
// classBodies): a training or admin bot holds no player's slot, so it is not in the list. The setup's guard 0xBF9 tells every
// body of the list that stands outside its area 0x5D1 every 1.5 s; with the bots in the list an admin bot put in front of the
// attackers' room was sent back before a Death Blossom could reach it. A host that is not one answers the list from its Pawns.
type BodiesHost interface {
	PlayerBodies(hero bool) []uint32
}

// PoolsHost is a host that gives the health component (51) of an entity the match runs combat for (a player's body, a
// training bot): the pool getters of a map object's graph (driver.IsPoolClass). An entity it does not know stays null.
type PoolsHost interface {
	Pools(entity uint32) (driver.Pools, bool)
}

// HardPointHost is a host that places a hard point of an entity's model in the world (STUConfigVarGetEntityHardPointPosition in a map object's graph:
// 0C2C asks the hard points of the objects it carries, 0C55 the players' bodies'); a host that is not one leaves it null.
type HardPointHost interface {
	HardPoint(entity uint32, node uint64) ([3]float64, bool)
}

func (w *world) Pawns() []runtime.Pawn {
	if h, ok := w.r.host.(PawnHost); ok {
		return h.Pawns()
	}
	return nil
}

// MapEntityHost is a host that lists the map's objects that stand, with their tags and places.
type MapEntityHost interface {
	MapEntities() []runtime.Pawn
}

// MapEntities implements runtime.MapEntityFinder through the host.
func (w *world) MapEntities() []runtime.Pawn {
	if h, ok := w.r.host.(MapEntityHost); ok {
		return h.MapEntities()
	}
	return nil
}

// FlagHost is a host that knows the filter flags of the match's bodies.
type FlagHost interface {
	WithFlags(mask uint32) []uint32
	FlagsOf(entity uint32) uint32
}

var _ runtime.FlagDirectory = (*world)(nil)

func (w *world) WithFlags(mask uint32) []uint32 {
	if h, ok := w.r.host.(FlagHost); ok {
		return h.WithFlags(mask)
	}
	return nil
}

func (w *world) FlagsOf(entity uint32) uint32 {
	if h, ok := w.r.host.(FlagHost); ok {
		return h.FlagsOf(entity)
	}
	return 0
}

func (w *world) Tagged(tag uint64) []uint32 {
	if h, ok := w.r.host.(DirectoryHost); ok {
		return h.Tagged(tag)
	}
	return nil
}

func (w *world) TagsOf(entity uint32) (map[uint64]bool, bool) {
	if h, ok := w.r.host.(DirectoryHost); ok {
		return h.TagsOf(entity)
	}
	return nil, false
}

// The route of a moving object (a payload).
func (w *world) RouteLength() float32 {
	if w.r.route == nil {
		return 0
	}
	return w.r.route.Path.Length()
}

// PhaseDistance implements runtime.RouteWorld: a phase ends where the table says, and starts where the nearest phase before it that
// has an end ended (0: the route's start). A Hybrid's phase 0 has no end here, as its control point is not on the route; the length of
// the route must not stand in for it.
func (w *world) PhaseDistance(phase int, end bool) (float32, bool) {
	if end {
		d, known := w.r.ends[phase]
		return d, known
	}
	before, start := -1, float32(0) // a phase number under 0 is none
	for p, d := range w.r.ends {
		if p > before && p < phase {
			before, start = p, d
		}
	}
	return start, true
}

// phaseClass is the answer of STUConfigVarGetParametricMoverInfo (STUConfigVarGetParametricMoverInfo {m_checkpointID, m_progress, m_infoType}) for a
// phase and a mode. The class is server-only (no client evaluator: kb classes.csv stock_class "data"), so its modes come from its
// uses. Modes 0 and 1 are a phase's end and start distance (payload.md). Modes 2, 3 and 4 are the mover's place, yaw and pitch at
// m_progress, a fraction of the route's length: the cart's graph 0x1225 n236 writes them into #8041, #8039 and #8040, the vars its
// n119/n120/n121 fill with its own STUConfigVarGetEntityPosition, STUConfigVarGetEntityYaw and STUConfigVarGetEntityPitch, and the progress it gives (#7879) is a fraction
// of the length (n130: (#7879 + the phase's start) / #7583 the length, at most 1; n242: #7926 = start / length plus #8436). The
// CreateEntity n117 makes 0x15F5 at #8041 after them (the 0x91A restart). INFERRED from those uses; the yaw and pitch are the
// route's frame there as Runner.Turned gives it.
func (w *world) phaseClass(phase, mode int, progress expr.Value) expr.Value {
	if mode >= 2 && mode <= 4 && w.r.route != nil && progress != nil {
		at, tangent := w.r.poseAt(float32(expr.Float(progress)) * w.r.route.Path.Length())
		switch mode {
		case 2:
			return expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}
		case 3:
			return yawOfRotation(w.r.frame(tangent))
		default:
			return pitchOfRotation(w.r.frame(tangent))
		}
	}
	if mode != 0 && mode != 1 {
		w.Warn.Once(fmt.Sprintf("phasedistance%d", mode), "the phase distance class STUConfigVarGetParametricMoverInfo has a mode %d, which the server does not answer", mode)
		return nil
	}
	d, ok := w.PhaseDistance(phase, mode == 0)
	if !ok {
		return nil
	}
	return expr.F32(float64(d))
}

// PhaseEnds implements runtime.RouteWorld: the ends by ascending phase number, which is the number the graph writes and need not be
// their order along the route.
func (w *world) PhaseEnds() []float32 {
	out := make([]float32, 0, len(w.r.ends))
	for _, number := range slices.Sorted(maps.Keys(w.r.ends)) {
		out = append(out, w.r.ends[number])
	}
	return out
}

func (w *world) RouteEvents() []runtime.RouteEvent { return w.r.events }

// RoundStart implements runtime.RouteWorld: a value the movement states did not write themselves (WroteDistance) is the graph's.
// A value the graph wrote (where the round places the entity) starts the event floor again (runtime.RouteEventFloor): a new
// round's walk is held only by the waypoints it passes itself.
func (w *world) RoundStart(seen float32) float32 {
	if !w.r.wroteSet || seen != w.r.wrote {
		w.r.roundStart, w.r.eventFloor = seen, 0
		w.r.eventPassed = false
	}
	return w.r.roundStart
}

// PassedEvent implements runtime.RouteEventFloor.
func (w *world) PassedEvent(distance float32) {
	w.r.eventFloor = max(w.r.eventFloor, distance)
	w.r.eventPassed = true
}

// EventFloor implements runtime.RouteEventFloor.
func (w *world) EventFloor() (float32, bool) { return w.r.eventFloor, w.r.eventPassed }

// WroteDistance implements runtime.RouteWorld: RoundStart tells the states' own writes by it.
func (w *world) WroteDistance(distance float32) { w.r.wrote, w.r.wroteSet = distance, true }

func (w *world) Distance() float32 { return w.r.moved }

func (w *world) Advance(distance float32) { w.r.moved = distance }

// ResetRoute puts the object back at the start of its route: the next route state starts from there.
func (w *world) ResetRoute() { w.ResetRouteTo(0) }

// ResetRouteTo implements runtime.RouteRestarter: the object starts again at distance (the payload's checkpoint after a 0x91A
// restart, 0x1225 n103). The checkpoint is the round's floor from there (runtime.RouteEventFloor), as one passed on the walk is.
func (w *world) ResetRouteTo(distance float32) {
	distance = max(distance, 0)
	w.r.moved, w.r.reset, w.r.resetTo, w.r.eventFloor = distance, true, distance, distance
	w.r.eventPassed = distance > 0
}

// ResetDistance implements runtime.RouteRestarter.
func (w *world) ResetDistance() float32 { return w.r.resetTo }

// previousCheckpoints is the answer of STUConfigVarGetParametricMoverPreviousCheckpoints (STUConfigVarGetParametricMoverPreviousCheckpoints {m_parametricMover,
// m_currentCheckpoint}): the event waypoints of the mover's route at or before the distance m_currentCheckpoint, in route order.
// The class is server-only (no client record, configvar.go NoRecordClasses), so its meaning comes from its one use: the cart's
// graph 0x1225 n261 asks it with #12648, the distance n103 restarts the cart at (resetRoute), and sends each entity it lists
// 0xB3A (n263), which a waypoint's graph 0x121E answers (n11 -> n10) with the 0x938 it gives a cart that reaches it (n0 0x070
// -> n1 -> n3 -> n10): the cart's door and spawn tag lists (#12580/#12582, n185-n192) as they stood at the restart's place.
// At, not only before: a walk there passes a waypoint at that distance (the route state's <=), and the restarted state skips
// it so (pathFollow.restart), so a waypoint left out at the boundary would never answer. The waypoints after it, in the
// restarted phase, are passed again by the walk. INFERRED from the graphs; nil for a mover that is not this object.
func (w *world) previousCheckpoints(cfg expr.Config, instance *runtime.Instance) expr.Value {
	if instance == nil || w.r.route == nil || expr.ToEntity(instance.Evaluate(cfg["m_parametricMover"], nil)) != w.r.Entity() {
		return nil
	}
	at := float32(expr.Float(instance.Evaluate(cfg["m_currentCheckpoint"], nil)))
	out := expr.Array{}
	for _, e := range w.r.events {
		if e.Distance <= at {
			out = append(out, expr.Entity{ID: e.Entity})
		}
	}
	return out
}

// TakeJump implements runtime.RouteJumper: the distance JumpRoute asked for, once.
func (w *world) TakeJump() (float32, bool) {
	d, jump := w.r.jumpTo, w.r.jump
	w.r.jump = false
	return d, jump
}

// TakeReset reports whether a reset is waiting for the next route state, and takes it.
func (w *world) TakeReset() bool {
	reset := w.r.reset
	w.r.reset = false
	return reset
}

func (w *world) AddTags(entity uint32, tags []uint64) {
	if w.r.host != nil {
		w.r.host.AddTags(w.r, entity, tags)
	}
}

func (w *world) RemoveTags(entity uint32, tags []uint64) {
	if w.r.host != nil {
		w.r.host.RemoveTags(w.r, entity, tags)
	}
}

// RaiseSignal, RefreshSignal and LowerSignal implement nodes.Signals through the host: the target is the world, or another entity (the
// mode entity, for its settings).
func (w *world) RaiseSignal(target uint32, d runtime.Delivery) {
	w.signal(target, nodes.SignalUp, d)
}

func (w *world) RefreshSignal(target uint32, d runtime.Delivery) {
	w.signal(target, nodes.SignalRefresh, d)
}

func (w *world) LowerSignal(target uint32, d runtime.Delivery) {
	w.signal(target, nodes.SignalDown, d)
}

func (w *world) signal(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	if w.r.host != nil {
		w.r.host.Signal(w.r, target, change, d)
	}
}

// PassesEntryFilter implements runtime.EntryFilterer: only the filter's conditions are tested, as in the mode's world, for neither words
// nor tags are known here.
func (w *world) PassesEntryFilter(inst *runtime.Instance, filter data.Object, sender uint32) bool {
	return driver.PassesEntryFilter(inst, filter, sender, nil, nil)
}

// Ruleset is the mode's value of a rule, or the one the match changed it to.
func (w *world) Ruleset(key int) expr.Value {
	if value, ok := w.r.rules[key]; ok {
		return value
	}
	return w.BaseWorld.Ruleset(key)
}

func (w *world) Position(entity uint32) expr.Vec3 {
	at, _ := w.Stands(entity)
	return at
}

var _ nodes.Placer = (*world)(nil)

// Stands implements nodes.Placer: where the object itself is, or a body of the match (a flag's carrier); false for another entity.
func (w *world) Stands(entity uint32) (expr.Vec3, bool) {
	if entity == w.r.Entity() {
		p, _, _ := w.r.Pose()
		return expr.Vec3{X: p[0], Y: p[1], Z: p[2]}, true
	}
	for _, p := range w.Pawns() {
		if p.Entity == entity {
			return p.Position, true
		}
	}
	if h, ok := w.r.host.(PlaceHost); ok { // another object, a static one, a map point (a flag asks where its stand is)
		if at, known := h.PlaceOf(entity); known {
			return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, true
		}
	}
	return expr.Vec3{}, false
}

// PlaceHost is a host that knows where the entities of the match stand besides the bodies: the other objects, the static ones, the
// map's points. After LeSqueed's vm-casc-parser commit ecebf592 (mapobjs/world.go PlaceHost).
type PlaceHost interface {
	PlaceOf(entity uint32) ([3]float64, bool)
}

// MoveHost is a host that puts the entities it places (PlaceHost) elsewhere when an object's graph teleports one: false when it does
// not place the entity or does not move it (an object on a route).
type MoveHost interface {
	MoveTo(entity uint32, to [3]float64) bool
}

// Teleport implements nodes.Placer for the object itself, off a route: it is put at the place (Capture the Flag's flag back at
// its base, 0xCDE's TeleportTo states). After LeSqueed's vm-casc-parser commit ecebf592 (mapobjs/world.go Teleport).
//
// Another entity is put there by the host when it places it (MoveHost): Capture the Flag's flag moves its capture zone, the map
// entity in #8583, to the sudden-death base #8549 (0xCDE n287 and n359, TeleportTo with m_target #8583) before its carried state
// measures the carrier's distance to that zone (n22: dist(owner, #8583) < 2.5 -> n24 captured); left where it was, a sudden-death
// capture never scored.
func (w *world) Teleport(entity uint32, to expr.Vec3) bool {
	if entity != w.r.Entity() {
		if h, ok := w.r.host.(MoveHost); ok {
			return h.MoveTo(entity, [3]float64{to.X, to.Y, to.Z})
		}
		return false
	}
	if w.r.route != nil {
		return false
	}
	w.r.Position = [3]float64{to.X, to.Y, to.Z}
	return true
}

// HeroImage implements runtime.HeroImages through the host (expr.HeroImages).
func (w *world) HeroImage(hero, key uint64) (uint64, bool) {
	if h, ok := w.r.host.(runtime.HeroImages); ok {
		return h.HeroImage(hero, key)
	}
	return 0, false
}

// HeroBody implements runtime.HeroRoster through the host (expr.HeroRoster).
func (w *world) HeroBody(hero uint64) (uint64, bool) {
	if h, ok := w.r.host.(runtime.HeroRoster); ok {
		return h.HeroBody(hero)
	}
	return 0, false
}

// RosterHeroes implements runtime.HeroRoster through the host.
func (w *world) RosterHeroes() (expr.Array, bool) {
	if h, ok := w.r.host.(runtime.HeroRoster); ok {
		return h.RosterHeroes()
	}
	return nil, false
}

// Native answers the config classes the objects' graphs read about the world: STUConfigVarGetEntityPosition, an entity's position, and
// STUConfigVarGetMasterEntity, the game mode's settings, which are the mode entity: the client finds them as the first entity with the mode
// component (ModeEntity_First, 0xcdd340 through 0xd0a0a0); without a mode entity the class has no answer, as in the bodies' world.
// What a condition reads of a body (its team, its place, whether it is in a volume) is answered by the QueryHost's world, the one the
// bodies' searches use.
func (w *world) Native(cfg expr.Config, instance *runtime.Instance) expr.Value {
	if value, known := w.healthNative(cfg, instance); known {
		return value
	}
	switch class, _ := cfg["$"].(string); class {
	case "STUConfigVarGetEntityPosition":
		return w.Position(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)))
	case "STUConfigVarGetEntityFacingVector":
		// the facing of a placed entity: the computer 0x265F gives its spawn point's (0x3992, n6 0x27A) to Create Dummy Bot;
		// the cart's own (0x1225 n286, message 0xC49's 0x092) is its route's frame
		if facing, ok := w.facingOf(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))); ok {
			return facing
		}
	case "STUConfigVarGetEntityYaw", "STUConfigVarGetEntityPitch":
		// the yaw and pitch of a placed entity: the cart's own turn the entity its CreateEntity 0x1225 n117 makes is given (#8039
		// n120/n128, #8040 n121/n127); a body is the query world's (below)
		entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
		angle := w.pitchOf
		if class == "STUConfigVarGetEntityYaw" {
			angle = w.yawOf
		}
		if v, ok := angle(entity); ok {
			return v
		}
	case "STUConfigVarIsBreakableAtFullHealth": // the Black Forest spawner makes its door again when this is false
		if h, ok := w.r.host.(BreakableHost); ok {
			if full, known := h.AtFullHealth(expr.ToEntity(instance.Evaluate(cfg["m_breakableEntity"], nil))); known {
				return full
			}
		}
	case "STUConfigVarGetMasterEntity":
		if w.r.mode == 0 {
			return nil
		}
		return expr.Entity{ID: w.r.mode}
	case "STUConfigVarGetParametricMoverTotalDistance": // the length of the entity's route
		return expr.F32(float64(w.RouteLength()))
	case "STUConfigVarGetParametricMoverInfo": // the distance where a phase ends (m_infoType 0) or starts (1); 2, 3, 4: the place, yaw, pitch at m_progress
		return w.phaseClass(expr.Int(instance.Evaluate(cfg["m_checkpointID"], nil)), expr.Int(instance.Evaluate(cfg["m_infoType"], nil)),
			instance.Evaluate(cfg["m_progress"], nil))
	case "STUConfigVarGetParametricMoverPreviousCheckpoints": // the mover's checkpoints up to a distance
		if v := w.previousCheckpoints(cfg, instance); v != nil {
			return v
		}
	case "STUConfigVarGetAutoBalanceScalar": // the slope reading: a cart on a route reads 0.5, the flat (as menkai reads the payload's graph)
		return expr.F32(0.5)
	case "STUConfigVarGameParticipantsBodyList": // the bodies of the match's players (BodiesHost), never a training or admin bot's
		if h, ok := w.r.host.(BodiesHost); ok {
			hero := instance != nil && expr.Truthy(instance.Evaluate(cfg["m_alwaysGetPrimaryBody"], nil))
			all := expr.Array{}
			for _, e := range h.PlayerBodies(hero) {
				all = append(all, expr.Entity{ID: e})
			}
			return all
		}
		var all expr.Array
		for _, p := range w.Pawns() {
			all = append(all, expr.Entity{ID: p.Entity})
		}
		return all
	case "STUConfigVarGetEntityHardPointPosition":
		// where a hard point of an entity's model is (CODE 0xCF5440 -> 0xD19970 -> posed 0xD21470, as driver.BodyWorld answers
		// it): the evaluator is the class's own, so a map object's graph reads it as a body's does; no write for an entity the
		// client does not hold or whose model lacks the node
		if h, ok := w.r.host.(HardPointHost); ok && instance != nil {
			entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
			if hp, isAsset := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset); isAsset {
				if at, found := h.HardPoint(entity, hp.GUID); found {
					return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}
				}
			}
		}
	case "STUConfigVarGameParticipantsList": // every player of the match, as their controllers (modescript classAllPlayers)
		if h, ok := w.r.host.(PlayersHost); ok {
			all := expr.Array{}
			for _, e := range h.Players() {
				all = append(all, expr.Entity{ID: e})
			}
			return all
		}
	case expr.FilterClass:
		if pass, known := w.selfFilter(cfg, instance); known { // a word the host does not know: its dead bit alone
			return pass
		}
	}
	if h, ok := w.r.host.(QueryHost); ok {
		world := h.Query()
		if v, known := query.Native(world, cfg, query.InstanceAsker(world, instance)); known {
			return v // the answer the bodies' world gives
		}
	}
	return w.BaseWorld.Native(cfg, instance)
}

// EntityVar is another entity's variable as the host holds it. The mode entity answers only the variables it holds (the client's
// member 0x1B80C30 has no ruleset step, modescript.World.EntityVar): Capture the Flag's flag reads its rule 0x6CC5 bare (0xCDE),
// which reads false unless the card sets it.
func (w *world) EntityVar(entity uint32, id int) expr.Value {
	if entity != w.r.Entity() && w.r.host != nil {
		if v := w.r.host.EntityVar(w.r, entity, id); v != nil {
			return v
		}
	}
	return w.BaseWorld.EntityVar(entity, id)
}

// PollsEntityVars makes a state of an object's graph that reads another entity's variable read it again every update, as the mode's
// world does (modescript.World.PollsEntityVars): another entity's variable is no variable of this component, so nothing wakes the
// state when it changes. A capture ring's wait (0xB78 n45: #sender.id(99), the point's captured flag, 0 until the capture completes)
// is such a state: unpolled, it never saw the flag turn and the capture's Play effect (n28, its sounds) never ran.
func (w *world) PollsEntityVars() bool { return true }

// SendMessage gives a message to another entity, through the host.
func (w *world) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	if w.r.host != nil {
		w.r.host.Send(w.r, target, message, params, sender)
	}
}

type exclusivePickupHost interface {
	ExclusivePickupOwner(*Runner) uint32
}

func (w *world) PickupOn(entity uint32, key *runtime.State, centre expr.Vec3, radius float64, team, kind int) {
	r := w.r
	if _, ok := r.volumes[key]; !ok {
		r.order = append(r.order, key)
	}
	var owner uint32
	if host, ok := r.host.(exclusivePickupHost); ok && team >= 0 {
		owner = host.ExclusivePickupOwner(r)
	}
	r.volumes[key] = volume{centre: centre, radius: radius, team: team, kind: kind, owner: owner}
	r.pickup, r.hasPickup = r.volumes[key], true
}

func (w *world) PickupOff(entity uint32, key *runtime.State) {
	r := w.r
	delete(r.volumes, key)
	r.order = slices.DeleteFunc(r.order, func(k *runtime.State) bool { return k == key })
}

// EntityMakingHost gives created entities their own authored components.
type EntityMakingHost interface {
	MakeObjectEntity(r *Runner, request nodes.Making) (uint32, bool)
}

func (w *world) MakeEntity(request nodes.Making) (uint32, bool) {
	r := w.r
	if host, ok := r.host.(EntityMakingHost); ok {
		id, made := host.MakeObjectEntity(r, request)
		if made {
			r.spawned = append(r.spawned, id)
		}
		return id, made
	}
	return w.SpawnEntity(request.Maker, request.Definition, request.Position)
}

func (w *world) ReleaseEntity(maker, entity uint32) {
	w.RemoveEntity(maker, entity)
}

func (w *world) SpawnEntity(owner uint32, definition uint64, position expr.Vec3) (uint32, bool) {
	r := w.r
	if r.host == nil {
		return 0, false
	}
	id, ok := r.host.SpawnEntity(r, definition, [3]float64{position.X, position.Y, position.Z})
	if ok {
		r.spawned = append(r.spawned, id)
	}
	return id, ok
}

// TurnHost is a host that turns the entities it made for an object (SpawnEntity): a CreateEntity state's m_rotationYaw.
type TurnHost interface {
	TurnSpawned(r *Runner, entity uint32, rotation [4]float64)
}

// TurnSpawned implements nodes.SpawnTurner through the host.
func (w *world) TurnSpawned(owner, entity uint32, rotation [4]float64) {
	if h, ok := w.r.host.(TurnHost); ok {
		h.TurnSpawned(w.r, entity, rotation)
	}
}

func (w *world) RemoveEntity(owner, entity uint32) {
	r := w.r
	if r.host != nil {
		r.host.RemoveEntity(r, entity)
	}
	r.spawned = slices.DeleteFunc(r.spawned, func(id uint32) bool { return id == entity })
}

func (w *world) ModifyHealth(target, instigator uint32, amount float64, _ bool) {
	if target == w.r.Entity() && w.r.ScriptHealth(amount) {
		return
	}
	if w.r.host != nil {
		w.r.host.Heal(w.r, target, amount)
	}
}

// OtherDestroyer is a host that takes away an entity an object's graph destroys that is not the object itself: Retribution's
// zone 0x14D4 (placeable 1406) destroys the mission's units and vehicles outside its area on 0xA79 (n5/n6 -> n8 -> n13 -> n10).
type OtherDestroyer interface {
	DestroyOther(r *Runner, entity uint32)
}

// DestroyEntity takes the object away, when it is the object's own graph that asks; another entity goes to the host
// (OtherDestroyer).
func (w *world) DestroyEntity(owner, entity uint32) {
	r := w.r
	if entity != r.Entity() {
		if h, ok := r.host.(OtherDestroyer); ok && entity != 0 {
			h.DestroyOther(r, entity)
		}
		return
	}
	if r.Gone {
		return
	}
	r.Gone = true
	r.volumes, r.order = map[*runtime.State]volume{}, nil
	if r.host != nil {
		r.host.RemoveObject(r)
	}
}

// DummyBotHost is a host that makes and takes away the dummy bots an object's graphs ask for (the Practice Range's training
// partner computer 0x265F). Without one none is made.
type DummyBotHost interface {
	CreateDummyBot(r *Runner, bot nodes.DummyBot) (uint32, bool)
	DestroyDummyBot(r *Runner, team, slot int)
}

var _ nodes.DummyBotWorld = (*world)(nil)

// CreateDummyBot implements nodes.DummyBotWorld through the host.
func (w *world) CreateDummyBot(owner uint32, bot nodes.DummyBot) (uint32, bool) {
	if h, ok := w.r.host.(DummyBotHost); ok {
		return h.CreateDummyBot(w.r, bot)
	}
	return 0, false
}

// DestroyDummyBot implements nodes.DummyBotWorld through the host.
func (w *world) DestroyDummyBot(owner uint32, team, slot int) {
	if h, ok := w.r.host.(DummyBotHost); ok {
		h.DestroyDummyBot(w.r, team, slot)
	}
}

// DeadBit is the filter word's kind bit of a dead entity: the graphs' filters ask for it to find the dead (Resurrect's 0xCA: kind
// 1, all of 0x10, an ally) and refuse it to keep the living (the Elimination's, the health root's: none of 0x10). From main.
const DeadBit = 0x10

// selfFilter answers whether an object with no kind bits (whose word the match's facts leave unknown, objectFacts) passes an entity
// filter (STUConfigVarGetEntityPassesFilter) that asks only the masks of its own filter word: the dead bit while it is Dead, and nothing else (a target
// block's 0xB5C waits for its own death so; from main). false, false for an object with kind bits, a filter on another entity or
// one that asks more (tags, a condition).
func (w *world) selfFilter(cfg expr.Config, instance *runtime.Instance) (pass, known bool) {
	if w.r.Kind != 0 || expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)) != w.r.Entity() {
		return false, false
	}
	filter := data.Obj(cfg["m_filter"])
	_, tags, masksRead, restRead := runtime.FilterParts(filter)
	if !masksRead || !restRead || tags != [3]any{} || filter["m_condition"] != nil {
		return false, false
	}
	word := uint64(0)
	if w.r.Dead {
		word = DeadBit
	}
	self := w.r.Entity()
	pass, _ = driver.FilterTest{Asker: self, Word: func(uint32) (uint64, bool) { return word, true }}.Masks(filter, self)
	return pass, true
}

var _ runtime.MaskTester = (*world)(nil)

// PassesMasksOf implements runtime.MaskTester: the client's mask test of a candidate for the asking entity, the object (query.Masks on the facts the
// host's query world has: the candidate's word and gate, Entity_IsHostile of the two parties), which the object's TrackTargets and
// tag specs ask (p110_word3). Not settled without a query host or for an asker or a candidate it has no facts of.
func (w *world) PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool) {
	return w.passesMasksOf(filter, nil, asker, candidate)
}

var _ runtime.MaskReader = (*world)(nil)

// PassesReadMasksOf implements runtime.MaskReader: PassesMasksOf of a filter whose masks are read (runtime.FilterMasks), as a list
// asks it of each candidate.
func (w *world) PassesReadMasksOf(filter data.Object, masks [6]uint64, asker, candidate uint32) (pass, settled bool) {
	return w.passesMasksOf(filter, &masks, asker, candidate)
}

// passesMasksOf is PassesMasksOf, of the filter's masks read where read is not nil (query.MasksAs).
func (w *world) passesMasksOf(filter data.Object, read *[6]uint64, asker, candidate uint32) (pass, settled bool) {
	h, ok := w.r.host.(QueryHost)
	if !ok {
		return false, false
	}
	qw := h.Query()
	facts, known := qw.Facts(candidate)
	askerFacts, askerKnown := qw.Facts(asker)
	if !known || !askerKnown {
		// an object the query world has no facts of (no kind bits, no pickup) keeps the team its graph gave it (TeamWorld) in
		// the words-only reading
		return false, false
	}
	return query.MasksAs(qw, filter, read, facts, asker, askerFacts) // not query.Masks: it would read the asker's facts again
}

// WorldType is the type of a map object's world (the world census of package script/census reads its methods).
func WorldType() reflect.Type { return reflect.TypeOf((*world)(nil)) }
