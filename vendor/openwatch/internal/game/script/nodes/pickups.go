// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"maps"
	"math"
	"slices"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The three state classes of the health pack's graph (0x46) that reach into the match. Each does something only in a
// world that implements the interface it asks for: the hero bodies' worlds implement none of them but the making and
// destroying of entities (entities.go), so a hero graph with a ModifyHealth (most of them) runs as before; the match's
// combat reads those states itself.

// PickupWorld is a world that keeps the pickup volumes of its entities, for the finders (STUStatescriptStateTrackRegisteredItems) of the bodies to
// ask which one they touch.
type PickupWorld interface {
	// PickupOn registers the volume of a state of the entity's graph: a sphere at centre, of a team (-1: any) and a kind.
	PickupOn(entity uint32, key *runtime.State, centre expr.Vec3, radius float64, team, kind int)
	// PickupOff removes it.
	PickupOff(entity uint32, key *runtime.State)
}

// EntitySpawner is a world that makes the entities a CreateEntity state asks for (a pad's visible pack). An EntityMaker
// world is asked instead when it is one.
// SpawnTurner is an EntitySpawner world that turns an entity it made (a CreateEntity state's m_rotationYaw): rotation is a
// quaternion (x, y, z, w).
type SpawnTurner interface {
	TurnSpawned(owner, entity uint32, rotation [4]float64)
}

type EntitySpawner interface {
	// SpawnEntity makes the entity of the definition at position, for the entity whose graph asked, and returns its id.
	SpawnEntity(owner uint32, definition uint64, position expr.Vec3) (uint32, bool)
	// RemoveEntity takes it away again, when the state that made it ends.
	RemoveEntity(owner, entity uint32)
}

// HealthModifier is a world that applies the health a ModifyHealth state gives.
type HealthModifier interface {
	// ModifyHealth gives target amount health (a negative amount is damage); instigator is the entity that did it. lethal is
	// the package's m_evenIfInvincible: the change passes a StateInvincible and a StateUnkillable (the Workshop's Kill 0x1482 n1
	// sets it, its Damage 0x1483 n0 does not).
	ModifyHealth(target, instigator uint32, amount float64, lethal bool)
}

// HealthSetter is a world that sets an entity's pools together to an amount (STUStatescriptActionSetHealth).
type HealthSetter interface {
	SetHealth(entity uint32, amount float64) bool
}

// EntityDestroyer is a world that takes away the entity a DestroyEntity action names.
type EntityDestroyer interface {
	// DestroyEntity takes the entity away, for the entity whose graph asked.
	DestroyEntity(owner, entity uint32)
}

// PickupFinder is a world that tells which pickup a body touches: the body's own graph asks it.
type PickupFinder interface {
	// PickupFor is the entity of the pickup of the kind that the body touches; false for none.
	PickupFor(body uint32, kind int) (uint32, bool)
}

func registerPickups(r *runtime.Registry) {
	r.Handler(destroyEntity, "STUStatescriptActionDestroyEntity")
	r.Handler(setHealth, "STUStatescriptActionSetHealth")
	r.State(func(s *runtime.State) runtime.Hooks { return &pickupFinderState{Base: runtime.Base{State: s}} }, "STUStatescriptStateTrackRegisteredItems")
	r.State(func(s *runtime.State) runtime.Hooks { return &pickupVolume{Base: runtime.Base{State: s}} }, "STUStatescriptStateRegisterTrackItem")
	r.State(func(s *runtime.State) runtime.Hooks { return &createEntityState{Base: runtime.Base{State: s}} },
		"STUStatescriptStateCreateEntity")
	r.State(func(s *runtime.State) runtime.Hooks { return &modifyHealthState{Base: runtime.Base{State: s}} },
		"STUStatescriptStateModifyHealth")
}

// pickupVolume is STUStatescriptStateRegisterTrackItem, server-only: while it is on, a sphere (m_radius) at m_location that a body's pickup
// finder can touch. m_optFriendlyTeam is its team (the owner's team, -1 for none), m_itemType its kind. Read from graph 0x46
// (radius 0.7, centre 0.5 m above the pad).
type pickupVolume struct{ runtime.Base }

func (p *pickupVolume) OnBegin() { p.register() }

// The volume must also refresh when the hack expires and unsets its owner.
func (p *pickupVolume) DependencyChanged() { p.register() }

// Reentry reads the volume again: 0x46 n11 begins n12 when the pack's owner #0x18FC changes, while n12 is on, and its team is
// what depends on it (a hack makes the pack its hacker's team's). HYPOTHESIS that a begin while on re-reads: the class is not in
// the client, and without it the plug would do nothing and a hacked pack would stay everyone's.
func (p *pickupVolume) Reentry() { p.register() }

func (p *pickupVolume) register() {
	world, ok := p.Inst.Comp.World.(PickupWorld)
	if !ok {
		return
	}
	centre, _ := p.EvalField("m_location", false).(expr.Vec3)
	radius := expr.Float(p.EvalField("m_radius", false))
	team := -1
	if value := p.EvalField("m_optFriendlyTeam", true); value != nil {
		team = expr.Int(value)
	}
	kind := data.Int(data.Obj(p.Field("m_itemType"))["m_itemType"])
	world.PickupOn(p.Inst.Comp.Entity, p.State, centre, radius, team, kind)
}

