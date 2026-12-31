// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The classes and fields of a blend-tree set the server reads (animset's package comment says what each holds).
const (
	blendSetClass      = "STUAnimBlendTreeSet"
	blendSetAliases    = "m_blendTreeAnimAliases"
	blendSetItems      = "m_blendTreeItems"
	blendItemTree      = "m_gameData"
	blendItemLoads     = "m_configSchema" // STUAnimConfigVar_Schema
	blendLoadsClips    = "m_animationRefs"
	blendTreeClips     = "m_animDatas"
	blendClipAnimation = "m_animationGUID"
	blendTreeNodes     = "m_nodes"
	innerTreeAlias     = "m_animAliasGUID"
	innerTreeClass     = "STUAnimGameData_NodeAnimBlendTreeProxy"
	innerTreeTree      = "m_staticChildGameData"
	selectorCategories = "m_packedChildCategoryInfo"
	selectorChildren   = "m_childNodeIndices"
	selectorClass      = "STUAnimGameData_NodeBranchByCategory"
	selectorSlot       = "m_paramIndexPlus1_CategoryDataFlow"
	sectorClass        = "STUAnimGameData_NodeStrafe"
	sectorChildren     = "m_childNodeIndices"
	sectorRanges       = "m_minMaxAnglesQuantized"
	sectorSlot         = "m_paramIndexPlus1_StrafeAngleDataFlow"
	blendSetStopTime   = "m_holdMovementTime"
	blendSetTagged     = "m_metadataItems" // STUAnimBlendTree_CompiledMetadata: the tagged alias table
	taggedAlias        = "m_animAliasGUID"
	taggedExactIDs     = "m_categoryIds"
	taggedWords        = "m_packedCategoryData"
	taggedRangeIDs     = "m_rangeIds"
	taggedRanges       = "m_packedRangeData"
	adjustClass        = "STUAnimGameData_NodeSetRotationPS"
	branchChildren     = "m_childNodeIndices"
	branchClass        = "STUAnimGameData_NodeStateMachine"
	branchConditions   = "m_childConditions"
	defaultBranchClass = "STUAnimGameData_NodeBlendPartition"
	ikClass            = "STUAnimGameData_NodeToDirectionIK"
	passInput          = "m_childNodeIndex"
	partitionWeights   = "m_bonePartitionWeights"
	partitionFirst     = "m_minPartitionBoneIndex"
	partitionLast      = "m_maxPartitionBoneIndex"
	partitionIsolate   = "m_childIsolateWeights"
	conditionKind      = "m_type"
	conditionOutside   = "m_compareMode"
	conditionRange     = "m_range"
	conditionSlot      = "m_paramIndexPlus1_DataFlowGUID"
	conditionValue     = "m_categoryGUID"
	conditionThreshold = "m_value" // kind 5
	conditionConstant  = "m_true"
	conditionMode      = "m_logicOperation"
	conditionOf        = "m_operands"
	conditionAlias     = "m_animAliasGUID"        // kinds 8 (STUAnimGameData_Condition_AnimAliasCompare) and 13 (STUAnimGameData_Condition_HaveAnimAlias)
	conditionNegate    = "m_negateResult"         // kinds 8 and 13
	conditionCheck     = "m_onlyForHaveAnimAlias" // kind 8
	planeBlendChildren = "m_childNodeIndices"
	planeBlendClass    = "STUAnimGameData_NodeBlend2d"
	planeBlendPoints   = "m_blendDriverValues"
	planeBlendWeighted = "m_highDetailServerPose"
	planeBlendX        = "m_blendDriverX"
	planeBlendY        = "m_blendDriverY"
	blendSetParams     = "m_paramIds"
	blendSetRuntime    = "m_gamedataGlobal" // STUAnimGameData_BlendTreeGlobal: its m_paramIds is the list the client fills and the trees' slots index, not the set's own
	blendSetUpdater    = "m_animParamUpdater"
	aimUpdaterClass    = stuname.STUAnimParamUpdater_TurretHash  // the aim parameter updater
	bipedUpdaterClass  = stuname.STUAnimParamUpdater_Biped3PHash // STUAnimParamUpdater_Biped3P
	blendTreeSlots     = "m_paramIndexMapping"
	driverClamp        = "m_doClamp"
	driverCurve        = "m_pow"
	driverInput        = "m_paramIndexPlus1_Driver"
	driverOffset       = "m_offset"
	driverScale        = "m_valueOrScale"
	driverWrap         = "m_doWrap"
	nodeLayers         = "m_layerInfos"
	lineBlendClass     = "STUAnimGameData_NodeBlend1d"
	lineBlendX         = "m_blendDriver"
	lineBlendPoints    = "m_blendDriverValues"
	layerNode          = "m_nodeIndex"
	layerWeight        = "m_allBonesMaskWeight"
	clipNodeClass      = "STUAnimGameData_NodeAnimation"
	aimClass           = "STUAnimGameData_NodeAnimationPose2d"
	aimColumns         = "m_numPoseFramesX"
	aimRows            = "m_numPoseFramesY"
	aimSource          = "m_poseDataIndex"
	clipNodeIndex      = "m_animDataIndex"
	clipNodeRate       = "m_timeDriverScaleOrValue"
	clipNodeLoop       = "m_timeDriverLoops"
	clipNodeParam      = "m_paramIndexPlus1_TimeDriver" // the tree's parameter slot (1-based) its time reads, 0 for none
	clipNodeOffset     = "m_timeDriverOffset"
	blendClipKey       = "m_animIdentifierGUID" // the clip's direction key, a 0x0D8 GUID the client maps to the tree's speed tag (strideTag)
	blendTreeTags      = "m_globalFloats"       // the tree's tagged values (STUAnimGameData_BlendTree_GlobalFloatItem: m_identifierGUID the 0x0D8 tag, m_value)
	treeTagKey         = "m_identifierGUID"
	treeTagValue       = "m_value"
	blendClipSeconds   = "m_animDuration"
)

