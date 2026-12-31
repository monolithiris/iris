// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package animset is an animation blend-tree set (an 0x021 STUAnimBlendTreeSet) as the server reads it: the aliases it
// answers and, per alias and animation category, the clips its tree plays. It holds the facts only; package graphmap reads
// the record in the install, the clips' lengths with it, and package graph keeps the result with the graph data.
//
// What the record holds (MEASURED over the 292 sets the 0A5 emote unlocks name, 2026-10-14): m_blendTreeAnimAliases lists the aliases
// the set answers, one for each m_blendTreeItems entry and in the same order (the k-th alias is the k-th item's: the 292
// sets have as many of each, and where an item's clip is also an inner tree of another item, that inner tree's alias is the
// item's); each m_blendTreeItems entry has a tree (m_gameData, STUAnimGameData_BlendTree) whose m_animDatas name clips (m_animationGUID, an
// 0x0A0 animation, with its length m_animDuration in seconds) and whose m_nodes hold inner trees (STUAnimGameData_NodeAnimBlendTreeProxy: m_staticChildGameData the
// tree, m_animAliasGUID its alias) and category selectors (STUAnimGameData_NodeBranchByCategory: m_childNodeIndices the node indices of its children,
// m_packedChildCategoryInfo the category each child answers, 0 for any other), and the other nodes Node lists; a tree plays down its node
// graph from node 0 (Set.Clips).
package animset

import (
	"math"
	"slices"

	"openwatch/internal/game/guidname"
)

// Set is a blend-tree set.
type Set struct {
	// Aliases are the aliases the set answers (m_blendTreeAnimAliases), the k-th the k-th item's.
	Aliases []uint64
	// Selectors are the alias its m_metadataItems entries give an identifier (m_categoryIds -> m_animAliasGUID, the first entry naming it): the
	// clip STUStatescriptActionFindAnimation finds for a hit reaction's m_reactID.
	Selectors map[uint32]uint64 `json:",omitempty"`
	// Items are the trees of its items (m_blendTreeItems' m_gameData), in the record's order.
	Items []*Tree
	// Params are the animation parameters the set's drivers read, by their slot (m_gamedataGlobal's m_paramIds, the list the client's
	// fill walks at the set's +0x198; the set's own longer m_paramIds is another list): a tree's ParamSlots name
	// slots of this list. On Reinhardt's 0x44 alias 0x73 that gives the biped getter's aim parameters 0xB6 and 0x14.
	Params []uint32
	// AimUpdater says the set's m_animParamUpdater is the aim updater (STUAnimParamUpdater_Turret): the client's character then answers the
	// parameters 0x88, 0x89 and 0x8A from the movement state's animation block (world.AimPose).
	AimUpdater bool
	// BipedUpdater says the set's m_animParamUpdater is the biped updater (STUAnimParamUpdater_Biped3P, STUAnimParamUpdater_Biped3P, factory
	// by the type): its body's movement records carry its block (world.BipedPose). Every hero's set has it in 1.74.
	BipedUpdater bool `json:",omitempty"`
	// StopTime is the seconds the set's updater keeps a body in its moving category after the last input (m_holdMovementTime).
	StopTime float32
	// Play are the clip nodes' rates and loop flags, for those that are not rate 1 and looping.
	Play map[uint64]ClipPlay `json:",omitempty"`
	// Parents are the categories a category also counts as (STUAnimCategory m_cachedParentIds), for those with any.
	Parents map[uint64][]uint64 `json:",omitempty"`
	// Seconds are the clips' lengths in seconds, by clip GUID (m_animDatas' m_animDuration, the value in the clip file's header).
	Seconds map[uint64]float32
	// Tagged is the set's table of tagged aliases (m_metadataItems, STUAnimBlendTree_CompiledMetadata), which the bot animation query asks (Set.Query).
	Tagged []Tagged `json:",omitempty"`
	// Baked is the set's gameplay skeleton and baked poses, only while the data is collected (graphmap.BakedRigs).
	Baked any `json:"-"`
}

// Inputs are the values of a set's animation parameters by their id (a Set.Params entry); nil reads every parameter as 0.
type Inputs func(param uint32) float64

// aimPitchParam is the biped updater's aim pitch, by its id in Set.Params.
const aimPitchParam = 0x80000014

// turnLeftParam is 0xB5: (limit - offset) / limit of the updater's turn spring at +0xD0, held in [0, 1]. Its
// init sets the limit +0xC to 2.0944 (2*pi/3) and the offset +0x20 to 0; only a turn past the limit moves the offset
// , and the end of one clears it. So it reads 1 at rest; HYPOTHESIS for a body in such a turn, which is
// not modelled, as 0xB6 is not. The other init may set another limit, only a positive one, and clears
// the offset too: it still reads 1.
const turnLeftParam = 0xB5

// AimInputs are the parameters that follow from a body's aim alone (pitch: the state's +0x42, s16 units, down positive): the
// character tick writes parameter 0x14 as that word in radians times -2/pi, held in [-1, 1]
// , so up is positive and a view straight up reads 1. Every client works it out from the state it has,
// nothing else goes on the wire. The rest reads 0: parameter 0xB6 is the yaw the same tick's turn spring leaves
// at +0x10C (HYPOTHESIS: off 0 only while the body turns; not measured).
func AimInputs(pitch int) Inputs {
	v := max(min(float32(int16(pitch))*(2*math.Pi/65536)*(-2/math.Pi), 1), -1)
	return func(param uint32) float64 {
		switch param &^ paramHighBit {
		case aimPitchParam &^ paramHighBit:
			return float64(v)
		case turnLeftParam:
			return 1
		}
		return 0
	}
}

// Motion is what a body's movement state gives its base updater: the velocity in the world, the yaw (s16 units), and the
// command's throttle bytes (right, forward; the state's +0x20 and +0x21).
type Motion struct {
	Velocity  [3]float64
	Yaw       float64
	Throttles [2]int
	// InputThrottles are the record's throttles of the last command that had any (right, forward).
	InputThrottles [2]int
	// Category is the category the updater holds as parameter 0x18: its index, 0 for none known.
	Category uint64
}

// The movement categories: a body counts as moving while its last input frame is under
// 0.1 s old, whatever its speed.
const (
	CategoryMoving   = 0x05
	CategoryStanding = 0x09
)

// The base updater's movement parameters: 0x8F, 0x8E its +0x40, +0x48; 0x235, 0x236 its +0xA4, +0xAC.
const (
	moveRightParam      = 0x8F
	moveForwardParam    = 0x8E
	velocityLeftParam   = 0x235
	velocityFrontParam  = 0x236
	inputDirectionParam = 0x09 // the last input's direction over pi, right positive
	categoryParam       = 0x18 // the category the updater holds
	// stanceParam is what every hero's standing tree selects its stance clip on. The client's getter answers category 0x68, or 0x69
	// while the updater's turn spring state (+0x100) is 2. A hero's two stance clips differ only in the root bone's rotation, which hit shapes
	// leave out (models.withoutRootYaw), so for hit shapes the two answers are one body and this always answers 0x68. MEASURED on the client:
	// a probe saw 0x68 selected for Ana and state 2 on Sombra, both matching their unturned bodies.
	stanceParam    = 0xB7
	stanceCategory = categoryType<<52 | 0x68
	paramHighBit   = 0x80000000
)

// MoveInputs are in with the movement parameters a moving body answers. (the update, velocity from the
// state's +0x90 over its scale +0x1C, here 1): +0xA4 and +0xAC are the velocity along the model's axes q*(1,0,0) and q*(0,0,1)
// . writes +0x40..+0x48: the throttles as (right, 0, forward) * 1/127,
// each at least -1, of length l, plus
// 0.2*l*(-left, 0, front) of that velocity, held to unit length. INFERRED: the state's rotation q is the yaw
// alone. Not client-checked.
func MoveInputs(in Inputs, m Motion) Inputs {
	yaw := m.Yaw * 2 * math.Pi / 65536
	sin, cos := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	vx, vz := float32(m.Velocity[0]), float32(m.Velocity[2])
	left, front := vx*cos-vz*sin, vx*sin+vz*cos
	x, z, length := throttleDirection(m.Throttles)
	x, z = x-0.2*length*left, z+0.2*length*front
	if sq := x*x + z*z; sq > 1 {
		scale := 1 / float32(math.Sqrt(float64(sq)))
		x, z = x*scale, z*scale
	}
	direction := math.Atan2(float64(m.InputThrottles[0]), float64(m.InputThrottles[1])) / math.Pi
	return func(param uint32) float64 {
		switch param &^ paramHighBit {
		case inputDirectionParam:
			return direction
		case categoryParam:
			return float64(m.Category)
		case moveRightParam:
			return float64(x)
		case moveForwardParam:
			return float64(z)
		case velocityLeftParam:
			return float64(left)
		case velocityFrontParam:
			return float64(front)
		}
		if in == nil {
			return 0
		}
		return in(param)
	}
}