func (p *pickupVolume) OnEnd(finished bool) {
	if world, ok := p.Inst.Comp.World.(PickupWorld); ok {
		world.PickupOff(p.Inst.Comp.Entity, p.State)
	}
}

// createEntityState is STUStatescriptStateCreateEntity: while it is on, the entity m_entityDef names exists at
// m_position; its id goes to m_out_entity (the pack's visible body, 0x26), where the next node finds it to play its graph.
// An EntityMaker world makes it as it makes a Pet's (entities.go); an EntitySpawner world, the pad's, as below.
type createEntityState struct {
	runtime.Base
	made  uint32
	maker bool // made by an EntityMaker
}

func (c *createEntityState) OnBegin() {
	_, c.maker = c.Inst.Comp.World.(EntityMaker)
	if c.maker {
		c.made, _ = makeEntity(c.Inst, c.Node, c.State)
		return
	}
	spawner, ok := c.Inst.Comp.World.(EntitySpawner)
	if !ok {
		return
	}
	asset, isAsset := c.EvalField("m_entityDef", false).(expr.Asset)
	if !isAsset {
		return
	}
	// m_position is a place (the cart's 0x1225 n117: #8041, its own STUConfigVarGetEntityPosition by n119/n129/n251) or an entity whose place it
	// is (a pad's 0x26: its owner). Read as an entity alone, a place named no entity and the cart's entity 0x15F5 (graph 0xC4F:
	// effect 0x1A4C on itself) was made at the world's origin.
	at, isPlace := c.EvalField("m_position", false).(expr.Vec3)
	if !isPlace {
		at = c.Inst.Comp.World.Position(expr.ToEntity(c.EvalField("m_position", false)))
	}
	id, made := spawner.SpawnEntity(c.Inst.Comp.Entity, asset.GUID, at)
	if !made {
		return
	}
	c.made = id
	if turner, ok := c.Inst.Comp.World.(SpawnTurner); ok {
		// CODE: the client's creation (from the state's begin, which passes the record's +0xe8 m_entityDef,
		// +0xf8 m_position, +0x100 m_scale, +0x108 m_rotationYaw and +0x188 m_out_entity, never +0x110 m_rotationPitch) turns
		// the entity m_rotationYaw (m_rotationYaw, 0 when null) RADIANS about up: (0, sin a/2, 0, cos a/2). The cart's 0x1225 n117
		// gives it #8039, which n120/n128/n236 fill in degrees (STUConfigVarGetEntityYaw, STUConfigVarGetParametricMoverInfo mode 3), radians all the same; its
		// m_rotationPitch -#8040 the client does not read. Before, the entity took its maker's placed rotation.
		a := 0.0
		if turn := c.Field("m_rotationYaw"); turn != nil {
			a = expr.Float(c.EvalField("m_rotationYaw", false))
		}
		turner.TurnSpawned(c.Inst.Comp.Entity, id, [4]float64{0, math.Sin(a / 2), 0, math.Cos(a / 2)})
	}
	if target, has := expr.Lvalue(c.Field("m_out_entity")); has {
		c.Inst.Write(target, true, expr.Entity{ID: id})
	}
}

func (c *createEntityState) OnEnd(finished bool) {
	if c.made == 0 {
		return
	}
	if c.maker {
		releaseEntity(c.Inst, c.made)
	} else if spawner, ok := c.Inst.Comp.World.(EntitySpawner); ok {
		spawner.RemoveEntity(c.Inst.Comp.Entity, c.made)
	}
	c.made = 0
}

// PackageModifier is a world that gives the health change of a ModifyHealth state as the state's package whole: the
// amount, the loadout and tags, the aura, as the combat's hit definition reads it (m_modifyHealth). A world that is one
// is asked for the targets m_healthPoolOwner names, once each, or over time (m_overTimeSeconds); a HealthModifier world is asked for
// the amount as before, and a world that is neither ignores the state.
type PackageModifier interface {
	// ModifyPackage gives target the package modify names, scaled by scale (1 for the whole of it; the part of a
	// period that passed for a state that gives it over time). The state is the one that gives it: its instance, its
	// component's entity and the aura it is in are the credit's source.
	ModifyPackage(s *runtime.State, modify data.Object, target uint32, scale float64)
	// ModifiesPackages reports whether the world gives packages at all: a world that has no one to give them to (the
	// match has not wired it) is treated as one that is not a PackageModifier, so its states run as they did before.
	ModifiesPackages() bool
}

// PackagePusher is a HealthModifier world that also gives each target the push its package names (the knockback fields of
// STUStatescriptModifyHealth: the record builds, CODE). The game mode entity's world is one: its server-only states push
// the players, as Retribution's breach blast 0x105C n189 throws back those in its cone (amount 0, push 20, floor 6, one ring of
// 20 m), while its health changes stay the host's script health.
type PackagePusher interface {
	PushPackage(s *runtime.State, modify data.Object, target uint32)
}

// packageModifier is the world of the state as a PackageModifier, when it gives packages; for a state that gives its package over
// its period (spreadOnce), a HealthModifier world gives the parts as amounts (healthShares).
func (m *modifyHealthState) packageModifier() (PackageModifier, bool) {
	if world, ok := m.Inst.Comp.World.(PackageModifier); ok && world.ModifiesPackages() {
		return world, true
	}
	if world, ok := m.Inst.Comp.World.(HealthModifier); ok && m.spreadOnce() {
		return healthShares{world}, true
	}
	return nil, false
}

