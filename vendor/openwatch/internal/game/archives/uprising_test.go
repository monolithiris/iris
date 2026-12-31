// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: an Uprising card not reaching its difficulty, the story ruleset's team lost, or a skin given to another hero than the
// theme's own (the ruleset's two lists are not in the same order).
func TestUprisingCardsAskForTheirDifficultyAndTheStoryTeam(t *testing.T) {
	for card, want := range map[uint64]int{
		guidname.CardUprisingStoryNormal: Normal, guidname.CardUprisingStoryHard: Hard,
		guidname.CardUprisingStoryExpert: Expert, guidname.CardUprisingStoryLegendary: Legendary,
	} {
		m, ok := Of(guidname.ModeUprising, card)
		if !ok || m.Difficulty != want || m.AllHeroes || m.Ruleset != guidname.RulesetUprisingStory {
			t.Errorf("card %X: %+v %v", card, m, ok)
		}
	}
	h, ok := HostOf(guidname.ModeUprising)
	if !ok || h.PlayStage != 2 || h.LineUp || h.Encounter || len(h.Heroes) != 4 {
		t.Fatalf("host %+v %v", h, ok)
	}
	if theme, ok := h.Skin(h.Default, guidname.HeroTracer); !ok || theme != guidname.SkinThemeTracerUprising {
		t.Errorf("Tracer's skin %X %v", theme, ok)
	}
	if _, ok := h.Skin(h.Default, guidname.HeroMoira); ok {
		t.Error("a hero the story does not offer has a forced skin")
	}
}

// Catches: an All Heroes or challenge card of Uprising's second mode on another difficulty, without its ruleset's values, or
// with the story's team or skins.
func TestUprisingsAllHeroesCardsAskForTheirDifficultyAndEveryHero(t *testing.T) {
	const result = 0x2822 // the mission's result banner: two of the challenges' rulesets do not set it
	for card, want := range map[uint64]Mission{
		guidname.CardUprisingAllHeroesNormal:    {Normal, true, []int{result, RuleAllHeroes}, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesHard:      {Hard, true, []int{result, RuleAllHeroes}, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesExpert:    {Expert, true, []int{result, RuleAllHeroes}, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesLegendary: {Legendary, true, []int{result, RuleAllHeroes}, guidname.RulesetUprisingAllHeroes},
		guidname.CardGlassCannon:                {Expert, true, []int{RuleAllHeroes, RuleGlassCannon}, guidname.RulesetGlassCannon},
		guidname.CardMoltenCores:                {Expert, true, []int{result, RuleAllHeroes, RuleMoltenCores}, guidname.RulesetMoltenCores},
		guidname.CardBulletproofBarriers:        {Expert, true, []int{RuleAllHeroes, RuleBulletproofBarriers}, guidname.RulesetBulletproofBarriers},
	} {
		m, ok := Of(guidname.ModeUprisingAllHeroes, card)
		if !ok || m.Difficulty != want.Difficulty || !m.AllHeroes || m.Ruleset != want.Ruleset {
			t.Errorf("card %X: %+v %v, want %+v", card, m, ok, want)
		}
		if got := slices.Sorted(slices.Values(m.Rules)); !slices.Equal(got, slices.Sorted(slices.Values(want.Rules))) {
			t.Errorf("card %X sets the values %X, want %X", card, got, want.Rules)
		}
	}
	h, ok := HostOf(guidname.ModeUprisingAllHeroes)
	if !ok || h.PlayStage != 2 || h.LineUp || h.Encounter || len(h.Heroes) != 0 || !h.Default.AllHeroes {
		t.Fatalf("host %+v %v", h, ok)
	}
	if _, ok := h.Skin(h.Default, guidname.HeroTracer); ok {
		t.Error("an All Heroes match forces a skin")
	}
}