// throttleDirection is: the throttle bytes as a direction and its length.
func throttleDirection(throttles [2]int) (x, z, length float32) {
	x = max(float32(throttles[0])*(1.0/127), -1)
	z = max(float32(throttles[1])*(1.0/127), -1)
	sq := x*x + z*z
	switch {
	case sq < 0.004:
		return x, z, 0
	case sq <= 0.996:
		return x, z, float32(math.Sqrt(float64(sq)))
	}
	scale := 1 / float32(math.Sqrt(float64(sq)))
	return x * scale, z * scale, 1
}

// Tree is a tree of a set: the clips it plays itself and its nodes.
type Tree struct {
	// Alias names the tree where an inner-tree node holds it (m_animAliasGUID); 0 for an item's own tree.
	Alias uint64
	// Clips are the animations the tree plays itself (m_animDatas' m_animationGUID), in order.
	Clips []uint64
	// Nodes are its nodes in the record's order (Node says which classes the server models).
	Nodes []Node
	// ParamSlots are the set's parameter slots its drivers read (m_paramIndexMapping): a driver's input k is ParamSlots[k-1].
	ParamSlots []int
	// Listed are the animations an item's record lists for its tree (the item's m_configSchema STUAnimConfigVar_Schema m_animationRefs), in order,
	// repeats kept: the tree's own clips and the ones its pose sources play (Reinhardt's barrier item 119 of set 0x44 lists
	// 905, 94D, 94D, 082, 956: its clips 905/956/082 and 0x94D once for each of its two aim grids). Nil for an inner tree. The
	// graph data keeps it only for the items that hold an aim node (KeepAimListed).
	Listed []uint64 `json:",omitempty"`
}

// Node is a node of a tree.
type Node struct {
	Tree     *Tree     // an inner tree (STUAnimGameData_NodeAnimBlendTreeProxy)
	Selector *Selector // a category selector (STUAnimGameData_NodeBranchByCategory)
	Sector   *Sector   // a selector by direction (STUAnimGameData_NodeStrafe)
	Blend    *Blend    // a blend over a plane (STUAnimGameData_NodeBlend2d)
	Pass     *Pass     // a node that poses its input and adjusts it (STUAnimGameData_NodeToDirectionIK, STUAnimGameData_NodeSetRotationPS)
	Branch   *Branch   // a choice by conditions (STUAnimGameData_NodeStateMachine, STUAnimGameData_NodeBlendPartition)
	Aim      *Aim      // a grid of aim poses (STUAnimGameData_NodeAnimationPose2d)
	Line     *Line     `json:",omitempty"` // a blend along one driver (STUAnimGameData_NodeBlend1d), read for aim grids only: Class still names it
	// Layers are the nodes of the tree played over this one (m_layerInfos).
	Layers []Layer `json:",omitempty"`
	// Clip is the animation a clip node (STUAnimGameData_NodeAnimation) plays: the entry of the tree's m_animDatas its m_animDataIndex names (0: none).
	Clip uint64
	// Play is how a clip node plays it, for one whose time reads a parameter or that has a speed tag (nil: Set.Play's).
	Play *ClipPlay `json:",omitempty"`
	// Alias is the alias an inner-tree node names without a tree of its own (m_animAliasGUID with no m_staticChildGameData): the set's tree of
	// that alias. HYPOTHESIS (MEASURED 2026-10-16 over the install's 596 sets: 1,251 of the 2,722 inner-tree nodes hold no tree;
	// the client's reading of them is not traced): the node plays what the set plays for that alias.
	Alias uint64
	// Class is the class of a node the reader does not model (empty for a modelled one, and for a node that is none): a
	// resolve that reaches it stops (Set.Clips).
	Class string
}

// Layer is a node of the tree a node carries over itself and its weight (m_nodeIndex, m_allBonesMaskWeight), times its driver when it has one
// (m_weightDriver). MEASURED: Sigma's lift, layer 14 of his base tree, has a driver of constant 0.6; his client's hit shapes fit 0x6E65 plus
// 0.6 of 0x7099 to 0.7 mm, against 10.3 cm at the whole clip. The driver's curve fields are not read.
type Layer struct {
	Node   int
	Weight float32
	Driver *Driver `json:",omitempty"`
}

// Sector picks one of a tree's nodes by a value in [-1, 1], the direction a body moves over pi.:
// the value times 127, held to [-127, 127] and cut to a whole number; the first child whose pair of Ranges holds it, else the last
// child. Slot is the parameter it reads (m_paramIndexPlus1_StrafeAngleDataFlow, +0x38): the tree's m_paramIndexMapping entry Slot-1.
type Sector struct {
	Children []int
	Ranges   []int8 // m_minMaxAnglesQuantized: two ends per child
	Slot     int
}

// pick is the node the sector chooses at the value; -1 for a sector with none.
func (sel *Sector) pick(value float32) int {
	if len(sel.Children) == 0 {
		return -1
	}
	v := int(max(min(value*127, 127), -127))
	for k := range sel.Children {
		if 2*k+1 < len(sel.Ranges) && int(sel.Ranges[2*k]) <= v && v <= int(sel.Ranges[2*k+1]) {
			return sel.Children[k]
		}
	}
	return sel.Children[len(sel.Children)-1]
}

// Pass is a node that poses the node it names and adjusts that pose (a direction IK, STUAnimGameData_NodeToDirectionIK, and STUAnimGameData_NodeSetRotationPS): the clip
// it plays is its input's. CODE: for the class 0x30C2E3AE (STUAnimGameData_NodeToDirectionIK) the byte at
// +64 of the node, for 0xD0275504 (STUAnimGameData_NodeSetRotationPS) the byte at +92, each the class's m_childNodeIndex in the schema.
type Pass struct {
	Input int // m_childNodeIndex
}

// Aim is a grid of poses over two drivers (STUAnimGameData_NodeAnimationPose2d): Columns (+0x32, m_numPoseFramesX) by Rows (+0x33, m_numPoseFramesY) poses, X
// (+0x18, m_blendDriverX) choosing along a row and Y (+0x24, m_blendDriverY) along a column, the pose of cell (column c, row r) being
// the r*Columns+c-th of the node's pose source (+0x30, m_poseDataIndex; UNKNOWN which animation of the set that names: on
// Reinhardt's barrier hold, set 0x44 alias 0x73, the item's animation list holds 0x94D for both of its aim nodes). CODE (the
// class's evaluator, reached from the class switch): Weights.
type Aim struct {
	Columns, Rows int
	X, Y          Driver
	Source        int // m_poseDataIndex
	// Clip is the clip of the set's baked pose the source names (the set's m_gamedataGlobal m_poseDatas[Source], m_animationID), each cell one of
	// its samples. CODE and the
	// client's own list (hitprobe): Symmetra's alias 1 samples baked pose 27, then pose 29 at cell 7 of 5x3.
	Clip uint64 `json:",omitempty"`
}

// AimWeight is a cell of an aim grid and its weight.
type AimWeight struct {
	Cell   int
	Weight float32
}

// Weights are the cells the aim grid blends at the drivers' values x and y (each in [-1, 1]) and their weights, in the client's
// float32 arithmetic: a driver over n > 1 cells is placed at (v+1)/2*(n-1), held in [0, n-1-2^-13 (1.192e-4)]; its
// whole part is the cell, the rest the fraction (a driver over one cell is cell 0, fraction 0). Fractions under 0.004 count as
// 0: none gives the cell alone; one gives the cell and its neighbour along that axis (1-f, f); both give a triangle of the cell
// (1-fx-fy), its right neighbour (fx) and the one below (fy), or, when fx+fy >= 1.0002, of the far corner (1-gx-gy) with
// gx = 1-fx and gy = 1-fy, its left neighbour (gx) and the one above (gy).
func (a *Aim) Weights(x, y float32) []AimWeight {
	w, h := a.Columns, a.Rows
	if w < 1 || h < 1 {
		return nil
	}
	place := func(v float32, n int) (int, float32) {
		if n <= 1 {
			return 0, 0
		}
		f := (v + 1) * 0.5 * float32(n-1)
		f = min(f, float32(n-1)-0.00011920929)
		f = max(f, 0)
		k := int(f)
		return k, f - float32(k)
	}
	cx, fx := place(x, w)
	cy, fy := place(y, h)
	base := w*cy + cx
	switch {
	case fx >= 0.004 && fy >= 0.004:
		if fy <= -0.0001 || fx <= -0.0001 || fx+fy >= 1.0002 {
			gx, gy := 1-fx, 1-fy
			corner := (cy+1)*w + 1 + cx
			return []AimWeight{{corner, 1 - (gx + gy)}, {corner - 1, gx}, {corner - w, gy}}
		}
		return []AimWeight{{base, 1 - (fx + fy)}, {base + 1, fx}, {base + w, fy}}
	case fx >= 0.004:
		return []AimWeight{{base, 1 - fx}, {base + 1, fx}}
	case fy >= 0.004:
		return []AimWeight{{base, 1 - fy}, {base + w, fy}}
	}
	return []AimWeight{{base, 1}}
}