// healthShares gives the parts of a package through a HealthModifier: the Workshop's Start Damage Over Time (0x1D46 n10) and Start
// Heal Over Time (0x1D49 n22) run on the mode entity, whose world changes health by an amount (issue #689).
type healthShares struct{ HealthModifier }

func (healthShares) ModifiesPackages() bool { return true }

func (h healthShares) ModifyPackage(s *runtime.State, modify data.Object, target uint32, scale float64) {
	amount := expr.Float(s.Evaluate(modify["m_amount"], false)) * scale
	if data.Int(modify["m_behavior"]) != 0 {
		amount = -amount
	}
	h.ModifyHealth(target, expr.ToEntity(s.Evaluate(modify["m_instigator"], false)), amount, expr.Truthy(s.Evaluate(modify[stuname.M_evenIfInvincible], false)))
}

// modifyHealthState is STUStatescriptStateModifyHealth: a health change on the entities m_healthPoolOwner names while it is on.
// In a PackageModifier world it gives m_modifyHealth once each time an entity joins the variable, or, where
// m_overTimeSeconds is set, the package every m_overTimeSeconds seconds, spread over the updates (the data: a regeneration of 20 a
// second has a period of 1 s; a field aura gives 35 * 5 in 4.95 s). That this is the amount's meaning, and not a rate, is not
// verified. A one-shot with a period gives its whole package once over that period (spreadOnce). In a pickup's world it gives
// m_modifyHealth's amount to the one entity at its begin (and its push, in a PackagePusher); the pack's (m_finishStateAfterModification set) gives it once and ends. In any
// other world the state has no effect. A one-shot (once) is over as soon as it has given to the targets that are there at its begin.
type modifyHealthState struct {
	runtime.Base
	done  []uint32           // the entities in the variable that had the package (the state of a PackageModifier world)
	given map[uint32]float64 // the share of the package each entity had of a one-shot over its period (spreadOnce)
	last  int                // ms: the last tick
	began int                // ms: when this activation began
	ahead bool               // a scanned state with an update rate gave its first update at once (Tick)
	// decided is the command frame of a spreadOnce state's last update (rateDue), -1 before its first; paid is the ms
	// through which it has given its package.
	decided, paid int
}

// spreadOnce reports whether the state gives its package once over its period: m_finishStateAfterModification set, no "lasting" flag
// m_loopModification, and a period m_overTimeSeconds. Over the install's 11 such states (the Venom Mine's poison 0x73 n0, the Biotic
// Rifle's aura script 0B95 n0 and n9 and the Biotic Orb's 10B3 n5 among them) each sits in a Wait of its own period (the mine and
// the orb read one variable, 215, for both) or of little more (0B95: 0.5 s in 0.6 s), so the amount is a total and not a rate that
// repeats; the states that have the lasting flag are rates (20 a second, period 1). The flag is the node's, and what it means is
// the server's rule. HYPOTHESIS, as the client has no class for it; refuted by a retail Biotic Rifle hit of 84, which is 70 at
// 0.6 / 0.5.
func (m *modifyHealthState) spreadOnce() bool {
	if _, has := m.periodOf(); !has {
		return false
	}
	return data.Int(m.Field("m_finishStateAfterModification")) != 0 && data.Int(m.Field("m_loopModification")) == 0
}

// lasting reports whether the state is a rate kept while it is on (m_loopModification).
func (m *modifyHealthState) lasting() bool { return data.Int(m.Field("m_loopModification")) != 0 }

// scanned reports whether the state is a lasting one that a TrackTargets state begins in its own subgraph and whose
// targets (m_healthPoolOwner) are that tracker's m_out_Targets: the state begins with the tracker and its first update is
// the tracker's first scan, at the begin (Tick). DATA: of the 54 lasting states with a nonzero rate, 8 sit so (Winston's beam
// 0xFE n37 in n25 on #468, 0x44 n79, 0xA7 n2, 0x1C9 n38, 0x65E n4, 0x1007 n27 and n29, 0x2B72 n7); Moira's beam 0F76
// n50/n51 begins in a BooleanSwitch (n227, n75), Echo's 0x1FBD n22 in a Stack (n106), the healing orb 1102 n0 and the
// health pack 0x79 n0 in no state, and those update on the frames lastingDue picks.
// HYPOTHESIS: that the tracker's scan, not the state, sets the first update; the class has no client code.
func (m *modifyHealthState) scanned() bool {
	if !m.lasting() {
		return false
	}
	owner, ok := m.Field("m_healthPoolOwner").(data.Object)
	return ok && trackerFeeds(m.Inst.Graph, m.Index, owner)
}

// scannedStates is, by graph, each state index a TrackTargets state holds in its subgraph, with the tracker's m_out_Targets.
var scannedStates sync.Map // *graph.Graph -> map[int]data.Object

// trackerFeeds reports whether the state of a graph with this index is in a TrackTargets state's subgraph and owner names
// the variable that tracker keeps its targets in.
func trackerFeeds(g *graph.Graph, index int, owner data.Object) bool {
	if g == nil {
		return false
	}
	found, ok := scannedStates.Load(g)
	if !ok {
		held := map[int]data.Object{}
		for _, n := range g.Nodes {
			out, has := n.Fields["m_out_Targets"].(data.Object)
			if n.Class != "STUStatescriptStateTrackTargets" || !has {
				continue
			}
			for _, plug := range n.Plugs() {
				for _, item := range data.Lst(plug["m_subgraphStateIndices"]) {
					held[data.Int(item)] = out
				}
			}
		}
		found, _ = scannedStates.LoadOrStore(g, held)
	}
	out, has := found.(map[int]data.Object)[index]
	return has && data.Int(out["m_identifier"]) == data.Int(owner["m_identifier"]) &&
		data.Int(out["m_global"]) == data.Int(owner["m_global"]) && owner["m_identifier"] != nil
}