// TypeBlendSet is what the GUIDs of blend-tree sets (file type 021) have in bits 48 to 59.
const TypeBlendSet = 0x040

const (
	categoryType         = 0x280 // STUAnimCategory (GUIDs 0x028...)
	categoryParentsField = "m_cachedParentIds"

	conditionExprNodes = "m_nodes" // kind 25 (hash 9B2111C5; the type table names it, so the hash never matched)
	conditionExprLeafs = "m_args"
	conditionExprBits  = "m_negateArgFlags"
	exprOp             = "m_packedOpType"
	exprNegate         = "m_negate"
	exprLeft           = "m_indexPlus1L"
	exprRight          = "m_indexPlus1R"
	conditionExact     = "m_doExactMatchOnly" // kind 9
)

// BlendSets are the install's blend-tree sets (021) by GUID text, each with all its trees and the length of every clip it names.
// The seconds are the record's: on the 2113 clips compared they equal those of the clip file's header (animation-clips.md of the
// workspace). A set that does not decode is left out and named in the issues.
func (m *Mapper) BlendSets(src Source) (map[string]*animset.Set, []string) {
	sets := map[string]*animset.Set{}
	var issues []string
	parents := m.categoryParents(src)
	for _, g := range src.OfType(TypeBlendSet) {
		doc, err := m.decode(src, g)
		var set *animset.Set
		if err == nil {
			set, err = m.BlendSet(doc)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("blend set %016X: %v", g, err))
			continue
		}
		set.Parents = parents
		sets[guidText(g)] = set
	}
	return sets, issues
}

// categoryParents are the categories each animation category also counts as, for those with any (animset.Set.Parents).
func (m *Mapper) categoryParents(src Source) map[uint64][]uint64 {
	parents := map[uint64][]uint64{}
	for _, g := range src.OfType(categoryType) {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		if list := words(v.list(doc.Instances[0], categoryParentsField)); len(list) > 0 {
			parents[g] = list
		}
	}
	return parents
}

