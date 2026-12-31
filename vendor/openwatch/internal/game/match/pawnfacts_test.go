// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// pawnFacts gives filterFacts' Player and Pawn for every entity it answers (a player's body and entity, a training bot's body and
// controller), so BodyWorld.pawnOf reads the same pawn without building every fact; any other entity it leaves to filterFacts.
func TestPawnFactsAgreeWithFilterFacts(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroReaper)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody || len(a.m.bots) == 0 {
		t.Fatalf("setup: body %v, %d training bots", p.hasBody, len(a.m.bots))
	}
	entities := []uint32{p.entity, p.body, 0, 0xFFFFFFF0}
	for _, b := range a.m.bots {
		entities = append(entities, b.Entity, b.NoticeEntity)
	}
	answered := 0
	for _, e := range entities {
		player, pawn, known, ok := a.m.pawnFacts(e)
		if !ok {
			continue
		}
		answered++
		facts, fknown := a.m.filterFacts(p, e)
		if known != fknown || player != facts.Player || pawn != facts.Pawn {
			t.Errorf("entity %#x: pawnFacts %v %#x %v, filterFacts %v %#x %v", e, player, pawn, known, facts.Player, facts.Pawn, fknown)
		}
	}
	if answered < 4 {
		t.Errorf("pawnFacts answered %d entities, want the player's two and the bots'", answered)
	}
	if player, _, _, _ := a.m.pawnFacts(p.entity); !player {
		t.Error("the player's entity is no player")
	}
}

// filterKnown answers filterFacts' known, and filterTags its tags, for every entity (players, training bots, made entities, map objects and ones no one
// has), so EntityValid and the asks that only want to know an entity answer as before without making its facts.
func TestFilterKnownAndTagsAgreeWithFilterFacts(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroReaper)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	entities := []uint32{p.entity, p.body, 0, 0xFFFFFFF0}
	for _, b := range a.m.bots {
		entities = append(entities, b.Entity, b.NoticeEntity)
	}
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			entities = append(entities, e.ID)
		}
	}
	if a.m.objects != nil {
		entities = append(entities, a.m.objects.All()...)
	}
	known := 0
	for _, e := range entities {
		facts, want := a.m.filterFacts(p, e)
		if got := a.m.filterKnown(e); got != want {
			t.Errorf("entity %#x: filterKnown %v, filterFacts %v", e, got, want)
		}
		if tags, got := a.m.filterTags(e); got != want || !slices.Equal(tags, facts.Tags) {
			t.Errorf("entity %#x: filterTags %v %v, filterFacts %v %v", e, tags, got, facts.Tags, want)
		}
		if want {
			known++
		}
	}
	if !p.hasBody || len(a.m.bots) == 0 || known <= 4 || known == len(entities) {
		t.Fatalf("setup: body %v, %d training bots, %d of %d entities known", p.hasBody, len(a.m.bots), known, len(entities))
	}
	// a brain's world answers its controller as the bot's player with no tags (botai.go, herobrain.go), also when the controller holds one
	agree := func(controller uint32, br *botBrain) {
		a.m.held[controller] = map[uint64]int{0x2D2: 1}
		delete(a.m.heldLists, controller)
		w := br.script.World
		for _, e := range slices.Concat(entities, []uint32{controller}) {
			facts, want := w.FilterFacts(e)
			if got := w.FilterKnown(e); got != want {
				t.Errorf("brain %#x, entity %#x: FilterKnown %v, FilterFacts %v", controller, e, got, want)
			}
			if tags, got := w.FilterTags(e); got != want || !slices.Equal(tags, facts.Tags) {
				t.Errorf("brain %#x, entity %#x: FilterTags %v %v, FilterFacts %v %v", controller, e, tags, got, facts.Tags, want)
			}
		}
	}
	brains := 0
	for controller, br := range a.m.brains {
		if br.script != nil {
			brains++
			agree(controller, br)
		}
	}
	if brains == 0 {
		t.Fatal("setup: no training bot's brain runs")
	}
	p.bot = &heroBot{dummy: true} // as the Practice Range's computer makes its training partner
	br := a.m.heroBrainOf(p)
	if br == nil || br.script == nil {
		t.Fatal("setup: the hero bot has no brain")
	}
	agree(p.entity, br)
}