// periodOf is m_overTimeSeconds in seconds; false when the state has none.
func (m *modifyHealthState) periodOf() (float64, bool) {
	if m.Field("m_overTimeSeconds") == nil {
		return 0, false
	}
	return expr.Float(m.EvalField("m_overTimeSeconds", false)), true
}

// targets are the entities m_healthPoolOwner names now. The state reads the variable at every update instead of watching it:
// a watched read creates the variable where there was none (FindVar). Whether that would change the owner's frames was
// not shown (the two readings gave the same frames in the one scene tried); polling is the plainer of the two.
// It is read by reference, the whole list: the client has no class for the state (no read-slot fact), and the graphs feed
// it TrackTargets lists (Winston 01B:FE n25 #468 -> n37), every entity of which the package is for. By value (slot 4,
// ) a list narrows to its first element: Winston's beam hurt one of two enemies in its cone
// (match TestWinstonsBeamHurtsBothEnemiesInItsCone).
func (m *modifyHealthState) targets() []uint32 {
	return entitiesOf(m.EvalFieldRef("m_healthPoolOwner", false))
}

func (m *modifyHealthState) OnBegin() {
	if _, ok := m.packageModifier(); ok {
		return
	}
	modifier, ok := m.Inst.Comp.World.(HealthModifier)
	if !ok {
		return
	}
	// every target the field names, as the package path reads it (targets: the whole list, entitiesOf); by value
	// (ToEntity of slot 4) a TrackTargets list gave the package to its first entity only
	targets := m.targets()
	if len(targets) == 0 {
		return
	}
	spec := data.Obj(m.Field("m_modifyHealth"))
	amount := expr.Float(m.Evaluate(spec["m_amount"], false))
	instigator := expr.ToEntity(m.Evaluate(spec["m_instigator"], false))
	if data.Int(spec["m_behavior"]) != 0 { // a damage package (from main: the tutorial's 0xB58 n1272 takes 125 from its player)
		amount = -amount
	}
	lethal := expr.Truthy(m.Evaluate(spec[stuname.M_evenIfInvincible], false))
	pusher, pushes := m.Inst.Comp.World.(PackagePusher)
	for _, target := range targets {
		modifier.ModifyHealth(target, instigator, amount, lethal)
		if pushes {
			pusher.PushPackage(m.State, spec, target)
		}
	}
	if data.Int(m.Field("m_finishStateAfterModification")) != 0 { // once: the state is over, so that the next pickup begins it afresh
		m.RequestFinish(0)
	}
}

// once reports whether the state is a one-shot whose activation is over once it has given its package: m_finishStateAfterModification set,
// no "lasting" flag m_loopModification, no period, and no state above it whose subgraph it is in. The client has no class for
// the state and only stores its flags, so the end is a server rule, read from the data: of the 210 ModifyHealth states 78 have the
// one-shot flag alone; 16 of these have a finished plug, dead if they never finished, and 62 have none and could only be ended
// by their graph. Left on, the impact state 0x10A n15 began once in the life of its graph, and the next landing had no slam, damage
// or push.
// One in a state's subgraph that the parent's subgraph plug begins itself (the in-flight shove of 0x10A n21 under the
// TrackTargets n20 that finds who it passes) is the parent's: its parent begins and ends it, and it gives its package to
// each target as it comes. One a sibling's plug begins inside the subgraph is a one-shot as its flag says: Call Mech's
// landing 0x26A n36 (250 damage), begun by the TrackTargets n35's begin plug (n213) inside the Anim n48's subgraph, hit
// each enemy that walked into the 2.5 m track for the whole 1 s Wait n49 when left on. Shield Bash 0xEE3 n15 and n132 (5
// damage) are such too, begun by a BooleanSwitch on a one-target list (n16 on TrackTargets n17's #375, max 1; n133 on
// TrackRay n134's #468), and keep one hit a bash: the hit ends the dash (n140 -> #488 -> transition n143 ends MovementMod
// n20, which holds both trackers), so no second target reaches the list either way.
// The flag's name in the is m_finishStateAfterModification, so the retail server finishes
// it once given (the recorded keys leave graph 0x10A's impact state on: they are Gibraltar's server's, not retail's). The
// client has no class for the state (0x826613B7 (STUStatescriptStateModifyHealth): no), so a begin it predicts stays on until the server's frame ends
// it: one ss_rollback on/off row per predicted activation even when the server begins it in the same frame (Reinhardt's
// 0x7D n110, begun 0.1 s after every spawn through n28 -> n112 -> n109 -> n108), which no server can avoid while the
// state finishes as its flag says.
// A finish ends the states of its subgraph, as in the client; what the begin plug started goes on.
func (m *modifyHealthState) once() bool {
	if _, has := m.periodOf(); has {
		return false
	}
	if data.Int(m.Field("m_finishStateAfterModification")) == 0 || data.Int(m.Field("m_loopModification")) != 0 {
		return false
	}
	return !inSubgraph(m.Inst.Graph, m.Index) || finishLinked(m.Node) || !subgraphBegun(m.Inst.Graph, m.Node.Pos)
}