// BlendSet reads a blend-tree set record (0x021). An error for a record of another class.
func (m *Mapper) BlendSet(doc *stu.Doc) (*animset.Set, error) {
	if len(doc.Instances) == 0 || doc.Instances[0].Class == nil || doc.Instances[0].Class.Name != blendSetClass {
		return nil, fmt.Errorf("not a %s", blendSetClass)
	}
	v := m.newView(doc)
	root := doc.Instances[0]
	set := &animset.Set{Aliases: words(v.list(root, blendSetAliases)), Seconds: map[uint64]float32{}}
	for _, entry := range v.list(root, "m_metadataItems") {
		inst := asInstance(entry)
		alias := words([]any{v.field(inst, "m_animAliasGUID")})
		if len(alias) == 0 || alias[0] == 0 {
			continue
		}
		for _, id := range words(v.list(inst, "m_categoryIds")) {
			if set.Selectors == nil {
				set.Selectors = map[uint32]uint64{}
			}
			if _, seen := set.Selectors[uint32(id)]; !seen {
				set.Selectors[uint32(id)] = alias[0]
			}
		}
	}
	for _, id := range words(v.list(v.instance(root, blendSetRuntime), blendSetParams)) {
		set.Params = append(set.Params, uint32(id))
	}
	v.params = set.Params
	if updater := v.instance(root, blendSetUpdater); updater != nil {
		set.AimUpdater = updater.Hash == aimUpdaterClass
		set.BipedUpdater = updater.Hash == bipedUpdaterClass
		set.StopTime = float32(max(floatOf(v.field(updater, blendSetStopTime)), 0))
	}
	for _, item := range v.list(root, blendSetItems) {
		tree := v.blendTree(v.instance(asInstance(item), blendItemTree), set.Seconds, 0, 0)
		if tree != nil {
			for _, clip := range v.list(v.instance(asInstance(item), blendItemLoads), blendLoadsClips) {
				tree.Listed = append(tree.Listed, uintOf(clip))
			}
		}
		set.Items = append(set.Items, tree)
	}
	set.Play = v.clipPlay
	for _, entry := range v.list(root, blendSetTagged) {
		e := asInstance(entry)
		set.Tagged = append(set.Tagged, animset.Tagged{Alias: uintOf(v.field(e, taggedAlias)),
			ExactIDs: words32(v.list(e, taggedExactIDs)), Words: words32(v.list(e, taggedWords)),
			RangeIDs: words32(v.list(e, taggedRangeIDs)), Ranges: words32(v.list(e, taggedRanges))})
	}
	v.nameAimClips(set, root)
	return set, nil
}

// nameAimClips sets each aim node's Clip from the baked pose its source names (animset.Aim.Clip), and keeps the set's baked rig for BakedRigs.
func (v *view) nameAimClips(set *animset.Set, root *stu.Instance) {
	bake := v.instance(root, blendSetRuntime)
	poses := v.list(bake, "m_poseDatas")
	set.Baked = v.bakedRig(bake, poses, set.Seconds)
	var visit func(t *animset.Tree, depth int)
	visit = func(t *animset.Tree, depth int) {
		if t == nil || depth > 64 {
			return
		}
		for _, n := range t.Nodes {
			if n.Aim != nil && n.Aim.Source >= 0 && n.Aim.Source < len(poses) {
				if id := uintOf(v.field(asInstance(poses[n.Aim.Source]), "m_animationID")); id != 0 {
					n.Aim.Clip = props.ClipGUID(id)
				}
			}
			visit(n.Tree, depth+1)
		}
	}
	for _, item := range set.Items {
		visit(item, 0)
	}
}

// bakedRig is a set's gameplay skeleton and baked poses as the graph data writes them (graph.Store.BakedRig): {"bones", "parents", "poses":
// [{"c": clip, "n": samples, "s": seconds, "d": the samples' floats, little-endian, base64}]}, in the record's order, an aim node's source
// indexing it. CODE: reads sample k's bone j at (k*bones + j)*2 of the list, a rotation then a position. Nil for a set without a skeleton.
func (v *view) bakedRig(bake *stu.Instance, poses []any, seconds map[uint64]float32) Object {
	skeleton := v.instance(bake, "m_skeleton")
	var bones, parents []any
	for _, b := range v.list(skeleton, "m_boneIds") {
		bones = append(bones, int(uintOf(b)))
	}
	for _, p := range v.list(skeleton, "m_parentIndices") {
		parents = append(parents, int(int64(int16(uintOf(p)))))
	}
	if len(bones) == 0 || len(parents) != len(bones) || len(poses) == 0 {
		return nil
	}
	kept := make([]any, len(poses))
	for k, entry := range poses {
		kept[k] = Object{"c": 0, "n": 0, "s": 0, "d": ""}
		pose := asInstance(entry)
		id := uintOf(v.field(pose, "m_animationID"))
		n, vecs := int(v.number(pose, "m_numFrames", 0)), v.list(pose, "m_poseDataVecs")
		if id == 0 || n < 1 || len(vecs) != n*2*len(bones) {
			continue
		}
		data := make([]byte, 0, n*len(bones)*28)
		good := true
		for _, vec := range vecs {
			s, ok := vec.(stu.Struct)
			if !ok || len(s.Raw) < 12 {
				good = false
				break
			}
			if len(data)%28 == 0 { // the rotation
				if len(s.Raw) < 16 {
					good = false
					break
				}
				data = append(data, s.Raw[:16]...)
			} else {
				data = append(data, s.Raw[:12]...)
			}
		}
		if !good {
			continue
		}
		clip := props.ClipGUID(id)
		kept[k] = Object{"c": guidText(clip), "n": n, "s": float32Value(seconds[clip]), "d": base64.StdEncoding.EncodeToString(data)}
	}
	return Object{"bones": bones, "parents": parents, "poses": kept}
}

