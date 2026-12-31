// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/settle"
)

// The config vars whose value is a record of the game's data rather than a number in the graph, and the records.
const (
	// VibrationVar names a vibration record (VibrationRecord) in m_vibration.
	VibrationVar = "STUConfigVarGamePadVibration"
	// PriorityVar names a stack priority record (PriorityRecord) in m_priority.
	PriorityVar = stuname.STUConfigVarStackPriority
	// ValueRecordVar holds, in m_gameValue, an STUConfigVarGameValue config var that names a value record in its own m_gameValue.
	ValueRecordVar = stuname.STUConfigVarGetGameValue

	// VibrationRecord and PriorityRecord are the classes of the records a VibrationVar and a PriorityVar name.
	VibrationRecord = "STUGamePadVibration"
	PriorityRecord  = stuname.STUStatescriptStackPriority

	valueRecordRef = stuname.STUConfigVarGameValue
	plainValue     = stuname.STUGameValue_Basic     // a value record with an m_value
	scaledValue    = stuname.STUGameValue_HeroStats // a value record with an m_pvpValue and, optionally, a scale in m_pvpBotValues
)

// Record is a record of the game's data that a config var names: the root object of the record as the file's "records"
// section holds it, every field in the generic form, keyed by the record's GUID.
type Record struct {
	GUID   uint64
	Class  string
	Fields data.Object
}

// Priority is a stack priority record (STUStatescriptStackPriority): its level (m_priority) and its flag (m_newestStateTakesPrecedence).
type Priority struct {
	Level float64
	Flag  int
}

// Above reports whether the flag puts a new entry above the entries of the same level.
func (p Priority) Above() bool { return p.Flag != 0 }

// float is a float field as the client holds it: a float32, widened.
func (r Record) float(field string) float64 { return float64(float32(data.Float(r.Fields[field]))) }

// Seconds is the duration of a vibration record (m_duration); false for any other record.
func (r Record) Seconds() (float64, bool) {
	if r.Class != VibrationRecord {
		return 0, false
	}
	return r.float("m_duration"), true
}

// Priority is the level and flag of a stack priority record; false for any other record.
func (r Record) Priority() (Priority, bool) {
	if r.Class != PriorityRecord {
		return Priority{}, false
	}
	return Priority{Level: r.float("m_priority"), Flag: data.Int(r.Fields[stuname.M_newestStateTakesPrecedence])}, true
}

// Record is the record with a GUID; false when the data has none.
func (s *Store) Record(guid uint64) (Record, bool) {
	r, ok := s.record(guid)
	return r, ok
}

// EnumerationRecord is the class of an enumeration record (114): its options, m_options, each an identifier in m_id.
const EnumerationRecord = "STUEnumeration"

// FirstOption is the GUID of an enumeration record's first option (m_options[0].m_id), 0 when it has none; false for a
// record of another class. The client's reads the first option of the list (+0x8) and its identifier's word.
func (r Record) FirstOption() (uint64, bool) {
	if r.Class != EnumerationRecord {
		return 0, false
	}
	options := data.Lst(r.Fields["m_options"])
	if len(options) == 0 {
		return 0, true
	}
	return data.GUID(data.Obj(options[0])["m_id"]), true
}

// LoadoutClass is the class of an ability's loadout record (09E) and LoadoutTextureField its texture (STUConfigVarGetLoadoutIcon's answer;
// reads it at +0x48/+0x50 after an is-a STULoadout check).
const (
	LoadoutClass        = "STULoadout"
	LoadoutTextureField = "m_texture" // m_texture
)

// LoadoutButton reads a loadout's logical button from a graph pack, or returns -1 when absent.
func (s *Store) LoadoutButton(loadout uint64) int {
	const field = "m_logicalButton"
	ld, ok := s.Record(loadout)
	if !ok || ld.Class != LoadoutClass {
		return -1
	}
	button, ok := s.Record(data.GUID(ld.Fields[field]))
	if !ok || button.Class != stuname.STUInputLogicalButton || button.Fields[field] == nil {
		return -1
	}
	return data.Int(button.Fields[field])
}

// LoadoutTexture is the texture GUID of a loadout record; false for a record of another class.
func (r Record) LoadoutTexture() (uint64, bool) {
	if r.Class != LoadoutClass {
		return 0, false
	}
	return data.GUID(r.Fields[LoadoutTextureField]), true
}