// finishLinked reports whether the node's finished plug links on. A one-shot in a subgraph whose finished plug leads
// somewhere is a step of its graph's own loop, which goes on only when it finishes: Meteor Strike 0xC51 n7 (in n48's
// subgraph) hurts #375[#39] and its finished plug n8 -> n3 (#39 + 1) -> n4 (#39 < count(#375)) begins it again for the next
// target; left on, the strike hurt only the first of three enemies (match TestLs1MeteorStrikeHitsEveryTarget). The
// in-flight shove 0x10A n21 links no finished plug and stays its parent's.
func finishLinked(n *graph.Node) bool { return plugLinked(n, "m_onFinishedPlug") }

// plugLinked reports whether the node's plug links on.
func plugLinked(n *graph.Node, field string) bool {
	plug, ok := n.Fields[field].(data.Object)
	return ok && len(graph.LinksOf(plug)) > 0
}

// subgraphBegins is the node positions each graph's subgraph plugs link to (the states a parent begins itself), by graph.
var subgraphBegins sync.Map // *graph.Graph -> map[int]bool

// subgraphBegun reports whether a subgraph plug of the graph links to the node at pos: its parent state begins it.
func subgraphBegun(g *graph.Graph, pos int) bool {
	if g == nil {
		return false
	}
	if found, ok := subgraphBegins.Load(g); ok {
		return found.(map[int]bool)[pos]
	}
	begun := map[int]bool{}
	for _, n := range g.Nodes {
		for _, plug := range n.Plugs() {
			if _, ok := plug["m_subgraphStateIndices"]; !ok {
				continue
			}
			for _, link := range graph.LinksOf(plug) {
				begun[link.Pos] = true
			}
		}
	}
	subgraphBegins.Store(g, begun)
	return begun[pos]
}

// subgraphStates is the graph's states that are in some state's subgraph (the index lists of its subgraph plugs, by
// graph).
var subgraphStates sync.Map // *graph.Graph -> map[int]bool

// inSubgraph reports whether the state of a graph with this index is in a state's subgraph.
func inSubgraph(g *graph.Graph, index int) bool {
	if g == nil {
		return false
	}
	if found, ok := subgraphStates.Load(g); ok {
		return found.(map[int]bool)[index]
	}
	children := map[int]bool{}
	for _, n := range g.Nodes {
		for _, plug := range n.Plugs() {
			for _, item := range data.Lst(plug["m_subgraphStateIndices"]) {
				children[data.Int(item)] = true
			}
		}
	}
	subgraphStates.Store(g, children)
	return children[index]
}

func (m *modifyHealthState) OnEnter() {
	if _, ok := m.packageModifier(); !ok {
		return
	}
	m.done, m.given, m.last, m.ahead = nil, nil, m.Now(), false
	m.began = m.last
	// from this frame's start, or from where the last activation's end paid through when it ended in this frame (the Repair
	// Pack 0x0EE1 begins again so, 0x0F6F)
	m.decided, m.paid = -1, max(m.paid, m.Inst.Comp.Frame*m.Inst.Comp.FrameMS)
	m.Ticks()
	if _, has := m.periodOf(); !has {
		m.applyNew()
	}
	if m.once() {
		m.RequestFinish(0)
	}
}

// give hands the package to one target, with that target as runtime.EntityParam: the package of 0x10A n15 reads param(92) in a
// distance to owner() (50 within 1 m, less with the distance, 1 at 5 m), and no game message carries that parameter.
func (m *modifyHealthState) give(world PackageModifier, modify data.Object, target uint32, scale float64) {
	defer m.Inst.WithParam(runtime.EntityParam, expr.Entity{ID: target})()
	world.ModifyPackage(m.State, modify, target, scale)
}

func (m *modifyHealthState) DependencyChanged() {
	if _, ok := m.packageModifier(); !ok {
		return
	}
	if _, has := m.periodOf(); !has {
		m.applyNew()
	}
}

// applyNew gives the package to each target that joined the variable since the last update. A target that left the
// variable joins again when it comes back: Swift Strike (0x1DB n12) stays on for the body's life and empties its list
// at each dash (n67, n72), so the next dash hits the same enemy again.
func (m *modifyHealthState) applyNew() {
	world, ok := m.packageModifier()
	if !ok {
		return
	}
	targets := m.targets()
	m.done = slices.DeleteFunc(m.done, func(id uint32) bool { return !slices.Contains(targets, id) })
	modify := data.Obj(m.Field("m_modifyHealth"))
	settles := m.settles(modify)
	for _, id := range targets {
		if slices.Contains(m.done, id) {
			continue
		}
		m.done = append(m.done, id)
		if settles {
			m.deferHeal(world, modify, id)
			continue
		}
		m.give(world, modify, id, 1)
	}
}

func (m *modifyHealthState) deferHeal(world PackageModifier, modify data.Object, target uint32) {
	defer m.Inst.WithParam(runtime.EntityParam, expr.Entity{ID: target})()
	// The finished plug can clear the heal amount before combat applies the modifiers (0x2535 n62 -> n60), and so can a
	// transition of the same update: Reaper's The Reaping (0x75 n38: 0.35 times #420) sets #420 to 0 in n35, and a heal
	// that read #420 at the settle gave 0 (matrix 2026-11-26).
	pending := maps.Clone(modify)
	pending["m_amount"] = m.Evaluate(modify["m_amount"], false)
	pending["m_instigator"] = m.Evaluate(modify["m_instigator"], false)
	m.Inst.Comp.Settle(func() { m.give(world, pending, target, 1) })
}

