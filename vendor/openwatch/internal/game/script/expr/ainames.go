// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"slices"
	"strings"

	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
)

// AISpec is one class of the role table's ai family (data/statescript_roles_174.json, ai.*): its kind (the role's attribute
// "kind"), the config fields its request carries (the role's "in.NN" fields) and the output variables the engine writes (its
// "out.NN" fields), each in the order of its key.
type AISpec struct {
	Kind string
	Ins  []string
	Outs []string
}

// AINames are what the AI states and the engine's side of a bot's controller read of the role table: every class of the ai
// family with its spec, the kinds and request fields the engine reads (field names without the "m_" prefix, as a request
// carries them), and the config var that names a hint point's entity (role ai.config.hint_entity).
type AINames struct {
	specs map[string]AISpec

	// Behaviour, Move, Target, AtTarget, AimAlong, Trigger and Fire are the kinds of the controller's behaviour, the move,
	// its target position (STUStatescriptStatePathConstraint_TowardTarget: the way it heads), its path goal at a place
	// (STUStatescriptStatePathGoal_AtTarget: where it ends), the aim along a way, the trigger (STUStatescriptStateForceAIFiring) and the
	// face-aim request (STUStatescriptStateAIFaceAim, role ai.face_aim): the engine fires the weapon the face-aim request
	// names while a trigger is on.
	Behaviour, Move, Target, AtTarget, AimAlong, Trigger, Fire string
	// AimYawRate and AimPitchRate are how fast a pawn's aim turns under an engage or aim-along state, radians a second
	// (driver.AIEngine.AimRates).
	AimYawRate, AimPitchRate string
	// Arrive is the move's arrival distance, TargetPlace and AtTargetPlace the target position's and the path goal's place, AimWay the
	// aim's way and FireField the weapon the face-aim request names (m_weaponID), whose input the engine presses.
	Arrive, TargetPlace, AtTargetPlace, AimWay, FireField string
	// HintEntity is the config var class of a hint point's entity, HintIdentifier its field that holds the identifier.
	HintEntity, HintIdentifier string
	// TargetBias is the class of the request (role ai.request_E834E718) that names an entity variable for the engine's target pick,
	// TargetBiasEntity its field naming the entity (driver.AIEngine.KeepsTarget).
	TargetBias, TargetBiasEntity string
	// Spawned is the engine's game message a bot's scripts are told at its make (ids message.spawned); FireInput the input a
	// fire request names that the AI controllers' fire control maps to the primary fire (ids bots.fire_input).
	Spawned, FireInput uint64
	// SpawnClip is the animation alias a training bot's kit plays on being told it spawned (ids bots.spawn_clip).
	SpawnClip uint64
	// Order and Face are the kinds of the face-velocity request (role ai.face_velocity, STUStatescriptStateAIFaceVelocity) and
	// the face-vector request (ai.face_vector, STUStatescriptStateAIFaceVector): with the face-aim request they are
	// the requests filed on one slot of the pawn's component 86 (the Gibraltar census: BCD004B5's slot 12), a list sorted by
	// each request's priority whose top the AI mover takes (AiFireState_begin pushes onto component 0x56 +0x280 sorted
	// by +0x14: training-bots.md 22.4). Priority is the request field that holds a request's StackPriority
	// (field m_priority, evaluated to an expr.Priority).
	Order, Face, Priority string
	// Engage is the kind of the turret's and bot's engage state (role ai.engage, STUStatescriptStateAimRotate), EngageInput its field naming
	// the input pressed while a target is held and EngageRange the distance a foe is taken within. TargetMessage is the
	// engine's target message (ids message.ai_target), TargetFlag and TargetEntity its parameters. EngageSlot is the engage
	// state's fire-control slot (m_targetingID of its parent STUStatescriptStateAimBase, uint), the slot STUConfigVarGetAITarget reads the target from.
	Engage, EngageInput, EngageRange, EngageSlot string
	// Hint is the kind of the input hint (role ai.hint, STUStatescriptStateSuspendAIFiring), HintInput the input it names and HintAllow its bool:
	// a hint with HintAllow false holds its input released (AIEngine.Blocked).
	Hint, HintInput, HintAllow string
	TargetMessage              uint64
	TargetFlag, TargetEntity   int
	// Button is the kind of the press-button state (role ai.button, STUStatescriptStateAIPressButton), ButtonInput its logical
	// button, ButtonEntity the entity it is pressed on and ButtonSingle whether one activation is one press.
	Button, ButtonInput, ButtonEntity, ButtonSingle string
}

