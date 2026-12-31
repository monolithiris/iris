// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Storm Rising's cards played as another mission or with another team. The story cards play the story ruleset's
// four heroes in their themes; an All Heroes card plays every hero in his own skin; the stages are 0x197B's.
func TestStormRisingsHostIsItsCardsAndTeam(t *testing.T) {
	h, ok := HostOf(guidname.ModeStormRising)
	if !ok || h.PlayStage != 3 || h.LineUp || h.Encounter || len(h.Heroes) != 4 {
		t.Fatalf("Storm Rising's host %+v %v", h, ok)
	}
	if m := h.Of(0x063000000000008C); m.Difficulty != Expert || m.AllHeroes || !m.Has(RuleStory) || m.Ruleset != 0x0FD00000000000B0 {
		t.Errorf("the story Expert card %+v", m)
	}
	if m := h.Of(0x063000000000008F); m.Difficulty != Hard || !m.AllHeroes || !m.Has(RuleAllHeroes) {
		t.Errorf("the All Heroes Hard card %+v", m)
	}
	if theme, ok := h.Skin(h.Default, guidname.HeroWinston); !ok || theme != 0x0A500000000016D3 {
		t.Errorf("Winston's story skin %X %v", theme, ok)
	}
	if _, ok := h.Skin(h.Of(0x0630000000000090), guidname.HeroWinston); ok {
		t.Error("an All Heroes card forces a skin")
	}
}

// Catches: Storm Rising's challenge cards Storm Raging and Thunderstorm not offered: a match on them played the story on Normal
// with its four heroes, and the mode entity held neither challenge's value, so the units' 0x2535 never ran their rules.
func TestStormRisingOffersItsTwoChallenges(t *testing.T) {
	h, _ := HostOf(guidname.ModeStormRising)
	for _, c := range []struct {
		card, ruleset uint64
		rule          int
	}{{0x063000000000011B, 0x0FD0000000000100, 0x6ED6}, {0x06300000000001AB, 0x0FD0000000000130, 0x886C}} {
		if m := h.Of(c.card); m.Difficulty != Expert || !m.AllHeroes || !m.Has(RuleAllHeroes) || !m.Has(c.rule) || m.Ruleset != c.ruleset {
			t.Errorf("card %X: %+v", c.card, m)
		}
	}
}