// settles reports whether the state's package waits for the end of its update pass (runtime Component.Settle): a one-shot
// heal (m_behavior 0, no period). Freezethaw's thaw (0x1A5A n57 -> s46 -> s47 -> s48, whose finished plug aborts the heal
// filter n58) shows that the heal meets the modifiers that are on once the chain it begins has run: given at the begin, the
// filter's factor 0 took it whole and the frozen body stayed at 1 (match TestAThawHealsTheFrozenBody). HYPOTHESIS that the
// retail health component takes a statescript heal after the statescript update, as the client's deferred phase
// runs after every instance; damage and over-time packages are given as before.
func (m *modifyHealthState) settles(modify data.Object) bool {
	if !m.once() {
		return false
	}
	behavior, has := modify["m_behavior"]
	return has && behavior != nil && data.Int(behavior) == 0
}

func (m *modifyHealthState) Tick() {
	world, ok := m.packageModifier()
	if !ok {
		m.Base.Tick()
		return
	}
	if _, has := m.periodOf(); !has { // the targets it has not given the package to
		m.applyNew()
		m.Base.Tick()
		return
	}
	if period := m.updateFrames(); period > 0 && m.spreadOnce() {
		// A one-shot over its period updates as a rate-limited tracker scans (rateDue): at once, then on the frames of its
		// period that the hash of the node and the entity picks, each update giving the time since the last through its frame.
		// Ana's dart (0B95 n0, 70 over 0.5 s at rate 3) so gives one frame's share at the hit, the next a few frames later,
		// then every 12 frames, and the rest when its graph ends it (OnEnd). DATA: retail's tooltip on the Overwatch wiki,
		// 75 over 0.592 s as [2.4, 7.2, 28.8, 28.8, 7.8] with [0.048, 0.192, 0.192, 0.16] s between: one frame, three, twelve,
		// twelve, and the rest at the Wait of 0.6 that holds the state (n6). The server gave 40% at the hit, a whole update
		// ahead, and all of it within 0.4 s (user 2026-12-04: "too fast and instant"). HYPOTHESIS: that the class shares
		// TrackTargets' rate test; it has no
		// client code.
		c := m.Inst.Comp
		if m.decided != c.Frame && (m.decided < 0 || rateDue(uint32(m.Node.RID), c.Entity, c.Frame, m.decided, period)) {
			m.decided = c.Frame
			m.payThrough(world, (c.Frame+1)*c.FrameMS)
		}
		m.endsWithItsPeriod()
		m.Base.Tick()
		return
	}
	if every := m.updateEvery(); every > 0 && !m.ahead && m.scanned() && len(m.targets()) > 0 {
		// A lasting state its tracker begins gives its first update at its begin (Winston's beam FE n37 in n25: its first damage
		// came 0.1 s after the press, before) and nothing at its end (OnEnd). Any other lasting state keeps its first update one
		// update after its begin: given at the begin, Moira's beam (0F76 n50) took 60 in a second for its 50 (#11984) and her
		// orb (1102 n0) healed 66.6 a second for 65. HYPOTHESIS: the first update is due at the begin, as a rate-limited
		// tracker's first scan.
		m.ahead = true
		m.last = m.Now() - int(every*1000)
	}
	if m.lasting() && !m.scanned() && m.updateFrames() > 0 {
		if c := m.Inst.Comp; c.Now%c.FrameMS == c.FrameMS-1 && m.lastingDue() { // at a frame's last ms, as trackTargets.due
			m.payUpdate(world)
		}
		m.Base.Tick()
		return
	}
	if every := m.updateEvery(); every > 0 && float64(m.Now()-m.last)/1000 < every-1e-6 {
		m.endsWithItsPeriod()
		m.Base.Tick() // not yet its update: the time passed is given at the next one
		return
	}
	m.pay(world, 0)
	m.endsWithItsPeriod()
	m.Base.Tick()
}

// endsWithItsPeriod finishes a spreadOnce state once its period is over: it has given its whole package, and nothing else
// in its graph ends it. Read from the graphs, not from the client (no class there): of the 14 non-lasting ModifyHealth
// states with a period, 3 name a finished plug (0x1688 n68, 0x1D46 n10, 0x1D49 n22; 0x1D46 n10 -> a SetVar -> StopScript)
// and 3 an end plug (0x11B9 n3 -> StopScript of its own instance, 0x150F n1, 0x1B2D n1) and sit in no Wait; Brigitte's
// Inspire heal 0x11B9 (period #215 = 6, played on each ally by 0x12D8 n2) stayed on the server for ever, so no Gone reached
// the clients and the heal's effect link never left. HYPOTHESIS: that the state's own end is its period; a graph with a Wait
// of the same variable ends together with it (the other 8 of the 14).
func (m *modifyHealthState) endsWithItsPeriod() {
	if !m.spreadOnce() || m.updateFrames() > 0 && inSubgraph(m.Inst.Graph, m.Index) &&
		!finishLinked(m.Node) && !plugLinked(m.Node, "m_onEndPlug") {
		// A state in another's subgraph ends with it: Ana's dart (0B95 n0) gave its last 0.052 s at the Wait's 0.6 s. Not one whose
		// own end leads on, which its parent does not end: the Dynamite's burn 0x150F n1 (in the combat modifier cache n16) stops its
		// graph with the fire, and the Workshop's 0x1D46 n10 and 0x1D49 n22 (in a BooleanSwitch) take themselves off their count.
		return
	}
	if period, _ := m.periodOf(); float64(m.Now()-m.began)/1000 >= period {
		m.RequestFinish(0)
	}
}