// Values are the aim grid's drivers' values in a tree of a set under the parameters' values (Driver.value).
func (a *Aim) Values(s *Set, t *Tree, in Inputs) (x, y float32) {
	return a.X.value(s, t, in), a.Y.value(s, t, in)
}

// Branch chooses among a tree's nodes by conditions: STUAnimGameData_NodeStateMachine the child of
// the first condition that holds, none when none does; STUAnimGameData_NodeBlendPartition the child of the first condition from the second
// on that holds, else its first child. A nil condition holds.
type Branch struct {
	Children   []int        // m_childNodeIndices
	Conditions []*Condition // m_childConditions
	// FromSecond is STUAnimGameData_NodeBlendPartition's rule: its first child is the default and the first condition is not asked.
	FromSecond bool
	// Partition is how a NodeBlendPartition poses its first child on the bones of the one it chooses (Set.BaseUnder).
	Partition *Partition `json:",omitempty"`
}

// Partition is the bone mask of a STUAnimGameData_NodeBlendPartition (op 5 kind 2 blend): when a
// later child is chosen and the first condition holds too, the pose is the chosen child's with the first child's over it: whole on
// the bones before First, by Weights from First to Last, none after Last (props.BakedRig.Partition). The hip position's share
// (m_childInheritHipPosMultipliers, m_hipBoneIndex) is not read: no node of the install that names a hip bone gives a later child one.
type Partition struct {
	Weights     []float32 // m_bonePartitionWeights: the first child's share, by the rig's bone
	First, Last int       // m_minPartitionBoneIndex, m_maxPartitionBoneIndex
	Isolate     []float32 // m_childIsolateWeights: how far a bone keeps the turn in the model's frame that the chosen child gives it, by child
}

// The condition kinds a Branch evaluates.
const (
	ConditionCompare  = 5  // STUAnimGameData_Condition_DataFlowValueCompare: a parameter against a threshold
	ConditionRange    = 6  // STUAnimGameData_Condition_DataFlowRangeCompare: a parameter within a range
	ConditionAlias    = 8  // STUAnimGameData_Condition_AnimAliasCompare: a parameter's value is an alias
	ConditionEquals   = 9  // STUAnimGameData_Condition_AnimCategoryCompare: a parameter's value is a GUID
	ConditionAnswers  = 13 // STUAnimGameData_Condition_HaveAnimAlias: the set answers an alias
	ConditionAll      = 14 // STUAnimGameData_Condition_LogicCombine: a combination of conditions
	ConditionConstant = 15 // STUAnimGameData_Condition_ConfigBool: a constant
	ConditionExpr     = 25 // STUAnimGameData_Condition_LogicExpression: a boolean expression over its leaves
)

// ClipPlay is how a clip node plays its clip (STUAnimGameData_NodeAnimation): Rate (m_timeDriverScaleOrValue) in lengths of the clip per second, Once (m_timeDriverLoops clear)
// holding its end. MEASURED: Roadhog's layer has rate 1/length and loops once in its length of seconds on the client; rate 0 stays on the
// first frame (Lucio's 0x2CAF, within 1 mm).
//
// CODE: with a parameter slot (m_paramIndexPlus1_TimeDriver, 1-based in the tree's ParamSlots) the node's time
// in lengths of its clip is the parameter's value times Rate plus Offset (m_timeDriverOffset), for a looping node cut to [0, 1); Param is
// that parameter's id (a Set.Params entry, 0 for none). Speed is the tree's tag (m_globalFloats) for the clip's direction key
// (m_animIdentifierGUID, graphmap.strideTag): the speed in m/s the clip's stride is made for, which the updater's stride phase reads (Stride).
type ClipPlay struct {
	Rate   float32
	Once   bool
	Param  uint32  `json:",omitempty"`
	Offset float32 `json:",omitempty"`
	Speed  float32 `json:",omitempty"`
}

// The biped updater's stride phases: 0x1AD the first stride tracker's (its +0x114), 0x2C1 the second's (+0x128).
// CODE: while its category is a moving one (0x05, 0x65) the phase
// grows by the body's ground speed, held to at most 1.5 times the dominant clip's speed tag and to at least 0.25
// times it only when StrideFloored, times the tick's
// seconds over the clip's stride (the tag times the clip's length), wrapped to [0, 1); at any other category it eases to 0, the
// shorter way round, by min(8 times the tick's seconds, 1) of the way. The two trackers are the same unless the
// updater's +0x30 flag is set.
const (
	strideParam  = 0x1AD
	strideParam2 = 0x2C1
	strideLeast  = 0.25 // the tracker's minimum and maximum speed over the tag
	strideMost   = 1.5
	strideEase   = 8
)

// Stride is the stride a clip node plays by, when its time reads the updater's stride phase: the metres a body moves over one loop
// of its clip (its speed tag times the clip's length), and the tag; false for a node whose time reads something else or has no tag.
func (s *Set) Stride(n *Node) (stride, tag float64, ok bool) {
	if n == nil || n.Play == nil || n.Play.Speed <= 0 {
		return 0, 0, false
	}
	if p := n.Play.Param &^ paramHighBit; p != strideParam && p != strideParam2 {
		return 0, 0, false
	}
	length := float64(s.Seconds[n.Clip])
	return float64(n.Play.Speed) * length, float64(n.Play.Speed), length > 0
}

// StrideStep is the stride phase after a tick of seconds at a ground speed, on a clip of the stride and speed tag (Stride),
// moving or not (the category's), from phase. floored holds the speed to at least strideLeast times the tag:
// only when the set's stop time (the block's +0xC8) is about 0 or the last input (+4) is at least that old (StrideFloored).
func StrideStep(phase, seconds, speed, stride, tag float64, moving, floored bool) float64 {
	if !moving || stride <= 0 {
		d := math.Mod(-phase, 1) // 0 - phase, the shorter way round
		if d > 0.5 {
			d -= 1
		} else if d < -0.5 {
			d += 1
		}
		next := phase + d*min(strideEase*seconds, 1)
		return next - math.Floor(next)
	}
	speed = min(speed, strideMost*tag)
	if floored {
		speed = max(speed, strideLeast*tag)
	}
	next := phase + speed*seconds/stride
	return next - math.Floor(next)
}

// StrideFloored says the tracker holds the speed to its least (StrideStep): a stop time of about 0 (against,
// 1.19e-4), or a last input at least the stop time ago; hasInput false is no input yet (the block's +4 of -1 counts from tick 0).
// NOT MODELLED: also moves +4 to a tick whose ramped speed passes 3 m/s in the first 0.67 s of its +0x1C.
func StrideFloored(stopTime, sinceInput float64, hasInput bool) bool {
	return stopTime <= 0.00011920929 || !hasInput || sinceInput >= stopTime
}

// StrideSeconds is the time in a stride node's clip (Stride) at the phase: the phase times the node's rate plus its offset, in
// lengths of the clip, cut to [0, 1) for a looping node.
func (s *Set) StrideSeconds(n *Node, phase float64) float64 {
	p := n.Play
	t := phase*float64(p.Rate) + float64(p.Offset)
	if p.Once {
		t = min(max(t, 0), 1)
	} else {
		t -= math.Floor(t)
	}
	return t * float64(s.Seconds[n.Clip])
}

// LayerSeconds is the time in a layer clip after seconds of playing it.
func (s *Set) LayerSeconds(clip uint64, seconds float64) float64 {
	rate, once := 1.0, false
	if p, has := s.Play[clip]; has {
		rate, once = float64(p.Rate), p.Once
	}
	length := float64(s.Seconds[clip])
	t := seconds * rate * length
	if length <= 0 {
		return 0
	}
	if once {
		return min(t, length)
	}
	return math.Mod(t, length)
}

