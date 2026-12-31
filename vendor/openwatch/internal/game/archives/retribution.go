// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package archives holds what the server knows of the Overwatch Archives mission Retribution (game mode 0x25 on the Rialto
// night map 0x79F): which queue card asks for which difficulty and hero rule, the encounter script of the map (encounter.go:
// its directors, spawners and spawn groups, DATA since round 23), and what the install does not give. docs/RETRIBUTION.md says
// what is read and what is not.
package archives

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/guidname"
)

// Difficulties, as the cards name them.
const (
	Normal = iota + 1
	Hard
	Expert
	Legendary
)

// Mission is what a queue card asks of the match.
type Mission struct {
	Difficulty int
	// AllHeroes: the card's ruleset lists no heroes (0x9C All Heroes, 0xFD/0x103/0x12F the challenge missions); else the story
	// ruleset 0x8D's four.
	AllHeroes bool
	// Rules are the ruleset values the card's ruleset sets on the mode entity (its m_gamemode.m_masterVars, every one a bool 1):
	// DATA, see rulesetRules.
	Rules []int
	// Ruleset is the card's ruleset (0FD, data/game_queues_174.json): round 48, the game setup's +0xA8, whose
	// m_gamemode.m_loadingScreen the loading graph 0x147 shows (only the story's 0x8D names one, 0x09A...63F; DATA).
	Ruleset uint64
}

// Ruleset values of the mission's rulesets (0C0 m_gamemode.m_masterVars, all bool 1: DATA, record 0x0FD.8D, 9C, FD, 103,
// 12F) and what the mode's graphs read them as:
// - Story (0x3741, #14145e): the story ruleset 0x8D. 0x100B n185 holds the line-up's 0xA0F with it (n188), n142 counts 3 s
// instead of 4.8, n237 holds 0xA47; the HUD graph 0x1272 (0x100B n73) shows the four teammate cards with it (n24 -> n29..n32).
// - AllHeroes (0x27CA, #10186e): 0x9C and the three challenges. 0x100B n291 plays the opening movie only without it (n163), the
// achievements are the story's only without it (n244), and n197 picks the result's text by it.
// - Crits (0x6E87, #28295e, 0xFD Surgical Strike), CloseQuarters (0x7065, #28773e, 0x103), Sympathy (0x886B, #34923e, 0x12F):
// the challenges. 0x100B reads them for their achievements (n326, n325, n335); the rules are the units' and the players'
// graphs, which read them off the mode entity (GetMasterEntity): the units' 0x2535 hands the engine 0x255B on #28295 (n10 ->
// n9; combat.onlyCriticalsCode), holds a unit invincible on #28773 until a player's or a pet's 0x254B finds it within 4 m
// (n6 -> n3 -> n5 -> n20; 0xF45 n168 -> n167, n171), and on #34923 broadcasts a hit's damage that the other units heal
// twice from (n81 -> n82, n59 -> n62).
const (
	RuleStory         = 0x3741
	RuleAllHeroes     = 0x27CA
	RuleCrits         = 0x6E87
	RuleCloseQuarters = 0x7065
	RuleSympathy      = 0x886B
)

// ModeValues are the values the mode record itself sets (record 0x0230000000000025, m_masterVars: 0x2822 and 0x3460,
// each STUGameModeValueBool 1; DATA). 0x2822 is #10274, which the result banner 0x27F reads to present the mission's result screen
// 0x639.05A "MissionFailed"/"MissionComplete" (n35 -> n44) instead of VICTORY/DEFEAT; 0x3460's readers are not followed.
var ModeValues = []int{0x2822, 0x3460}

var (
	story      = []int{RuleStory}
	allHeroes  = []int{RuleAllHeroes}
	challenge  = func(rule int) []int { return []int{RuleAllHeroes, rule} }
	storySkins = map[uint64]uint64{
		// The story ruleset 0x8D's team: m_availableHeroes (STUGameModeAvailableHeroesSpecific) lists the heroes (m_heroes) and beside them the skin
		// theme each plays (m_forcedSkins, 0A5): the Blackwatch skins (data/lobby_items_174.json names them). DATA.
		guidname.HeroMoira: guidname.SkinThemeMoiraBlackwatch, guidname.HeroCassidy: guidname.SkinThemeCassidyBlackwatch,
		guidname.HeroGenji: guidname.SkinThemeGenjiBlackwatch, guidname.HeroReaper: guidname.SkinThemeReaperBlackwatch,
	}
)

