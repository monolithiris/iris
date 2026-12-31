// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The entity filters' masks (STUConfigVarFilter), as the client tests an entity against them: shared by the statescript worlds that
// answer an entity filter (package driver) and the lists a graph keeps (package nodes: a mode graph's TrackTargets and tag specs).
// After LeSqueed's vm-casc-parser commit 3e2fe804 (runtime/filtermasks.go), which moved the test here from package driver for its
// two users; the reading of the relations is this tree's (Entity_IsHostile 0xc1cf60: an entity of no team is an enemy of an asker
// of a team), which vm's leaves unsettled.

// AnyKind is the value of a filter's m_acceptBitmask that takes an entity of any kind.
const AnyKind = 0x3FFFFFFF

// filterMasks are an entity filter's six masks in the client's order (its record's +0x20 to +0x48, read from the type's
// field table): kinds one of which the entity must have, kinds all of which it must have, kinds none of which it may
// have, then relations that admit it, relations it must have and relations that exclude it (1 an ally, 2 an enemy, 4
// itself).
func filterMask(key string) int {
	switch key {
	case stuname.M_acceptBitmask:
		return 0
	case stuname.M_requiresBitmask:
		return 1
	case stuname.M_rejectBitmask:
		return 2
	case stuname.M_acceptRelativeBitmask:
		return 3
	case stuname.M_requiresRelativeBitmask:
		return 4
	case stuname.M_rejectRelativeBitmask:
		return 5
	}
	return -1
}

// The relations of the masks.
const (
	relationAlly  = 1
	relationEnemy = 2
	relationSelf  = 4
)

// SpectatorBit is the filter word's bit 28: the client settles the relation of an entity that has it otherwise.
const SpectatorBit = 0x10000000

// tagLists are an entity filter's three lists of target tags: any of which, all of which and none of which the entity
// must carry (the client's tag test client routine, after the masks).
func tagList(key string) int {
	switch key {
	case stuname.M_acceptTargetTags:
		return 0
	case stuname.M_requireTargetTags:
		return 1
	case stuname.M_rejectTargetTags:
		return 2
	}
	return -1
}

// EntityFilterer is a world that tests an entity against an entity filter (STUConfigVarFilter) as the client's filter test
// does (the component's vtable +336, 0xD0DA20): its masks, its condition with the entity as parameter 8 evaluated in the
// instance, and its tag lists; known is false where the world cannot answer. After LeSqueed's vm-casc-parser commit ae71a630
// (a combat modifier's filter on the other party of a strike).
type EntityFilterer interface {
	PassesFilter(filter data.Object, entity uint32, instance *Instance) (pass, known bool)
}

// MaskTester is a world that answers the client's mask test of a candidate against a filter for an asking entity of its own (the
// filter gate 0xd0dbee, then 0xBCAAE0 with Entity_IsHostile for the relation) with the one shared test, driver.FilterTest.Masks,
// on the words, the parties and the gate it knows; settled is false where it knows too little. The lists a graph keeps (package
// nodes: a map object's TrackTargets, a tag spec's filter of flags) ask it before the words-only reading (PassesMasks), which
// leaves a relation open and asks no gate (p110_word3).
type MaskTester interface {
	PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool)
}

// MaskReader is a MaskTester that takes the filter's masks as FilterMasks read them (read true), so that a list does not read
// the filter again for each of its candidates.
type MaskReader interface {
	PassesReadMasksOf(filter data.Object, masks [6]uint64, asker, candidate uint32) (pass, settled bool)
}