// Condition is a condition of a Branch. CODE:
// - 6: the parameter in Slot (+28, m_paramIndexPlus1_DataFlowGUID: the tree's m_paramIndexMapping entry Slot-1) is within Range (+16, m_range), both
// ends widened by 2^-23; Outside (+24, m_compareMode) asks for the opposite;
// - 9: the value the parameter in Slot (+25, m_paramIndexPlus1_DataFlowGUID) holds is the GUID Value (+16, m_categoryGUID); a parameter with no value
// answers false. The comparison is the evaluation context's at +152, which its constructor sets to:
// equality; the flag at +24 (m_doExactMatchOnly) it is given is not read;
// - 8: the value the parameter in Slot (+26, m_paramIndexPlus1_DataFlowGUID) holds (: the context's +0x40 list of 8-byte values, by the
// tree's slot table) is the alias Value (+16, m_animAliasGUID); with Check (+24, m_onlyForHaveAnimAlias) set a value the set does not answer
// counts as none; Outside (+25, m_negateResult) asks for the opposite. The client keeps
// a per-context cache of the value (+0xC9 the slot, +0xCA a change count, +0xB0 the cached value when the count is 0 and bit
// 0 of +0xC8 is set), the same value while the slot holds it;
// - 13: the set answers the alias Value, Outside (+24, m_negateResult)
// negates;
// - 14: Of in order (+16, m_operands): with Mode (+32, m_logicOperation) 0 or 1 all of them must hold (the loop stops at the first
// that does not), with 2 or more any one (it stops at the first that does); bit 0 of Mode negates the answer; a nil
// entry is skipped;
// - 15: Constant (+16, m_true).
type Condition struct {
	Kind     int
	Slot     int
	Value    uint64
	Range    [2]float64
	Outside  bool
	Of       []*Condition
	Mode     int
	Constant bool
	Check    bool // kind 8's m_onlyForHaveAnimAlias
	// Kind 25: the expression's nodes (op, negate, left, right; an operand k > 0 is node k-1, k < 0 leaf !k), its leaves
	// (none counts as true) and the bits that negate them.
	Expr       [][4]int
	Leaves     []*Condition
	LeafNegate uint32
	// Exact is kind 9's m_doExactMatchOnly: the value must be the GUID itself, no category that counts as it (Set.countsAs).
	Exact bool
	// Kind 5 (STUAnimGameData_Condition_DataFlowValueCompare): how the parameter compares to Threshold, the same field as kind 6's Outside, read as a number.
	Compare   int
	Threshold float32
}

// Blend is a blend over a plane (STUAnimGameData_NodeBlend2d): at each of its points (m_blendDriverValues) the pose of the node it lists beside it
// (m_childNodeIndices, an index into the tree's nodes); two drivers give the place on the plane, X (m_blendDriverX) against the points' x
// and Y (m_blendDriverY) against their y. CODE: with m_highDetailServerPose clear it plays
// the one node whose point is nearest the drivers' place; with it set, the three nearest, weighted by projection
// along the segments between them, the nearest one being the node names the blend's own. MEASURED
// (body 0x1C's set 0x2A, alias 0x3B, the hook's throw): nine points, x in {-0.5, 0, 0.5} and y in {1, 0, -1}, each a clip
// node, m_highDetailServerPose clear; X reads the set's parameter 0x800000B6, Y 0x80000014, both clamped to [-1, 1].
type Blend struct {
	Points   [][2]float64
	Children []int
	X, Y     Driver
	Weighted bool // m_highDetailServerPose
}

// Driver is a blend driver (STUAnimGameData_BlendDriver): a value from an animation parameter of the set, or a constant.
// CODE: input 0 gives Scale itself; input k (1 to
// 254) the parameter in the set's slot ParamSlots[k-1] of the driver's tree (0 past the list), times Scale plus Offset; 255
// a value of the playing instance that is not read (UNKNOWN: read as 0, and no driver of the install's sets the server
// poses uses it). Then Clamp holds it in [-1, 1], else Wrap brings it there by steps of 2; Curve 2 squares it keeping its
// sign, 3 cubes it.
type Driver struct {
	Input         uint8   // m_paramIndexPlus1_Driver
	Scale, Offset float64 // m_valueOrScale, m_offset
	Wrap          bool    // m_doWrap
	Clamp         bool    // m_doClamp
	Curve         uint8   // m_pow
}

// unreadInput is the driver input of the playing instance's own value.
const unreadInput = 0xFF

// value is the driver's value in a tree of a set under the parameters' values, in the client's float32 arithmetic.
func (d Driver) value(s *Set, t *Tree, in Inputs) float32 {
	v := float32(d.Scale)
	if d.Input != 0 {
		var p float32
		if k := int(d.Input) - 1; d.Input != unreadInput && in != nil && k < len(t.ParamSlots) {
			if slot := t.ParamSlots[k]; slot >= 0 && slot < len(s.Params) {
				p = float32(in(s.Params[slot]))
			}
		}
		v = p*float32(d.Scale) + float32(d.Offset)
	}
	switch {
	case d.Clamp:
		v = max(min(v, 1), -1)
	case d.Wrap:
		for v < -1 {
			v += 2
		}
		for v > 1 {
			v -= 2
		}
	}
	switch d.Curve {
	case 2:
		v *= float32(math.Abs(float64(v)))
	case 3:
		v *= v * v
	}
	return v
}

// nearest is the index of the blend's point nearest (x, y): the first of the least squared distance; -1 for none.
func (b *Blend) nearest(x, y float32) int {
	best, at := float32(math.MaxFloat32), -1
	for k, p := range b.Points {
		dx, dy := float32(p[0])-x, float32(p[1])-y
		if d := dy*dy + dx*dx; d < best {
			best, at = d, k
		}
	}
	return at
}

// Selector picks one of a tree's nodes by the value of one of the set's parameters, the animation category the playing state
// names (objectAt).
type Selector struct {
	// Children are the node indices of the tree it chooses among (m_childNodeIndices), Categories the word each answers (m_packedChildCategoryInfo,
	// categoryGUID).
	Children   []int
	Categories []uint32
	// Slot is the parameter it reads (m_paramIndexPlus1_CategoryDataFlow, +88): the tree's m_paramIndexMapping entry Slot-1; 0 reads no value.
	Slot int
}

// categoryGUID is the GUID a selector's word names. CODE: the low 31 bits of the
// word under the type bits of 0x028, and 0 for a word whose low bits
// are 0; bit 31 goes to the comparison as a flag that the context's comparison does not read. So
// 0x8000006E and 0x6E both name the category 0x028000000000006E (MEASURED: Wrecking Ball's set 0x84A lists [0x8000006E, 0x82,
// 0] for alias 0x5A5 where the sitting emote's set 0x648 lists [0x8000006E, 0x80000082, 0]).
func categoryGUID(word uint32) uint64 {
	if word&0x7FFFFFFF == 0 {
		return 0
	}
	return categoryType<<52 | uint64(word&0x7FFFFFFF)
}

// categoryType is the GUID type of an animation category (the 0x028 of 0x028000000000006E), in the GUID's bits 52 up.
const categoryType = 0x028

// pick is the node a selector chooses when the parameter it reads holds value: the child of the first word
// that names it, else the last child; -1 for a selector with none.
func (sel *Selector) pick(value uint64) int {
	n := min(len(sel.Categories), len(sel.Children))
	if n == 0 {
		return -1
	}
	for k := range n {
		if categoryGUID(sel.Categories[k]) == value {
			return sel.Children[k]
		}
	}
	return sel.Children[n-1]
}

// pickHeld is pick under the animator's comparison (Set.countsAs): a word's high bit marks its entry exact.
func (sel *Selector) pickHeld(s *Set, value uint64) int {
	n := min(len(sel.Categories), len(sel.Children))
	if n == 0 {
		return -1
	}
	for k := range n {
		if s.countsAs(value, categoryGUID(sel.Categories[k]), int32(sel.Categories[k]) < 0) {
			return sel.Children[k]
		}
	}
	return sel.Children[n-1]
}

// objectAt is the GUID the parameter in a tree's slot holds. HYPOTHESIS (the reading every
// selector had before, MEASURED on the emote sets' lengths): the playing state's animation category, whatever the parameter;
// the client that fills the instance's parameters (+64 of its context) is not read. Every selector of the emote sets
// and of Wrecking Ball's alias 0x5A5 reads a slot (the parameters E4, E5 and 0x800000B6), never 0. What would show it wrong: a
// selector whose child under the state's category differs from the clip the client plays.
func objectAt(slot int, category uint64) uint64 {
	if slot == 0 {
		return 0
	}
	return category
}

// objectOf is objectAt with what the parameter is known to hold: parameter 0x18 is the movement category of the updater,
// for a body whose category is known (Motion.Category); anything else as objectAt.
func objectOf(s *Set, t *Tree, in Inputs, slot int, category uint64) uint64 {
	if in != nil && slot > 0 && slot-1 < len(t.ParamSlots) {
		if k := t.ParamSlots[slot-1]; k >= 0 && k < len(s.Params) && s.Params[k]&^paramHighBit == categoryParam {
			if held := uint64(in(s.Params[k])); held != 0 {
				return categoryType<<52 | held
			}
		}
	}
	if in != nil && slot > 0 && slot-1 < len(t.ParamSlots) {
		if k := t.ParamSlots[slot-1]; k >= 0 && k < len(s.Params) && s.Params[k]&^paramHighBit == stanceParam {
			return stanceCategory
		}
	}
	return objectAt(slot, category)
}