// OnEnd gives what the time since the last update owes, so that a state with an update rate (updateEvery) that ends
// between two updates still gives the time it was on: a Repair Pack (0EDD, 110 over its period) healed 103 without it. A
// lasting state gives no part update (endOfLasting): paid, each release of a beam was one more small hit and hit sound
// (0x1C7 n120) right after the last, and every tap earned Moira her 3 energy a damage event (0F76 n48).
func (m *modifyHealthState) OnEnd(finished bool) {
	if world, ok := m.packageModifier(); ok && m.updateEvery() > 0 && m.lasting() {
		m.endOfLasting(world)
	} else if ok && m.updateFrames() > 0 && m.spreadOnce() {
		m.payThrough(world, m.Now()) // the time since its last update to its end, no more than the rest of the package
	} else if ok && m.updateEvery() > 0 {
		if _, has := m.periodOf(); has {
			m.pay(world, m.updateEvery())
		}
	}
	m.Base.OnEnd(finished)
}

// endOfLasting gives what the end of a lasting state owes. A state its tracker began (scanned) gave each update ahead
// its begin, and owes nothing. One with m_finishStateAfterModification set gives its part update as a state that is not
// lasting does: the healing orb's aura (1102 n0) and the health pack's heal (0x79 n0, 0x10DC n0) name both flags, and
// unpaid, the orb gave a Friendly Bot it passed one payout fewer (match TestMoirasHealingOrbHealsAHurtFriendlyRangeBot).
// Any other gives no part update, only the one that falls due in its end frame (lastingDue): the heal 0xC8E n35 (400 a second,
// rate 3, in BooleanSwitch n39) on a hurt AI filler ended in the frame of its update (0.2 s after the last), and dropped,
// that update's 80 was lost (match TestAHurtFillerWalksToAPackAndIsHealed). HYPOTHESIS for both: the flag's name
// says such a state's end is its modification's, owed in full, and the update of an end frame is given before the end;
// the class has no client code.
func (m *modifyHealthState) endOfLasting(world PackageModifier) {
	every := m.updateEvery()
	switch {
	case m.scanned():
	case data.Int(m.Field("m_finishStateAfterModification")) != 0:
		m.pay(world, every)
	case m.lastingDue():
		m.payUpdate(world)
	}
}

// lastingDue reports whether a lasting state's update falls in this command frame: the frames of its period that the hash
// of the node and the entity picks, as a rate-limited tracker's (rateDue), not a whole period from its begin. Counted from
// the begin, a beam tapped for less than its 0.2 s never paid (Symmetra's 0x157C n170, Zarya's, Moira's: issue #681). The
// class has no client code, so INFERRED from the enum it shares with TrackTargets, as for a one-shot over its period (Tick).
func (m *modifyHealthState) lastingDue() bool {
	c := m.Inst.Comp
	last := m.last / c.FrameMS
	return last != c.Frame && rateDue(uint32(m.Node.RID), c.Entity, c.Frame, last, m.updateFrames())
}

// payUpdate gives a lasting state's update whole, also the first one, however short the state has been on. Blizzard, live patch
// of 2019-08-13: "Fixed a bug in which full damage was not dealt by abilities that rapidly gain/lose targets, such as
// fast-tracking with Zarya's and Symmetra's primary fire beams"; before it a beam lost within about 0.15 s could deal "a
// partial damage value instead of the full amount" (Josh Noh, 2019-07-22).
func (m *modifyHealthState) payUpdate(world PackageModifier) {
	period, _ := m.periodOf()
	m.last = m.Now()
	m.payFor(world, period, float64(m.updateFrames()*m.Inst.Comp.FrameMS)/1000)
}

// pay gives each target the share of the package the time since the last update owes (elapsed over the period; for a
// spreadOnce state no more than the rest of the whole package). A positive limit caps the time (an end gives no more
// than one update's worth).
func (m *modifyHealthState) pay(world PackageModifier, limit float64) {
	period, _ := m.periodOf()
	elapsed := float64(m.Now()-m.last) / 1000
	if limit > 0 {
		elapsed = min(elapsed, limit)
	}
	m.last = m.Now()
	m.payFor(world, period, elapsed)
}

// payThrough gives a spreadOnce state's targets the share of the time from its last update to through (ms): an update the
// end of its command frame (rateDue), an end the end's ms. Paid to its frame's end, a pack cut short gave that frame again
// in the next pack's time left (0x0F6F), 221.8 for two packs' 220.
func (m *modifyHealthState) payThrough(world PackageModifier, through int) {
	if through <= m.paid {
		return
	}
	period, _ := m.periodOf()
	elapsed := float64(through-m.paid) / 1000
	m.paid, m.last = through, m.Now()
	m.payFor(world, period, elapsed)
}

