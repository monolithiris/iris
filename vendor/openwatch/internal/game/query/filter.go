// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/stu/stuname"
)

// The STUConfigVarFilter fields, read from how the data uses them (unverified: the client's filter code sits behind its
// world interface). Its other fields (m_rejectBitmask among them) are not read.
const (
	// kindsField is a bitmask tested on the entity's filter word (Passes). For an entity without a word the older reading holds (legacy):
	// 1 is heroes only, anything else anybody.
	kindsField = stuname.M_acceptBitmask
	// relationField is the relation to the asking entity: allies, enemies or itself.
	relationField = stuname.M_requiresRelativeBitmask
	// otherField: bit 0 enemies when no relation is given, bit 2 never itself.
	otherField = stuname.M_rejectRelativeBitmask
)

// Relation is how an entity stands to the one that asks, as the filters write it.
type Relation int

// The relations.
const (
	Allies  Relation = 1
	Enemies Relation = 2
	Itself  Relation = 4
)

// DeadBit is the filter word's bit 4, which the client sets on a dead body's word itself (CODE 0xB8B020 -> 0xB8BEB0). A
// filter that wants dead bodies asks it in its all-of mask (m_requiresBitmask): Mercy's Resurrect target search 0xCA n90 (all-of
// 16, none-of 0x20000, allies, condition health == 0).
const DeadBit = 0x10

// asksDead reports whether the filter explicitly handles a dead body (driver.AsksDead).
func asksDead(filter data.Object) bool { return driver.AsksDead(filter) }

// heroesOnly is the kinds value of a filter that takes heroes only.
const heroesOnly = 1

// RelationOf is how other stands to the asking entity (false: there is none, and every entity is an enemy). An entity
// without a team takes its owner's (the client's relation function client routine falls back on the pet master's team);
// in a free-for-all only itself and what it owns are allies.
func RelationOf(w World, asker Facts, hasAsker bool, other Facts) Relation {
	if !hasAsker {
		return Enemies
	}
	if asker.Entity == other.Entity {
		return Itself
	}
	if w.OwnerEntity(other.Entity) == asker.Entity || w.OwnerEntity(asker.Entity) == other.Entity {
		return Allies
	}
	if w.FreeForAll() {
		if w.OwnerEntity(asker.Entity) == w.OwnerEntity(other.Entity) {
			return Allies
		}
		return Enemies
	}
	if asker.Team == NoTeam || other.Team == NoTeam {
		return Enemies
	}
	if asker.Team == other.Team {
		return Allies
	}
	return Enemies
}

// Passes reports whether an entity passes an entity filter (STUConfigVarFilter) for the entity that asks. No filter
// passes every entity. driver.FilterTest does what the client does (0xd0da20): first the masks on the candidate's word, the relation
// masks on the asker's as well, then the condition, then the tag lists. Where the words do not settle the
// masks the reading of the fields from before the words decides them, which is not the client's (unverified: see above): a
// candidate without a word (Word 0 and WordKnown false: none of the match's, whose bodies, bots, made entities, map objects and
// points all carry the word the client holds; the key runs' and tables' worlds), a mask that is not a number, and the
// spectator bit on the candidate where the words do not settle its relation (0xBCAAE0 then asks 0xc1c690 in place of
// Entity_IsHostile). Where the words settle the masks but not the relation (an asker of no team or none the world knows: a
// made entity's search, a shot's, a turret's; the free-for-all team) the relation is RelationOf's and the kinds are tested on
// the candidate's word as 0xBCAAE0 tests them: before, these fell to the legacy reading, which tests no kinds but heroes alone
// (p110_word). A search whose asker has no word but whose masks ask only kinds is settled by the candidate's: before, the
// RIP-Tire's blast (0x233 pos 60, kinds 128, which no body's word has) fell back on that reading, which takes any entity for
// kinds 128, and killed its own owner (live 2026-10-16, "Menkai killed Menkai"). The tag lists test a candidate whose tags
// are known in full (Facts.Tags: a pad's, a body's: fx16); any other passes them.
func Passes(w World, filter data.Object, candidate Facts, a Asker) bool {
	if filter == nil {
		return true
	}
	if candidate.Marker { // a marker is found by its tags alone (from main)
		if _, named := driver.FilterTags(filter, a.EvaluateRef); !named {
			return false
		}
		// and passes the masks as any candidate does (0xd0da20 tests every entity the tag query hands it): on the word 0 of a
		// placeable that runs nothing, so a filter of kinds refuses it; its filter gate is not known, so not asked (p110_word3)
		marker := candidate
		marker.WordKnown = true
		if pass, settled := Masks(w, filter, marker, a.Entity()); settled && !pass {
			return false
		}
		test := driver.FilterTest{Asker: a.Entity(), Condition: a.EvaluateFor, Eval: a.EvaluateRef,
			Tags: func(entity uint32) ([]uint64, bool) { return candidate.Tags, entity == candidate.Entity }}
		pass, _ := test.Rest(filter, candidate.Entity)
		return pass
	}
	asker, hasAsker := w.Facts(a.Entity())
	test := driver.FilterTest{Asker: a.Entity(), Condition: a.EvaluateFor, Eval: a.EvaluateRef}
	if candidate.Tags != nil {
		test.Tags = func(entity uint32) ([]uint64, bool) { return candidate.Tags, entity == candidate.Entity }
	}
	pass, settled := masks(w, filter, nil, candidate, a.Entity(), asker, hasAsker)
	if !settled {
		pass = legacy(w, filter, candidate, asker, hasAsker)
	}
	if !pass {
		return false
	}
	rest, _ := test.Rest(filter, candidate.Entity)
	return rest
}

