// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Retribution's host losing what the match read of it before missions were looked up by mode (its story team and
// skins, the mode record's values, 0x100B's play stage 3, its line-up and encounter), or a mode that is no mission found.
func TestRetributionsHostIsItsOwnTables(t *testing.T) {
	h, ok := HostOf(guidname.ModeRetribution)
	if !ok || h.PlayStage != 3 || !h.LineUp || !h.Encounter || len(h.Heroes) != 4 || len(h.ModeValues) != 2 {
		t.Fatalf("Retribution's host %+v %v", h, ok)
	}
	if theme, ok := h.Skin(h.Default, guidname.HeroMoira); !ok || theme != guidname.SkinThemeMoiraBlackwatch {
		t.Errorf("Moira's skin %X %v", theme, ok)
	}
	if m := h.Of(guidname.CardRetributionAllHeroesHard); m.Difficulty != Hard || !m.AllHeroes {
		t.Errorf("the All Heroes Hard card %+v", m)
	}
	if _, ok := h.Skin(h.Of(guidname.CardRetributionAllHeroesHard), guidname.HeroMoira); ok {
		t.Error("an All Heroes card forces a skin")
	}
	if _, ok := HostOf(guidname.ModeAssault); ok {
		t.Error("a mode that is no hosted mission has a host")
	}
}

// Catches: a hero a graph makes at a difficulty (CreateEntity m_aiDifficulty) playing at another: the four identifiers are the
// four difficulties in order.
func TestADifficultyIdentifierIsItsDifficulty(t *testing.T) {
	for want, id := range []uint64{guidname.IdentifierDifficultyNormal, guidname.IdentifierDifficultyHard,
		guidname.IdentifierDifficultyExpert, guidname.IdentifierDifficultyLegendary} {
		if got, ok := DifficultyOf(id); !ok || got != Normal+want {
			t.Errorf("%X: %d %v", id, got, ok)
		}
	}
	if _, ok := DifficultyOf(guidname.ModeUprising); ok {
		t.Error("an identifier that is no difficulty is one")
	}
}
