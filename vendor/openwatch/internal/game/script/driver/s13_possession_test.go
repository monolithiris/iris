// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: STUConfigVarGetPrimaryAndCurrentPossessedEntities in a body's or a controller's world not listing a player entity's component 44 (its
// controlled body, slot 0, then its primary possessable, slot 2, when that differs), listing anything for a known entity without
// the component, or settling an entity the match does not know. The computer's gallery relays its pick 0x1214 through it
// (0x265F n29) from the player's entity to his body.
func TestBodyWorldPossessionList(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		switch e {
		case 0x20:
			return EntityFacts{Player: true, Pawn: 0x30, Controlled: 0x30}, true
		case 0x21:
			return EntityFacts{Player: true, Pawn: 0x31, Controlled: 0x41}, true
		case 0x50:
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0x20, expr.Array{expr.Entity{ID: 0x30}}}, {0x21, expr.Array{expr.Entity{ID: 0x41}, expr.Entity{ID: 0x31}}}, {0x50, expr.Array{}}} {
		if v, ok := w.Fact(expr.PossessionListClass, c.entity, nil, nil); !ok || !reflect.DeepEqual(v, c.want) {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
	if v, ok := w.Fact(expr.PossessionListClass, 0x60, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}

type s13Bots struct {
	made      []nodes.DummyBot
	destroyed [][2]int
}

func (b *s13Bots) CreateDummyBot(owner uint32, bot nodes.DummyBot) (uint32, bool) {
	b.made = append(b.made, bot)
	return 0x77, true
}

func (b *s13Bots) DestroyDummyBot(owner uint32, team, slot int) {
	b.destroyed = append(b.destroyed, [2]int{team, slot})
}

// Catches: a Create / Destroy Dummy Bot run in a body's or a controller's graph (the computer's section-12 child on the player's
// body, 0x265F n8/n5) that makes no bot: the bots are the match's whatever world asks (DummyBots); without it none is made.
func TestBodyWorldMakesTheMatchsDummyBots(t *testing.T) {
	t.Parallel()
	bots := &s13Bots{}
	var w nodes.DummyBotWorld = &BodyWorld{DummyBots: bots}
	if id, ok := w.CreateDummyBot(0x10, nodes.DummyBot{Hero: 5, Team: 1}); !ok || id != 0x77 || len(bots.made) != 1 {
		t.Fatalf("made %X %v (%d bots), want 77 true 1", id, ok, len(bots.made))
	}
	w.DestroyDummyBot(0x10, 1, 0)
	if len(bots.destroyed) != 1 || bots.destroyed[0] != [2]int{1, 0} {
		t.Fatalf("destroyed %v, want [[1 0]]", bots.destroyed)
	}
	if _, ok := (&BodyWorld{}).CreateDummyBot(0x10, nodes.DummyBot{Hero: 5}); ok {
		t.Fatal("a world without the match's dummy bots made one")
	}
}
