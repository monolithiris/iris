// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// The stock frame validator refuses a delta that names an instance whose parent the client no longer holds, a gone
// one among them, and the client applies no later delta of the entity after it: an instance must not go a chunk after its
// parent did. The same two going in one chunk is applied: the validator runs before anything is destroyed.
func TestTheClientRefusesAnInstanceGoneAfterItsParent(t *testing.T) {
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
	encoder := &statescript.Encoder{Codecs: table}
	rep := NewReplica(store, encoder)
	src := driver.Source{Comp: runtime.NewComponent(runtime.Config{Entity: 1, Graphs: store, Names: scripttest.Names()})}
	g := store.Graph(1)
	tree := func() *driver.Snapshot {
		return &driver.Snapshot{Instances: map[int]driver.InstanceInfo{1: {Graph: 1}, 2: {Graph: 1, Parent: &[2]int{1, 0}}}}
	}
	for _, c := range []struct {
		name    string
		chunks  [][]int // the instances each delta names gone
		refused []bool
	}{
		{"the child a chunk after its parent", [][]int{{1}, {2}, {}}, []bool{false, true, true}},
		{"both in one chunk", [][]int{{1, 2}, {}}, []bool{false, false}},
	} {
		client := (&decode.Decoder{Graphs: store, Codecs: table}).NewClientBody(nil)
		stream := driver.NewStream(1)
		full, err := rep.FullFrame(src, tree())
		if err != nil {
			t.Fatal(err)
		}
		initial := stream.Full(full, tree())
		raw, _ := initial.Chunk.Bytes()
		if _, err := client.Apply(raw, initial.Chunk.Len()); err != nil {
			t.Fatal(err)
		}
		stream.Arrived(initial.ChunkLast)
		for i, gone := range c.chunks {
			var wires []*statescript.InstanceWire
			for _, id := range gone {
				wires = append(wires, &statescript.InstanceWire{ID: id, Graph: g, Gone: true})
			}
			frame, err := encoder.RemoteDelta(wires, nil, statescript.Graphs{1: g})
			if err != nil {
				t.Fatal(err)
			}
			part := stream.Delta(frame, &driver.Snapshot{Instances: map[int]driver.InstanceInfo{}}, driver.KeySet{})
			raw, _ := part.Chunk.Bytes()
			read, err := client.Apply(raw, part.Chunk.Len())
			if err != nil {
				t.Fatal(err)
			}
			if read.Refused != c.refused[i] {
				t.Errorf("%s: chunk %d refused %v, want %v", c.name, i+1, read.Refused, c.refused[i])
			}
			stream.Arrived(part.ChunkLast)
		}
	}
}
