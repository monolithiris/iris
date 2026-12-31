// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A viewer's movement records are written over only after the server gave them back: a caller that keeps a list keeps its records.
func TestMovementRecordsAreUsedAgainOnlyOnceGivenBack(t *testing.T) {
	var r remoteRoom
	ask := func(entities ...uint32) []*world.EntityUpdate {
		list := r.begin()
		for _, entity := range entities {
			list = append(list, r.update(entity, &world.Movement{AirTicks: int(entity)}))
		}
		r.list = list
		return list
	}
	holds := func(list []*world.EntityUpdate, entities ...uint32) bool {
		if len(list) != len(entities) {
			return false
		}
		for i, u := range list {
			if u.Entity != entities[i] || u.Movement.AirTicks != int(entities[i]) || u.Relative || u.Yields {
				return false
			}
		}
		return true
	}
	kept := ask(1, 2, 3)
	next := ask(4, 5)
	if !holds(kept, 1, 2, 3) || !holds(next, 4, 5) {
		t.Fatal("a list not given back was written over")
	}
	next[1].Relative, next[1].Yields = true, true
	first := next[0]
	r.back = true
	if again := ask(6, 7, 8); !holds(again, 6, 7, 8) || again[0] != first {
		t.Error("a list given back was not used again, or its records keep the last ones' marks")
	}
	if !holds(kept, 1, 2, 3) {
		t.Error("the list never given back changed")
	}
}

// A reel's records leave out the owner's chunks. The one with a Build, which the reels keep whole, stays when the next records are
// made; the queued updates themselves are not changed.
func TestReelRecordsWithABuildAreTheirOwn(t *testing.T) {
	p := &Player{entity: 1, body: 2}
	chunk := &bits.Writer{}
	build := func(int) (*world.Record, error) { return nil, nil }
	made := &world.EntityUpdate{Entity: 2, Op: world.OpCreate, Build: build, Chunk: chunk, ChunkLast: 4}
	plain := &world.EntityUpdate{Entity: 2, Chunk: chunk, ChunkLast: 5}
	other := &world.EntityUpdate{Entity: 9, Chunk: chunk, ChunkLast: 6}
	got := p.reelRecords([]*world.EntityUpdate{other, made, plain})
	if len(got) != 3 || got[0] != other || got[1].Chunk != nil || got[1].Build == nil || got[2].Chunk != nil {
		t.Fatalf("the reel's records are %+v", got)
	}
	create := got[1]
	p.reelRecords([]*world.EntityUpdate{{Entity: 1, Chunk: chunk}, {Entity: 1, Op: world.OpDestroy, Chunk: chunk}})
	if create.Entity != 2 || create.Op != world.OpCreate || create.Build == nil {
		t.Errorf("the kept create became %+v", create)
	}
	if made.Chunk != chunk || plain.Chunk != chunk || plain.ChunkLast != 5 {
		t.Error("a queued update lost its chunk")
	}
}
