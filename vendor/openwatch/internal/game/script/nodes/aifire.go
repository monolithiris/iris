// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"

	"openwatch/internal/game/stu/stuname"
)

// ComponentWorld is a world that knows what its entities are made of and who controls them. In a world that is none, no entity
// has any of the components the graphs ask for.
type ComponentWorld interface {
	// HasComponent reports whether the entity's definition carries a component of the class, by its name in the install's data
	// ("STUAIMovementComponent").
	HasComponent(entity uint32, class string) bool
	// ControllerOf is the entity that controls this one (a bot's controller); false when nobody does.
	ControllerOf(entity uint32) (uint32, bool)
}

// WeaponTableWorld is a world that knows an AI controller's targeting component's weapons: whether its targeting channel
// holds the weapon. known is false when the entity has no targeting component the world reads.
type WeaponTableWorld interface {
	AimsWeapon(controller uint32, channel int, weapon uint64) (holds, known bool)
}

// The two components a facing request needs.
const (
	aiHostComponent       = stuname.STUAIMovementComponent  // 0x56 on the body: the client's AI mover reads it
	aiControllerComponent = stuname.STUAITargetingComponent // 0x46 on the controller: what marks a bot
)

func registerAIFire(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &aiFireState{aiState: aiState{Base: runtime.Base{State: s}}}
	}, faceAimClass)
}

// faceAimClass is STUStatescriptStateAIFaceAim, the one facing class whose request maker looks in the targeting table: the
// makers of AIFaceVelocity and AIFaceVector make their request with no such test.
const faceAimClass = stuname.STUStatescriptStateAIFaceAim

// aiFireState is STUStatescriptStateAIFaceAim, STUStatescriptStateAIFaceAim (role ai.face_aim): a facing request whose fields are
// m_aimChannelToFace, m_weaponID and m_onlyIfTargetKnown. CODE: the facing states' slot 12
// evaluates m_bodyEntity, takes the body's STUAIMovementComponent (STUAIMovementComponent, component 0x56) and its controller's
// STUAITargetingComponent (STUAITargetingComponent, component 0x46), and aborts the state at once when the body has
// no movement component or the request maker makes none: it makes one only with both components and when
// the targeting component's weapon table holds m_weaponID; the request goes to the movement component
// . A hero's body, a player's, carries no 0x56, so its graphs' face-aim states (graph 0x8B6 state 2) begin and end in
// the same tick; only a training bot, whose definition has 0x56 and whose controller has 0x46, keeps the state on. The
// weapon-table test is weaponHeld (made controllers, entities.AimsWeapon); the poll (slot 15, run by the instance's
// poll) evaluates the three fields again and puts them in the request (+0x28 channel, +0x20 weapon, +0x2C
// m_onlyIfTargetKnown) only when the table holds the new weapon in the new channel, keeping the request it has otherwise and
// never aborting (DependencyChanged). The face-velocity and face-vector states share the type but not the test (faceAimClass).
// In a world that takes AI (a bot's controller, match/botai.go) it is the AI's request instead (ai.go), on while the state is:
// the engine presses the input its m_weaponID names (the fire control's button for that weapon, botai.go fireButtons) while a
// trigger is on (driver.AIEngine). That press is the server's reading (INFERRED): the client has no code that fires for a
// face-aim (its class makes a facing request; ForceAIFiring, STUStatescriptStateForceAIFiring, and the targeting table's fill are not in the
// client: docs/research/archives-pve-client-check.md).
type aiFireState struct {
	aiState
}

// OnBegin keeps the state on only for a body whose request the client's maker would make.
func (a *aiFireState) OnBegin() {
	if !a.weaponHeld() {
		a.Request(runtime.Abort, 0)
		return
	}
	if _, ai := a.world(); ai {
		return
	}
	if world, ok := a.Inst.Comp.World.(ComponentWorld); ok && world.HasComponent(a.Inst.Comp.Entity, aiHostComponent) {
		if controller, has := world.ControllerOf(a.Inst.Comp.Entity); has && world.HasComponent(controller, aiControllerComponent) {
			return
		}
	}
	a.Request(runtime.Abort, 0)
}

// DependencyChanged is the face-aim's poll: the request takes the fields evaluated now only when the
// targeting table holds the weapon in the channel; otherwise it stays as it was.
func (a *aiFireState) DependencyChanged() {
	if !a.weaponHeld() {
		return
	}
	a.aiState.DependencyChanged()
}

// noAimChannel is the channel the request maker takes when m_aimChannelToFace gives none (ss_value_to_int(9999)).
const noAimChannel = 9999

// weaponHeld is the request maker's table test: the controller's targeting component has a channel
// m_aimChannelToFace (m_aimChannelToFace, an int, else 9999) holding the weapon m_weaponID (m_weaponID, an id, else 0). True where
// the world cannot tell (no WeaponTableWorld, no controller, or one with no targeting component it reads), so only a table
// the world knows takes a request away.
func (a *aiFireState) weaponHeld() bool {
	if a.Node.Class != faceAimClass {
		return true
	}
	world, ok := a.Inst.Comp.World.(WeaponTableWorld)
	if !ok {
		return true
	}
	controls, ok := a.Inst.Comp.World.(ComponentWorld)
	if !ok {
		return true
	}
	controller, has := controls.ControllerOf(a.Inst.Comp.Entity)
	if !has {
		return true
	}
	channel := noAimChannel
	if cfg := a.Field("m_aimChannelToFace"); cfg != nil {
		if v := a.Evaluate(cfg, false); v != nil {
			channel = expr.Int(v)
		}
	}
	var weapon uint64
	if cfg := a.Field("m_weaponID"); cfg != nil {
		weapon = valueID(a.Evaluate(cfg, false))
	}
	holds, known := world.AimsWeapon(controller, channel, weapon)
	return holds || !known
}
