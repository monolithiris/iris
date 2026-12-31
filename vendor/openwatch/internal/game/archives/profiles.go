// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"openwatch/internal/game/guidname"
)

// The units' AI difficulty profiles: each
// unit's parent definition (0x1D41, 0x1E7E, 0x1EBC, 0x1EBE, 0x227A) has STUAIBehaviorComponent m_difficultyProfiles, four
// STUAIDifficultyProfile {m_difficultyID the difficulty (identifiers), m_tuning a profile 0x0B5...}; a profile is
// STUAITuning, whose map m_valMap holds STUAITuningValue {m_identifier, m_val the value} over its parent m_parentTuning
// (0x0B5...1, 31 values shared by every unit). Below are the values of the identifiers the units' graphs read through
// STUConfigVarGetAITuningValue (the AI's difficulty value, with a default), at Normal, Hard, Expert, Legendary, the parent's filled in. They
// are damages: 0x1961 is the amount of the Trooper's rifle hit (0x102E #476, default 20), 1.6 at Normal and 10 at Legendary.
// The 23 values every profile shares (0x196E..0x1985: 6, 2, 10, 6, 1, 25, 90 in threes; 0x1CD0..0x1D37) no graph reads: the
// native AI's own (INFERRED: its aim and perception; their meaning is not read).
var profiles = map[uint64][4]map[uint64]float64{
	guidname.HeroTrooper: {
		{0x1961: 1.6, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 8}, // 0x0B5...6C
		{0x1961: 4, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 20},  // 0x0B5...68
		{0x1961: 6, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 30},  // 0x0B5...6D
		{0x1961: 10, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 40}, // 0x0B5...6E
	},
	guidname.HeroSniper: {
		{0x1961: 40, 0x1962: 2, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},    // 0x0B5...76
		{0x1961: 100, 0x1962: 5, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},   // 0x0B5...78
		{0x1961: 150, 0x1962: 7.5, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15}, // 0x0B5...79
		{0x1961: 200, 0x1962: 10, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},  // 0x0B5...77
	},
	guidname.HeroHeavyAssault: {
		{0x1961: 1.65, 0x1962: 99.000008, 0x1A86: 0.1, 0x1A87: 1.5, 0x1C96: 16.5, 0x1D62: 13.200001, 0x356A: 57.750004}, // 0x0B5...73
		{0x1961: 5, 0x1962: 300, 0x1A86: 0.1, 0x1A87: 1.5, 0x1C96: 50, 0x1D62: 40, 0x356A: 175},                         // 0x0B5...6B
		{0x1961: 7.5, 0x1962: 450, 0x1A86: 0.1, 0x1A87: 1.5, 0x1C96: 75, 0x1D62: 60, 0x356A: 262.5},                     // 0x0B5...75
		{0x1961: 10, 0x1962: 600, 0x1A86: 0.1, 0x1A87: 1.5, 0x1C96: 100, 0x1D62: 80, 0x356A: 350},                       // 0x0B5...74
	},
	guidname.HeroAssassin: {
		{0x1961: 24.750002, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15, 0x2046: 24.750002}, // 0x0B5...7A
		{0x1961: 75, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15, 0x2046: 75},               // 0x0B5...7C
		{0x1961: 112.5, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15, 0x2046: 112.5},         // 0x0B5...7D
		{0x1961: 150, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15, 0x2046: 150},             // 0x0B5...7B
	},
	guidname.HeroEnforcer: {
		{0x1961: 1.32, 0x1962: 4, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15}, // 0x0B5...6F
		{0x1961: 4, 0x1962: 4, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},    // 0x0B5...6A
		{0x1961: 6, 0x1962: 4, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},    // 0x0B5...71
		{0x1961: 10, 0x1962: 4, 0x1A86: 0.1, 0x1A87: 1.5, 0x1D62: 15},   // 0x0B5...72
	},
}

// Profile is the unit's AI difficulty values at the mission's difficulty by identifier (01C GUID); nil for a unit with none.
func (m Mission) Profile(unit uint64) map[uint64]float64 {
	levels, ok := profiles[unit]
	if !ok {
		return nil
	}
	out := map[uint64]float64{}
	for k, v := range levels[min(max(m.Difficulty, Normal), Legendary)-1] {
		out[guidname.TypeIdentifier|k] = v
	}
	return out
}