// aliasAt is the alias the parameter in a tree's slot holds, as a kind-8 condition reads it (the raw 8 bytes compared
// with the condition's alias). HYPOTHESIS (hk10): the only object the server knows a parameter holds is the playing state's
// animation category (objectAt), a GUID of type 0x028, never an alias (type 0x0C8), so an alias parameter reads as none; what
// fills the client's alias parameters is not traced. MEASURED on Reinhardt's set 0x44 item 0 (alias 0x...02): its branches n2,
// n4, n5 and n10 ask kind-8 conditions "slot holds some alias" (m_animAliasGUID 0, m_negateResult set) on slots 2, 10, 11, 12, 13 whose
// chosen children are null nodes; read as none they fall through to n7, the category tree 0x...80044099 (Barrier Field's
// hold 0x956 under 0x...CA). What would show it wrong: a recording whose base pose with no StateAnim on is not that tree's.
func aliasAt(slot int, category uint64) uint64 {
	if v := objectAt(slot, category); v>>52 == aliasType {
		return v
	}
	return 0
}

// aliasType is the GUID type of an animation alias (the 0x0C8 of 0x0C80000000000002), in the GUID's bits 52 up.
const aliasType = 0x0C8

// paramAt is the number the parameter in a tree's slot holds, read as a driver's input reads it (Driver.value, scale 1).
func paramAt(s *Set, t *Tree, in Inputs, slot int) float32 {
	if slot <= 0 || slot >= unreadInput {
		return 0
	}
	return Driver{Input: uint8(slot), Scale: 1}.value(s, t, in)
}

// exprNode is a kind 25 expression's node k: the left operand, the right when an op 0 (and) has a true left or another op (or) a false one.
// : a left operand 0 answers false; a right operand 0 keeps the left's answer.
func (c *Condition) exprNode(k int, leaf func(int) (bool, bool), depth int) (bool, bool) {
	if k < 0 || k >= len(c.Expr) || depth > maxDepth {
		return false, false
	}
	node := c.Expr[k]
	operand := func(x int, none bool) (bool, bool) {
		switch {
		case x > 0:
			return c.exprNode(x-1, leaf, depth+1)
		case x < 0:
			return leaf(^x)
		}
		return none, true
	}
	v, known := operand(node[2], false)
	if !known {
		return false, false
	}
	if (node[0] == 0) == v {
		if v, known = operand(node[3], v); !known {
			return false, false
		}
	}
	return v != (node[1] != 0), true
}

// countsAs says a category held matches an entry naming another (the comparison the client's animator gives the
// evaluation): the same GUID, or, unless the entry is exact, an entry in the held category's m_cachedParentIds list (Set.Parents).
func (s *Set) countsAs(held, entry uint64, exact bool) bool {
	if held == entry {
		return true
	}
	if exact || s == nil || entry>>52 != categoryType {
		return false
	}
	return slices.ContainsFunc(s.Parents[held], func(parent uint64) bool { return uint32(parent) == uint32(entry) }) // the list holds ids (uint), not GUIDs
}

// holds evaluates a condition (Condition says how); known is false for a kind the server does not evaluate.
func (c *Condition) holds(s *Set, t *Tree, category uint64, in Inputs, depth int) (holds, known bool) {
	if c == nil {
		return true, true
	}
	if depth > maxDepth {
		return false, false
	}
	switch c.Kind {
	case ConditionCompare:
		const eps = 1.1920929e-07
		d := paramAt(s, t, in, c.Slot) - c.Threshold
		switch c.Compare {
		case 0:
			return d > -eps && d < eps, true
		case 1:
			return !(d > -eps && d < eps), true
		case 2:
			return -eps >= d, true
		case 3:
			return d >= eps, true
		case 4:
			return eps > d, true
		case 5:
			return d > -eps, true
		}
		return false, true
	case ConditionRange:
		const eps = 1.1920929e-07
		v := paramAt(s, t, in, c.Slot)
		lo, hi := float32(min(c.Range[0], c.Range[1])), float32(max(c.Range[0], c.Range[1]))
		if c.Outside {
			return v < lo+eps || v > hi-eps, true
		}
		return v > lo-eps && v < hi+eps, true
	case ConditionEquals:
		v := objectOf(s, t, in, c.Slot, category)
		return v != 0 && s.countsAs(v, c.Value, c.Exact), true
	case ConditionAlias:
		v := aliasAt(c.Slot, category)
		if c.Check && v != 0 && s.treeOf(v) == nil {
			v = 0
		}
		return (v == c.Value) != c.Outside, true
	case ConditionAnswers:
		return (c.Value != 0 && s.treeOf(c.Value) != nil) != c.Outside, true
	case ConditionAll:
		all := c.Mode&^1 == 0
		last := false
		for _, sub := range c.Of {
			if sub == nil {
				continue
			}
			h, ok := sub.holds(s, t, category, in, depth+1)
			if !ok {
				return false, false
			}
			last = h
			if h != all {
				break
			}
		}
		if c.Mode&1 != 0 {
			return !last, true
		}
		return last, true
	case ConditionExpr:
		leaf := func(k int) (bool, bool) {
			held := true
			if k < len(c.Leaves) && c.Leaves[k] != nil {
				h, known := c.Leaves[k].holds(s, t, category, in, depth+1)
				if !known {
					return false, false
				}
				held = h
			}
			return held != (c.LeafNegate>>(k&31)&1 != 0), true
		}
		if len(c.Expr) == 0 {
			return leaf(0)
		}
		return c.exprNode(0, leaf, depth+1)
	case ConditionConstant:
		return c.Constant, true
	}
	return false, false
}

// choose is the node a branch chooses (Branch says how): -1 for none; known is false for a condition the server does not
// evaluate.
func (b *Branch) choose(s *Set, t *Tree, category uint64, in Inputs, depth int) (child int, known bool) {
	k, known := b.chosen(s, t, category, in, depth)
	if k < 0 {
		return -1, known
	}
	return b.Children[k], known
}

// chosen is choose's child by its place in Children.
func (b *Branch) chosen(s *Set, t *Tree, category uint64, in Inputs, depth int) (k int, known bool) {
	first := 0
	if b.FromSecond {
		first = 1
	}
	for k := first; k < len(b.Conditions) && k < len(b.Children); k++ {
		h, ok := b.Conditions[k].holds(s, t, category, in, depth)
		if !ok {
			return -1, false
		}
		if h {
			return k, true
		}
	}
	if b.FromSecond && len(b.Children) > 0 {
		return 0, true
	}
	return -1, true
}

// resolve is the clip a tree plays down its node graph from its root, node 0 (in the trees read here the one node no other
// names), each node giving the child it plays as the client's dominant child does: a selector the child its
// parameter picks, a pass node its input, a branch the child of its condition, a blend over a plane the node nearest its
// drivers' place, an inner tree its own root, a node that names an alias the set's tree of that alias, a clip
// node its clip; a tree without nodes its first clip. false when it reaches a node the reader does not model or that plays
// nothing.
func (t *Tree) resolve(s *Set, category uint64, in Inputs, depth int) (uint64, bool) {
	n, ok := t.resolveNode(s, category, in, depth)
	if !ok {
		return 0, false
	}
	return n.Clip, true
}

// resolveNode is the clip node resolve reaches (for a tree without nodes, a node of its first clip).
func (t *Tree) resolveNode(s *Set, category uint64, in Inputs, depth int) (*Node, bool) {
	switch {
	case t == nil || depth > maxDepth:
		return nil, false
	case len(t.Nodes) == 0 && len(t.Clips) > 0:
		return &Node{Clip: t.Clips[0]}, true
	}
	return t.nodeAt(s, 0, category, in, depth)
}

func (t *Tree) node(s *Set, k int, category uint64, in Inputs, depth int) (uint64, bool) {
	n, ok := t.nodeAt(s, k, category, in, depth)
	if !ok {
		return 0, false
	}
	return n.Clip, true
}

// nodeAt is the clip node node k plays (node).
func (t *Tree) nodeAt(s *Set, k int, category uint64, in Inputs, depth int) (*Node, bool) {
	if depth > maxDepth || k < 0 || k >= len(t.Nodes) {
		return nil, false
	}
	n := &t.Nodes[k]
	switch {
	case n.Class != "":
		return nil, false
	case n.Clip != 0:
		return n, true
	case n.Tree != nil:
		return n.Tree.resolveNode(s, category, in, depth+1)
	case n.Alias != 0:
		return s.treeOf(n.Alias).resolveNode(s, category, in, depth+1)
	case n.Selector != nil:
		return t.nodeAt(s, n.Selector.pickHeld(s, objectOf(s, t, in, n.Selector.Slot, category)), category, in, depth+1)
	case n.Sector != nil:
		if in == nil {
			return nil, false // no body moves here: the reading of Clips and BaseClip stands
		}
		return t.nodeAt(s, n.Sector.pick(paramAt(s, t, in, n.Sector.Slot)), category, in, depth+1)
	case n.Pass != nil:
		return t.nodeAt(s, n.Pass.Input, category, in, depth+1)
	case n.Branch != nil:
		child, known := n.Branch.choose(s, t, category, in, depth+1)
		if !known {
			return nil, false
		}
		return t.nodeAt(s, child, category, in, depth+1)
	case n.Blend != nil:
		b := n.Blend
		p := b.nearest(b.X.value(s, t, in), b.Y.value(s, t, in))
		if p < 0 || p >= len(b.Children) {
			return nil, false
		}
		return t.nodeAt(s, b.Children[p], category, in, depth+1)
	}
	return nil, false
}

