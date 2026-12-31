// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// A hero stat value for a bot (STUConfigVarGetGameValue, PC build: the evaluator the sum, whose
// STUGameValue_HeroStats branch asks first and takes m_pvpValue only when that gives nothing). answers when the
// record has m_pvpBotValues (+0x38) and the entity is a bot's (: its controller, or its pet master's, holds components 92
// and 75 and the hero of 75 has its byte +0x1BC, m_isPlaytestReady, set), at the difficulty the world holds (its vt+0xE0 object's
// +0x250): the identifier 0x0D8000000000195E takes the easy value, 0x0D80000000001960 and 0x0D800000000026DF the hard one,
// any other the medium one. By the class of m_pvpBotValues: STUGameValue_PvPBot_Raw gives its own m_easy / m_medium / m_hard;
// STUGameValue_PvPBot_Scalar m_pvpValue times its own m_easyScalar / m_mediumScalar / m_hardScalar (+8 / +0xC / +0x10); STUGameValue_PvPBot_ExternalScalar m_pvpValue
// times m_easyScalar / m_mediumScalar / m_hardScalar of the STUGameValue_PvPBotScalars record m_pvpBotScalars names.

const (
	botRaw            = "STUGameValue_PvPBot_Raw"
	botScalar         = "STUGameValue_PvPBot_Scalar"
	botExternalScalar = "STUGameValue_PvPBot_ExternalScalar"

	difficultyEasy   = 0x0D8000000000195E
	difficultyHard   = 0x0D80000000001960
	difficultyHarder = 0x0D800000000026DF
)

// GameValue is ValueTotal for the entity the config var names: a hero stat record with m_pvpBotValues gives its bot value when bot
// says the entity passes (at the difficulty given), else its m_pvpValue; every other record as ValueTotal.
func (s *Store) GameValue(cfg any, bot bool, difficulty uint64) (float64, bool) {
	if data.Str(data.Obj(cfg)["$"]) != ValueRecordVar {
		return 0, false
	}
	guid := NamedRecord(cfg)
	r, ok := s.record(guid)
	if !ok || r.Class != scaledValue || r.Fields[stuname.M_pvpBotValues] == nil || len(s.children[guid]) > 0 {
		return s.ValueRecordTotal(guid)
	}
	if bot {
		if v, ok := s.botValue(r, difficulty); ok {
			return v, true
		}
	}
	if _, has := r.Fields[stuname.M_pvpValue]; !has {
		return 0, false
	}
	return r.float(stuname.M_pvpValue), true
}

// botValue is 's value of a hero stat record at a difficulty; false for a class it does not know or a scalar record the
// data lacks.
func (s *Store) botValue(r Record, difficulty uint64) (float64, bool) {
	values := data.Obj(r.Fields[stuname.M_pvpBotValues])
	pick := func(easy, medium, hard float64) float64 {
		switch uint64(difficulty) {
		case difficultyEasy:
			return easy
		case difficultyHard, difficultyHarder:
			return hard
		}
		return medium
	}
	f := func(o data.Object, field string) float64 { return float64(float32(data.Float(o[field]))) }
	value := float32(r.float(stuname.M_pvpValue))
	switch data.Str(values["$"]) {
	case botRaw:
		return pick(f(values, "m_easy"), f(values, "m_medium"), f(values, "m_hard")), true
	case botScalar:
		return float64(value * float32(pick(f(values, "m_easyScalar"), f(values, "m_mediumScalar"), f(values, "m_hardScalar")))), true
	case botExternalScalar:
		scalars, ok := s.record(data.GUID(values["m_pvpBotScalars"]))
		if !ok {
			return 0, false
		}
		return float64(value * float32(pick(scalars.float("m_easyScalar"), scalars.float("m_mediumScalar"), scalars.float("m_hardScalar")))), true
	}
	return 0, false
}

// HeroPlaytestReady reports whether a hero record (STUHero) has its byte +0x1BC, m_isPlaytestReady, set, which tests
// ; false for a hero record the data the server holds lacks.
func (s *Store) HeroPlaytestReady(hero uint64) bool {
	r, ok := s.record(hero)
	return ok && r.Class == "STUHero" && data.Float(r.Fields["m_isPlaytestReady"]) != 0
}
