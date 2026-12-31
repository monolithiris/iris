// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// How a player's graph asks for a body: STUStatescriptStateHero and STUStatescriptActionRespawn, in the hero select controllers
// 0C90 (the attack modes and Control) and 13C1 (the Practice Range). The client has no code for either: it builds Respawn as the
// generic action (enter 0x123cc10 answers false) and StateHero is server-only. The reading is the C++ server's documents'
// (death-and-respawn.md 11.4, game-mode-and-controller.md 12.2); HYPOTHESIS, refuted by a live spawn elsewhere than at the
// graph's point.
//
// StateHero gives its owner the hero m_hero (the controller's variable 940) at m_spawnPos (a point 0C8F picked, or a place) facing
// m_spawnYawInDegrees. Its m_respawnOnHeroChange (8418) and m_reloadCount (17268) are not read: what they do is unknown. Respawn
// brings back m_targets, the owner's pawn (STUConfigVarGetPrimaryPossessedEntity); its m_isResurrection is true on the node of a
// resurrecting ability and false on the controller's, and its m_isVoluntary is not used. In a world that is no EngineSpawner the
// state is a plain one and the action only follows its plug.

// HeroRequest is a controller's request for a body of a hero.
type HeroRequest struct {
	Controller  uint32 // the player's entity whose graph asks
	Hero        uint64 // the hero, an 02E GUID
	Point       uint32 // the spawn point's entity; 0 when a place is given
	Position    expr.Vec3
	HasPosition bool
	Yaw         float64 // degrees
	HasYaw      bool
}

// RespawnRequest is a controller's or an ability's request to bring pawns back to life.
type RespawnRequest struct {
	Controller  uint32
	Targets     []uint32 // the pawns; empty when the owner has none
	Point       uint32
	Position    expr.Vec3
	HasPosition bool
	Yaw         float64 // degrees
	HasYaw      bool
	InPlace     bool // m_isResurrection
}

// PawnDropper is a world whose engine takes a controller's pawn away: the end of a StateHero state (heroState.OnEnd).
type PawnDropper interface {
	DropPawn(controller uint32)
}

// EngineSpawner is a world whose engine makes the players' bodies.
type EngineSpawner interface {
	SpawnHero(HeroRequest)
	RespawnPawns(RespawnRequest)
}

const heroClass = "STUStatescriptStateHero"

func registerSpawn(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &heroState{Base: runtime.Base{State: s}} }, heroClass)
	r.Handler(respawnAction, stuname.STUStatescriptActionRespawn)
}

// spawnPlace reads where a body goes: point gives an entity or a position, yaw a facing in degrees, which counts only as a float.
func spawnPlace(inst *runtime.Instance, point, yaw any, watcher *runtime.State) (entity uint32, position expr.Vec3, hasPosition bool, degrees float64, hasYaw bool) {
	switch at := inst.Evaluate(point, watcher).(type) {
	case expr.Entity:
		if expr.ValidEntity(at.ID) {
			entity = at.ID
		}
	case expr.Vec3:
		position, hasPosition = at, true
	}
	degrees, hasYaw = inst.Evaluate(yaw, watcher).(float64)
	return entity, position, hasPosition, degrees, hasYaw
}

// heroState is StateHero. Its end takes the controller's pawn away (PawnDropper), after LeSqueed's vm-casc-parser commit
// 53c435bd, whose reading this is. MEASURED in the graphs 0xC90 n95, 0x13C1 n28 and 0x13A4 n40: every controller holds its
// StateHero (n0, n113, n0) as the false branch of a BooleanSwitch on SuppressBody (v9490), and the one abort of that switch is
// the round's reset 0x669 (0xC90 n27 -> n72, 0x13C1 n64 -> n44, 0x13A4 n8 -> n22), which clears the hero (v940 = 0) first; a
// pick or a respawn re-begins the switch (a Reentry while it is on), never aborts it. After the reset the graph waits for "no
// valid pawn" (0xC90 n66 -> n65 HeroSelectAllowed, n73 the screen's 0x738) and its no-pawn pick branch (n259 -> n257 -> n262
// -> n256, 0x685) to make the next hero: MEASURED in vm's session 2026-10-16 18:16:44 (Temple of Anubis, round 2) that with the
// pawn kept neither ran and the screen never opened. CODE: the client's class (its type vtable RVA 0x2745840) has its begin and
// end slots (+0x1B8, +0x1C0) in encrypted bytes, so what the client does at the end is UNKNOWN. HYPOTHESIS (gap-match-rules)
// that the engine destroys the pawn when the state ends; refuted by a retail round reset whose living players keep their
// bodies through the next round's hero select.
type heroState struct {
	runtime.Base
	asked   bool // this activation asked for a hero: hero at point
	hero    uint64
	point   uint32
	recheck runtime.Recheck // the last apply's reads of the hero and its place
}

func (h *heroState) OnEnter() {
	h.recheck.Forget()
	h.asked = false
	h.apply()
}

func (h *heroState) DependencyChanged() { h.apply() }

// OnEnd forgets what the state asked for and has the engine take the pawn away. A graph torn down with its component (the
// player left, the match ended) leaves the pawn to its owner's teardown.
func (h *heroState) OnEnd(finished bool) {
	h.recheck.Forget()
	h.asked = false
	if h.Inst.Teardown {
		return
	}
	if dropper, ok := h.Inst.Comp.World.(PawnDropper); ok {
		dropper.DropPawn(h.Inst.Comp.Entity)
	}
}

// apply asks the engine for the body the fields name now, once for each hero and point.
func (h *heroState) apply() {
	spawner, ok := h.Inst.Comp.World.(EngineSpawner)
	if !ok {
		return
	}
	if h.recheck.Same(h.State) {
		return // the hero and place of the last apply, which asked for them or had none to ask for
	}
	var (
		hero                expr.Asset
		point               uint32
		position            expr.Vec3
		hasPosition, hasYaw bool
		yaw                 float64
	)
	h.recheck.Record(h.State, func() {
		hero, _ = h.EvalField("m_hero", true).(expr.Asset)
		point, position, hasPosition, yaw, hasYaw = spawnPlace(h.Inst, h.Field(stuname.M_spawnPos), h.Field(stuname.M_spawnYawInDegrees), h.State)
	})
	if hero.GUID == 0 || h.asked && h.hero == hero.GUID && h.point == point {
		return
	}
	h.asked, h.hero, h.point = true, hero.GUID, point
	spawner.SpawnHero(HeroRequest{
		Controller: h.Inst.Comp.Entity, Hero: hero.GUID, Point: point,
		Position: position, HasPosition: hasPosition, Yaw: yaw, HasYaw: hasYaw,
	})
}

// respawnAction is STUStatescriptActionRespawn: the engine brings the pawns of m_targets back, then the graph goes on.
func respawnAction(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if spawner, ok := inst.Comp.World.(EngineSpawner); ok {
		point, position, hasPosition, yaw, hasYaw := spawnPlace(inst, node.Fields[stuname.M_spawnPos], node.Fields[stuname.M_spawnYawInDegrees], nil)
		spawner.RespawnPawns(RespawnRequest{
			Controller: inst.Comp.Entity, Targets: entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true)), Point: point,
			Position: position, HasPosition: hasPosition, Yaw: yaw, HasYaw: hasYaw, InPlace: expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_isResurrection, nil, false)),
		})
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}