// Has reports whether the mission's ruleset sets the value.
func (m Mission) Has(rule int) bool { return slices.Contains(m.Rules, rule) }

// Skin is the skin theme the mission's ruleset puts on a hero whatever the player owns (the story's only); false for none.
func (m Mission) Skin(hero uint64) (uint64, bool) {
	if m.AllHeroes {
		return 0, false
	}
	theme, ok := storySkins[hero]
	return theme, ok
}

// cards are the Retribution queue cards of data/game_queues_174.json. The challenge missions are Expert: their Arcade cards
// (0EE 0xDC, 0xE7, 0x185) say "Difficulty: Expert" (reference/arcade.json; DATA, round 20; rounds 1-19 had Legendary).
var cards = map[uint64]Mission{
	guidname.CardRetributionStoryNormal: {Normal, false, story, guidname.RulesetStory}, guidname.CardRetributionStoryHard: {Hard, false, story, guidname.RulesetStory},
	guidname.CardRetributionStoryExpert: {Expert, false, story, guidname.RulesetStory}, guidname.CardRetributionStoryLegendary: {Legendary, false, story, guidname.RulesetStory},
	guidname.CardRetributionAllHeroesNormal: {Normal, true, allHeroes, guidname.RulesetAll}, guidname.CardRetributionAllHeroesHard: {Hard, true, allHeroes, guidname.RulesetAll},
	guidname.CardRetributionAllHeroesExpert: {Expert, true, allHeroes, guidname.RulesetAll}, guidname.CardRetributionAllHeroesLegendary: {Legendary, true, allHeroes, guidname.RulesetAll},
	guidname.CardSurgicalStrike: {Expert, true, challenge(RuleCrits), guidname.RulesetSurgicalStrike},        // Surgical Strike
	guidname.CardCloseQuarters:  {Expert, true, challenge(RuleCloseQuarters), guidname.RulesetCloseQuarters}, // Close Quarters
	guidname.CardSympathyGains:  {Expert, true, challenge(RuleSympathy), guidname.RulesetSympathyGains},      // Sympathy Gains
}

// StoryHeroes are the heroes the story's ruleset 0x8D lists: Moira, Cassidy, Genji, Reaper.
var StoryHeroes = []uint64{guidname.HeroMoira, guidname.HeroCassidy, guidname.HeroGenji, guidname.HeroReaper}

// Of is the mission a match of the mode asks for with the card: the card's, or the mission's default (Retribution's: the story on
// Normal) for a match of the mode with no card of the mission (a custom game, .map). False for a mode that is no hosted mission.
func Of(mode, card uint64) (Mission, bool) {
	h, ok := HostOf(mode)
	if !ok {
		return Mission{}, false
	}
	return h.Of(card), true
}

// Reach is how near the extraction's dropship a player stands (a third of it) to board it.
const Reach = 30.0

// Rendezvous is the zone 0x14D4's place (placeable 1406), the target of the phase "Head to the Extraction Point". The phase is
// its graph's count of the players in the area of the entity tagged 0x55D (0x14DA, match.stepObjective), the map's box of that
// placeable from x 163.6 east.
var Rendezvous = [3]float64{174.89, -1.22, -20.64}

// Extraction is where the players board the escape dropship: the zone 0x105C n13 hands "Get in the Dropship" (0x1458 n3 ->
// 0x1457's #11103) is the entity tagged 0x53C, which on Rialto night is the marker placeable 1712 alone, at the terrace's east
// edge (DATA, data/map_markers_174.json; round 30). Rounds 1-29 took the dropship prop's own place (placeable 1802, 160.25 1.14
// 35.88, graph 0x146E), 70 m from the terrace where the video's players board (12:45-12:53). 0x1457 counts the players in the
// map's box of that point (centre 211.60 7.21 -20.36, half extents 1.91 1.87 6.38: the landed ship's cabin); the server's own
// reach round it (Reach) is used only where no objective graph runs (INFERRED, match.stepWaves).
var Extraction = [3]float64{206.74, 5.34, -20.38}