// BakedRigs are the baked rigs of the sets the bodies' model components name, by set GUID; the other sets' rigs are dropped.
func BakedRigs(sets map[string]*animset.Set, modelSets Object, bodies []Body) Object {
	out := Object{}
	for _, body := range bodies {
		key, _ := modelSets[guidText(body.GUID)].(string)
		if set := sets[key]; set != nil && set.Baked != nil {
			if rig, ok := set.Baked.(Object); ok && rig != nil {
				out[key] = rig
			}
		}
	}
	for _, set := range sets {
		set.Baked = nil
	}
	return out
}

// blendTree is one tree of a set (an STUAnimGameData_BlendTree), nil for none. The lengths of its clips go into seconds; alias is
// the one an inner tree is played under, and depth how many trees it lies in.
func (v *view) blendTree(inst *stu.Instance, seconds map[uint64]float32, alias uint64, depth int) *animset.Tree {
	if inst == nil || depth > 64 {
		return nil
	}
	t := &animset.Tree{Alias: alias}
	for _, slot := range words(v.list(inst, blendTreeSlots)) {
		t.ParamSlots = append(t.ParamSlots, int(int16(slot)))
	}
	tags := map[uint64]float32{}
	for _, tag := range v.list(inst, blendTreeTags) {
		tags[uintOf(v.field(asInstance(tag), treeTagKey))] = float32(v.number(asInstance(tag), treeTagValue, 0))
	}
	var indexed []uint64 // the clips by their place in m_animDatas, the index a clip node names
	var speeds []float32 // their speed tags (strideTag), 0 for none
	for _, clip := range v.list(inst, blendTreeClips) {
		animation := uintOf(v.field(asInstance(clip), blendClipAnimation))
		indexed = append(indexed, animation)
		speeds = append(speeds, tags[strideTag(uintOf(v.field(asInstance(clip), blendClipKey)))])
		if animation != 0 {
			t.Clips = append(t.Clips, animation)
			seconds[animation] = float32(v.number(asInstance(clip), blendClipSeconds, 0))
		}
	}
	for _, item := range v.list(inst, blendTreeNodes) {
		node := asInstance(item)
		var n animset.Node
		if node != nil && node.Class != nil {
			for _, l := range v.list(node, nodeLayers) {
				layer := asInstance(l)
				entry := animset.Layer{Node: int(uintOf(v.field(layer, layerNode))), Weight: float32(v.number(layer, layerWeight, 0))}
				if inst, _ := layer.Fields[layerDriverHash].(*stu.Instance); inst != nil {
					driver := v.blendDriver(inst)
					entry.Driver = &driver
				}
				n.Layers = append(n.Layers, entry)
			}
		}
		switch {
		case node == nil:
		case node.Class == nil:
			n.Class = fmt.Sprintf("%08X", node.Hash)
		case node.Class.Name == innerTreeClass:
			alias := uintOf(v.field(node, innerTreeAlias))
			if inner := v.instance(node, innerTreeTree); inner != nil {
				n.Tree = v.blendTree(inner, seconds, alias, depth+1)
			} else {
				n.Alias = alias
			}
		case node.Class.Name == ikClass || node.Class.Name == adjustClass:
			n.Pass = &animset.Pass{Input: int(uintOf(v.field(node, passInput)))}
		case node.Class.Name == branchClass || node.Class.Name == defaultBranchClass:
			b := &animset.Branch{FromSecond: node.Class.Name == defaultBranchClass}
			for _, c := range v.list(node, branchChildren) {
				b.Children = append(b.Children, int(uintOf(c)))
			}
			for _, c := range v.list(node, branchConditions) {
				b.Conditions = append(b.Conditions, v.condition(asInstance(c), 0))
			}
			if b.FromSecond {
				b.Partition = &animset.Partition{First: int(uintOf(v.field(node, partitionFirst))), Last: int(uintOf(v.field(node, partitionLast)))}
				for _, w := range v.list(node, partitionWeights) {
					b.Partition.Weights = append(b.Partition.Weights, float32(floatOf(w)))
				}
				for _, w := range v.list(node, partitionIsolate) {
					b.Partition.Isolate = append(b.Partition.Isolate, float32(floatOf(w)))
				}
			}
			n.Branch = b
		case node.Class.Name == selectorClass:
			s := &animset.Selector{Slot: int(uintOf(v.field(node, selectorSlot)))}
			for _, c := range v.list(node, selectorChildren) {
				s.Children = append(s.Children, int(uintOf(c)))
			}
			for _, c := range v.list(node, selectorCategories) {
				s.Categories = append(s.Categories, uint32(uintOf(c)))
			}
			n.Selector = s
		case node.Class.Name == sectorClass:
			sector := &animset.Sector{Slot: int(uintOf(v.field(node, sectorSlot)))}
			for _, c := range v.list(node, sectorChildren) {
				sector.Children = append(sector.Children, int(uintOf(c)))
			}
			for _, r := range v.list(node, sectorRanges) {
				sector.Ranges = append(sector.Ranges, int8(uintOf(r)))
			}
			n.Sector = sector
		case node.Class.Name == planeBlendClass:
			b := &animset.Blend{}
			for _, p := range v.list(node, planeBlendPoints) {
				if point, ok := p.(stu.Struct); ok && len(point.Raw) >= 8 {
					b.Points = append(b.Points, [2]float64{float64(f32(point.Raw, 0)), float64(f32(point.Raw, 4))})
				}
			}
			for _, c := range v.list(node, planeBlendChildren) {
				b.Children = append(b.Children, int(int32(uintOf(c)))) // 0xFFFFFFFF is -1, no child
			}
			b.X, b.Y = v.blendDriver(v.instance(node, planeBlendX)), v.blendDriver(v.instance(node, planeBlendY))
			b.Weighted = uintOf(v.field(node, planeBlendWeighted)) != 0
			n.Blend = b
		case node.Class.Name == lineBlendClass:
			line := &animset.Line{X: v.blendDriver(v.instance(node, lineBlendX))}
			for _, p := range v.list(node, lineBlendPoints) {
				line.Points = append(line.Points, float32(floatOf(p)))
			}
			for _, c := range v.list(node, planeBlendChildren) {
				line.Children = append(line.Children, int(int32(uintOf(c))))
			}
			n.Line = line
			n.Class = node.Class.Name
		case node.Class.Name == aimClass:
			n.Aim = &animset.Aim{Columns: int(uintOf(v.field(node, aimColumns))), Rows: int(uintOf(v.field(node, aimRows))),
				X: v.blendDriver(v.instance(node, planeBlendX)), Y: v.blendDriver(v.instance(node, planeBlendY)),
				Source: int(int64(uintOf(v.field(node, aimSource))))}
		case node.Class.Name == clipNodeClass:
			if k := int(int32(uintOf(v.field(node, clipNodeIndex)))); k >= 0 && k < len(indexed) {
				n.Clip = indexed[k]
				rate, loop := float32(v.number(node, clipNodeRate, 1)), uintOf(v.field(node, clipNodeLoop)) != 0
				play := animset.ClipPlay{Rate: rate, Once: !loop, Offset: float32(v.number(node, clipNodeOffset, 0)), Speed: speeds[k]}
				if slot := int(uintOf(v.field(node, clipNodeParam))); slot > 0 && slot <= len(t.ParamSlots) {
					if at := t.ParamSlots[slot-1]; at >= 0 && at < len(v.params) {
						play.Param = v.params[at]
					}
				}
				if rate != 1 || !loop {
					if v.clipPlay == nil {
						v.clipPlay = map[uint64]animset.ClipPlay{}
					}
					v.clipPlay[n.Clip] = animset.ClipPlay{Rate: rate, Once: !loop}
				}
				if play.Param != 0 || play.Offset != 0 || play.Speed != 0 {
					n.Play = &play // a clip plays in several nodes, each with its own direction key (Soldier's 0x1D04 forward and back)
				}
			}
		default:
			n.Class = node.Class.Name
		}
		t.Nodes = append(t.Nodes, n)
	}
	return t
}

