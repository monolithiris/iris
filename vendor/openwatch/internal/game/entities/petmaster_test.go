// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// bodyHost is host that also steps bodies (entities.BodyHost), as the match is: a body pet's create is the components the
// set gives it in a plain create.
type bodyHost struct{ *host }

func (bodyHost) Mover(*entities.Entity) *mover.Mover           { return nil }
func (bodyHost) WireBody(*entities.Entity, *driver.BodyScript) {}
func (bodyHost) BodyStarted(*entities.Entity)                  {}
func (bodyHost) MoveBody(*entities.Entity, int)                {}
func (bodyHost) TrackBody(*entities.Entity, int)               {}
func (bodyHost) BodyWord(*entities.Entity) uint64              { return 0 }

func (bodyHost) BodyCreate(e *entities.Entity, c world.Components, origin int) (*world.Record, error) {
	return world.Create(origin, e.Definition, c, world.DefaultCreate())
}

// A made body whose definition has no STUPetComponent is created without the pet component 72: the client builds an
// entity's components from its definition and its update reader refuses an index whose bit is clear in the
// entity's mask (+0x88) with 0x40134. The Tutorial's guide 003:350B, made by the mode entity
// D0000010 (0xB55 n5), is such a body; RIP-Tire 003:039C, made by a player's body, has one and keeps 72.
// Catches: 72 written for every body pet (live crash 2026-10-30 11:58, "Failed to deserialize component update for
// 0x040000000000350B PE:{A0040000}/72, 0 of 4; 34 components").
func TestAMadeBodyNamesThePetComponentOnlyWhenItsDefinitionHasOne(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := bodyHost{&host{health: map[uint32][3]float64{}}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h}, 0)
	for _, c := range []struct {
		maker uint32
		def   uint64
	}{{0xD0000010, guidname.EntityTutorialGuide}, {body, guidname.EntityRipTire}} {
		id, ok := set.MakeEntity(nodes.Making{Maker: c.maker, Definition: c.def, Position: expr.Vec3{Z: -5.3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", c.def&0xFFFF)
		}
		e := set.Get(id)
		r, err := e.Create(0)
		if err != nil {
			t.Fatal(err)
		}
		has := e.Record.Has("STUPetComponent")
		t.Logf("%04X: body %v, pet component %v, create names %v", c.def&0xFFFF, e.Body, has, r.Declared)
		if slices.Contains(r.Declared, 72) != has {
			t.Errorf("%04X (made by %08X): create names 72 %v, its definition has STUPetComponent %v", c.def&0xFFFF, c.maker,
				!has, has)
		}
	}
}

var _ entities.BodyHost = bodyHost{}
