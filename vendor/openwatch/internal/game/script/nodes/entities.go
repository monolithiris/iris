// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// The creating nodes: a Pet state (STUStatescriptStatePet) and a CreateEntity state keep the entity they make while they
// are on, the STUStatescriptActionSpawnPet action makes one that lives on its own, DestroyEntity (pickups.go) takes one away. The client
// runs them as plain states; only the server gives them meaning, so their fields are read from the data: the definition
// m_entityDefinition (m_entityDef in a CreateEntity), where m_position, which way m_vPlacementForward (or m_initialVelocity), and the
// variable that gets the entity, m_outSpawnedPet (m_out_entity in a CreateEntity). Unverified readings.

// Making is an entity a creating node asks its world for.
type Making struct {
	// AssignedID is the wire identity already leased for a predicted projectile. Zero uses the set's allocator.
	AssignedID uint32
	// Plain makes a body's definition a plain entity the host moves itself (a mission's vehicle, flown along its way).
	Plain bool
	// Maker is the entity whose graph asks.
	Maker uint32
	// PetMaster is the explicit owner supplied by a Pet state's m_master.
	PetMaster uint32
	// Definition is the entity's 003 definition.
	Definition uint64
	// Controller is a hero creation's explicit AI-controller definition; zero
	// keeps the controller named by the hero body's definition.
	Controller uint64
	// Difficulty is the identifier supplied by the creating graph's m_aiDifficulty.
	Difficulty uint64
	// SkinTheme is the skin theme the creating graph's m_aiSkinTheme gives the body (0D1C: OR14's and Bastion's); 0 for none.
	SkinTheme uint32
	// Position is where it is made: the node's point, the place of the entity the node names, else the maker's place.
	Position expr.Vec3
	// Facing is the way it faces, when the node gives one (HasFacing).
	Facing    expr.Vec3
	HasFacing bool
	// Up is the normal of the surface it stands on, when it is made on one (HasUp: a projectile's landing on a wall).
	Up    expr.Vec3
	HasUp bool
	// Keeper is the state it lives while (a Pet's, a CreateEntity's); nil for one that lives on its own.
	Keeper *runtime.State
	// NoClobber is a maker's m_clobberOldestPetThisType (a Pet state's or a SpawnPet action's, registration
	// , +0xD0) or a landing spec's m_clobberOldestPet naming false: at the keep limit of its pet component the
	// oldest pet of the definition does not go, and no new one is made (entities). DATA: SpawnPet 12 true, 2 false (0x0169
	// n25, 0x0BA6 n1), 8 absent; Pet 2 true, 3 false (0x0095 n51, 0x0DD3 n12, 0x0EE3 n8), 6 absent; every landing spec
	// that names it, 11, true. No client code reads the field (neither class has a client implementation), so what an
	// absent one means is not stated: it keeps the oldest going, as before.
	NoClobber bool
	// Script is a graph its maker has it run besides its definition's own (a landing spec's), nil for none.
	Script *graph.Graph
	// Parent is the entity it is made the child of (m_parentEntity, 0: none) and Bone the parent's bone (m_parentBone, 0: its
	// origin): it keeps its place and turn in the parent's frame from where it is made, after commit
	// 58b6b68a. HYPOTHESIS: Position is in the world (0xF2 n75 turns the probe's point into the world before n74 makes the
	// teleport's marker with the platform the point is on as its parent; no client code holds the class's enter: its
	// has none).
	Parent uint32
	Bone   uint64
	// Unshown is an entity the clients are told nothing of: one they have under an id of their own (a flown projectile's:
	// the client makes it from the shot), whose graphs only the server runs on its place, after
	// commit 9563c797.
	Unshown bool
	// Held is an entity a state of a world that is no EntityMaker keeps, where Keeper cannot name it: a map object's CreateEntity
	// (an EntitySpawner world), whose end takes the entity away (createEntityState.OnEnd, RemoveEntity). It lives while that
	// state is on, as a kept one does, and no engine life ends it: the snowball piles 0x1732 of the spawners' 0xCD5 n6 (n8 ends
	// n6 when its pile goes) all went 120 s after they were made (live 2026-11-21 20:28:41) and the spawners made none again.
	Held bool
	// Team is the team index a CreateEntity's m_explicitSpawnTeam gives it (STUConfigVarTeam {m_teamIdx}: 0xB55 n5 gives the tutorial's
	// guide 1), when HasTeam, after main's nodes/entities.go.
	Team    int
	HasTeam bool
	// InheritTeam is a CreateEntity's m_spawnOnOwnerTeam with no m_explicitSpawnTeam: the entity takes its maker's team bits. CODE: the client's
	// full create (from the action and the state's slot 56, with the config's +0xd0 m_explicitSpawnTeam and
	// +0x13c m_spawnOnOwnerTeam) writes the new entity's component 26 with the team m_explicitSpawnTeam evaluates to (-1
	// clears the team bits), else, with m_spawnOnOwnerTeam set, with the maker's team, else not at all
	// (p110_word4). 125E n38/n77, 0D56 n32 and 19EB n4 set it.
	InheritTeam bool
	// AIHero is the hero a CreateEntity makes (m_aiHero; 0: none, the entity is Definition's), AsAI whether it is played by the
	// AI (m_spawnAsAI), AIController the AI controller definition it plays under (m_controllerDef: 0 the hero's own),
	// AIDifficulty its difficulty identifier (m_aiDifficulty) and AISkin its skin theme (m_aiSkinTheme). Uprising's wave graph
	// 0xD1C n13 makes every unit so, Storm Rising's 0x1952 its four heroes, and 0x197B n158 an Assassin without m_spawnAsAI
	// (DATA). The client holds no code for the hero path (the spawn of a hero was the server's: INFERRED from the fields' names,
	//), so the world decides what such an entity is.
	AIHero       uint64
	AsAI         bool
	AIController uint64
	AIDifficulty uint64
	AISkin       uint64
	// RosterEntry is a CreateEntity's m_aiEcologyRosterEntryID (0: none): the roster id of a unit of the active ecology
	// (STUAIEcology m_roster -> m_rosterEntryID), which the world resolves to its hero bundle. SpawnJob is its m_spawnJobID, when
	// HasSpawnJob: the spawn job the unit belongs to, the int the unit's MECAISpawnData m_spawnJobID (+0x78) mirrors to the
	// client. Retribution's payload scripts make every unit so (0x113F n9, 0x13CE n4: the roster id #11888[i], the job #11035,
	// DATA). The client holds no native read of either field (static analysis field-uses: none, within the index's 92%): the AI path of
	// the node is the server's. A node with a roster entry and no definition or hero asks its world all the same: the world
	// resolves the entry through its active ecology (match: the one maker of a unit).
	RosterEntry uint64
	SpawnJob    int
	HasSpawnJob bool
	// HeroBundle is a CreateEntity's m_aiHeroBundle (0: none), an STUAIHeroBundle (0D7): the gunship's 0x11E0 makes its passengers
	// so (n33..n37, the bundle #14047[i], m_spawnAsAI, DATA), the boat's spot graph 0x13A8 its own. No client code reads the field
	// (the class's AI path is the server's, as RosterEntry's); a world resolves it as it resolves a roster entry.
	HeroBundle uint64
	// Graphs are graphs its maker adds to the entity's own, each with its overrides, and ControllerGraphs the same for its AI
	// controller: what a world that resolves RosterEntry gives the unit (graph.RosterUnit: the ecology-wide body and controller
	// scripts, the bundle's own). None from a node.
	Graphs, ControllerGraphs []graph.BodyGraph
	// Turn is a CreateEntity's m_rotationYaw as it evaluated, when HasTurn (Facing holds it read as radians); a world that reads it
	// otherwise turns the entity itself (the mode's world reads it in degrees, from main: 0xB55 n57 makes the tutorial's guide face
	// as its marker does, STUConfigVarGetEntityYaw).
	Turn    float64
	HasTurn bool
	// Fall is the share of the world's gravity it falls with from where it is made to the floor below, when the creating node
	// sets m_restitution (0: it stays where it is made); it rests where it lands, without a bounce (entities.Set.fall). Winston's
	// Barrier Projector (0xFA n26: 0.5; made 0.1 m over his base position STUConfigVarGetEntityBasePosition, his feet plus his body offset) drops to
	// the floor and stays (user, played the original: a standing deploy drops and stays, no bounce).
	// STAND-IN: names the field STUStatescriptActionSpawnPet m_restitution, which the client's projectile
	// bounce reads as the share of speed kept, but a pet's floor landing shows no bounce, so what
	// the server's pet mover does with it (walls only, a speed threshold, ...) is unknown; the share of gravity is not proven
	// (nor is whole gravity). The node's m_initialVelocity is m_initialVelocity (the projector's: Winston's own velocity,
	// STUConfigVarGetEntitySurfaceVelocityVector), not read as a speed here. No client code moves the entity: STUStatescriptActionSpawnPet is
	// server-only on the client, its STUSimpleMovementComponent only builds an
	// interference proxy, and the client draws the dome 0x1C3 from the movement records of its
	// STUMirroredAnimComponent (match.madeMovements), so the drop it shows is the server's falling place.
	Fall float64
}

