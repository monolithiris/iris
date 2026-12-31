// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// The stock frame validator requires a parent record for every child entry,
// including Gone. Keep both ancestors until the child has received its off edge.
func TestRemoteRetirementKeepsAncestorsUntilChildStatesAreOff(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{"index":1,"items":1,
		"states":[0],"remote":[0],
		"nodes":[{"pos":0,"rid":0,"state":0,"remote":0,"class":"STUStatescriptStateClientOnlySharedVars",
		"fields":{"m_isState":1}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	rep := NewReplica(store, &statescript.Encoder{Codecs: table})
	decoder := &decode.Decoder{Graphs: store, Codecs: table}
	client := decoder.NewClientBody(nil)
	stream := driver.NewStream(1)
	src := driver.Source{Comp: runtime.NewComponent(runtime.Config{Entity: 1, Graphs: store, Names: scripttest.Names()})}
	base := &driver.Snapshot{Instances: map[int]driver.InstanceInfo{
		1: {Graph: 1},
		2: {Graph: 1, Parent: &[2]int{1, 0}},
		3: {Graph: 1, Parent: &[2]int{2, 0}},
	}}
	base.States.Set(driver.StateKey{3, 0}, driver.StateInfo{Class: "STUStatescriptStateClientOnlySharedVars", Active: true})
	apply := func(chunk *bits.Writer) *decode.Frame {
		t.Helper()
		raw, err := chunk.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		frame, err := client.Apply(raw, chunk.Len())
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	full, err := rep.FullFrame(src, base)
	if err != nil {
		t.Fatal(err)
	}
	initial := stream.Full(full, base)
	apply(initial.Chunk)
	stream.Arrived(initial.ChunkLast)
	if !client.States[[2]int{3, 0}] {
		t.Fatal("the child did not begin with a synced state on")
	}
	empty := &driver.Snapshot{Instances: map[int]driver.InstanceInfo{}}
	// Retry the off edge once before acknowledging it.
	for range 2 {
		frame, keys, left, err := rep.DeltaSnap(src, stream, empty, nil)
		if err != nil || frame == nil {
			t.Fatalf("off delta: frame %v, error %v", frame, err)
		}
		part := stream.Delta(frame, left, keys)
		read := apply(part.Chunk)
		for _, ancestor := range []int{1, 2} {
			if entry := read.Instances[ancestor]; entry != nil && entry.Gone {
				t.Fatalf("instance %d is gone while its child still needs a state update", ancestor)
			}
			if _, kept := left.Instances[ancestor]; !kept {
				t.Fatalf("snapshot lost ancestor %d before the child was retired", ancestor)
			}
		}
		child := read.Instances[3]
		if child == nil || child.Gone || len(child.States) != 1 || child.States[0].Active {
			t.Fatalf("child did not receive its off edge: %+v", child)
		}
	}
	stream.Arrived(stream.Last())
	frame, keys, left, err := rep.DeltaSnap(src, stream, empty, nil)
	if err != nil || frame == nil {
		t.Fatalf("Gone delta: frame %v, error %v", frame, err)
	}
	part := stream.Delta(frame, left, keys)
	read := apply(part.Chunk)
	for _, id := range []int{1, 2, 3} {
		if entry := read.Instances[id]; entry == nil || !entry.Gone {
			t.Fatalf("instance %d is missing from final Gone: %+v", id, entry)
		}
	}
	if len(left.Instances) != 0 || len(client.Records) != 0 {
		t.Fatalf("retirement left instances: sender %+v, viewer %+v", left.Instances, client.Records)
	}
}
