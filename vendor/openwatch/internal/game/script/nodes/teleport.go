// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Placer is a world that puts entities somewhere else. The client builds TeleportTo as a plain base action, which only follows its
// plug, so the body moves by the server alone and its owner learns of it by a correction. In a world that is none the action does
// no more than the client's.
type Placer interface {
	// Teleport puts the entity's feet at a place, with no speed left. False when the world does not move this entity, or refuses.
	Teleport(entity uint32, to expr.Vec3) bool
	// Stands is where the entity stands; false when that is not known.
	Stands(entity uint32) (expr.Vec3, bool)
}

// The TeleportTo action and its fields. In 36 of its 37 nodes m_target is who moves and m_locationWS where to, a position or an
// entity. Some turn the body too, by degrees.
const (
	teleportClass = stuname.STUStatescriptActionTeleportTo
	teleportWho   = "m_target"
	teleportWhere = stuname.M_locationWS
	teleportYaw   = stuname.M_worldYawDegrees
	teleportPitch = stuname.M_pitchDegrees
)

func registerTeleport(r *runtime.Registry) {
	r.Handler(teleportTo, teleportClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &attach{Base: runtime.Base{State: s}} }, attachClass)
}

// teleportTo moves entities to a place. One node, a graph that throws its own body out, has the two fields the other way round, so
// they are told apart by what they hold. The goal is a position in m_locationWS, else one in m_target, else where the entity of
// m_locationWS stands. The entities of m_target move; the owner does when that is unset or is the goal; nobody does when it is set
// and names none. HYPOTHESIS for the node that is the other way round: its position is the goal and its entity counts for nothing;
// refuted if a body lands at that entity. The body is not turned.
func teleportTo(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	placer, ok := inst.Comp.World.(Placer)
	if !ok {
		inst.Comp.Warn().Once(teleportClass, "node class %s has no model in this world: no entity is moved", teleportClass)
		inst.Follow(node, "m_outPlug", nil)
		return true
	}
	who, where := teleportField(inst, node, teleportWho), teleportField(inst, node, teleportWhere)
	entities := entitiesOf(who)
	if len(entities) == 0 {
		if _, explicitList := who.(expr.Array); explicitList {
			inst.Follow(node, "m_outPlug", nil)
			return true
		}
		if _, isPlace := who.(expr.Vec3); isPlace || node.Field(teleportWho) == nil {
			entities = []uint32{inst.Comp.Entity}
		} else {
			// the node means somebody it cannot name now: moving the owner in their place would be wrong
			inst.Comp.Warn().Once(teleportClass+"/who", "node class %s: %s names no entity, nothing moves", teleportClass, teleportWho)
			inst.Follow(node, "m_outPlug", nil)
			return true
		}
	}
	to, isPlace := where.(expr.Vec3)
	if !isPlace {
		to, isPlace = who.(expr.Vec3)
	}
	if !isPlace {
		if entity := expr.ToEntity(where); expr.ValidEntity(entity) {
			to, isPlace = placer.Stands(entity)
		}
	}
	moved := false
	if isPlace {
		for _, entity := range entities {
			moved = placer.Teleport(entity, to) || moved
		}
	}
	if moved {
		if node.Field(teleportYaw) != nil || node.Field(teleportPitch) != nil {
			inst.Comp.Warn().Once(teleportClass+"/turn", "node class %s: the turn is not modelled", teleportClass)
		}
	} else {
		inst.Comp.Warn().Once(teleportClass+"/goal", "node class %s: nothing moved, the goal is not known or the world does not move the entity", teleportClass)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// teleportField is what a field of the node holds, nil for an unset one; who moves is read as a whole list.
func teleportField(inst *runtime.Instance, node *graph.Node, name string) expr.Value {
	if node.Field(name) == nil {
		return nil
	}
	if name == teleportWho {
		return inst.EvaluateRef(node.Field(name), nil)
	}
	return inst.Evaluate(node.Field(name), nil)
}

// attachClass is the Attach state. Its client class (vtable 0x266FD50) answers the mover modifier type 8 (+0x1B8, 0xF79BF0); the
// movement states' shared enter 0xD307D0 hangs the modifier on the owner's own mover, and the class's configure (+0x1C0,
// 0xD30200) fills it from the node's fields. The client's own record of the class (meta 0x3197720: ten fields, 0x140 bytes)
// places them where the configure reads them (the schema of this tree lists six, with m_overrideYawInDegreesPS at 0x118: it is at 0x138):
//   - m_parentEntity (+0xF0) the parent entity, to the modifier +0x20 (0xD30299);
//   - m_parentHardPoint (+0xF8) a hard point: when it names one the configure takes a path of junk code (0xD30429..0xD30583), not read;
//   - m_parentBone (+0x100) the parent's bone, as the sub-index +0x24 (0xD30383);
//   - m_parentOffset (+0x108) the offset, a vector in the parent's frame, +0x30 (0xD303AE; none: zero);
//   - m_parentAppliesAimPitch (+0x110) a bool, +0x58: the ground phase sets the state flag 0x8000 with it (0xC487FB, 0xC4894D);
//   - m_softCharacterAttach (+0x118) a bool, +0x5B: the kept-place path of the ground phase (0xC484FD..0xC4884B), with m_targetOffsetMaxDisplacement (+0x128,
//     a radius, -1 when absent) and m_targetCharacterOffset (+0x130, a second point); m_attachFromCurrentPosition (+0x120) a bool: the offset becomes the
//     owner's place now in the parent's frame (0xD306CA..0xD30748);
//   - m_overrideYawInDegreesPS (+0x138) a yaw in degrees, to +0x54 in radians with +0x5A set (0xD3077D..0xD30791).
//
// The modifier's ground phase (+0x40, 0xC484C0) with +0x5B clear writes the movement state's parent (the entity and the
// sub-index, 0xC3ADA0), the offset as its position in that frame, an identity rotation and no velocity, and clears the state
// flag 0x80000 (0xC4890D..0xC489E7); its facing step (+0x38, 0xC47CB0) with +0x5A set turns the body to the parent's rotation
// times the yaw (0xC47CD0..0xC47F85) and sets the flag 0x100000. In the data (graph cache, decoder 30) the class has 28 nodes:
// every one names its parent by a variable; 14 a bone, 3 a variable for it; 3 a hard point; 16 an offset (6 constants, 10
// expressions); m_parentAppliesAimPitch false in 12; m_overrideYawInDegreesPS in 9 (0 in 7, an entity's yaw in 2); none has m_softCharacterAttach or the three
// fields after it. The server holds the owner where the modifier puts it (match.holdAttached, ActiveAttachments).
const (
	attachClass     = stuname.STUStatescriptStateAttach
	attachParent    = stuname.M_parentEntity
	attachHardPoint = stuname.M_parentHardPoint
	attachBone      = stuname.M_parentBone
	attachOffset    = stuname.M_parentOffset
	attachFlag      = stuname.M_parentAppliesAimPitch
	attachKept      = stuname.M_softCharacterAttach
	attachHere      = stuname.M_attachFromCurrentPosition
	attachSecond    = stuname.M_targetCharacterOffset
	attachYaw       = stuname.M_overrideYawInDegreesPS
	attachRadius    = "m_targetOffsetMaxDisplacement"
	boneClass       = "STUConfigVarBone"
)

// Attachment is what an Attach that is on holds: its owner to the parent, at the offset in the parent's frame, and, with Turns,
// facing the parent's yaw plus Yaw degrees.
type Attachment struct {
	Parent uint32
	Offset expr.Vec3
	Yaw    float64
	Turns  bool
	// Bone is the parent's bone (m_parentBone, the sub-index +0x24 of the modifier, 0xD30383) whose frame the offset is in; 0:
	// the parent's origin.
	Bone uint64
	// Kept is the kept-place path (m_softCharacterAttach, +0x5B) with a second point (m_targetCharacterOffset, configure 0xD30200: +0x40, and +0x5C set
	// when the field is given): the ground phase 0xC484C0 keeps the body's place in the parent's frame while it lies within the
	// radius (m_targetOffsetMaxDisplacement, +0x50) of the segment from the offset to Second, else puts it at the offset, and then gives it the
	// velocity that takes it to Second in one step (Second minus its place, over the step's seconds: 0xC48A..0xC48B, 0x9B6A70).
	// So from its second step on the body is held at Second in the parent's frame (Junkrat's RIP-Tire 0x233 n160: 1.4 m ahead of
	// him for its first 1.4 s, n73).
	Kept   bool
	Second expr.Vec3
	// Radius is that radius (m_targetOffsetMaxDisplacement, configure 0xD30200 -> +0x50; -1 when the field is absent). With one
	// (>= 0) the ground phase 0xC484C0 tests the body's place in the parent's frame against the segment from Offset to Second
	// (0xC4860F..0xC4874F) and puts the body back at Offset when it lies farther (0xC48751: MoverShape_SetPosition, no sweep);
	// otherwise, or with a body already in the parent's frame inside it, the place is kept. From there the step's velocity
	// (0xC48A..: Second minus the place over the step) is moved by the mover's own step, so the map stops it: a wall between
	// Junkrat and the RIP-Tire's 1.4 m point (0x233 n160, radius 1) holds the tire on his side (U-0150).
	Radius float64
	// HardPoint is the parent's hard point (m_parentHardPoint, +0xF8; 0: none) the owner is held at: the riders' 0x1217 n7 holds
	// its passenger at the vehicle's hard point #6153, the one the vehicle's PlayScript hands it (param 0x408, DATA). The
	// configure's hard-point path is junk code, not read (above): HYPOTHESIS that the owner is held at the hard point's place in the
	// world (the parent's model's node, as STUConfigVarGetEntityHardPointPosition answers it), the offset added in the parent's
	// frame (match.attachment).
	HardPoint uint64
}

// attach holds its owner on its parent while it is on. The world holds the body (match.holdAttached reads ActiveAttachments
// after each of the body's steps); the state counts the hold for the world (Carrier) so that what pushes a body can leave one
// that is carried alone.
type attach struct {
	runtime.Base
	held bool // the world counts this state's hold (Carrier)
}

// Carrier is a world that counts what carries its entities. Under the client's modifier (0xc484c0) a carried mover lives in its
// parent's frame and has no velocity, so a push finds nothing to act on and has to leave it out.
type Carrier interface {
	// Carry begins (on) or ends the hold of an Attach on the entity; false when the world does not count it.
	Carry(entity uint32, on bool) bool
}

func (a *attach) OnBegin() {
	if carrier, isCarrier := a.Inst.Comp.World.(Carrier); isCarrier {
		if _, ok := attachmentOf(a.State); ok {
			a.held = carrier.Carry(a.Inst.Comp.Entity, true)
		}
	}
}

func (a *attach) OnEnd(finished bool) {
	if !a.held {
		return
	}
	a.held = false
	if carrier, ok := a.Inst.Comp.World.(Carrier); ok {
		carrier.Carry(a.Inst.Comp.Entity, false)
	}
}

// attachmentOf is the attachment of an Attach state as the configure reads its fields (it runs at every tick the modifier is
// hung); false when the parent names no entity, or the owner itself. The flag m_parentAppliesAimPitch and the kept-place path with no
// second point are not modelled, and each is warned of once: the owner is held at the parent's origin plus the offset (HYPOTHESIS, gap-made-entities: the
// data's bones are a few tenths of a metre off it; refuted by a recording of a held body against its parent).
func attachmentOf(s *runtime.State) (Attachment, bool) {
	comp := s.Inst.Comp
	f := s.Node.Fields
	a := Attachment{Parent: expr.ToEntity(s.Evaluate(f[attachParent], false))}
	if !expr.ValidEntity(a.Parent) || a.Parent == comp.Entity {
		return a, false
	}
	if v, ok := s.Evaluate(f[attachOffset], false).(expr.Vec3); ok {
		a.Offset = v
	}
	if f[attachYaw] != nil {
		a.Yaw, a.Turns = expr.Float(s.Evaluate(f[attachYaw], false)), true
	}
	if cfg := f[attachBone]; cfg != nil {
		a.Bone = literalGUID(s, cfg, "bone")
	}
	if cfg := f[attachHardPoint]; cfg != nil {
		a.HardPoint = literalGUID(s, cfg, "m_hardPoint")
	}
	if attachGiven(s, f[attachKept]) && f[attachSecond] != nil {
		if v, ok := s.Evaluate(f[attachSecond], false).(expr.Vec3); ok {
			a.Kept, a.Second, a.Radius = true, v, -1
			if f[attachRadius] != nil {
				a.Radius = expr.Float(s.Evaluate(f[attachRadius], false))
			}
		}
	}
	kept := ""
	if !a.Kept {
		kept = attachKept
	}
	for _, unread := range []struct{ field, what string }{
		{attachFlag, "the state flag 0x8000"},
		{kept, "the kept-place path with no second point (held at the offset)"},
		{attachHere, "the offset from the owner's place (held at the field's offset)"},
	} {
		if unread.field != "" && attachGiven(s, f[unread.field]) {
			comp.Warn().Once(attachClass+"/"+unread.field, "node class %s: %s is not modelled", attachClass, unread.what)
		}
	}
	return a, true
}

// attachGiven reports whether a field of the Attach names something: a bone's asset, or a value that is not 0.
func attachGiven(s *runtime.State, cfg any) bool {
	if cfg == nil {
		return false
	}
	if o, ok := cfg.(data.Object); ok && o["$"] == boneClass {
		return data.GUID(o["m_bone"]) != 0
	}
	return expr.Truthy(s.Evaluate(cfg, false))
}

// ActiveAttachments are the attachments of the Attach states that are on in the component, in instance and state order.
func ActiveAttachments(c *runtime.Component) []Attachment {
	var found []Attachment
	for _, state := range c.StatesOf(attachClass) {
		if _, ok := state.H.(*attach); !ok || !state.Active {
			continue
		}
		if a, ok := attachmentOf(state); ok {
			found = append(found, a)
		}
	}
	return found
}
