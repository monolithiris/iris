// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import "openwatch/internal/game/guidname"

// Uprising (docs/UPRISING.md): the Archives mission of mode 0x0F on King's Row (Archives) 0x6FE, four players (Tracer, Mercy,
// Torbjörn, Reinhardt; any hero in mode 0x1A) against Null Sector. Its mode graph 0xD28 and the graphs it plays hold the whole flow:
// the objective director 0xD47 and its parts, the waves (0xD1C makes each unit), the payload, the end. What the server adds is
// this file's: which card asks for which difficulty, the story's team and the mode graph's stages.

// The mission's mode, map and story ruleset.
const (
	UprisingMode    uint64 = guidname.ModeUprising
	UprisingMap     uint64 = guidname.MapKingsRowArchives
	UprisingRuleset uint64 = guidname.RulesetUprisingStory
)

// uprisingStory is the story ruleset 0x61's value on the mode entity (its m_gameMode.m_masterVars: 0x2822, bool 1; DATA,
// record 0x0FD0000000000061), the one Retribution's mode record sets (ModeValues: the mission's result banner).
var uprisingStory = []int{0x2822}

// uprisingHost is Uprising's story:
// - the cards 0x29, 0x24, 0x2A, 0x2B (Normal, Hard, Expert, Legendary), all on the ruleset 0x61, four players of team blue;
// - the ruleset's team: m_heroes Reinhardt, Mercy, Tracer, Torbjörn and m_forcedSkins 0x1B66, 0x1B87, 0x1B7B, 0x1BAD, whose
// m_associatedHero are Tracer, Reinhardt, Mercy and Torbjörn;
// - the mode record's m_masterVars: 0x1A5F (#6751, the difficulty, which STUConfigVarGetDifficulty answers from the card) and
// 0x3460, bool 1; its m_controllerScript 0xD2A plays the PvP controller 0xC90 (n2), no line-up;
// - 0xD28's stage switch n9 on #59 has four cases: 0 the loading (n82: every player loaded, n83 sets 1), 1 the hero select (n43:
// 0x68E's count of picks or #8613, then the countdown #1303 and n37 sets 2), 2 the mission (n12), 3 the end (n127, after
// 0x71B, n124).
var uprisingHost = Host{
	Mode: guidname.ModeUprising,
	Cards: map[uint64]Mission{
		guidname.CardUprisingStoryNormal:    {Normal, false, uprisingStory, guidname.RulesetUprisingStory},
		guidname.CardUprisingStoryHard:      {Hard, false, uprisingStory, guidname.RulesetUprisingStory},
		guidname.CardUprisingStoryExpert:    {Expert, false, uprisingStory, guidname.RulesetUprisingStory},
		guidname.CardUprisingStoryLegendary: {Legendary, false, uprisingStory, guidname.RulesetUprisingStory},
	},
	Default: Mission{Difficulty: Normal, Rules: uprisingStory, Ruleset: guidname.RulesetUprisingStory},
	Heroes:  []uint64{guidname.HeroReinhardt, guidname.HeroMercy, guidname.HeroTracer, guidname.HeroTorbjorn},
	Skins: map[uint64]uint64{
		guidname.HeroTracer: guidname.SkinThemeTracerUprising, guidname.HeroReinhardt: guidname.SkinThemeReinhardtUprising,
		guidname.HeroMercy: guidname.SkinThemeMercyUprising, guidname.HeroTorbjorn: guidname.SkinThemeTorbjornUprising,
	},
	ModeValues:  []int{0x3460},
	PlayStage:   2,
	RespawnVars: respawnVars,
}

// Uprising's challenge rules (DATA, owdump record of the rulesets 0xF9, 0xFF, 0x12E): 0xD28 n272, n273 and n276 read them for
// their achievements, the units' graphs read the other two off the mode entity (0x2535 n1; 0xBD8 n42, 0xDD0 n30, 0xE75 n37).
// Glass Cannon's play is its ruleset's team values 0x2537 and 0x2539.
const (
	RuleGlassCannon         = 0x70EE
	RuleMoltenCores         = 0x6E8C
	RuleBulletproofBarriers = 0x886A
)

// uprisingAllHeroes are the values of the All Heroes ruleset 0x64 on the mode entity (0x2822 and RuleAllHeroes, bool 1; DATA).
var uprisingAllHeroes = []int{0x2822, RuleAllHeroes}

// uprisingAllHeroesHost is Uprising with every hero (DATA, owdump record of the mode 0x1A, its rulesets and its cards): the mode
// record is 0x0F's (map layer, mode graph 0xD28, body 0xD29, controller 0xD2A, values) but for its heroes
// (STUGameModeAvailableHeroesAll) and m_ticketCountPerPlayer. The three challenges' m_difficultyID is Expert.
var uprisingAllHeroesHost = Host{
	Mode: guidname.ModeUprisingAllHeroes,
	Cards: map[uint64]Mission{
		guidname.CardUprisingAllHeroesNormal:    {Normal, true, uprisingAllHeroes, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesHard:      {Hard, true, uprisingAllHeroes, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesExpert:    {Expert, true, uprisingAllHeroes, guidname.RulesetUprisingAllHeroes},
		guidname.CardUprisingAllHeroesLegendary: {Legendary, true, uprisingAllHeroes, guidname.RulesetUprisingAllHeroes},
		guidname.CardGlassCannon:                {Expert, true, challenge(RuleGlassCannon), guidname.RulesetGlassCannon},
		guidname.CardMoltenCores:                {Expert, true, append(challenge(RuleMoltenCores), 0x2822), guidname.RulesetMoltenCores},
		guidname.CardBulletproofBarriers:        {Expert, true, challenge(RuleBulletproofBarriers), guidname.RulesetBulletproofBarriers},
	},
	Default:     Mission{Normal, true, uprisingAllHeroes, guidname.RulesetUprisingAllHeroes},
	ModeValues:  uprisingHost.ModeValues,
	PlayStage:   uprisingHost.PlayStage,
	RespawnVars: respawnVars,
}

func init() {
	register(&uprisingHost)
	register(&uprisingAllHeroesHost)
}