// strideTag is the tree's speed tag of a clip's direction key, the client's own table: the
// keys 0x44..0x47 and 0x9F..0xA2 (0x0D8 GUIDs) answer the tags 0x4C..0x4F and 0xA3..0xA6; 0 for any other key, which the tracker
// skips (it keeps the speed it had).
func strideTag(key uint64) uint64 {
	const kind = 0x0D80000000000000
	switch low := key &^ kind; {
	case key&^0xFFFFFFFFFFFF != kind:
	case low >= 0x44 && low <= 0x47:
		return kind | (low + 8)
	case low >= 0x9F && low <= 0xA2:
		return kind | (low + 4)
	}
	return 0
}

// condition is a condition of a branch (animset.Condition says what each field does); nil for none.
func (v *view) condition(inst *stu.Instance, depth int) *animset.Condition {
	if inst == nil || depth > 64 {
		return nil
	}
	c := &animset.Condition{
		Kind:      int(enumOf(v.field(inst, conditionKind))),
		Slot:      int(uintOf(v.field(inst, conditionSlot))),
		Value:     uintOf(v.field(inst, conditionValue)),
		Outside:   enumOf(v.field(inst, conditionOutside)) != 0,
		Mode:      int(enumOf(v.field(inst, conditionMode))),
		Constant:  uintOf(v.field(inst, conditionConstant)) != 0,
		Compare:   int(enumOf(v.field(inst, conditionOutside))),
		Threshold: float32(v.number(inst, conditionThreshold, 0)),
	}
	if c.Value == 0 {
		c.Value = uintOf(v.field(inst, conditionAlias))
	}
	if v.field(inst, conditionNegate) != nil {
		c.Outside = uintOf(v.field(inst, conditionNegate)) != 0
	}
	c.Check = uintOf(v.field(inst, conditionCheck)) != 0
	c.Exact = uintOf(v.field(inst, conditionExact)) != 0
	for _, n := range v.list(inst, conditionExprNodes) {
		node := asInstance(n)
		c.Expr = append(c.Expr, [4]int{intOf(v.field(node, exprOp)), intOf(v.field(node, exprNegate)), intOf(v.field(node, exprLeft)), intOf(v.field(node, exprRight))})
	}
	for _, leaf := range v.list(inst, conditionExprLeafs) {
		c.Leaves = append(c.Leaves, v.condition(asInstance(leaf), depth+1))
	}
	c.LeafNegate = uint32(uintOf(v.field(inst, conditionExprBits)))
	if r, ok := v.field(inst, conditionRange).(stu.Struct); ok && len(r.Raw) >= 8 {
		c.Range = [2]float64{float64(f32(r.Raw, 0)), float64(f32(r.Raw, 4))}
	}
	for _, sub := range v.list(inst, conditionOf) {
		c.Of = append(c.Of, v.condition(asInstance(sub), depth+1))
	}
	return c
}