// Cabin is the middle of the map's box of that point, in which 0x1457 counts them.
var Cabin = [3]float64{211.6, 7.21, -20.36}

// The specials come at the encounter's spots (round 25, DATA: a spot's definition names its spawn group, Spot): rounds 22-24's
// own places for them (the walkway's sniper, the bell tower's assassin ...) are gone. Three spots play the cut-scene (Spot.Intro).

// Rope is where the n-th unit of a dropship's group comes down, in the dropship's frame (DATA: the dropship prop 0x22EF's
// clip 0x0A0...4F43, 4 s, lets six ropes, bones 0xB1B..0xB2A, fall 30 m from six points, bones 0xB1A..0xB29, about it).
var Rope = [...][3]float64{{0, -0.22, 2.37}, {-2.2, -0.3, 0.86}, {-1.92, -0.22, -1.52}, {0.83, -0.22, -2.22},
	{2.28, -0.24, -0.67}, {1.8, -0.22, 1.56}}

// Seats are where a vehicle's n-th passenger stands aboard, in the vehicle's frame (x left, y up, z ahead, metres): its model's hard
// points 0x29, 0x32, 0x2A, 0x33 (DATA: ` record -guid` of the models 0x0D00000000005EC6, the gunship's, and
// 0x0D00000000005F07, the boat's; props.ModelHardPoints). They are the four the gunship's 0x11E0 makes its ropes at (#14047, n33-n37)
// and the boat's 0x1547 attaches its passengers to (0x1217's STUStatescriptStateAttach), in the graphs' order. The gunship's are on its cabin
// floor (the model's floor mesh is at -1.37, its roof at 0.84); the boat's about its hull's top (1.86). INFERRED: that
// a passenger's feet are at the hard point.
var Seats = map[uint64][4][3]float64{
	guidname.EntityGunship: {{-0.353, -1.306, 0.452}, {0.495, -1.339, 0.465}, {-0.439, -1.346, -0.871}, {0.586, -1.331, -0.759}},
	guidname.EntityBoat:    {{1.605, 1.623, 1.488}, {-0.794, 2.195, 2.148}, {0.432, 2.22, -0.22}, {-0.199, 2.194, -2.318}},
}

// DropHeight is how high over the ground the drop graph 0x13B4 keeps the fall loop (the dropship groups' per-unit graph, DATA:
// graph 13B4 -game): on 0x9BE it casts a ray 100 m down (n3), and while the unit is more than DropHeight over the hit
// (n6: #479 > 4.9) it plays the fall loop guidname.AnimFallLoop (n4); nearer, the landing 0x554, which the group's selector
// turns into its clip (n14 -> n8: 0x54C for the dropships' groups).
const DropHeight = 4.9

// Callout is the call of a wave that comes at a spawner of the definition in the phase, 0 for none: the players' calls of
// where a wave comes from (DATA: stimuli every story hero's set holds, named by the lines' own labels in Reyes' 0x19F:
// 0x9B5 "BlckDrDrpshp-Spwn", 0x9B6 "BlckDrBt-Spwn", 0x9B7 "BlckDrClng-Spwn", 0x9B8 "BlckDrWndw-Spwn", 0x9B9
// "BlckDrDr-Spwn"). No graph of the install asks the ceiling, window or door ones (the dropship's are asked by
// 0x11E0/0x1547, the boat's by 0x13A8, graphs the server does not run on the props), so which prop calls which is INFERRED:
// by the prop's definition, and the breach's dropship (over the mansion's atrium, phase Arming) is the ceiling.
func Callout(definition uint64, phase int) uint64 {
	switch definition {
	case guidname.EntityCeilingRig:
		if phase == PhaseArming {
			return guidname.VoiceCallCeiling
		}
		return guidname.VoiceCallDropship
	case guidname.EntityBoatArrival:
		return guidname.VoiceCallBoat
	case guidname.EntityBreakableDoor, guidname.EntityDoor:
		return guidname.VoiceCallDoor
	case guidname.EntityZipWindow:
		return guidname.VoiceCallWindow
	}
	return 0
}

// GUIDText is a GUID as the encounter data writes it.
func GUIDText(guid uint64) string { return fmt.Sprintf("0x%016X", guid) }

