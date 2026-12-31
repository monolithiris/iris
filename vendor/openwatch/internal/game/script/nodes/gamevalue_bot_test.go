// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// botWorld holds a bot's body 0x30 controlled by 0x31, an AI controller playing hero 0x02E0000000000002, a player's body 0x40,
// and the mission's difficulty.
type botWorld struct {
	runtime.BaseWorld
	difficulty uint64
}

func (*botWorld) ControllerOf(entity uint32) (uint32, bool) {
	switch entity {
	case 0x30:
		return 0x31, true
	case 0x40:
		return 0x41, true
	}
	return 0, false
}

func (w *botWorld) Fact(class string, entity uint32, cfg expr.Config, _ *runtime.Instance) (expr.Value, bool) {
	switch class {
	case stuname.STUConfigVarIsEntityAIBot:
		return entity == 0x31, true
	case "STUConfigVarGetEntityHero":
		return expr.Asset{GUID: 0x02E0000000000002}, true
	case stuname.STUConfigVarGetDifficulty:
		return expr.Asset{GUID: w.difficulty}, true
	}
	return nil, false
}

// Catches: GetGameValue of a hero stat with bot values unanswered, or answered unscaled for a bot. The client's sum
// asks first: for an entity whose controller is an AI's (component 92) playing a hero whose m_isPlaytestReady is set, the
// Health record 0x0F48000000000001 (m_pvpValue 150, its scalars 0x0F48000000000004: 0.25 / 0.5 / 1) gives 37.5 at Normal
// (0x...195E), 75 at Hard (0x...195F, medium), 150 at Legendary (0x...1960); a player's body gets m_pvpValue, 150.
func TestGetGameValueScalesAHeroStatByTheBotsDifficulty(t *testing.T) {
	t.Parallel()
	text := `{"graphs": [` + graphJSON(1, []int{}, nil) + `], "bodies": {}, "records": {
		"0x0F48000000000001": {"$": "STUGameValue_HeroStats", "m_pvpValue": 150, "m_pvpBotValues": {"$": "STUGameValue_PvPBot_ExternalScalar", "m_pvpBotScalars": "0x0F48000000000004"}},
		"0x0F48000000000004": {"$": "STUGameValue_PvPBotScalars", "m_easyScalar": 0.25, "m_mediumScalar": 0.5, "m_hardScalar": 1},
		"0x02E0000000000002": {"$": "STUHero", "m_isPlaytestReady": 1}}}`
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	value := func(entity uint32) expr.Config {
		return expr.Config{"$": stuname.STUConfigVarGetGameValue,
			"m_gameValue": expr.Config{"$": stuname.STUConfigVarGameValue, "m_gameValue": "0x0F48000000000001"}, "m_entity": expr.Entity{ID: entity}}
	}
	for _, c := range []struct {
		difficulty uint64
		entity     uint32
		want       float64
	}{
		{0x0D8000000000195E, 0x30, 37.5},
		{0x0D8000000000195F, 0x30, 75},
		{0x0D80000000001960, 0x30, 150},
		{0x0D8000000000195E, 0x40, 150},
	} {
		w := &botWorld{difficulty: c.difficulty}
		_, inst := componentOf(t, 0x30, w, store, nil)
		if got := inst.Evaluate(value(c.entity), nil); got != c.want {
			t.Errorf("entity %X at %X: %v, want %v", c.entity, c.difficulty, got, c.want)
		}
	}
}