// enumOf is a decoded enum field's value; else the field as a word.
func enumOf(x any) int64 {
	if e, ok := x.(stu.EnumValue); ok {
		return e.Value
	}
	return int64(uintOf(x))
}

// layerDriverHash is a layer's driver field (m_weightDriver), read by its hash: the class schema gives the field another name.
const layerDriverHash = stuname.M_weightDriverHash

// blendDriver is a blend driver (STUAnimGameData_BlendDriver; animset.Driver says what each field does); the zero driver
// for none.
func (v *view) blendDriver(inst *stu.Instance) animset.Driver {
	if inst == nil {
		return animset.Driver{}
	}
	return animset.Driver{
		Input:  uint8(uintOf(v.field(inst, driverInput))),
		Scale:  floatOf(v.field(inst, driverScale)),
		Offset: floatOf(v.field(inst, driverOffset)),
		Wrap:   uintOf(v.field(inst, driverWrap)) != 0,
		Clamp:  uintOf(v.field(inst, driverClamp)) != 0,
		Curve:  uint8(uintOf(v.field(inst, driverCurve))),
	}
}

// floatOf is a decoded float field; 0 for anything else.
func floatOf(x any) float64 {
	switch t := x.(type) {
	case float32:
		return float64(t)
	case float64:
		return t
	}
	return 0
}

// f32 is the little-endian float32 at an offset of a struct's bytes.
func f32(raw []byte, at int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(raw[at:]))
}

// words32 are the 32-bit numbers of a list field.
func words32(list []any) []uint32 {
	var out []uint32
	for _, x := range list {
		out = append(out, uint32(uintOf(x)))
	}
	return out
}

// words are the numbers of a list field.
func words(list []any) []uint64 {
	var out []uint64
	for _, x := range list {
		out = append(out, uintOf(x))
	}
	return out
}
