// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import "testing"

// Local keeps Posed's shapes and order, each part on a node in its node's frame: the node's frame put on it gives Posed's.
func TestRigLocalIsPosedInTheNodesFrames(t *testing.T) {
	mesh := Shape{Kind: Mesh, Vertices: []Vec{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Records: []Record{{A: 0, B: 1, C: 2}}}
	r := Rig{
		Nodes:      map[uint32]RigNode{7: {T: Vec{2, 3, 4}, Q: Quat{0, 0.70710678, 0, 0.70710678}}},
		FrameNodes: []uint32{7},
		Shapes: []RigShape{
			{Shape: mesh, Node: 7, HasNode: true},
			{Shape: mesh, Node: 7, HasNode: true, Moving: true},
			{Shape: Shape{Kind: Sphere, Centre: Vec{5, 5, 5}, Radius: 1}},
		},
	}
	posed, local, frames := r.Posed(nil), r.Local(), r.NodeFrames(nil)
	if len(local) != 2 || len(posed) != 2 {
		t.Fatalf("local %d, posed %d shapes; want 2 each (the moving part left out)", len(local), len(posed))
	}
	if local[0].Node != 7 || local[0].Vertices[0] != mesh.Vertices[0] {
		t.Fatalf("the node's part: node %d, first point %v; want node 7 and the rig's own point %v", local[0].Node, local[0].Vertices[0], mesh.Vertices[0])
	}
	at := AtNode(local[0], frames[7])
	for i := range at.Vertices {
		if at.Vertices[i] != posed[0].Vertices[i] {
			t.Fatalf("point %d: local at the node's frame %v, posed %v", i, at.Vertices[i], posed[0].Vertices[i])
		}
	}
	if local[1].Node != 0 || local[1].Centre != posed[1].Centre {
		t.Fatalf("the part on no node: node %d centre %v; want 0 and %v", local[1].Node, local[1].Centre, posed[1].Centre)
	}
}
