// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import "encoding/binary"

// Rig is the physics of a model (a 00C file) as data: the nodes its physics parts hang on, with their bind translation,
// rotation and parent, and the shapes that stop a category (the static ones and the moving parts'), each in its node's own
// frame. It is what the server
// reads of a model and nothing more (no mesh for drawing, no texture, no material), so a data pack made from the player's
// install can hold it instead of the model file (internal/game/datapack). Shapes and NodeFrames give what ModelShapesPosed
// and ModelNodeFrames give from the file.
type Rig struct {
	Nodes  map[uint32]RigNode `json:"nodes,omitempty"`
	Shapes []RigShape         `json:"shapes,omitempty"`
	// FrameNodes are the nodes of every entry of the model's physics list, whether or not its shape is kept: the nodes
	// ModelNodeFrames gives a frame of.
	FrameNodes []uint32 `json:"frameNodes,omitempty"`
	// Sphere is the model's bounding sphere (ModelSphere), nil for a model whose MDLC chunk has none.
	Sphere *Bounds `json:"sphere,omitempty"`
}

// RigNode is a node of a model's skeleton: its bind translation and rotation in its parent's frame.
type RigNode struct {
	T         Vec    `json:"t"`
	Q         Quat   `json:"q"`
	Parent    uint32 `json:"parent,omitempty"`
	HasParent bool   `json:"hasParent,omitempty"`
}

// RigShape is a physics shape in its node's frame (the frame is put on it when the rig is posed). Moving: its part is not
// one the client makes static (Posed leaves it out, PosedAll keeps it).
type RigShape struct {
	Shape   Shape  `json:"shape"`
	Node    uint32 `json:"node,omitempty"`
	HasNode bool   `json:"hasNode,omitempty"`
	Moving  bool   `json:"moving,omitempty"`
	// Part is how the client's builders take the part (partKind): "" static, else "dynamic", "unmade" or "other <class> <motion>".
	Part string `json:"part,omitempty"`
	// Remains: the part keeps a body the mover meets once its breakable zone breaks (remainsBroken).
	Remains bool `json:"remains,omitempty"`
}

// ModelRig reads a model's rig: its nodes and the shapes that stop the category, the moving parts' marked. A model with no
// physics has an empty rig.
func ModelRig(data []byte, category int) (rig Rig, err error) {
	rig, err = modelRig(data, category, Everything)
	if err == nil {
		if sphere, ok := ModelSphere(data); ok {
			rig.Sphere = &sphere
		}
	}
	return rig, err
}