// EntityMaker is a world that makes the entities a graph's creating nodes ask for. A world that is one is asked before
// an EntitySpawner.
type EntityMaker interface {
	// MakeEntity makes the entity and returns its id; false when the world makes none.
	MakeEntity(m Making) (uint32, bool)
	// ReleaseEntity takes away an entity a state kept, when the state ends.
	ReleaseEntity(maker, entity uint32)
}

func registerEntities(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &petState{Base: runtime.Base{State: s}} }, "STUStatescriptStatePet")
	// the action form STUStatescriptActionCreateEntity (67 nodes in the install, the same fields) after
	// commit 02f3128c (nodes/entities.go)
	r.Handler(createEntity, "STUStatescriptActionSpawnPet", "STUStatescriptActionCreateEntity")
}

// petState is STUStatescriptStatePet: while it is on, the entity it names exists (a barrier, a pet the hero holds); it
// finishes when that entity goes (a barrier broken: graph 0x0244 n8's end then takes the barrier's status off its holder
// and stops the ability), after upstream's pull request #106 (opened by JessicaBoom, its commit 4638c43f by LizRollin).
type petState struct {
	runtime.Base
	made uint32
}

// PetScriptStarter runs the scripts just launched on a kept entity before
// its keeper's end plugs inspect it.
type PetScriptStarter interface{ StartPetScripts(entity uint32) }

