// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroselect

import "openwatch/internal/game/script/runtime"

// FilterClass is STUStatescriptStateHeroSelect "Filter categories", the hero select's category and limit filter (0C90 n179, 13C1 n419). Stock
//
// - begin: asks the component 74 (participant) of the state's entity and appends the
// state to its filter list (+0x58 items, +0x60 count), and keeps itself ticking ((1)).
// - tick slot 28: rebuilds four id lists, each from a list config var walked with the container iterator
// and then cut by to the ids that
// occur at least n times (n: an int config var, default 1): state +0x1C0 from m_heroAllowlist (+0xF0, n m_heroAllowlistMinOccurrences +0xF8),
// +0x1D0 from m_heroDenylist (+0x100, n m_heroDenylistMinOccurrences +0x108), +0x1E0 from m_heroExactList (+0x110, n m_heroExactListMinOccurrences +0x118) and +0x1F0
// from m_categoryDenylist (+0x120, n m_categoryDenylistMinOccurrences +0x128); a list that changed makes the component dirty (vt+576,
// vt+24 with 37: a client service's watcher event, service slot 0x24 of the client manager, the shape of the instance
// service setter 's event 0x2A; client-local, nothing the server keeps). It also keeps the bool m_allowHeroSelect (+0xE8)
// at +0x210, which no client code reads back (no reader of a state +0x210 in the class, CanUseHero or the component's
// callers), so it is not modelled.
// - end: swap-removes the state from the component's list (the last item takes its place).
//
// CanUseHero reads the list after the queue's role test and before the team's hero lists: for each state in the
// list's order, a hero whose category (the 01C id at +0x58 of its STUHero: RoleOf) is in +0x1F0 is refused, a hero in
// +0x1D0 is refused, and then when +0x1E0 has ids the hero is allowed if it is one of them and refused if not, else a hero in
// +0x1C0 is allowed; allowed returns at once (the team lists are not asked), and a state that decides nothing passes to the
// next. In the Practice Range (0C90 n179, 13C1 n419) +0x1D0 is v10476 cut at v8432 (a hero limit), +0x1E0 is v10489 and
// +0x1F0 is CategoryBlacklist v8916 cut at max(1, v8917) (a role limit).
const FilterClass = "STUStatescriptStateHeroSelect"

// The config fields of FilterClass: the four lists and their counts, in the order of the state's lists.
const (
	FieldAllow           = "m_heroAllowlist"                  // +0xF0 -> +0x1C0: allowed
	FieldAllowCount      = "m_heroAllowlistMinOccurrences"    // +0xF8
	FieldBlock           = "m_heroDenylist"                   // +0x100 -> +0x1D0: refused
	FieldBlockCount      = "m_heroDenylistMinOccurrences"     // +0x108
	FieldOnly            = "m_heroExactList"                  // +0x110 -> +0x1E0: the only heroes allowed when it has any
	FieldOnlyCount       = "m_heroExactListMinOccurrences"    // +0x118
	FieldBlockCategories = "m_categoryDenylist"               // +0x120 -> +0x1F0: refused categories
	FieldBlockCatCount   = "m_categoryDenylistMinOccurrences" // +0x128
)

// Filter is one FilterClass state's four lists, as its tick builds them.
type Filter struct {
	Allow, Block, Only, BlockCategories []uint64
}

// KeepRepeated is: for n > 1 it keeps the ids of the list that occur at least n times in it (every copy), removing the
// others one by one with the list's swap-remove (the last item takes the removed one's place and that place is looked at
// again); for n <= 1 the list is left as it is. The list is changed in place and returned.
func KeepRepeated(ids []uint64, n int) []uint64 {
	if n <= 1 {
		return ids
	}
	for i := 0; i < len(ids); i++ {
		count := 0
		for _, id := range ids {
			if id == ids[i] {
				count++
			}
		}
		if count >= n {
			continue
		}
		last := len(ids) - 1
		ids[i] = ids[last]
		ids = ids[:last]
		i--
	}
	return ids
}

func has(ids []uint64, id uint64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Decide is the filter's part of CanUseHero: decided is false when the filter says nothing
// about the hero.
func (f *Filter) Decide(hero, category uint64) (allowed, decided bool) {
	switch {
	case has(f.BlockCategories, category), has(f.Block, hero):
		return false, true
	case len(f.Only) > 0:
		return has(f.Only, hero), true
	case has(f.Allow, hero):
		return true, true
	}
	return false, false
}

// Filters is the filter list of one entity's component 74 (+0x58/+0x60): the FilterClass states that are on for it, in the
// order of the list.
type Filters struct {
	keys    []*runtime.State
	filters []*Filter
}

// Set adds the state's filter at the list's end or, when the state is on the list, gives it the new
// lists (the tick); a nil filter removes the state with the list's swap-remove.
func (l *Filters) Set(key *runtime.State, f *Filter) {
	i := 0
	for i < len(l.keys) && l.keys[i] != key {
		i++
	}
	switch {
	case f == nil && i < len(l.keys):
		last := len(l.keys) - 1
		l.keys[i], l.filters[i] = l.keys[last], l.filters[last]
		l.keys, l.filters = l.keys[:last], l.filters[:last]
	case f == nil:
	case i < len(l.keys):
		l.filters[i] = f
	default:
		l.keys, l.filters = append(l.keys, key), append(l.filters, f)
	}
}

// Len is the number of states on the list.
func (l *Filters) Len() int {
	if l == nil {
		return 0
	}
	return len(l.keys)
}

// Decide asks the states in the list's order; the first that decides answers (CanUseHero's loop). decided is false when none
// does (and for a nil list), and CanUseHero goes on to the team's hero lists.
func (l *Filters) Decide(hero, category uint64) (allowed, decided bool) {
	if l == nil {
		return false, false
	}
	for _, f := range l.filters {
		if allowed, decided := f.Decide(hero, category); decided {
			return allowed, true
		}
	}
	return false, false
}