// MasksOf is a world's mask test of a candidate for an asking entity (the graph's): MaskTester's where the world is one and settles it, else
// PassesMasks of the candidate's word with no asker (word false: none known, not settled). masks are FilterMasks(filter), read.
func MasksOf(w World, filter data.Object, masks [6]uint64, asker, candidate uint32, word func() (uint64, bool)) (pass, settled bool) {
	if t, ok := w.(MaskReader); ok {
		if pass, settled := t.PassesReadMasksOf(filter, masks, asker, candidate); settled {
			return pass, true
		}
	} else if t, ok := w.(MaskTester); ok {
		if pass, settled := t.PassesMasksOf(filter, asker, candidate); settled {
			return pass, true
		}
	}
	v, known := word()
	if !known {
		return false, false
	}
	return PassesMasks(masks, v, 0, false)
}

// FilterParts reads a filter: its masks (masksRead false when one is not a plain number), the tag lists it sets, and
// whether it asks nothing else (restRead false for any field but the condition, which FilterTest evaluates): the server
// answers the masks, the condition and the tags.
func FilterParts(filter data.Object) (masks [6]uint64, tags [3]any, masksRead, restRead bool) {
	if p, ok := expr.CompiledShared(filter).(*filterParts); ok {
		return p.masks, p.tags, p.masksRead, p.restRead
	}
	return takeApart(filter)
}

// filterParts are FilterParts' answers of a filter of the graph data, taken once (expr.OnCompiled): a filter test takes the
// filter apart at every test, and the walk of its fields cost more than the test.
type filterParts struct {
	masks               [6]uint64
	tags                [3]any
	masksRead, restRead bool
}

func init() {
	expr.OnCompiled = func(o expr.Config) any {
		for key := range o {
			if filterMask(key) >= 0 || tagList(key) >= 0 {
				p := &filterParts{}
				p.masks, p.tags, p.masksRead, p.restRead = takeApart(o)
				return p
			}
		}
		return nil // no filter
	}
}

// takeApart is FilterParts' walk of a filter's fields.
func takeApart(filter data.Object) (masks [6]uint64, tags [3]any, masksRead, restRead bool) {
	if filter == nil {
		return masks, tags, false, false
	}
	masksRead, restRead = true, true
	for key, value := range filter {
		if key == "$" || key == stuname.M_jitPtr || key == "m_condition" {
			continue
		}
		if i := filterMask(key); i >= 0 {
			switch value.(type) {
			case nil:
			case data.Object, data.List, string, bool:
				masksRead = false
			default:
				masks[i] = uint64(data.Int(value))
			}
			continue
		}
		if FilterFieldEmpty(value) {
			continue
		}
		if i := tagList(key); i >= 0 {
			tags[i] = value
			continue
		}
		restRead = false
	}
	return masks, tags, masksRead, restRead
}

// FreeForAllTeam is the team TeamOf gives everyone of a free-for-all (team bit 4).
const FreeForAllTeam = 4

// TeamOf is the team a filter word names (bits 23 to 27: the client's teams 0 to 4, 4 the free-for-all one), -1 for
// none.
func TeamOf(word uint64) int {
	for team := 0; team < 5; team++ {
		if word&(0x800000<<team) != 0 {
			return team
		}
	}
	return -1
}

// PassesMasks is the client's test of an entity against a filter's masks (client routine, which the filter test client routine
// calls with the entity's word and the asking entity's): no mask passes; else one of the kinds (or any kind), all of
// the second mask's, none of the third's, and the relations: an admitting relation admits the entity whatever its
// kinds, a required one it lacks or an excluding one it has refuses it.
//
// Allies are the asking entity itself (same) and those that share its team, 0 to 3. Every other entity is an enemy to an asker with a
// team, those without a team too, because the client asks Entity_IsHostile (0xc1cf60; hostileBetween in driver). That function excepts
// three cases: one team of 0 to 3, the neutral bit, and two entities of one player. The third needs no check here: all entities of a
// player on a team have the team's bit, and a word without one is a map object's, such as a pad's (mapobjs.Object.Kind).
//
// settled is false when the two words do not decide it for the client either: the entity has the spectator bit or is of the
// free-for-all team, the asker has no team, or an asker of the free-for-all team meets an entity with a team, which one player may own.
func PassesMasks(m [6]uint64, word uint64, asker uint64, same bool) (pass, settled bool) {
	if m == [6]uint64{} {
		return true, true
	}
	if m[3]|m[4]|m[5] == 0 {
		return PassesMasksAs(m, word, 0), true
	}
	var relation uint64
	switch {
	case same:
		relation = relationAlly | relationSelf
	case word&SpectatorBit != 0:
		return refusedWhateverRelation(m, word)
	default:
		a, b := TeamOf(asker), TeamOf(word)
		if a < 0 || b == 4 || (a == 4 && b >= 0) {
			return refusedWhateverRelation(m, word)
		}
		if a == b {
			relation = relationAlly
		} else {
			relation = relationEnemy
		}
	}
	return PassesMasksAs(m, word, relation), true
}