func (p *petState) OnBegin() {
	p.made, _ = makeEntity(p.Inst, p.Node, p.State)
	if p.made != 0 {
		p.Ticks()
	}
}

func (p *petState) Tick() {
	if p.made != 0 && !p.Inst.Comp.World.EntityValid(p.made) {
		p.made = 0
		p.RequestFinish(0)
	}
}

func (p *petState) OnEnd(finished bool) {
	if p.made != 0 && !p.Inst.Teardown {
		// End plugs may read the pet, including its remaining health.
		if world, ok := p.Inst.Comp.World.(PetScriptStarter); ok {
			world.StartPetScripts(p.made)
		}
		return
	}
	p.release()
}

func (p *petState) AfterEnd() { p.release() }

// Release lets the pet go when its script is retired (runtime.Releaser): a respawned body's Pet state begins in the same
// tick, and a maker that does not clobber (Brigitte's barrier, 0xEE3 n8) is refused while the old body's pet still counts
// toward its master's limit (entities.petsFull). MEASURED 2026-12-02 (match bench): the old barrier was swept only after the
// new body's n8 began, so no barrier was made for the rest of the life (issue #264).
func (p *petState) Release() { p.release() }

func (p *petState) release() {
	releaseEntity(p.Inst, p.made)
	p.made = 0
}

