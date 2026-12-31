// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

var _ nodes.Posed = (*BodyWorld)(nil)

// Animations are the blend-tree sets' clips and the models' nodes under them (package models.Library, which the match gives the
// world from the composition root).
type Animations interface {
	ClipAt(set, alias, category uint64, in animset.Inputs) (uint64, bool)
	Node(model, node, animation uint64) (position, forward props.Vec, ok bool)
}

// ModelNodeInWorld is where a node (a bone or a hard point, by its whole id) of an entity's model is in the world, in its
// skeleton's bind pose where the entity stands and faces: another entity's (and the body's own) as the match places it
// (HardPoint), else the body's own model at its place and yaw. False for an entity whose model the world does not know, or a
// node its model lacks. After commit 3f81ba07 (BodyWorld.ModelNodeInWorld).
func (w *BodyWorld) ModelNodeInWorld(entity uint32, node uint64) (expr.Vec3, bool) {
	if w.HardPoint != nil {
		if at, ok := w.HardPoint(entity, node); ok {
			return at, true
		}
	}
	if w.Animations == nil || w.Model == 0 || entity != w.body || w.Origin == nil {
		return expr.Vec3{}, false
	}
	yaw, faces := w.yawRadians()
	if !faces {
		return expr.Vec3{}, false
	}
	at, _, ok := w.Animations.Node(w.Model, node, 0)
	if !ok {
		return expr.Vec3{}, false
	}
	return nodes.ModelToWorld(*w.Origin, math.Sin(yaw), math.Cos(yaw), expr.Vec3{X: float64(at[0]), Y: float64(at[1]), Z: float64(at[2])}), true
}

// hardPointClass is STUConfigVarGetEntityHardPointPosition {m_entity, m_hardPoint} and bodyHardPointClass STUConfigVarGetEntityVisualHardPointPosition
// : where a hard
// point of the entity's model is in the world. Both are answered by ModelNodeInWorld. gp5: it looks
// the entity up (vt+0x168, none no write), finds the model component, takes the hard
// point's posed local matrix from, passes it through
// and multiplies it by the entity's world rows, writing the point: the
// posed point, not the bind pose the old note guessed. 's step is not read (HYPOTHESIS: the same parent chain).
const (
	hardPointClass     = stuname.STUConfigVarGetEntityHardPointPosition
	bodyHardPointClass = stuname.STUConfigVarGetEntityVisualHardPointPosition
)

// hardPointForwardClass is STUConfigVarGetEntityHardPointZAxis {m_entity, m_hardPoint}: the way a hard point of the entity's model points.
const hardPointForwardClass = stuname.STUConfigVarGetEntityHardPointZAxis

// hardPointYawClass is STUConfigVarGetEntityVisualHardPointZAxisYaw {m_entity, m_hardPoint}: that axis as a yaw in degrees.
const hardPointYawClass = stuname.STUConfigVarGetEntityVisualHardPointZAxisYaw

// ModelNodeForward is the way a node's +z axis of an entity's model points in the world, in its skeleton's bind pose turned by
// the entity's yaw (HardPointForward, else the body's own model as ModelNodeInWorld); false as ModelNodeInWorld.
func (w *BodyWorld) ModelNodeForward(entity uint32, node uint64) (expr.Vec3, bool) {
	if w.HardPointForward != nil {
		if f, ok := w.HardPointForward(entity, node); ok {
			return f, true
		}
	}
	if w.Animations == nil || w.Model == 0 || entity != w.body {
		return expr.Vec3{}, false
	}
	yaw, faces := w.yawRadians()
	if !faces {
		return expr.Vec3{}, false
	}
	_, f, ok := w.Animations.Node(w.Model, node, 0)
	if !ok {
		return expr.Vec3{}, false
	}
	return nodes.ModelToWorld(expr.Vec3{}, math.Sin(yaw), math.Cos(yaw), expr.Vec3{X: float64(f[0]), Y: float64(f[1]), Z: float64(f[2])}), true
}

// PosedNodeInWorld implements nodes.Posed: where a node of the body's model (Model) is, where the body stands (Origin) and
// faces (its yaw), under the first frame of the clip the alias plays under the category, from the first of the given sets that
// answers it. A blend over a plane plays the node nearest its drivers' place (CODE, animset.Blend); its drivers read the set's
// animation parameters (the body 0x1C's throw: x the parameter 0x800000B6, y 0x80000014, CODE through the tree's slots), whose
// values the set's parameter updater (m_animParamUpdater, STUAnimParamUpdater_Biped3P) writes in the client: the y one follows the
// body's aim pitch (animset.AimInputs), so the throw plays its row for the aim, 0x311 when level. The tree's direction IK node (STUAnimGameData_NodeToDirectionIK,
// , applied) turns the root bone toward a yaw the parameter 0x800000B6 gives and reads no pitch: at 0 it
// leaves the pose as it is. After commits 291b9d74 and bde38797, whose world also posed the other
// entities the match knows; here the body alone (the hook's hand, the only caller, is the body's own). False when the world
// knows no animations, no model, no place or facing of the body, no set that answers the alias, or no such node.
func (w *BodyWorld) PosedNodeInWorld(entity uint32, node uint64, sets []uint64, alias, category uint64) (expr.Vec3, bool) {
	if w.Animations == nil || w.Model == 0 || entity != w.body || w.Origin == nil {
		return expr.Vec3{}, false
	}
	yaw, faces := w.yawRadians()
	if !faces {
		return expr.Vec3{}, false
	}
	var in animset.Inputs
	if w.Facing != nil {
		in = animset.AimInputs(w.Facing[1])
	}
	for _, set := range sets {
		clip, plays := w.Animations.ClipAt(set, alias, category, in)
		if !plays {
			continue
		}
		at, _, ok := w.Animations.Node(w.Model, node, clip)
		if !ok {
			return expr.Vec3{}, false
		}
		return nodes.ModelToWorld(*w.Origin, math.Sin(yaw), math.Cos(yaw),
			expr.Vec3{X: float64(at[0]), Y: float64(at[1]), Z: float64(at[2])}), true
	}
	return expr.Vec3{}, false
}
