// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import "openwatch/internal/game/guidname"

// Storm Rising (game mode 0x43 on Havana's Storm Rising map 0xAFE): what the match needs that its queue card does not say. The
// mission itself is the mode's own graphs: 0x19A3 takes the mission record (STUAIMission 0x0308000000000001) the map's loader
// hands it and plays its three scripts (expr.MissionFlowScriptClass ...); docs/STORM-RISING.md says what is read and what is not.

// The mission's mode, map and story ruleset.
const (
	StormRisingMode    uint64 = guidname.ModeStormRising
	StormRisingMap     uint64 = guidname.MapHavanaStormRising
	StormRisingRuleset uint64 = guidname.RulesetStormRisingStory
)

// The story ruleset 0x0FD.B0's team: Mercy 0x4, Genji 0x29,
// Tracer 0x3 and Winston 0x9, each in the skin theme whose own m_associatedHero is that hero (the m_forcedSkins list is in
// another order: 0x15DB Mercy, 0x16D3 Winston, 0x170F Tracer, 0x16D7 Genji).
var (
	stormRisingHeroes = []uint64{guidname.HeroMercy, guidname.HeroGenji, guidname.HeroTracer, guidname.HeroWinston}
	stormRisingSkins  = map[uint64]uint64{
		guidname.HeroMercy: 0x0A500000000015DB, guidname.HeroWinston: 0x0A500000000016D3,
		guidname.HeroTracer: 0x0A5000000000170F, guidname.HeroGenji: 0x0A500000000016D7,
	}
)

// The rulesets of the mode's queue cards (data/game_queues_174.json) and the values each sets on the mode entity (its
// m_gameMode.m_masterVars, every one a bool 1; DATA): the story 0xB0 sets RuleStory (0x3741), All Heroes 0xB4 RuleAllHeroes
// (0x27CA).
const (
	stormRisingStory     = 0x0FD00000000000B0
	stormRisingAllHeroes = 0x0FD00000000000B4
)

// The mode's two challenge cards (data/game_queues_174.json) and their rulesets, which set RuleAllHeroes and the challenge's
// value (DATA, the premade rulesets of the graph data): Storm Raging 0x11B, ruleset 0x100, #28374 (0x6ED6); Thunderstorm 0x1AB,
// ruleset 0x130, #34924 (0x886C). Both Arcade cards (0EE 0xE1, 0x186) list the tag 0CC 0x68, "Difficulty: Expert", as
// Retribution's challenges do. The rules are the units' 0x2535, read off the mode entity: on #28374 a unit's death (0x3E, n24)
// sends 0x11A2 to the allied units its 30 m search with line of sight finds (n25, n35), which enrages them; on #34924 a unit
// looks 7 m around for a visible enemy player (n70), casts 8 m at it (n77) and burns the body the ray hits for 25 a second (n68).
const (
	RuleStormRaging  = 0x6ED6
	RuleThunderstorm = 0x886C

	stormRaging      = 0x063000000000011B
	stormRagingRules = 0x0FD0000000000100
	thunderstorm     = 0x06300000000001AB
	thunderRules     = 0x0FD0000000000130
)

// stormRisingCards are the mode's story and All Heroes cards, Normal to Legendary (0x8A..0x8D, 0x8E..0x91), and its two
// challenges.
var stormRisingCards = map[uint64]Mission{
	0x063000000000008A: {Normal, false, story, stormRisingStory}, 0x063000000000008B: {Hard, false, story, stormRisingStory},
	0x063000000000008C: {Expert, false, story, stormRisingStory}, 0x063000000000008D: {Legendary, false, story, stormRisingStory},
	0x063000000000008E: {Normal, true, allHeroes, stormRisingAllHeroes}, 0x063000000000008F: {Hard, true, allHeroes, stormRisingAllHeroes},
	0x0630000000000090: {Expert, true, allHeroes, stormRisingAllHeroes}, 0x0630000000000091: {Legendary, true, allHeroes, stormRisingAllHeroes},
	stormRaging: {Expert, true, challenge(RuleStormRaging), stormRagingRules}, thunderstorm: {Expert, true, challenge(RuleThunderstorm), thunderRules},
}

// stormRisingHost is Storm Rising's Host. The mode's script 0x197B keeps the stage in #59 (its switch n7: 1 to 4, the play 3 and
// the end 4); the controller 0x194E plays the PvP controller 0xC90, so a pick makes the body (no line-up); the units come from
// the mission's own spawn requests, not the encounter file. The mode record's values are 0x2822 and 0x3460 (m_masterVars, DATA).
var stormRisingHost = Host{
	Mode: guidname.ModeStormRising, Cards: stormRisingCards, Default: Mission{Difficulty: Normal, Rules: story, Ruleset: stormRisingStory},
	Heroes: stormRisingHeroes, Skins: stormRisingSkins, ModeValues: []int{0x2822, 0x3460}, PlayStage: 3, RespawnVars: respawnVars,
}

func init() { register(&stormRisingHost) }
