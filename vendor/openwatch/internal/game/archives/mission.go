// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import "openwatch/internal/game/guidname"

// Host is what the match needs of an Archives mission that its queue card does not say: the mode it is played in, its cards,
// the story ruleset's team, the values the mode record sets and the stage of the mode graph in which the mission plays.
// Retribution's are this file's retributionHost (its tables are retribution.go's); every other mission's own file registers
// its Host (uprising.go).
type Host struct {
	Mode    uint64
	Cards   map[uint64]Mission
	Default Mission // a match of the mode with no card of the mission (a custom game, .map)
	// Heroes and Skins are the story ruleset's team (m_teams[0].m_availableHeroes: m_heroes, and m_forcedSkins, each theme the
	// skin of its own m_associatedHero: the two lists are not in the same order).
	Heroes []uint64
	Skins  map[uint64]uint64
	// ModeValues are the values the mode record itself sets (its m_masterVars, the bool ones).
	ModeValues []int
	// PlayStage is the mode graph's stage (its switch on #59) in which the mission plays: the stage before it is the hero
	// select, the one after it the end.
	PlayStage int
	// LineUp: the mode record's controller script holds the story's line-up (Retribution's 0xF44, heroselect.Mission): a pick
	// waits for the play stage. Without it the controller is the PvP one (Uprising's 0xD2A plays 0xC90): a pick makes the body.
	LineUp bool
	// Encounter: the mission plays the encounter file's directors (Retribution's Rialto, encounter.go).
	Encounter bool
	// StartMessage: the server sends the objective graph guidname.MessageMissionStart (0x85A) once the mode plays (Retribution's
	// 0x105C, docs/RETRIBUTION.md). No graph sends it; the objective flows take it as their next objective (0x105C and Storm
	// Rising's 0x1954, n0 -> n1.m_nextObjective). Storm Rising's 0x1954 begins its first card on its own once 0x197B found the
	// players (n4 -> n2 on #8892 -> n1): the message would skip that card, so it is not sent there (DATA).
	StartMessage bool
	// RespawnVars are the instance variables of a body's graphs that outlive a resurrection in place: the pawn of the game kept
	// its state, the server's new body is given it again (match/bodyspawn.go).
	RespawnVars []InstanceVar
}

// InstanceVar names an instance variable of a graph.
type InstanceVar struct{ Graph, ID int }

// respawnVars are the variables every mission's bodies keep through a resurrection in place (0x125E's #688).
var respawnVars = []InstanceVar{{Graph: 0x125E, ID: 688}}

var hosts = map[uint64]*Host{}

// register adds a mission's Host (from its file's init).
func register(h *Host) { hosts[h.Mode] = h }

// retributionHost is Retribution's Host, from retribution.go's tables: 0x100B plays in its stage 3 (its switch at pos 9 on #59,
// five cases, 4 its end).
var retributionHost = Host{
	Mode: guidname.ModeRetribution, Cards: cards, Default: Mission{Difficulty: Normal, Rules: story, Ruleset: guidname.RulesetStory},
	Heroes: StoryHeroes, Skins: storySkins, ModeValues: ModeValues, PlayStage: 3, LineUp: true, Encounter: true,
	StartMessage: true, RespawnVars: respawnVars,
}

// HostOf is the mission played in the mode; false for a mode that is no hosted mission.
func HostOf(mode uint64) (Host, bool) {
	if mode == guidname.ModeRetribution {
		return retributionHost, true
	}
	if h, ok := hosts[mode]; ok {
		return *h, true
	}
	return Host{}, false
}

// Of is the mission the card asks of the host's mode: the card's, else the host's default.
func (h Host) Of(card uint64) Mission {
	if m, ok := h.Cards[card]; ok {
		return m
	}
	return h.Default
}

// Skin is the skin theme the story ruleset puts on a hero whatever the player owns; false for none (an All Heroes card).
func (h Host) Skin(m Mission, hero uint64) (uint64, bool) {
	if m.AllHeroes {
		return 0, false
	}
	theme, ok := h.Skins[hero]
	return theme, ok
}

// DifficultyOf is the difficulty (Normal to Legendary) of a difficulty identifier (0x195E, 0x195F, 0x26DF, 0x1960: the mode
// graphs' switch on #6751, Retribution's 0x100B n77, Uprising's 0xD28 n96); false for another identifier.
func DifficultyOf(identifier uint64) (int, bool) {
	for i, id := range identifiers {
		if id == identifier {
			return Normal + i, true
		}
	}
	return 0, false
}