func newAINames(r *roles.Table, id *ids.Table) AINames {
	n := AINames{specs: map[string]AISpec{}}
	for _, m := range r.Members("ai") {
		spec := AISpec{Kind: m.Attrs["kind"]}
		fields := r.Roles[m.Role].Fields
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			switch {
			case strings.HasPrefix(key, "in."):
				spec.Ins = append(spec.Ins, fields[key].Name)
			case strings.HasPrefix(key, "out."):
				spec.Outs = append(spec.Outs, fields[key].Name)
			}
		}
		n.specs[m.Class] = spec
	}
	kind := func(role string) string {
		spec, ok := n.specs[r.Class(role)]
		if !ok || spec.Kind == "" {
			panic("expr: the ai role " + role + " has no kind")
		}
		return spec.Kind
	}
	in := func(role, name string) string {
		if !slices.Contains(n.specs[r.Class(role)].Ins, name) {
			panic("expr: the ai role " + role + " lists no field " + name)
		}
		return strings.TrimPrefix(name, "m_")
	}
	n.Behaviour = kind("ai.controller_behaviour")
	n.Move, n.Target, n.AtTarget = kind("ai.move"), kind("ai.target_position"), kind("ai.path_goal_at_target")
	n.AimAlong, n.Trigger, n.Fire = kind("ai.aim_along"), kind("ai.trigger"), kind("ai.face_aim")
	n.Arrive = in("ai.move", "m_overrideArrivalRadius")
	n.TargetPlace = in("ai.target_position", "m_targetPos")
	n.AtTargetPlace = in("ai.path_goal_at_target", "m_targetLoc")
	n.AimWay = in("ai.aim_along", "m_dir")
	n.AimYawRate, n.AimPitchRate = in("ai.aim_along", "m_yawRadiansPerSecond"), in("ai.aim_along", "m_pitchRadiansPerSecond")
	if in("ai.engage", "m_yawRadiansPerSecond") != n.AimYawRate || in("ai.engage", "m_pitchRadiansPerSecond") != n.AimPitchRate {
		panic("expr: the ai roles ai.engage and ai.aim_along name different aim rates")
	}
	n.FireField = in("ai.face_aim", "m_weaponID")
	n.Order, n.Face, n.Priority = kind("ai.face_velocity"), kind("ai.face_vector"), in("ai.face_velocity", "m_priority")
	n.Spawned, n.FireInput = id.Message("message.spawned"), id.Asset("bots.fire_input")
	n.SpawnClip = id.Asset("bots.spawn_clip")
	n.TargetBias, n.TargetBiasEntity = r.Class("ai.request_E834E718"), in("ai.request_E834E718", "m_forEntity")
	n.Engage, n.EngageInput, n.EngageRange = kind("ai.engage"), in("ai.engage", "m_forWeapon"), in("ai.engage", "m_maxRange")
	n.EngageSlot = in("ai.engage", "m_targetingID")
	n.Hint, n.HintInput, n.HintAllow = kind("ai.hint"), in("ai.hint", "m_forWeapon"), in("ai.hint", "m_suspendAll")
	n.Button, n.ButtonInput = kind("ai.button"), in("ai.button", "m_button")
	n.ButtonEntity, n.ButtonSingle = in("ai.button", "m_onEntity"), in("ai.button", "m_singlePress")
	n.TargetMessage = id.Message("message.ai_target")
	n.TargetFlag, n.TargetEntity = id.Param("param.ai_target_flag"), id.Param("param.ai_target_entity")
	n.HintEntity, n.HintIdentifier = r.Class("ai.config.hint_entity"), r.Field("ai.config.hint_entity", "identifier")
	return n
}

// Spec is the spec of an ai class; false for a class the family does not have.
func (n AINames) Spec(class string) (AISpec, bool) {
	spec, ok := n.specs[class]
	return spec, ok
}

// Classes are the ai family's classes, sorted.
func (n AINames) Classes() []string {
	out := make([]string, 0, len(n.specs))
	for class := range n.specs {
		out = append(out, class)
	}
	slices.Sort(out)
	return out
}

// AI are the ai family's names.
func (n *Names) AI() AINames { return n.ai }