// Masks is the mask test of Passes alone (driver.FilterTest.Masks on the candidate's word, the asker's, Entity_IsHostile of the
// two parties and the filter gate) for the entity asker: the one test the lists a graph keeps ask too (runtime.MaskTester: a map
// object's TrackTargets and tag specs). settled is false where Passes would take the legacy reading.
func Masks(w World, filter data.Object, candidate Facts, asker uint32) (pass, settled bool) {
	facts, known := w.Facts(asker)
	return masks(w, filter, nil, candidate, asker, facts, known)
}

// MasksAs is Masks for an asker whose facts the caller has just read (and found). read, when not nil, is the filter's masks as
// runtime.FilterMasks read them (read true), so that a list does not read the filter again for each of its candidates.
func MasksAs(w World, filter data.Object, read *[6]uint64, candidate Facts, asker uint32, facts Facts) (pass, settled bool) {
	return masks(w, filter, read, candidate, asker, facts, true)
}

// masks is Masks with the asker's facts read (and the filter's masks, read not nil).
func masks(w World, filter data.Object, read *[6]uint64, candidate Facts, entity uint32, asker Facts, hasAsker bool) (pass, settled bool) {
	if candidate.Word == 0 && !candidate.WordKnown {
		return false, false
	}
	test := driver.FilterTest{Asker: entity}
	if hasAsker {
		test.Asker = asker.Entity
	}
	test.Word = func(e uint32) (uint64, bool) {
		if e == candidate.Entity {
			return candidate.Word, true
		}
		return asker.Word, hasAsker && (asker.Word != 0 || asker.WordKnown) && e == asker.Entity
	}
	// the pairs the words do not settle (an asker of no team or unknown, the free-for-all team): Entity_IsHostile
	// (driver.IsHostile, the one the driver's filter tests ask) on the two parties, so the kinds are tested on the word
	// all the same
	test.Hostile = func(uint32, uint32) (bool, bool) {
		return driver.IsHostile(party(w, asker, hasAsker, entity), party(w, candidate, true, candidate.Entity)), true
	}
	test.Ungated = func(e uint32) bool { return e == candidate.Entity && candidate.Ungated }
	if read != nil {
		return test.ReadMasks(*read, candidate.Entity)
	}
	return test.Masks(filter, candidate.Entity)
}

// party is an entity as Entity_IsHostile reads it (driver.Party): its owners' root (World.OwnerEntity), its neutral bit, and its
// team, its word's alone. The client's team client routine reads component 26 (bits 23 to 27, -1 for none) and asks the owner
// (its call of itself at 0xc1bb78) only for an entity WITHOUT component 26, and every entity the server creates has one: the
// create reader adds component 22 (25, 26, 97) to each (clientcomp.Created, 0x78d060..0x78d096). So a word of no team bit is of
// no team, where the owner's team (Facts.Team, the free-for-all one in a free-for-all) was taken before (p110_word3). An asker
// the world does not know is of no team and its own root.
func party(w World, f Facts, known bool, entity uint32) driver.Party {
	if !known {
		return driver.Party{Entity: entity, Root: entity, Team: -1}
	}
	p := driver.WordParty(entity, f.Word)
	p.Root = w.OwnerEntity(entity)
	return p
}

// legacy judges a filter by the kinds and the relation alone, as the shipped data seems to mean them: for where the words leave the masks
// open.
func legacy(w World, filter data.Object, candidate Facts, asker Facts, hasAsker bool) bool {
	kinds := whole(filter[kindsField])
	if kinds != 0 && !candidate.Hero && kinds == heroesOnly {
		return false
	}
	wanted := Relation(whole(filter[relationField]))
	other := whole(filter[otherField])
	found := RelationOf(w, asker, hasAsker, candidate)
	if found == Itself && other&int64(Itself) != 0 {
		return false
	}
	if wanted != 0 {
		return allowed(wanted, found)
	}
	return other&1 == 0 || found == Enemies
}

// allowed reports whether a filter that wants one relation takes an entity of another: allies take the asking entity
// itself too; a relation value of no known kind takes nothing.
func allowed(wanted, found Relation) bool {
	switch wanted {
	case Allies:
		return found == Allies || found == Itself
	case Enemies, Itself:
		return found == wanted
	}
	return false
}

// whole is a number field cut toward zero, a bool as 0 or 1, and 0 for anything else.
func whole(v any) int64 {
	switch x := v.(type) {
	case bool:
		if x {
			return 1
		}
		return 0
	case nil, data.Object, data.List, string:
		return 0
	}
	return int64(data.Float(v))
}