// BaseNodeAt is the clip node of the set's base tree (its Aliases[0], as BaseClipAt) under the category and parameters, for its
// time (Stride); false where the tree's walk stops short (BaseClipAt's answer is then its fallback reading's, which has no node).
func (s *Set) BaseNodeAt(category uint64, in Inputs) (*Node, bool) {
	if s == nil || len(s.Aliases) == 0 || s.Aliases[0] == 0 {
		return nil, false
	}
	return s.treeOf(s.Aliases[0]).resolveNode(s, category, in, 0)
}

// LayerClip is a clip a layer plays and the layer's weight.
type LayerClip struct {
	Clip   uint64
	Weight float32
}

// LayerClips are the clips of the layers the nodes on an alias' resolved way carry (Node.Layers), in order: what the tree plays
// over the clip ClipAt names. A layer may carry layers of its own, which follow it: a crouched Sigma plays 0x7300 over his layer
// 0x7307. A layer that reaches nothing or a node the reader does not model (an aim grid) gives none.
func (s *Set) LayerClips(alias, category uint64, in Inputs) []LayerClip {
	if s == nil {
		return nil
	}
	var out []LayerClip
	t := s.treeOf(alias)
	if t != nil && len(t.Nodes) > 0 {
		t.layers(s, 0, category, in, 0, &out)
	}
	return out
}

// Line is a blend of children along one driver (STUAnimGameData_NodeBlend1d): its dominant child is the one whose point is nearest the driver's value
// . Symmetra's alias 1 holds her two aim grids in one, its driver the
// constant 0, and the client samples the first.
type Line struct {
	X        Driver
	Points   []float32
	Children []int
}

// nearest is the dominant child at a driver value; -1 for none.
func (l *Line) nearest(v float32) int {
	best, child := float32(math.MaxFloat32), -1
	for i, p := range l.Points {
		if i >= len(l.Children) {
			break
		}
		if d := max(p-v, v-p); d < best {
			best, child = d, l.Children[i]
		}
	}
	return child
}

// LayerAim is an aim grid a layer plays (Aim): its clip, the cells its drivers blend, and the layer's weight.
type LayerAim struct {
	Clip   uint64
	Pose   int // the set's baked pose the grid's cells are samples of (Aim.Source): a clip is baked several times, with different sample counts
	Cells  []AimWeight
	Weight float32
}

// LayerAims are the aim grids of the layers the nodes on an alias' resolved way carry, in order, as LayerClips with the grids it leaves out.
// A grid whose clip the data does not name gives none.
func (s *Set) LayerAims(alias, category uint64, in Inputs) []LayerAim {
	if s == nil {
		return nil
	}
	var out []LayerAim
	t := s.treeOf(alias)
	if t != nil && len(t.Nodes) > 0 {
		t.layerAims(s, 0, category, in, 0, &out)
	}
	return out
}

// aimAt is the aim node the way from node k ends at and the tree that holds it; nil for a way that ends elsewhere.
func (t *Tree) aimAt(s *Set, k int, category uint64, in Inputs, depth int) (*Aim, *Tree) {
	if t == nil || depth > maxDepth || k < 0 || k >= len(t.Nodes) {
		return nil, nil
	}
	n := t.Nodes[k]
	switch {
	case n.Aim != nil:
		return n.Aim, t
	case n.Line != nil:
		return t.aimAt(s, n.Line.nearest(n.Line.X.value(s, t, in)), category, in, depth+1)
	case n.Class != "" || n.Clip != 0:
	case n.Tree != nil:
		return n.Tree.aimAt(s, 0, category, in, depth+1)
	case n.Alias != 0:
		return s.treeOf(n.Alias).aimAt(s, 0, category, in, depth+1)
	case n.Selector != nil:
		return t.aimAt(s, n.Selector.pickHeld(s, objectOf(s, t, in, n.Selector.Slot, category)), category, in, depth+1)
	case n.Sector != nil:
		if in != nil {
			return t.aimAt(s, n.Sector.pick(paramAt(s, t, in, n.Sector.Slot)), category, in, depth+1)
		}
	case n.Pass != nil:
		return t.aimAt(s, n.Pass.Input, category, in, depth+1)
	case n.Branch != nil:
		if child, known := n.Branch.choose(s, t, category, in, depth+1); known {
			return t.aimAt(s, child, category, in, depth+1)
		}
	}
	return nil, nil
}

// layerAims walks the way as layers does and gathers the aim grids of the layers on it.
func (t *Tree) layerAims(s *Set, k int, category uint64, in Inputs, depth int, out *[]LayerAim) {
	if t == nil || depth > maxDepth || k < 0 || k >= len(t.Nodes) {
		return
	}
	n := t.Nodes[k]
	for _, l := range n.Layers {
		weight := l.Weight
		if l.Driver != nil {
			weight *= l.Driver.value(s, t, in)
		}
		if weight <= 0 {
			continue
		}
		if aim, held := t.aimAt(s, l.Node, category, in, depth+1); aim != nil && aim.Clip != 0 {
			x, y := aim.X.value(s, held, in), aim.Y.value(s, held, in)
			*out = append(*out, LayerAim{aim.Clip, aim.Source, aim.Weights(x, y), weight})
		}
	}
	switch {
	case n.Class != "" || n.Clip != 0 || n.Aim != nil:
	case n.Tree != nil:
		if len(n.Tree.Nodes) > 0 {
			n.Tree.layerAims(s, 0, category, in, depth+1, out)
		}
	case n.Alias != 0:
		if inner := s.treeOf(n.Alias); inner != nil && len(inner.Nodes) > 0 {
			inner.layerAims(s, 0, category, in, depth+1, out)
		}
	case n.Selector != nil:
		t.layerAims(s, n.Selector.pickHeld(s, objectOf(s, t, in, n.Selector.Slot, category)), category, in, depth+1, out)
	case n.Sector != nil:
		if in != nil {
			t.layerAims(s, n.Sector.pick(paramAt(s, t, in, n.Sector.Slot)), category, in, depth+1, out)
		}
	case n.Pass != nil:
		t.layerAims(s, n.Pass.Input, category, in, depth+1, out)
	case n.Branch != nil:
		if child, known := n.Branch.choose(s, t, category, in, depth+1); known {
			t.layerAims(s, child, category, in, depth+1, out)
		}
	case n.Blend != nil:
		b := n.Blend
		if p := b.nearest(b.X.value(s, t, in), b.Y.value(s, t, in)); p >= 0 && p < len(b.Children) {
			t.layerAims(s, b.Children[p], category, in, depth+1, out)
		}
	}
}

// Under is what a partition poses over a set's base clip: the clip node its first child plays, its mask and the chosen child's isolate weight.
// By is nil in data made before decoder 126, which knows that the node blends but not on which bones.
type Under struct {
	Node    *Node
	By      *Partition
	Isolate float32
}

// BaseUnder is the first partition on the way the set's base tree resolves (BaseNodeAt) that blends two clips: a crouched body's trees
// (guidname.AnimCategoryCrouchStill, CrouchMoving) put the crouch clip on the hips and legs of the standing or the moving one. False for none.
// shortcut: one partition, as no way of the install's hero trees holds two; gather them all when one does.
func (s *Set) BaseUnder(category uint64, in Inputs) (Under, bool) {
	if s == nil || len(s.Aliases) == 0 {
		return Under{}, false
	}
	return s.treeOf(s.Aliases[0]).under(s, 0, category, in, 0)
}