// identifiers are the difficulties' identifiers (01C), which the mode graph switches on (0x100B n77: 0x195E, 0x195F, 0x26DF,
// 0x1960 set #9948e to 0, 1, 2, 3; 0x1462 scales the score by it) and the units' STUAIDifficultyProfile list names: DATA.
var identifiers = [...]uint64{guidname.IdentifierDifficultyNormal, guidname.IdentifierDifficultyHard, guidname.IdentifierDifficultyExpert, guidname.IdentifierDifficultyLegendary}

// Identifier is the difficulty's identifier.
func (m Mission) Identifier() uint64 { return identifiers[min(max(m.Difficulty, Normal), Legendary)-1] }

// Skill is the AI players' skill (the custom games' 1 to 3) at the difficulty: Expert and Legendary both play the best.
func (m Mission) Skill() int { return min(max(m.Difficulty, Normal), 3) }

// The objective graph's phases (0x105C n1's list, #13601) and the message its "survive" steps complete on (0x1427 n7, 0x9EA):
// no graph sends it, the game's mission code did (INFERRED). The breach is survived when 0x105C's own charge #154 is full
// (n121, n125); the rooftop when the last area's waves are down.
const (
	PhaseBreach     = 0 // "Place Breaching Device" (0x1424): the prompt's interact
	PhaseArming     = 1 // "Survive Until the Breach" (0x1428)
	PhaseRendezvous = 2 // "Head to the Extraction Point" (0x14D9)
	PhaseHold       = 3 // "Survive Until Extraction" (0x1428)
	PhaseDropship   = 4 // "Get in the Dropship" (0x1458)

	// ChargeFull is where 0x105C's own charge loop stops (n125 runs while #154 < 0.99): the variable keeps the chase's last
	// value, 0.98999 on the bench, a hair under the graph's 0.99, so the server's test of it takes that margin.
	ChargeFull = 0.989

	PhaseVar       = 13601
	SuccessVar     = 8617 // 0x100B's: 0x71B's success parameter 0x3AE (n95)
	ChargeVar      = 154
	ObjectiveGraph = 0x105C
	// MovieGraph is the archive missions' movie player (0x13A6): 0x100B n163 plays it at the setup with the opening movie
	// 0x0AD...149 (97.3 s) and n169 at the end with 0x0AD...14A (30.8 s), its schema 0x33C4 the movie and 0x33C3 its length;
	// Uprising's 0xD28 and Storm Rising's 0x197B play it too (0x119; 0x1EB, 0x1EC). DATA (rtscan grep of every STU asset).
	// Its client nodes play the movie (n19, STUStatescriptActionSendMovieCompleteFromClientToServer); its server nodes last the movie's length + 20 s (n1, n14).
	MovieGraph = 0x13A6
)

// Special reports whether the unit is one of the specials (0xF45 n124's filter is not read: INFERRED, the units whose arrival
// the objective graph calls out by name, 0x105C n105, and that score 80 or 250 in 0x1462).
func Special(unit uint64) bool {
	return unit == guidname.HeroSniper || unit == guidname.HeroAssassin || unit == guidname.HeroHeavyAssault
}

// VoiceSet is the voice set the mission puts on a body with the tags; false for none.
//
// The story's voice for Reyes (DATA, graphs XML): the mission's body script 0xF45 waits 20 frames (n88), then on a body tagged
// guidname.TagStoryVoice (n89, 0xF6: Reaper's body 0x22) and without the All Heroes rule (n134, !#10186) puts the voice set guidname.VoiceSetReyes on
// it (n91, STUStatescriptStateOverrideVoiceDef m_override = 0x19F), the set that holds his mission lines. The server runs no body script of a mode, so it
// gives the body that set itself.
func (m Mission) VoiceSet(tags []uint64) (uint64, bool) {
	if m.AllHeroes || !slices.Contains(tags, guidname.TagStoryVoice) {
		return 0, false
	}
	return guidname.VoiceSetReyes, true
}

// blendSets are the units' bodies' blend sets (their model components' m_animBlendTreeSet: bodies 0x1D40, 0x1E7D, 0x1EBB, 0x1EBD,
// 0x2279; DATA).
var blendSets = map[uint64]uint64{
	guidname.HeroTrooper: guidname.SetTrooperBlend, guidname.HeroSniper: guidname.SetSniperBlend, guidname.HeroHeavyAssault: guidname.SetHeavyAssaultBlend,
	guidname.HeroAssassin: guidname.SetAssassinBlend, guidname.HeroEnforcer: guidname.SetEnforcerBlend,
}

