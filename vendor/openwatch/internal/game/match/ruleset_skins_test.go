// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/gamehost"
)

func TestRulesetSkinBindingOverridesTheEquippedAppearance(t *testing.T) {
	const hero, theme = uint64(0x02E0000000000003), uint64(0x0A50000000001B66)
	m := &Match{teamRules: map[int]rulesets.TeamRule{0: {Skins: map[uint64]uint64{hero: theme}}}}
	p := &Player{m: m, team: 0, skins: map[uint64]gamehost.Skin{hero: {Theme: 7, Golden: true}}}
	if got := p.skinFor(hero); got.Theme != int(theme) || got.Golden {
		t.Fatalf("forced story appearance %+v, want theme %X with its authored weapons", got, theme)
	}
	p.team = 1
	if got := p.skinFor(hero); got != p.skins[hero] {
		t.Fatalf("another team's skin rule leaked: %+v", got)
	}
}