func (t *Tree) under(s *Set, k int, category uint64, in Inputs, depth int) (Under, bool) {
	if t == nil || depth > maxDepth || k < 0 || k >= len(t.Nodes) {
		return Under{}, false
	}
	n := t.Nodes[k]
	switch {
	case n.Class != "" || n.Clip != 0:
	case n.Tree != nil:
		return n.Tree.under(s, 0, category, in, depth+1)
	case n.Alias != 0:
		return s.treeOf(n.Alias).under(s, 0, category, in, depth+1)
	case n.Selector != nil:
		return t.under(s, n.Selector.pickHeld(s, objectOf(s, t, in, n.Selector.Slot, category)), category, in, depth+1)
	case n.Sector != nil:
		if in != nil {
			return t.under(s, n.Sector.pick(paramAt(s, t, in, n.Sector.Slot)), category, in, depth+1)
		}
	case n.Pass != nil:
		return t.under(s, n.Pass.Input, category, in, depth+1)
	case n.Blend != nil:
		b := n.Blend
		if p := b.nearest(b.X.value(s, t, in), b.Y.value(s, t, in)); p >= 0 && p < len(b.Children) {
			return t.under(s, b.Children[p], category, in, depth+1)
		}
	case n.Branch != nil:
		b := n.Branch
		c, known := b.chosen(s, t, category, in, depth+1)
		if !known || c < 0 {
			return Under{}, false
		}
		if p := b.Partition; b.FromSecond && c > 0 && len(b.Conditions) > 0 {
			if holds, known := b.Conditions[0].holds(s, t, category, in, depth+1); holds && known {
				if first, plays := t.nodeAt(s, b.Children[0], category, in, depth+1); plays && first.Clip != 0 {
					u := Under{Node: first, By: p}
					if p != nil && c < len(p.Isolate) {
						u.Isolate = p.Isolate[c]
					}
					return u, true
				}
			}
		}
		return t.under(s, b.Children[c], category, in, depth+1)
	}
	return Under{}, false
}

// layers walks the way node resolves from node k and gathers the clips of the layers on it.
func (t *Tree) layers(s *Set, k int, category uint64, in Inputs, depth int, out *[]LayerClip) {
	if t == nil || depth > maxDepth || k < 0 || k >= len(t.Nodes) {
		return
	}
	n := t.Nodes[k]
	for _, l := range n.Layers {
		weight := l.Weight
		if l.Driver != nil {
			weight *= l.Driver.value(s, t, in)
		}
		if weight <= 0 {
			continue
		}
		if clip, ok := t.node(s, l.Node, category, in, depth+1); ok {
			*out = append(*out, LayerClip{clip, weight})
		}
		own := len(*out)
		t.layers(s, l.Node, category, in, depth+1, out) // the layers a layer carries itself, at its weight of theirs
		for i := own; i < len(*out); i++ {
			(*out)[i].Weight *= weight
		}
	}
	switch {
	case n.Class != "" || n.Clip != 0:
	case n.Tree != nil:
		if len(n.Tree.Nodes) > 0 {
			n.Tree.layers(s, 0, category, in, depth+1, out)
		}
	case n.Alias != 0:
		if inner := s.treeOf(n.Alias); inner != nil && len(inner.Nodes) > 0 {
			inner.layers(s, 0, category, in, depth+1, out)
		}
	case n.Selector != nil:
		t.layers(s, n.Selector.pickHeld(s, objectOf(s, t, in, n.Selector.Slot, category)), category, in, depth+1, out)
	case n.Sector != nil:
		if in != nil {
			t.layers(s, n.Sector.pick(paramAt(s, t, in, n.Sector.Slot)), category, in, depth+1, out)
		}
	case n.Pass != nil:
		t.layers(s, n.Pass.Input, category, in, depth+1, out)
	case n.Branch != nil:
		if child, known := n.Branch.choose(s, t, category, in, depth+1); known {
			t.layers(s, child, category, in, depth+1, out)
		}
	case n.Blend != nil:
		b := n.Blend
		if p := b.nearest(b.X.value(s, t, in), b.Y.value(s, t, in)); p >= 0 && p < len(b.Children) {
			t.layers(s, b.Children[p], category, in, depth+1, out)
		}
	}
}

// Clips are the animations the set plays for an alias under an animation category (0: none); nil when the set does not
// answer the alias. The alias's tree is the item it names (Aliases[k] the k-th item), else the inner tree that names it
// (m_animAliasGUID). A tree with nodes plays the one clip its node graph resolves to (resolve, every number parameter 0); a tree
// without nodes plays its own clips. A node graph that reaches a node the reader does not model (a blend over a line
// STUAnimGameData_NodeBlend1d, STUAnimGameData_NodeStrafe, STUAnimGameData_NodeAnimationPose2d, a condition of a kind the server does not evaluate) gives the reading before the
// node graph was walked instead (UNKNOWN which clip the client plays there; a task: model those classes from 's
// callees): a tree's own clips when it has some, else the child its selector picks, else every inner tree it holds.
func (s *Set) Clips(alias, category uint64) []uint64 {
	if s == nil || alias == 0 {
		return nil
	}
	tree := s.treeOf(alias)
	if tree == nil {
		return nil
	}
	if len(tree.Nodes) > 0 {
		if clip, ok := tree.resolve(s, category, nil, 0); ok {
			return []uint64{clip}
		}
	}
	var out []uint64
	tree.walk(category, &out, 0)
	return out
}

func (s *Set) treeOf(alias uint64) *Tree {
	for k, a := range s.Aliases {
		if a == alias && k < len(s.Items) && s.Items[k] != nil {
			return s.Items[k]
		}
	}
	for _, item := range s.Items {
		if t := item.find(alias, 0); t != nil {
			return t
		}
	}
	return nil
}

// maxDepth bounds a walk down a tree (a record whose nodes name themselves is malformed, not a loop to follow).
const maxDepth = 64

func (t *Tree) find(alias uint64, depth int) *Tree {
	if t == nil || depth > maxDepth {
		return nil
	}
	if t.Alias == alias {
		return t
	}
	for _, n := range t.Nodes {
		if found := n.Tree.find(alias, depth+1); found != nil {
			return found
		}
	}
	return nil
}

func (t *Tree) walk(category uint64, out *[]uint64, depth int) {
	if t == nil || depth > maxDepth {
		return
	}
	if len(t.Clips) > 0 {
		*out = append(*out, t.Clips...)
		return
	}
	for _, n := range t.Nodes {
		if n.Selector != nil {
			if child := t.pick(n.Selector, category); child != nil {
				child.walk(category, out, depth+1)
			}
			return
		}
	}
	for _, n := range t.Nodes {
		n.Tree.walk(category, out, depth+1)
	}
}

// pick is the inner tree a selector chooses for a category (Selector.pick); nil when that node holds none.
func (t *Tree) pick(sel *Selector, category uint64) *Tree {
	chosen := sel.pick(objectAt(sel.Slot, category))
	if chosen < 0 || chosen >= len(t.Nodes) {
		return nil
	}
	return t.Nodes[chosen].Tree
}

// ClipAt is the clip the set plays for an alias under an animation category (0: none) under the parameters' values: the clip
// its tree resolves to (resolve; a blend over a plane takes the node whose point is nearest its drivers' place, the node the
// client plays alone with m_highDetailServerPose clear and names the blend's own with it set). A node graph that reaches a node the reader
// does not model gives the reading before the node graph was walked (UNKNOWN, as in Clips): the first blend over a plane of
// the tree, else its first clip, else its selector's child. false when the set does not answer the alias.
func (s *Set) ClipAt(alias, category uint64, in Inputs) (uint64, bool) {
	if s == nil || alias == 0 {
		return 0, false
	}
	tree := s.treeOf(alias)
	if clip, ok := tree.resolve(s, category, in, 0); ok {
		return clip, true
	}
	return tree.at(s, category, in, 0)
}

func (t *Tree) at(s *Set, category uint64, in Inputs, depth int) (uint64, bool) {
	if t == nil || depth > maxDepth {
		return 0, false
	}
	for _, n := range t.Nodes {
		b := n.Blend
		if b == nil {
			continue
		}
		k := b.nearest(b.X.value(s, t, in), b.Y.value(s, t, in))
		if k < 0 || k >= len(b.Children) {
			return 0, false
		}
		c := b.Children[k]
		if c < 0 || c >= len(t.Nodes) {
			return 0, false
		}
		if child := t.Nodes[c]; child.Clip != 0 {
			return child.Clip, true
		}
		return t.Nodes[c].Tree.at(s, category, in, depth+1)
	}
	if len(t.Clips) > 0 {
		return t.Clips[0], true
	}
	for _, n := range t.Nodes {
		if n.Selector != nil {
			// a chosen node that names an alias without a tree of its own plays the set's tree of that alias (Node.Alias)
			if k := n.Selector.pick(objectAt(n.Selector.Slot, category)); k >= 0 && k < len(t.Nodes) && t.Nodes[k].Tree == nil && t.Nodes[k].Alias != 0 {
				return s.treeOf(t.Nodes[k].Alias).at(s, category, in, depth+1)
			}
			return t.pick(n.Selector, category).at(s, category, in, depth+1)
		}
	}
	for _, n := range t.Nodes {
		if clip, ok := n.Tree.at(s, category, in, depth+1); ok {
			return clip, true
		}
	}
	return 0, false
}