// BlendSet is the unit's body's blend set; 0 for none.
func BlendSet(unit uint64) uint64 { return blendSets[unit] }

// starThresholds and starLimits are the mode's entry in the settings asset 0x0CA.13B (STUGenericSettings_PVEScoring, m_gameModeScores; DATA,
// record): m_scores the scores that light the stars, m_difficultyStars how many stars a difficulty allows (m_maxStarsAvailable: Normal 3, Hard 4;
// a difficulty not listed all of them, 's default 0x7FFFFFFF). The client's STUConfigVarGetCurrentGameModeScoreArray takes
// the setup's mode (+0xB0) and the difficulty to, which gives -1 for each star past the allowance: 0x1462's list #8644e is
// -1 for a star whose #8650[i] is -1 (n40) and a fill fraction otherwise, and that -1 is the padlock (INFERRED for the icon: the
// widget's own; the counts are retail's, Normal 3 and 2 locks, Hard 4 and 1).
var (
	starThresholds = []float64{2500, 5000, 10000, 15000, 20000}
	starLimits     = map[uint64]int{guidname.IdentifierDifficultyNormal: 3, guidname.IdentifierDifficultyHard: 4}
)

// StarThresholds are the scores that light the stars at the difficulty (its identifier), -1 for a locked star; nil for an unknown
// difficulty.
func StarThresholds(difficulty uint64) []float64 {
	if !slices.Contains(identifiers[:], difficulty) {
		return nil
	}
	out := slices.Clone(starThresholds)
	if limit, limited := starLimits[difficulty]; limited {
		for i := limit; i < len(out); i++ {
			out[i] = -1
		}
	}
	return out
}

// Round 38 (live round 37: "the ship we're supposed to get on to end the mission doesn't appear"). The escape dropship is the
// map object 1802 (definition guidname.EntityDropship, graph 0x146E). DATA (record 0x229B: its STUModelComponent's blend set
// 0x8C7; roots of that set): its landing clip (0x146E n10, alias 0x58A) lasts DropshipLanding, its root from 114.7 m off
// and 30.3 m up to the object's own place (160.25 1.14 35.88); its lift-off (alias 0x597) 8 s. The install's clip-length table
// the server embeds has no row for the set, so n10 never ended on the server: n2 (#13043 = 0x32F7, landed) and n17 never began.
const (
	DropshipLanding = 16.667
)

// DropshipOrigin is the place its landing clip is played relative to (round 46). DATA: placeable 1802's 0x146E override 0x37EE
// (#14318) is an entity reference (uuid aba2d397cdfdfb49bacf75626b8bf42c) to the marker of definition 0x176 at 211.5 7.5 -22,
// unturned, 5 m from the terrace's boarding marker 1712; the landing's Anim state (n10, state 2) names #14318 as its
// m_scriptAnimatedMoverAnchor. INFERRED: that m_scriptAnimatedMoverAnchor is the entity the clip's root is relative to (the ship landed 73 m off, at its own
// placement, live 1880; retail's lands over the terrace, video 12:10).
var DropshipOrigin = [3]float64{211.5, 7.5, -22}

// DropshipGate is the bone of the escape dropship that a wall for the players' team alone hangs on (a hull of the mask 0x88): it lies
// along the ramp till the ship lifts off. DATA: 0.2 s into the lift-off (0x146E n15) n14 plays the clip 0x5303 over it in the additive
// slot: 0.1 s, two samples (the blend set 0x8C7's m_poseDatas), which turn this bone alone, dropshipGateTurn about its z axis.
// The server's clips keep no bone that a file turns and does not place.
const (
	DropshipGate     = 105
	dropshipGateTurn = -96.694 // degrees
)

// DropshipGateAt is the turn of that bone (x y z w) elapsed seconds into the lift-off.
func DropshipGateAt(elapsed float64) [4]float32 {
	sin, cos := math.Sincos(dropshipGateTurn * math.Pi / 360 * min(max((elapsed-0.2)/0.1, 0), 1))
	return [4]float32{0, 0, float32(sin), float32(cos)}
}
