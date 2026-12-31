// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// stickClass is STUStatescriptStateSphereInterference, the state a device that landed runs to learn what it stuck to, after
// commit c6a7e5c6 (nodes/stick.go), read again in the 1.74 client. The client builds no class of its own for it: its
// is in no registration of the node factory, whose walk goes to its parent STUStatescriptState, the generic state
// (CODE), so the client only begins and ends it and the server answers it. The client's record of the class (meta,
// seven fields, 0x120 bytes) agrees with the schema: m_sourceEntity (+0xE8) the entity, m_offset (+0xF0) an offset from it,
// m_radius (+0xF8), m_out_InterferingEntity (+0x100, a variable) the entity it touches, m_ignoreStaticWhenAttachedToStatic and m_useProjectileCollision (+0x108, +0x110, bools whose
// reader is not found) and the plug m_onInterference (+0x118). MEASURED (graph cache, decoder 30): eight nodes, in graphs 0x57, 0x96B,
// 0x9BB, 0xC1A, 0xD00, 0x151A, 0x157F and 0x1688, six of them run by made entities' definitions; m_sourceEntity is GetOwner in all,
// the offset one radius or so up (0 to 0.4), the radius 0.015 to 0.29; seven write the variable 6864 and every one of those
// follows the plug to a test of whether that entity carries the target tag 0x0D600000000002BD, whose false branch drops or
// destroys the device. Where the world cannot tell what the sphere touches, the state stays plain and its plug is not followed,
// as before it was modelled. DATA (nz): that tag is on Mei's Ice Wall 0x932, Cryo block 0x90B and 0x3D10 alone, no body carries it, so a
// body answered here always kills the device: the match answers none (no world.Stick). Junkrat's Steel Trap 0x9BB n84 runs when the trap
// is made: thrown into an enemy it died at once (n94 -> n87 -> n86 9999) and could not catch him (user 2026-11-02, TestSteelTrapLandedOnAnEnemyStandsAndCatches).
// INFERRED: the stock server's answer is not in the client; what it answers for the map and for Mei's ice is not modelled.
const (
	stickClass  = stuname.STUStatescriptStateSphereInterference
	stickEntity = stuname.M_sourceEntity
	stickOffset = stuname.M_offset_BD631144
	stickRadius = "m_radius"
	stickOut    = stuname.M_out_InterferingEntity
	stickPlug   = stuname.M_onInterference
)

// StickWorld is a world that knows what a device that landed touches.
type StickWorld interface {
	// StickTo is the entity a sphere of the radius, at the offset from the entity's place, touches; known is false when the world
	// cannot tell (the state then stays plain), and entity 0 with known true says nothing is there.
	StickTo(entity uint32, offset expr.Vec3, radius float64) (stuck uint32, known bool)
}

func registerStick(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &stick{Base: runtime.Base{State: s}} }, stickClass)
}

type stick struct{ runtime.Base }

func (s *stick) OnBegin() {
	world, ok := s.Inst.Comp.World.(StickWorld)
	if !ok {
		s.Inst.Comp.Warn().Once(stickClass, "node class %s has no model in this world: its plug is not followed", stickClass)
		return
	}
	entity := s.Inst.Comp.Entity
	if e := expr.ToEntity(s.Evaluate(s.Field(stickEntity), false)); expr.ValidEntity(e) {
		entity = e
	}
	offset, _ := s.Evaluate(s.Field(stickOffset), false).(expr.Vec3)
	radius := expr.Float(s.Evaluate(s.Field(stickRadius), false))
	stuck, known := world.StickTo(entity, offset, radius)
	if !known {
		s.Inst.Comp.Warn().Once(stickClass+"/unknown", "node class %s: the world cannot tell what its sphere touches, it stays plain", stickClass)
		return
	}
	if target, isVar := expr.Lvalue(s.Field(stickOut)); isVar && stuck != 0 {
		s.Inst.Write(target, true, expr.Entity{ID: stuck})
	}
	s.Inst.Follow(s.Node, stickPlug, s.State)
}