// payFor gives each target the share of the package elapsed seconds of the period owe.
func (m *modifyHealthState) payFor(world PackageModifier, period, elapsed float64) {
	if period <= 0 || elapsed <= 0 {
		return
	}
	modify := data.Obj(m.Field("m_modifyHealth"))
	once := m.spreadOnce()
	for _, id := range m.targets() {
		share := elapsed / period
		if once { // the whole package once over the period, then no more to this entity
			if m.given == nil {
				m.given = map[uint32]float64{}
			}
			share = min(share, 1-m.given[id])
			if share <= 1e-9 {
				continue
			}
			m.given[id] += share
		}
		m.give(world, modify, id, share)
	}
}

// updateFrames is the command frames between a state's updates by m_updateRate, as TrackTargets' (trackPeriods); 0 for none.
func (m *modifyHealthState) updateFrames() int {
	rate := data.Int(m.Field("m_updateRate"))
	if rate < 1 || rate >= len(trackPeriods) {
		return 0
	}
	return trackPeriods[rate]
}

// updateEvery is the state's update interval in seconds, m_updateRate (+0x148): the same field hash as TrackTargets'
// update rate and STUStatescriptStateMoveMutatorAvoidEdges's; 0
// for none (every tick). An over-time state gives what its period owes at each update, not each tick, so a health change
// event (and what counts them: Moira's 0F76 n48, 3 energy per "damage dealt") comes 5 times a second at rate 3: the
// beam's st21 and the healing orb's 1102 n0 both name 3. HYPOTHESIS: the client never instantiates this class
// (schema 826613B7 is server-only), so the reading is the field's meaning in the two classes the client runs.
func (m *modifyHealthState) updateEvery() float64 {
	switch data.Int(m.Field("m_updateRate")) {
	case 1:
		return 0.05
	case 2:
		return 0.1
	case 3:
		return 0.2
	case 4:
		return 0.5
	}
	return 0
}

// pickupFinderState is STUStatescriptStateTrackRegisteredItems, server-only, in a hero's graph 0x33 while the hero is hurt: it keeps the entity of
// the pickup of its kind that the body touches (the world says which) in m_outBestItem, the graph's #0x4AB, null when it
// touches none. The state completes, as every state with a transition plug does, when a transition takes a link: the plug
// leads to "if #0x4AB", which sends that pickup the game message 0x643 and waits half a second before the graph begins
// the finder again. Read from graph 0x33; how the game's own finder decides is not read.
type pickupFinderState struct {
	runtime.Base
	last uint32
}

func (f *pickupFinderState) OnBegin() {
	f.Ticks()
	f.look(true)
}

func (f *pickupFinderState) Tick() {
	if f.look(false) {
		f.TryComplete()
	}
}

// look asks the world which pickup the body touches and writes it to the variable when it changed (or always); it reports
// whether the body touches one.
func (f *pickupFinderState) look(always bool) bool {
	var found uint32
	if finder, ok := f.Inst.Comp.World.(PickupFinder); ok {
		kind := data.Int(data.Obj(f.Field("m_itemType"))["m_itemType"])
		if id, has := finder.PickupFor(f.Inst.Comp.Entity, kind); has {
			found = id
		}
	}
	if always || found != f.last {
		f.last = found
		if target, wants := expr.Lvalue(f.Field("m_outBestItem")); wants {
			var value expr.Value
			if found != 0 {
				value = expr.Entity{ID: found}
			}
			f.Inst.Write(target, true, value)
		}
	}
	return found != 0
}

// destroyEntity is DestroyEntity (STUStatescriptActionDestroyEntity): the entity m_entity names is taken away (a health pack's pad destroys itself
// when the mode turns the packs off, a made entity's graph its own entity). A world that is not an EntityDestroyer ignores it,
// as it did before the class had a handler: the action follows m_outPlug.
func destroyEntity(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if destroyer, ok := inst.Comp.World.(EntityDestroyer); ok {
		for _, entity := range destroyed(inst, node.Fields["m_entity"]) {
			destroyer.DestroyEntity(inst.Comp.Entity, entity)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// setHealth is SetHealth (STUStatescriptActionSetHealth), server-only: each entity of m_entities gets its pools together set to
// m_amount (HealthSetter); then m_outPlug. Its one node in the data is the Workshop's Set Player Health (0x2A32 n2: the players
// mapped to their bodies, the amount at least 1). m_scaleByRulesetHealthScalar is not applied: false at that node.
// A world that is no HealthSetter ignores it, as it did before the class had a handler.
func setHealth(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if setter, ok := inst.Comp.World.(HealthSetter); ok {
		amount := expr.Float(inst.EvalFieldOf(node.Class, node.Fields, "m_amount", nil, false))
		for _, entity := range entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_entities", nil, true)) {
			setter.SetHealth(entity, amount)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// destroyed are the entities a DestroyEntity's m_entity names. In a world that knows its entities (a mode's, a map object's) it
// may name many, and each of them goes: the field is a tag spec in Lucioball's mode (0xF9D pos 307, 308 and 316: every entity
// that carries tag 0x2F7), and the two deathmatch modes hand it the list a STUStatescriptActionFindEntities has just made of the entities tagged
// 0x442, the spawn rooms' doors, walls and fields that those modes play without (0xF60 pos 112 then 113, 0xF73 pos 85 then 84).
// A hero's graphs name their own entity, one they made or a list of those: read the same way in any world.
func destroyed(inst *runtime.Instance, field any) []uint32 {
	value, _ := listValue(inst, field)
	return slices.DeleteFunc(expr.Entities(value), func(entity uint32) bool { return entity == 0 })
}
