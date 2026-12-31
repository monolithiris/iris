// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript_test

import (
	"slices"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// Items with a frame go in that frame's group: a 1 bit, the frame (WU32), the size in bits of the items
// (VarB: what a client that applied the frame already skips), the items, a 0 bit; then a 0 bit and the loose items. A client
// that skips the group by its size lands on the group's closing bit, and the loose items read on after it. After
// commit 01b2eea7 (rm_test.go).
func TestRMItemsWithAFrameGoInItsFrameGroup(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x46)
	if g == nil || len(g.RemoteNodes) < 2 {
		t.Skip("no graph 0x46 with remote-synced nodes")
	}
	pickup, back := g.RemoteNodes[0], g.RemoteNodes[1]
	graphs := statescript.Graphs{1: g}
	var out bits.Writer
	rm := []statescript.RM{{Instance: 1, Node: back, Frame: 7}, {Instance: 1, Node: pickup, Frame: 5}, {Instance: 1, Node: pickup}}
	if err := statescript.WriteRM(&out, rm, graphs); err != nil {
		t.Fatal(err)
	}
	data, err := out.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(data)
	width := g.RemoteBits()
	item := func() int {
		if r.Bit() {
			t.Fatal("a big item")
		}
		r.Bits(8)
		if !r.Bit() || r.WU16() != 1 {
			t.Fatal("not instance 1")
		}
		return int(r.Bits(width))
	}
	var frames []int
	for r.Bit() {
		frames = append(frames, int(r.WU32()))
		size := int(r.VarB())
		start := r.Pos()
		var got []int
		for r.Bit() {
			got = append(got, item())
		}
		if r.Pos()-1-start != size {
			t.Errorf("frame %d: size %d, the items took %d bits", frames[len(frames)-1], size, r.Pos()-1-start)
		}
		if len(got) != 1 {
			t.Errorf("frame %d: %d items, want 1", frames[len(frames)-1], len(got))
		}
	}
	if len(frames) != 2 || frames[0] != 5 || frames[1] != 7 {
		t.Fatalf("frame groups %v, want [5 7]", frames)
	}
	var loose []int
	for r.Bit() {
		loose = append(loose, item())
	}
	if len(loose) != 1 || loose[0] != slices.Index(g.RemoteNodes, pickup) {
		t.Errorf("loose items %v, want the pickup's index", loose)
	}
}
