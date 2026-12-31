// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
)

// Round 25 (docs/RETRIBUTION.md): the specials and the waves where the map's encounter puts them.

// Catches: the encounter data losing what a spot brings (round 25, DATA): a spot's unit is its definition's spawn group, so the
// street's spot 334 is the sniper's cut-scene (0x13FB, its puppet taken away: 0x3690), 993 the balcony sniper, 1818 the plaza
// assassin's and 89 the bridge heavy assault's cut-scenes; a gunship's spot drops its Normal passengers at its flight's end.
func TestRetributionsSpotsAreTheirDefinitionsUnits(t *testing.T) {
	e := testDeps(t).Encounter
	spots := map[int]archives.Spot{}
	for _, p := range e.Points {
		for _, s := range p.Spots {
			spots[s.Index] = s
		}
	}
	for _, c := range []struct {
		index               int
		group               string
		intro, puppet, tale bool
	}{
		{334, archives.SniperSpot, true, true, true},
		{993, archives.SniperSpot, false, false, true},
		{1818, archives.AssassinSpot, true, false, true},
		{89, archives.HeavySpot, true, false, true},
		{165, archives.HeavySpot, false, false, false},
	} {
		s := spots[c.index]
		if s.Group != c.group || s.Intro != c.intro || s.Puppet != c.puppet || s.Story != c.tale {
			t.Errorf("spot %d: %+v", c.index, s)
		}
	}
	g := spots[892]
	units := e.Units(g, archives.Normal)
	if g.Group != archives.GunshipGroup || g.Unload == nil || len(units) != 4 || units[1].Hero != archives.GUIDText(guidname.HeroSniper) ||
		!units[0].Drop || across(g.Place(), [3]float64{-23.8, 0, -42.6}) > 0.5 {
		t.Fatalf("gunship spot 892: %+v, units %+v", g, units)
	}
	if _, ok := spots[699]; ok {
		t.Fatal("placeable 699 (a model, definition 0x2020) is taken for a spot")
	}
}

// Catches: an entry of the other rule running (round 25, DATA: STUAIFightConstraint_GameRuleSet names 0x100B's flags): the street director 1422's
// 0x3242 step is the story's entry (tag 0x4A3, the sniper's cut-scene) on a story card, an All Heroes one on its card.
func TestARetributionEntryRunsUnderItsRule(t *testing.T) {
	for _, d := range testDeps(t).Encounter.Directors {
		if d.Index != 1422 {
			continue
		}
		story := d.Steps(archives.Mission{Difficulty: archives.Normal}, nil)
		all := d.Steps(archives.Mission{Difficulty: archives.Normal, AllHeroes: true}, nil)
		if len(story) != 2 || d.Entries[story[1]].Tags[0].Tag != "0x0D600000000004A3" || story[1] == all[1] {
			t.Fatalf("story steps %v, All Heroes steps %v", story, all)
		}
		return
	}
	t.Fatal("no director 1422")
}