// modelRig is ModelRig for an instance that shows the visibility mask (looks.go): the parts of motion type 2 in none of its sets
// are left out, as the client makes no body of them.
func modelRig(data []byte, category int, visible uint64) (rig Rig, err error) {
	defer catch(&err)
	parts := chunks(data)
	payload := parts["MSTU"]
	if len(payload) < 16 {
		return Rig{}, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	table := s.nodes(parts["mskl"])
	rig.Nodes = make(map[uint32]RigNode, len(table))
	for number, n := range table {
		rig.Nodes[number] = RigNode{T: n.t, Q: n.q, Parent: n.parent, HasParent: n.hasParent}
	}
	for _, item := range s.array(0, fieldShapes, 8) {
		if len(item) < 4 {
			fail("short list entry")
		}
		wrapper := i32(item, 0)
		if wrapper < 0 || wrapper >= len(s.hashes) || !s.partVisible(wrapper, visible) {
			continue
		}
		nodeRaw := s.raw(s.fields[wrapper], fieldNode)
		if len(nodeRaw) >= 4 {
			rig.FrameNodes = append(rig.FrameNodes, u32(nodeRaw, 0))
		}
		if made, moving, ok := s.entryShape(wrapper, category); ok {
			shape := RigShape{Shape: made, Moving: moving, Part: s.partKind(wrapper), Remains: s.remainsBroken(wrapper)}
			if len(nodeRaw) >= 4 {
				shape.Node, shape.HasNode = u32(nodeRaw, 0), true
			}
			rig.Shapes = append(rig.Shapes, shape)
		}
	}
	return rig, nil
}

// posedRig is the rig's nodes with the poses put on them as pose puts them on the model reader's table, read a node at a time: an
// idle loop poses its object every tick, and a copy of the whole skeleton for the few nodes a frame's chain walks cost the most there.
type posedRig struct {
	nodes  map[uint32]RigNode
	poses  map[uint32]BonePose
	stored bool
}

func (r Rig) posedBy(poses map[uint32]BonePose) posedRig {
	bind := func(number uint32) (Vec, bool) { n, ok := r.Nodes[number]; return n.T, ok }
	return posedRig{nodes: r.Nodes, poses: poses, stored: posesStored(bind, poses)}
}

func (p posedRig) node(number uint32) (node, bool) {
	n, ok := p.nodes[number]
	if !ok {
		return node{}, false
	}
	out := node{t: n.T, q: n.Q, parent: n.Parent, hasParent: n.HasParent}
	if bone, posed := p.poses[number]; posed {
		out = posedNode(out, bone, p.stored)
	}
	return out, true
}

// Posed are the rig's static shapes in model space with the bones moved by poses (nil: the bind pose): what ModelShapesPosed
// gives from the model file for the rig's category.
func (r Rig) Posed(poses map[uint32]BonePose) []Shape {
	return r.posed(poses, func(s RigShape) bool { return !s.Moving })
}

// PosedAll is Posed with the moving parts' shapes too: what a cast meets of an entity a graph makes.
func (r Rig) PosedAll(poses map[uint32]BonePose) []Shape {
	return r.posed(poses, func(RigShape) bool { return true })
}

// PosedRemains is Posed for a broken prop: the shapes of the parts that keep a body the mover meets (RigShape.Remains).
func (r Rig) PosedRemains(poses map[uint32]BonePose) []Shape {
	return r.posed(poses, func(s RigShape) bool { return s.Remains })
}

// Local are Posed's shapes each in the frame of the node it hangs on (Node set), as the rig holds them, in Posed's order; a shape
// on no node is in model space. The client's body of a part is at its node's matrix with the part's points in the node's frame.
func (r Rig) Local() []Shape { return r.local(func(s RigShape) bool { return !s.Moving }) }

// LocalRemains are PosedRemains' shapes each in the frame of its node, as Local gives Posed's.
func (r Rig) LocalRemains() []Shape { return r.local(func(s RigShape) bool { return s.Remains }) }

func (r Rig) local(keep func(RigShape) bool) []Shape {
	out := make([]Shape, 0, len(r.Shapes))
	for _, s := range r.Shapes {
		if !keep(s) {
			continue
		}
		made := s.Shape
		if s.HasNode {
			made.Node = s.Node
		}
		out = append(out, made)
	}
	return out
}

func (r Rig) posed(poses map[uint32]BonePose, keep func(RigShape) bool) []Shape {
	if len(r.Shapes) == 0 {
		return nil
	}
	table := r.posedBy(poses)
	out := make([]Shape, 0, len(r.Shapes))
	for _, s := range r.Shapes {
		if !keep(s) {
			continue
		}
		made := s.Shape
		if s.HasNode {
			if frame, ok := nodeFrameBy(table.node, s.Node, true); ok {
				made = AtNode(made, frame)
			}
			made.Node = s.Node
		}
		out = append(out, made)
	}
	return out
}

// NodeFrames are the frames of the nodes the rig's physics parts hang on, with the bones moved by poses: what
// ModelNodeFrames gives from the model file.
func (r Rig) NodeFrames(poses map[uint32]BonePose) map[uint32]Frame {
	table := r.posedBy(poses)
	out := map[uint32]Frame{}
	for _, number := range r.FrameNodes {
		if frame, ok := nodeFrameBy(table.node, number, true); ok {
			out[number] = frame
		}
	}
	return out
}
