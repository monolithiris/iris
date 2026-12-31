// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"
	"sort"
	"strings"

	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Refs checks asset and entity references sent to a client:
//
// - An asset reference (a component "id" field or a statescript var/message GUID with type bits 48..59 set,
// top nibble clear, and index set) must exist in the install and maintain a consistent asset type per field.
// - An entity reference must be 0, 0xFFFFFFFF, or an entity currently live at the client.
//
// With Residency set, it also verifies that the asset is loaded in the active context (resident.go).
// Component 114 field 2 (m_gameRulesetGUID) is exempt from residency when it matches the active GameSetup ruleset.
type Refs struct {
	// Has reports whether the install holds an asset (gamedata.Source.Has).
	Has func(guid uint64) bool
	// Files are the stored types (bits 48..59) the install holds assets of; nil checks every type. A GUID of a type the
	// install holds no asset of is an identifier the client compares or stores, never resolves (reslookup.sh: 01C's 5238
	// code constants, 06C's 25, all cmp/store/arg), so only a type with files is held to Has.
	Files map[uint64]bool
	// Residency, when set, refuses an asset the client does not hold in Context (resident.go): kr2's queue card is in
	// the install but only the front end's package 077:DA loads it.
	Residency *Residency
	Context   Context
	// HeroOnly are the assets sent that only packages of heroes nobody picked so far load (Residency.HeroOnly): reported,
	// not refused (the in-match hero package requester is not read).
	HeroOnly []Violation
	mode     uint64          // component 114 field 1, the match's mode
	ruleset  uint64          // the game setup's ruleset (+0xA8) of the last game struct sent (GameStruct)
	heroes   map[uint64]bool // component 75 field 0, every hero picked so far
	live     map[uint32]bool
	seen     map[uint32]bool
	// types is the first GUID type each field carried, and where.
	types map[string]refType
	// Violations are the references the rules refuse, in the order found.
	Violations []Violation
	// Checked counts the references checked per field type.
	Checked map[string]int
}

type refType struct {
	typ   uint64
	where string
}

// Violation is one refused reference: its field type (asset, asset_type, entity, entity_gone), the field and what is wrong.
type Violation struct {
	Type, Field, Detail string
}

func (v Violation) String() string { return fmt.Sprintf("%s %s: %s", v.Type, v.Field, v.Detail) }

// NewRefs is a reference checker over the install's assets.
func NewRefs(has func(uint64) bool) *Refs {
	return &Refs{Has: has, live: map[uint32]bool{}, seen: map[uint32]bool{}, types: map[string]refType{}, Checked: map[string]int{}}
}

// FileTypes are the stored types of the GUIDs given (gamedata.Source.All): the types the install holds assets of.
func FileTypes(all []uint64) map[uint64]bool {
	out := map[uint64]bool{}
	for _, g := range all {
		out[g>>48&0xFFF] = true
	}
	return out
}

// IsGUID reports whether a u64 has a GUID's shape: a type in bits 48..59, a clear top nibble and an index.
func IsGUID(v uint64) bool { return v>>48&0xFFF != 0 && v>>60 == 0 && v&0xFFFFFFFF != 0 }

// Created records an entity's create.
func (r *Refs) Created(entity uint32) { r.live[entity] = true; r.seen[entity] = true }

// Destroyed records an entity's destroy.
func (r *Refs) Destroyed(entity uint32) { delete(r.live, entity) }

func (r *Refs) fail(typ, field, format string, args ...any) {
	r.Violations = append(r.Violations, Violation{typ, field, fmt.Sprintf(format, args...)})
}

// GameStruct records the game setup a game struct carries (20300 +0x80, 20301 +0x78: the setup at +0x0/+0x0): its ruleset
// (+0xA8) is the value component 114 field 2 is held to (Components).
func (r *Refs) GameStruct(gs jamcodec.Message) {
	if gs != nil {
		r.ruleset = jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(gs, "+0x0"), "+0x0"), "+0xA8")
	}
}

