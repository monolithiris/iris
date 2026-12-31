// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// A set made before its match has a clock (match.New makes it at frame 0: the map entity, and the map objects' first makes in
// their first step, ahead of the made set's) counts an entity's life from its first step, not from frame 0. The live server's
// first tick is its time since it started (server.firstTick), far past LifeSeconds in frames, so every such entity went in that
// first step (live 17:38:36: the map entity 0039 and all 16 Snowball Deathmatch piles 1732 "went: its life is over" in the ms
// they were made). Catches: the piles and the map entity gone at a live match's first tick.
func TestAnEntityMadeBeforeTheFirstStepLivesFromThatStep(t *testing.T) {
	t.Parallel()
	const (
		mapEntity = 0x0400000000000039
		first     = 1 << 22
	)
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: gamedatatest.Graphs(t), Host: &host{health: map[uint32][3]float64{}},
		FrameMS: 16}, 0)
	id, ok := set.MakeEntity(nodes.Making{Definition: mapEntity})
	if !ok {
		t.Skip("no map entity 0039 in the data")
	}
	set.Step(first)
	if set.Get(id) == nil {
		t.Fatalf("the entity made before the first step (frame %d) went in it", first)
	}
	life := int(entities.LifeSeconds * 1000 / 16)
	set.Step(first + life - 2)
	if set.Get(id) == nil {
		t.Fatalf("the entity went %d frames after the first step, before its life of %d", life-2, life)
	}
	set.Step(first + life + 1)
	if set.Get(id) != nil {
		t.Error("the entity stands past its life counted from the first step")
	}
}