// Loadout is what STUConfigVarGetLoadoutInfo reads of a loadout record: m_category, the GUID of m_name and the GUIDs of
// the target tags m_tagFilters; false for a record of another class.
func (r Record) Loadout() (category int64, name uint64, tags []uint64, ok bool) {
	if r.Class != LoadoutClass {
		return 0, 0, nil, false
	}
	for _, t := range data.Lst(r.Fields["m_tagFilters"]) {
		tags = append(tags, data.GUID(t))
	}
	return int64(data.Int(r.Fields["m_category"])), data.GUID(r.Fields["m_name"]), tags, true
}

// Records are all the records by GUID: every vibration, stack priority and value record of the game.
//
// It decodes every record, which stay live: a match asks for them one at a time (record, RecordsOfClass).
func (s *Store) Records() map[uint64]Record {
	if s.allRecords == nil {
		return nil
	}
	return s.allRecords()
}

// RecordsOfClass are the records of a class, in no order, each decoded as it is asked for.
func (s *Store) RecordsOfClass(class string) []Record {
	var out []Record
	for guid, c := range s.recordClass {
		if c == class {
			if r, ok := s.record(guid); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// record is the record of a GUID, decoded the first time it is asked for; false when the data has none.
func (s *Store) record(guid uint64) (Record, bool) {
	if r, ok := s.decodedRecords.Load(guid); ok {
		return r.(Record), true
	}
	packed, ok := s.byGUID[guid]
	if !ok {
		return Record{}, false
	}
	text, err := unpackRecord(packed)
	if err != nil {
		return Record{}, false
	}
	var fields data.Object
	if err := data.Decode(text, &fields); err != nil { // Parse read it
		return Record{}, false
	}
	got, _ := s.decodedRecords.LoadOrStore(guid, settle.Data(Record{GUID: guid, Class: data.Str(fields["$"]), Fields: fields}))
	return got.(Record), true
}

// Children are the records whose m_parent names the record, ascending.
func (s *Store) Children(guid uint64) []uint64 { return slices.Clone(s.children[guid]) }

// NamedRecord is the GUID of the record a config var of VibrationVar, PriorityVar or ValueRecordVar names; 0 for any other
// config var and for one that names none.
func NamedRecord(cfg any) uint64 {
	o := data.Obj(cfg)
	switch data.Str(o["$"]) {
	case VibrationVar:
		return data.GUID(o["m_vibration"])
	case PriorityVar:
		return data.GUID(o["m_priority"])
	case ValueRecordVar:
		if ref := data.Obj(o[stuname.M_gameValue]); data.Str(ref["$"]) == valueRecordRef {
			return data.GUID(ref[stuname.M_gameValue])
		}
	}
	return 0
}

// Vibration is the duration in seconds of the record a VibrationVar names; false for any other config var, one that names
// no record and one whose record the data lacks.
func (s *Store) Vibration(cfg any) (float64, bool) {
	if data.Str(data.Obj(cfg)["$"]) != VibrationVar {
		return 0, false
	}
	r, ok := s.record(NamedRecord(cfg))
	if !ok {
		return 0, false
	}
	return r.Seconds()
}

// StackPriority is the level and flag of the record a PriorityVar names; false for any other config var, one that names
// no record and one whose record the data lacks.
func (s *Store) StackPriority(cfg any) (Priority, bool) {
	if data.Str(data.Obj(cfg)["$"]) != PriorityVar {
		return Priority{}, false
	}
	r, ok := s.record(NamedRecord(cfg))
	if !ok {
		return Priority{}, false
	}
	return r.Priority()
}

// ValueTotal is the total of the value record a ValueRecordVar names where no holder changes it: ValueRecordTotal of the
// record; false for any other config var, one that names no record and one whose record the data lacks.
func (s *Store) ValueTotal(cfg any) (float64, bool) {
	if data.Str(data.Obj(cfg)["$"]) != ValueRecordVar {
		return 0, false
	}
	return s.ValueRecordTotal(NamedRecord(cfg))
}

// ValueRecordTotal is the own float of a value record: a plain record's m_value, or a scaled record's m_pvpValue where it
// has no scale (m_pvpBotValues). That float is the record's total only while no record names it as its m_parent (Children);
// a record that has children, a scaled record with a scale, a record of another class and a record the data lacks give
// false.
func (s *Store) ValueRecordTotal(guid uint64) (float64, bool) {
	r, ok := s.record(guid)
	if !ok {
		return 0, false
	}
	var field string
	switch r.Class {
	case plainValue:
		field = "m_value"
	case scaledValue:
		if r.Fields[stuname.M_pvpBotValues] != nil {
			return 0, false
		}
		field = stuname.M_pvpValue
	default:
		return 0, false
	}
	if _, has := r.Fields[field]; !has || len(s.children[guid]) > 0 {
		return 0, false
	}
	return r.float(field), true
}

// guidname.DataCommWheel is the generic settings record 0x0CA00000000001A5 (STUGenericSettings_CommWheel): m_actions, entries STUGenericSettings_CommWheelIcon
// {m_logicalButtonGUID a logical button (+0x8), m_actionImage its texture (+0x18)} in the 32-byte rows scans.
const (
	buttonTexturesClass = "STUGenericSettings_CommWheel"
)

// guidname.DataPVEScoring is the generic settings record 0x0CA000000000013B (STUGenericSettings_PVEScoring): m_gameModeScores, rows STUGameModeScores
// {m_gamemode (+0x8, its GUID +0x10), m_scores the scores (+0x18, floats), m_difficultyStars (+0x28) entries STUGameRulesetDifficultyStars
// {m_difficulty a difficulty (+0x8, GUID +0x10), m_maxStarsAvailable how many scores it keeps (+0x18)}}, 56-byte rows scans.
const (
	starScoresClass = "STUGenericSettings_PVEScoring"
)

// guidname.DataNameplates is the generic settings record 0x0CA0000000000004 (STUGenericSettings_Nameplates): m_nameplateRange the
// range in metres a plate shows within, m_healthTimeout how many seconds a health bar stays after a hit, beside the outline fade
// and the bar's size, which the server does not need.
const (
	nameplatesClass = "STUGenericSettings_Nameplates"
)

// Nameplates is the nameplates' range (m_nameplateRange, metres) and health bar timeout (m_healthTimeout, seconds); false when the
// record is not that table.
func (r Record) Nameplates() (reach, timeout float64, ok bool) {
	if r.Class != nameplatesClass {
		return 0, 0, false
	}
	return r.float("m_nameplateRange"), r.float("m_healthTimeout"), true
}

// StarScores is the star score list of a mode at a difficulty, as builds it: the first row whose m_gamemode is
// the mode; the count of the first m_difficultyStars entry naming the difficulty (none:
// 0x7fffffff, every score); each score below the count as it is, each one from it on -1. False when the record is
// not that table.
func (r Record) StarScores(mode, difficulty uint64) ([]float64, bool) {
	if r.Class != starScoresClass {
		return nil, false
	}
	for _, row := range data.Lst(r.Fields["m_gameModeScores"]) {
		o := data.Obj(row)
		if o == nil || data.GUID(o["m_gameMode"]) != mode {
			continue
		}
		keep := int64(0x7fffffff)
		for _, e := range data.Lst(o["m_difficultyStars"]) {
			if eo := data.Obj(e); eo != nil && data.GUID(eo["m_difficulty"]) == difficulty {
				keep = int64(int32(data.Float(eo["m_maxStarsAvailable"])))
				break
			}
		}
		scores := data.Lst(o["m_scores"])
		out := make([]float64, len(scores))
		for i, v := range scores {
			out[i] = -1
			if int64(i) < keep {
				out[i] = float64(float32(data.Float(v)))
			}
		}
		return out, true
	}
	return []float64{}, true
}

// ButtonTexture is the texture of a logical button in the button texture table (the first row naming it, as stops
// at the first match; 0 when no row names it); false when the record is not that table.
func (r Record) ButtonTexture(button uint64) (uint64, bool) {
	if r.Class != buttonTexturesClass {
		return 0, false
	}
	for _, row := range data.Lst(r.Fields["m_actions"]) {
		o := data.Obj(row)
		if o != nil && data.GUID(o["m_logicalButtonGUID"]) == button {
			return data.GUID(o["m_actionImage"]), true
		}
	}
	return 0, true
}
