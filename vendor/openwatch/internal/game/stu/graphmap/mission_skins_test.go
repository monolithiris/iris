// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"os"
	"testing"

	"encoding/json"
	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// This opt-in test only reads the install. It does not launch a client or server.
func TestInstalledStoryRulesetsKeepTheirOwnHeroSkinBindings(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to read the original install")
	}
	root, err := casc.GameRoot(game)
	if err != nil {
		t.Fatal(err)
	}
	src, err := gamedata.OpenSource(root)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := graphmap.NewMapper(reg).GameRulesets(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	set, err := rulesets.ParsePremade(data)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := set.Of(0x0630000000000029, 0x023000000000000F)
	if !ok {
		t.Fatal("original Uprising Story queue did not resolve")
	}
	for hero, theme := range map[uint64]uint64{
		0x02E0000000000003: 0x0A50000000001B66,
		0x02E0000000000007: 0x0A50000000001B87,
		0x02E0000000000004: 0x0A50000000001B7B,
		0x02E0000000000006: 0x0A50000000001BAD,
	} {
		if got := p.TeamRules[0].Skins[hero]; got != theme {
			t.Errorf("hero %X skin %X, want original theme %X", hero, got, theme)
		}
	}
}