// createEntity is STUStatescriptActionSpawnPet: the entity it names is made and lives on its own (a turret, a teleporter, a called
// mech); then m_outPlug.
func createEntity(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	makeEntity(inst, node, nil)
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// makeEntity asks the world for the entity a creating node names, kept by keeper (nil: it lives on its own), and writes
// its id to the node's variable. A world that is no EntityMaker makes none.
func makeEntity(inst *runtime.Instance, node *graph.Node, keeper *runtime.State) (uint32, bool) {
	maker, ok := inst.Comp.World.(EntityMaker)
	if !ok {
		return 0, false
	}
	m := Making{Maker: inst.Comp.Entity, Keeper: keeper}
	if cfg := node.Field("m_clobberOldestPetThisType"); cfg != nil {
		m.NoClobber = !expr.Truthy(inst.Evaluate(cfg, nil))
	}
	if node.Class == "STUStatescriptStatePet" {
		m.PetMaster = entityField(inst, node.Field("m_master"))
	}
	if difficulty, ok := inst.Evaluate(node.Field("m_aiDifficulty"), nil).(expr.Asset); ok {
		m.Difficulty = difficulty.GUID
	}
	if theme, ok := inst.Evaluate(node.Field("m_aiSkinTheme"), nil).(expr.Asset); ok { // m_aiSkinTheme
		m.SkinTheme = uint32(theme.GUID)
	}
	if asset, isAsset := inst.Evaluate(firstField(node, "m_entityDefinition", "m_entityDef"), nil).(expr.Asset); isAsset {
		m.Definition = asset.GUID
	}
	heroBody := false
	if hero, ok := inst.Evaluate(node.Field("m_aiHero"), nil).(expr.Asset); ok && hero.GUID != 0 {
		// The hero-valued creation path (for example 0D1C) names a hero's
		// gameplay entity. Its separate m_controllerDef value is an AI controller,
		// not a replacement for the hero's body (1AA1/196B/196C contain AI
		// components and no model, health or mover).
		// A world that knows no body for the hero leaves the definition to the node's other fields: the maker is still told the
		// hero (AIHero, below), and one that makes the hero's AI player itself needs no body definition.
		if roster, known := inst.Comp.World.(runtime.HeroRoster); known {
			if body, found := roster.HeroBody(hero.GUID); found && body != 0 {
				m.Definition, heroBody = body, true
				if controller, ok := inst.Evaluate(node.Field("m_controllerDef"), nil).(expr.Asset); ok {
					m.Controller = controller.GUID
				}
			}
		}
	}
	if wrapper, isObject := node.Field("m_controllerDef").(data.Object); !heroBody && isObject && m.Definition == 0 {
		// STUConfigVarEntityDefinition {m_entityDef}: the definition in a wrapper, after commit 615e9be4
		m.Definition = data.GUID(wrapper["m_entityDef"])
	}
	m.Position = placeOf(inst, inst.EvalFieldOf(node.Class, node.Fields, "m_position", nil, false))
	// round 49 (live round 48: 0x125E's revive drone made at the world's origin): with m_spawnOnOwnerTeam 1 and an entity in m_parentEntity (0x125E
	// n38/n77 alone of the install's CreateEntity nodes) m_position is an offset from that entity (owner()). INFERRED from that use.
	if data.Int(node.Field("m_spawnOnOwnerTeam")) == 1 && node.Field("m_parentEntity") != nil {
		if base, isEntity := inst.Evaluate(node.Field("m_parentEntity"), nil).(expr.Entity); isEntity && base.ID != 0 {
			at := inst.Comp.World.Position(base.ID)
			if offset, isPoint := inst.Evaluate(node.Field("m_position"), nil).(expr.Vec3); isPoint {
				at = expr.Vec3{X: at.X + offset.X, Y: at.Y + offset.Y, Z: at.Z + offset.Z}
			}
			m.Position = at
		}
	}
	m.Facing, m.HasFacing = inst.Evaluate(firstField(node, "m_vPlacementForward", "m_initialVelocity"), nil).(expr.Vec3)
	if pos := data.Obj(node.Field("m_position")); !m.HasFacing && data.Str(pos["$"]) == "STUConfigVarVec3" {
		// A literal world point and no way to face: the client's rotation stays identity, not the maker's yaw.
		// Dragonstrike's 0BA6 n1 makes 02BA at (0, 0, 0), whose space is the world for the world points 0132 hands its effects and
		// cosmetics (#432 in m_offset, an offset in the entity's space): turned by the arrow's yaw they drew the dragons
		// rotated about the world's origin (hd1). CODE for the client's own creation; INFERRED that the server's is the same.
		m.Facing, m.HasFacing = expr.Vec3{Z: 1}, true
	}
	if turn := node.Field("m_rotationYaw"); turn != nil {
		// a CreateEntity's turn (action +0xb0, state +0x108): the client's own creation (from the action,
		// the state's begin and slot 56) evaluates it as a float and turns the entity that many radians
		// about up (half of it into cosf/sinf: the quaternion (0, sin, 0, cos)), so its forward is (sin a, 0, cos a). Null
		// leaves the client's rotation identity (HYPOTHESIS for the server: the maker's yaw is kept, as before).
		a := expr.Float(inst.Evaluate(turn, nil))
		m.Facing, m.HasFacing = expr.Vec3{X: math.Sin(a), Z: math.Cos(a)}, true
		m.Turn, m.HasTurn = a, true
	}
	if v := node.Field("m_restitution"); v != nil {
		if scale := expr.Float(inst.Evaluate(v, nil)); scale > 0 {
			m.Fall = scale
		}
	}
	if team := node.Field("m_explicitSpawnTeam"); team != nil {
		if v := inst.Evaluate(team, nil); v != nil {
			m.Team, m.HasTeam = expr.Int(v), true
		}
	}
	if !m.HasTeam && node.Field("m_explicitSpawnTeam") == nil && data.Int(node.Field("m_spawnOnOwnerTeam")) != 0 {
		m.InheritTeam = true
	}
	m.Parent = entityField(inst, node.Field("m_parentEntity"))
	if bone, isAsset := inst.EvalFieldOf(node.Class, node.Fields, "m_parentBone", nil, false).(expr.Asset); isAsset && m.Parent != 0 {
		m.Bone = bone.GUID
	}
	if m.AIHero = assetField(inst, node, "m_aiHero"); m.AIHero != 0 {
		m.AsAI = data.Int(node.Field("m_spawnAsAI")) != 0
		m.AIController = assetField(inst, node, "m_controllerDef")
		m.AIDifficulty = assetField(inst, node, "m_aiDifficulty")
		m.AISkin = assetField(inst, node, "m_aiSkinTheme")
	}
	m.RosterEntry = assetField(inst, node, "m_aiEcologyRosterEntryID")
	m.HeroBundle = assetField(inst, node, "m_aiHeroBundle")
	if job := node.Field("m_spawnJobID"); job != nil {
		if v := inst.Evaluate(job, nil); v != nil {
			m.SpawnJob, m.HasSpawnJob = expr.Int(v), true
		}
	}
	if m.Definition == 0 && m.AIHero == 0 && m.RosterEntry == 0 && m.HeroBundle == 0 {
		return 0, false
	}
	id, made := maker.MakeEntity(m)
	if !made {
		return 0, false
	}
	if target, has := expr.Lvalue(firstField(node, "m_outSpawnedPet", "m_out_entity")); has {
		inst.Write(target, true, expr.Entity{ID: id})
	}
	return id, true
}

// assetField is the GUID a node's field evaluates to: an asset, or a definition in its wrapper (STUConfigVarEntityDefinition); 0 for
// anything else.
func assetField(inst *runtime.Instance, node *graph.Node, field string) uint64 {
	switch v := inst.Evaluate(node.Field(field), nil).(type) {
	case expr.Asset:
		return v.GUID
	case data.Object:
		return data.GUID(v["m_entityDef"])
	}
	return 0
}

// releaseEntity tells the world that the state that kept an entity ended.
func releaseEntity(inst *runtime.Instance, entity uint32) {
	if entity == 0 {
		return
	}
	if maker, ok := inst.Comp.World.(EntityMaker); ok {
		maker.ReleaseEntity(inst.Comp.Entity, entity)
	}
}

// placeOf is where a node's m_position puts an entity: the point itself, the place of the entity it names, else the
// maker's place.
func placeOf(inst *runtime.Instance, value expr.Value) expr.Vec3 {
	switch v := value.(type) {
	case expr.Vec3:
		return v
	case expr.Entity:
		return inst.Comp.World.Position(v.ID)
	case expr.Asset:
		// a target tag names the entity that carries it (from main: the tutorial's 0xB57 makes its target at "the entity tagged
		// 0x2B1")
		if dir, ok := runtime.DirectoryOf(inst.Comp.World); ok && v.GUID>>48 == TargetTagType {
			if found := dir.Tagged(v.GUID); len(found) > 0 {
				return inst.Comp.World.Position(found[0])
			}
		}
	}
	return inst.Comp.World.Position(inst.Comp.Entity)
}

// firstField is the first of the node's fields that is set.
func firstField(node *graph.Node, names ...string) any {
	for _, name := range names {
		if v := node.Field(name); v != nil {
			return v
		}
	}
	return nil
}
