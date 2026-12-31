// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
)

// A player whose hand-off names no hero starts as the hero the table marks, else as the table's first.
func TestTheFallbackHeroIsTheMarkedOneElseTheFirst(t *testing.T) {
	t.Parallel()
	marked := NewGameHeroes([]GameHero{{GUID: 1, Name: "a"}, {GUID: 2, Name: "b", Fallback: true}})
	if got := marked.Fallback().GUID; got != 2 {
		t.Fatalf("fallback %d, want the marked 2", got)
	}
	plain := NewGameHeroes([]GameHero{{GUID: 3, Name: "c"}, {GUID: 4, Name: "d"}})
	if got := plain.Fallback().GUID; got != 3 {
		t.Fatalf("fallback %d, want the first 3", got)
	}
	if got := NewGameHeroes(nil).Fallback(); got.GUID != 0 {
		t.Fatalf("fallback of an empty table %+v, want none", got)
	}
}

// A hero is found by its name, a unique prefix of it, its full GUID or the last three hex digits of its GUID; a text that
// fits two heroes finds neither, and Match lists them. After upstream's pull request #79 (ErikTheBorn, commit eebc8d78).
func TestHeroCommandIdentifiersAndAmbiguity(t *testing.T) {
	t.Parallel()
	playable := NewGameHeroes([]GameHero{
		{GUID: guidname.HeroCassidy, Name: "Cassidy", Role: "Damage", Body: 0x0400000000000042},
		{GUID: guidname.HeroLucio, Name: "D.Va", Role: "Tank", Body: 0x0400000000000079},
		{GUID: 0x02E000000000007D, Name: "Soldier: 76", Role: "Damage", Body: 0x040000000000007D},
		{GUID: guidname.HeroReaper, Name: "Reaper", Role: "Damage", Body: 0x0400000000000002},
		{GUID: guidname.HeroPharah, Name: "Reinhardt", Role: "Tank", Body: 0x0400000000000008},
	})
	h := playable.WithSpawnable([]GameHero{
		{GUID: guidname.HeroNulltrooper, Name: "Nulltrooper", Body: 0x0400000000000179},
		{GUID: guidname.HeroTrainingBot16B, Name: "Training Bot", Body: guidname.EntityProp16B},
		{GUID: guidname.HeroFriendlyBot16C, Name: "Training Bot", Body: 0x040000000000016C},
		{GUID: guidname.HeroCassidy, Name: "Cassidy again", Body: 1}, // a record the playable table has stays the table's
	})
	for _, c := range []struct{ text, name string }{
		{"2E0000000000179", "Nulltrooper"}, {"0x02E0000000000179", "Nulltrooper"}, {"179", "Nulltrooper"},
		{"null", "Nulltrooper"}, {"042", "Cassidy"}, {"CAS", "Cassidy"}, {"dva", "D.Va"}, {"soldier 76", "Soldier: 76"},
	} {
		got, ok := h.Find(c.text)
		if !ok || got.Name != c.name {
			t.Errorf("%q: %+v, %v", c.text, got, ok)
		}
	}
	for _, s := range []string{"", "r", "re", "unknown", "1179", "Training Bot", "16"} {
		if got, ok := h.Find(s); ok {
			t.Errorf("accepted ambiguous or unknown %q as %+v", s, got)
		}
	}
	if got := h.Match("Training Bot"); len(got) != 2 {
		t.Errorf("both training bots are the exact matches: %+v", got)
	}
	if hero, _ := h.Get(guidname.HeroCassidy); hero.NPC || hero.Name != "Cassidy" {
		t.Errorf("the playable Cassidy was replaced: %+v", hero)
	}
	if hero, _ := h.Get(guidname.HeroNulltrooper); !hero.NPC {
		t.Errorf("a record the playable table lacks is an NPC: %+v", hero)
	}
	for _, hero := range h.All() {
		for _, text := range []string{fmt.Sprintf("%016X", hero.GUID), fmt.Sprintf("%03X", hero.GUID&0xFFF)} {
			found := false
			for _, m := range h.Match(text) {
				found = found || m.GUID == hero.GUID
			}
			if !found {
				t.Errorf("identifier %s does not reach %+v", text, hero)
			}
		}
	}
}

// Catches: the hero table losing STUHero m_portraits (the image table STUConfigVarGetHeroIcon reads): Tracer's
// record keys 0x0D800000000040C8 to 0x0C00000000007DF7 in the catalog.
func TestHeroTableCarriesTheImageTables(t *testing.T) {
	t.Parallel()
	h, err := LoadGameHeroes("../../data")
	if err != nil {
		t.Fatal(err)
	}
	tracer, ok := h.Get(guidname.HeroTracer)
	if !ok || tracer.Images[guidname.IdentifierHeroImageLarge] != guidname.TextureTracerImageLarge {
		t.Fatalf("Tracer images %v", tracer.Images)
	}
	for _, g := range h.All() {
		if len(g.Images) == 0 {
			t.Errorf("%s has no image table", g.Name)
		}
	}
}