// Relation is the relation of a candidate to the asking entity as the client's mask test client routine takes it: an ally
// when Entity_IsHostile (0xc1cf60) says not hostile or the candidate is the asking entity, else an enemy, and itself for
// the asking entity.
func Relation(hostile, same bool) uint64 {
	switch {
	case same:
		return relationAlly | relationSelf
	case hostile:
		return relationEnemy
	}
	return relationAlly
}

// PassesMasksAs is the client's mask test of an entity of a word whose relation to the asking entity is
// known (Relation; 0 when the filter asks none): one of the kinds (or any kind), all of the second mask's and none of the
// third's, then the relation masks, which may admit the entity whatever its kinds (m[3]) or refuse it (m[4] a relation it
// lacks, m[5] one it has). CODE 0xBCAAE0: kinds = (m0 & word) != 0 || m0 == 0x3FFFFFFF; all = m1 == 0 || word&m1 == m1;
// none = word&m2 == 0; the relation step runs when the asker is given and a relation mask is set.
func PassesMasksAs(m [6]uint64, word uint64, relation uint64) bool {
	kind := m[0] == AnyKind || word&m[0] != 0
	all := word&m[1] == m[1]
	none := word&m[2] == 0
	if m[3]|m[4]|m[5] != 0 {
		if m[3]&relation != 0 {
			kind = true
		}
		if m[4]&^relation&(relationAlly|relationEnemy|relationSelf) != 0 {
			all = false
		}
		if m[5]&relation != 0 {
			none = false
		}
	}
	return kind && all && none
}

// refusedWhateverRelation settles a mask test whose relation the words do not give where the candidate's word refuses it
// whatever the relation: the relation step of 0xBCAAE0 can only admit by kinds (m[3]) and refuse by the other two, so a word
// that lacks one of the all-of kinds, has one of the none-of, or (with no admitting relation) has none of the kinds is
// refused by every relation. Not settled otherwise (pass false).
func refusedWhateverRelation(m [6]uint64, word uint64) (pass, settled bool) {
	kind := m[0] == AnyKind || word&m[0] != 0
	if word&m[1] != m[1] || word&m[2] != 0 || (!kind && m[3] == 0) {
		return false, true
	}
	return false, false
}

// FilterFieldEmpty reports whether a filter field asks for nothing: null, zero, false, or an object whose fields all ask for nothing
// (a tag list with no tag).
func FilterFieldEmpty(value any) bool {
	switch x := value.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case data.Object:
		for key, inner := range x {
			if key != "$" && key != stuname.M_jitPtr && key != "m_resourceKey" && !FilterFieldEmpty(inner) {
				return false
			}
		}
		return true
	case data.List:
		return len(x) == 0
	}
	return data.Float(value) == 0
}

// FilterMasks are a filter's six masks, as the client reads them; false when one is not a plain number (the filter is then no mask
// test). The test of a word against them is PassesMasks.
func FilterMasks(filter data.Object) ([6]uint64, bool) {
	masks, _, read, _ := FilterParts(filter)
	return masks, read
}