// Length is how long, in seconds, what the set plays for an alias and a category lasts; false when no length is known. A tree that
// resolves gives one clip. HYPOTHESIS for a tree that gives several (it reaches a node that is not modelled): the longest
// decides when the client goes on. A recorded state that ends at another clip's length would refute it.
func (s *Set) Length(alias, category uint64) (float32, bool) {
	seconds := float32(0)
	for _, id := range s.Clips(alias, category) {
		if length := s.Seconds[id]; length > seconds {
			seconds = length
		}
	}
	return seconds, seconds != 0
}

// AimClips are the clips that pose a set's aim grids (STUAnimGameData_NodeAnimationPose2d): for each item whose tree holds an aim node, the animations
// the item lists (Tree.Listed) that are none of its tree's own clips, in order, each once. DATA (set 0x44 item 119, Reinhardt's
// barrier hold: lists 905, 94D, 94D, 082, 956 with clips 905/956/082 and two aim nodes, sources 147/148), so the extra entries are
// the aim grids' pose sources. HYPOTHESIS (the client's slot -> clip lookup for Aim.Source is not traced; rbp/rbp2): an aim
// grid's poses are those clips' frames.
func (s *Set) AimClips() []uint64 {
	if s == nil {
		return nil
	}
	return s.aimClips(s.Items)
}

// AimClipsFor are AimClips of the one item that plays for an alias (its own alias, else the item whose tree holds the alias'
// tree): the aim sheets that pose the body while that alias plays (Reinhardt's barrier hold, alias 0x73 of set 0x44: 0x94D).
func (s *Set) AimClipsFor(alias uint64) []uint64 {
	if s == nil || alias == 0 {
		return nil
	}
	for k, a := range s.Aliases {
		if a == alias && k < len(s.Items) && s.Items[k] != nil {
			return s.aimClips(s.Items[k : k+1])
		}
	}
	for _, item := range s.Items {
		if item.find(alias, 0) != nil {
			return s.aimClips([]*Tree{item})
		}
	}
	return nil
}

// AimClipsPlaying are AimClipsFor the alias, or with no alias (no StateAnim plays: the base tree resolves by the stacks'
// category, match.entityClip) AimClips of the item whose tree lists the clip that plays (Tree.Listed): in the bench Reinhardt's
// barrier hold plays 0x956 of item 119 with no alias.
func (s *Set) AimClipsPlaying(alias, clip uint64) []uint64 {
	if s == nil {
		return nil
	}
	if alias != 0 {
		return s.AimClipsFor(alias)
	}
	if clip == 0 {
		return nil
	}
	for _, item := range s.Items {
		if item == nil {
			continue
		}
		for _, c := range item.Listed {
			if c == clip {
				if out := s.aimClips([]*Tree{item}); len(out) > 0 {
					return out
				}
				break
			}
		}
	}
	return nil
}

func (s *Set) aimClips(items []*Tree) []uint64 {
	var out []uint64
	seen := map[uint64]bool{}
	var visit func(t *Tree, depth int)
	visit = func(t *Tree, depth int) {
		if t == nil || depth > maxDepth {
			return
		}
		for _, n := range t.Nodes {
			if n.Aim != nil {
				own := map[uint64]bool{}
				for _, c := range t.Clips {
					own[c] = true
				}
				for _, c := range t.Listed {
					if c != 0 && !own[c] && !seen[c] {
						seen[c] = true
						out = append(out, c)
					}
				}
				break
			}
		}
		for _, n := range t.Nodes {
			visit(n.Tree, depth+1)
		}
	}
	for _, item := range items {
		visit(item, 0)
	}
	return out
}

// KeepAimListed drops the lists (Tree.Listed) of the items whose own tree holds no aim node: aimClips reads only the lists of
// the trees that hold one, and an inner tree has no list, so AimClips, AimClipsFor and AimClipsPlaying answer as before. The
// graph data keeps only these lists (graphmap.AimSheets).
func (s *Set) KeepAimListed() {
	if s == nil {
		return
	}
	for _, item := range s.Items {
		if item == nil {
			continue
		}
		aims := false
		for _, n := range item.Nodes {
			if n.Aim != nil {
				aims = true
				break
			}
		}
		if !aims {
			item.Listed = nil
		}
	}
}

// The stance parameter and the categories of a crouched body. CODE: it writes
// parameter 0x18 each tick; with the movement word's bit 2 (the crouch, mover.crouchedFlag) it is
// guidname.AnimCategoryCrouchMoving while it counts as moving and guidname.AnimCategoryCrouchStill otherwise, without it 0x05 and 0x09.
const (
	StanceParam = 0x18
)

// The dead parameter and category: the aim updater's getter answers guidname.AnimCategoryDead for DeadParam from the movement
// state's animation block (world.AimPose.Dead), the biped getter answers DeadParam from the character's +0x1A0.
const (
	DeadParam = 0x8A
)

// DeadClip is the clip the set's base tree plays for a dead body (CategoryClip of DeadParam, guidname.AnimCategoryDead): Torbjorn's turret's
// break (set 0x996). false for a nil set or one whose base tree plays nothing for it.
func (s *Set) DeadClip() (uint64, bool) {
	return s.CategoryClip(DeadParam, guidname.AnimCategoryDead)
}

// paramOf is the parameter id in a tree's slot, no high bit (0: slot 0 or past the lists).
func (t *Tree) paramOf(s *Set, slot int) uint32 {
	if slot <= 0 || slot > len(t.ParamSlots) || t.ParamSlots[slot-1] < 0 || t.ParamSlots[slot-1] >= len(s.Params) {
		return 0
	}
	return s.Params[t.ParamSlots[slot-1]] &^ paramHighBit
}

// CategoryClip is the clip the set's base tree (item 0) plays when the parameter holds the animation category: down the tree to
// the first selector reading that parameter with a word that names the category, or the first branch with a kind-9 condition
// asking it, then that child's clip. false when the base tree asks the parameter for no
// such category. It does not ask the conditions on the way there: the base tree's gates read the playing instance's values
// (kind 5 and the turn parameters) that the server does not run (Condition).
func (s *Set) CategoryClip(param uint32, category uint64) (uint64, bool) {
	if s == nil || len(s.Items) == 0 {
		return 0, false
	}
	seen := map[*Node]bool{}
	return s.Items[0].categoryClip(s, 0, param, category, seen, 0)
}

func (t *Tree) categoryClip(s *Set, k int, param uint32, category uint64, seen map[*Node]bool, depth int) (uint64, bool) {
	if t == nil || depth > maxDepth*4 || k < 0 || k >= len(t.Nodes) {
		return 0, false
	}
	n := &t.Nodes[k]
	if seen[n] {
		return 0, false
	}
	seen[n] = true
	played := func(child int) (uint64, bool) {
		if clip, ok := t.node(s, child, category, nil, 0); ok {
			return clip, true
		}
		if child >= 0 && child < len(t.Nodes) {
			c := t.Nodes[child]
			if c.Alias != 0 && c.Tree == nil {
				return s.treeOf(c.Alias).at(s, category, nil, 0)
			}
			return c.Tree.at(s, category, nil, 0)
		}
		return 0, false
	}
	switch {
	case n.Tree != nil:
		return n.Tree.categoryClip(s, 0, param, category, seen, depth+1)
	case n.Alias != 0:
		return s.treeOf(n.Alias).categoryClip(s, 0, param, category, seen, depth+1)
	case n.Pass != nil:
		return t.categoryClip(s, n.Pass.Input, param, category, seen, depth+1)
	case n.Selector != nil:
		sel := n.Selector
		if t.paramOf(s, sel.Slot) == param {
			for i := range min(len(sel.Categories), len(sel.Children)) {
				if categoryGUID(sel.Categories[i]) == category {
					return played(sel.Children[i])
				}
			}
		}
		for _, c := range sel.Children {
			if clip, ok := t.categoryClip(s, c, param, category, seen, depth+1); ok {
				return clip, true
			}
		}
	case n.Branch != nil:
		for i, c := range n.Branch.Conditions {
			if i < len(n.Branch.Children) && c.asks(s, t, param, category) {
				return played(n.Branch.Children[i])
			}
		}
		for _, c := range n.Branch.Children {
			if clip, ok := t.categoryClip(s, c, param, category, seen, depth+1); ok {
				return clip, true
			}
		}
	case n.Blend != nil:
		for _, c := range n.Blend.Children {
			if clip, ok := t.categoryClip(s, c, param, category, seen, depth+1); ok {
				return clip, true
			}
		}
	}
	return 0, false
}

// asks says the condition is "the parameter holds the category" (kind 9). A combination is not: the base trees' combinations
// are gates of many values at once (Reaper's alias 2: any of a turn, a timer or the two crouch categories), which lead to the
// tree that holds the selector.
func (c *Condition) asks(s *Set, t *Tree, param uint32, category uint64) bool {
	return c != nil && c.Kind == ConditionEquals && c.Value == category && t.paramOf(s, c.Slot) == param
}