// Asset checks an asset reference: field names the field (by its schema place, not its instance), where says where it
// was sent. 0 is no asset.
func (r *Refs) Asset(field, where string, guid uint64) { r.asset(field, where, guid, true) }

// asset checks an asset reference; resident says whether the client must hold it in its context (Residency).
func (r *Refs) asset(field, where string, guid uint64, resident bool) {
	if guid == 0 {
		return
	}
	r.Checked["asset"]++
	if r.Has != nil && (r.Files == nil || r.Files[guid>>48&0xFFF]) && !r.Has(guid) {
		r.fail("asset", field, "%s: %#016x (type %03X) is not in the install: asset lookup returns null", where, guid, guid>>48&0xFFF)
	} else if r.Residency != nil && resident {
		state := State{r.Context, r.mode, r.heroes}
		if why := r.Residency.HeroOnly(state, guid); why != "" {
			r.HeroOnly = append(r.HeroOnly, Violation{"hero_not_picked", field, fmt.Sprintf("%s: %#016x: %s", where, guid, why)})
		}
		if ok, why := r.Residency.Resident(state, guid); !ok {
			r.fail("not_resident", field, "%s: %#016x (type %03X): %s: asset lookup returns null", where, guid, guid>>48&0xFFF, why)
		}
	}
	typ := guid >> 48 & 0xFFF
	if first, ok := r.types[field]; !ok {
		r.types[field] = refType{typ, where}
	} else if first.typ != typ {
		r.fail("asset_type", field, "%s: %#016x is type %03X, the field carried type %03X before (%s): one reader checks one type", where, guid, typ, first.typ, first.where)
	}
}

// Entity checks an entity reference.
func (r *Refs) Entity(field, where string, id uint32) {
	if id == 0 || id == 0xFFFFFFFF {
		return
	}
	r.Checked["entity"]++
	if r.live[id] {
		return
	}
	if r.seen[id] {
		r.fail("entity_gone", field, "%s: entity %08X was destroyed before", where, id)
		return
	}
	r.fail("entity", field, "%s: entity %08X has no create at this client", where, id)
}

// Components checks a create's or an update's components by their field kinds (world.FieldKinds): an "entity" field is an
// entity reference, an "id" field holding a GUID an asset reference.
func (r *Refs) Components(where string, components map[int]map[int]any) {
	// What the client is told to hold comes first: the match's mode and the heroes picked (Residency's state).
	if n, ok := components[114][1].(uint64); ok && IsGUID(n) {
		r.mode = n
	}
	if n, ok := components[75][0].(uint64); ok && IsGUID(n) {
		if r.heroes == nil {
			r.heroes = map[uint64]bool{}
		}
		r.heroes[key(n)] = true
	}
	for index, fields := range components {
		kinds := world.FieldKinds(index)
		for number, v := range fields {
			r.Value(where, index, number, v)
			if number >= len(kinds) {
				continue
			}
			field := fmt.Sprintf("component %d field %d (%s)", index, number, kinds[number])
			switch kinds[number] {
			case "entity":
				if n, ok := v.(uint64); ok {
					r.Entity(field, where, uint32(n))
				}
			case "id":
				if n, ok := v.(uint64); ok && IsGUID(n) {
					r.asset(field, where, n, !(index == 114 && number == 2 && n == r.ruleset))
				}
			}
		}
	}
}

// Summary is the violations grouped by type and field: count and first example, sorted.
func (r *Refs) Summary() string {
	type group struct {
		n       int
		example string
	}
	groups := map[string]*group{}
	for _, v := range r.Violations {
		key := v.Type + " | " + v.Field
		if groups[key] == nil {
			groups[key] = &group{example: v.Detail}
		}
		groups[key].n++
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for k, n := range r.Checked {
		fmt.Fprintf(&b, "checked %s: %d\n", k, n)
	}
	for _, k := range keys {
		fmt.Fprintf(&b, "%5d  %s  e.g. %s\n", groups[k].n, k, groups[k].example)
	}
	return b.String()
}
