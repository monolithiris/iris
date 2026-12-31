// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The evaluators of an entity's health component (51). Each reads one slot of it: 0xceb6c0 via 0xd177c0 slot +0x40, 0xcd1da0
// via 0xd18110 +0x48, 0xcd8640 via 0xd17e00 +0x58, 0xcdfcc0 via 0xd1ac30 +0x70, 0xce5640 via 0xd1af70 +0x78, 0xcf55d0 via
// 0xd18420 +0x80, 0xccbd10 via 0xd1b2b0 +0x88. A slot adds up all three lists or takes the one its pool argument names,
// the amounts now or the maxima, of all parts or of the flagged ones alone (without the temporary).
//
// None holds a condition on the graph that asks: m_entity is looked up in the entity table (slot +0x168), then its component.
// The per-list helpers give 0 for a null id and for an entity without the component. An entity that is not found fails the
// evaluator: no value here. The sums give no value for a null id (not read).
//
// The graphs take STUConfigVarGetEntityHealth for "the owner is alive" (pool 0 above 0): an ability's switch on it ends the
// ultimate's active flag. 87 graphs read the combined health; Sigma's 0x1B55 copies his barrier's to its meter #586.
const (
	CurrentSumNative    = stuname.STUConfigVarGetEntityCombinedHealth
	currentHealthNative = stuname.STUConfigVarGetEntityCombinedRestorableHealth
	mostHealthNative    = stuname.STUConfigVarGetEntityCombinedMaxRestorableHealth
	healthPoolNative    = stuname.STUConfigVarGetEntityHealth
	maxOfPoolNative     = stuname.STUConfigVarGetEntityMaxHealth
	flaggedPoolNow      = stuname.STUConfigVarGetEntityCurrentRestorableHealth
	flaggedPoolMax      = stuname.STUConfigVarGetEntityMaxRestorableHealth
)

// poolGetter is what a pool class reads: the maxima or the amounts now, one list or the three added up, the flagged parts or
// all.
type poolGetter struct{ most, oneList, flagged bool }

var poolGetters = map[string]poolGetter{
	CurrentSumNative:    {},
	currentHealthNative: {flagged: true},
	mostHealthNative:    {most: true, flagged: true},
	healthPoolNative:    {oneList: true},
	maxOfPoolNative:     {most: true, oneList: true},
	flaggedPoolNow:      {oneList: true, flagged: true},
	flaggedPoolMax:      {most: true, oneList: true, flagged: true},
}

// IsPoolClass reports whether a config var class is one of the pool getters.
func IsPoolClass(class string) bool {
	_, ok := poolGetters[class]
	return ok
}

// CombinedMostNative is STUConfigVarGetEntityCombinedMaxHealth {m_entity}: CODE 0xcf12a0 -> 0xd17ae0, the null id (or one with
// its low 29 bits all set) 0 and answered, an id the lookup (vt+0x168) does not find no value, a found entity without
// component 51 0, else the component's vt+0x50: the maxima of all its parts, the three lists (the slot between the flagged
// sums' +0x48 and +0x58, beside the amounts now at +0x40).
const CombinedMostNative = stuname.STUConfigVarGetEntityCombinedMaxHealth

// IsHealthClass reports whether a config var class reads an entity's health component: the pool getters and the sum of
// the maxima.
func IsHealthClass(class string) bool { return class == CombinedMostNative || IsPoolClass(class) }

// HealthAnswer is what a health class (IsHealthClass) answers for an entity with these pools; false for any other class.
func HealthAnswer(class string, cfg expr.Config, pools Pools) (expr.Value, bool) {
	if class == CombinedMostNative {
		return expr.F32(pools.Most[0] + pools.Most[1] + pools.Most[2]), true
	}
	return PoolAnswer(class, cfg, pools)
}

// Pools are an entity's health component as the evaluators read it, by kind (health, armour, shields): the amounts
// now and the maxima of all its parts, and of the flagged ones, which are the same without the temporary parts. Named are
// its parts whose state names an identifier (m_healthPoolFamily), which a per-list evaluator that names one reads alone.
type Pools struct {
	Now, Most, FlaggedNow, FlaggedMost [3]float64
	Named                              []NamedPart
}

// NamedPart is a part of a health component whose HealthPool state names an identifier: its kind, amount now and maximum.
type NamedPart struct {
	ID        uint64
	Kind      int
	Now, Most float64
	Temporary bool
}

// WholePools are pools with no temporary part, so the flagged amounts are the whole ones. The game has temporary parts (a
// HealthPool state can ask for one), but the server's made entities keep none.
func WholePools(now, most [3]float64) Pools {
	return Pools{Now: now, Most: most, FlaggedNow: now, FlaggedMost: most}
}

// PoolAnswer is what a pool getter reads from the pools; false when the class is none.
func PoolAnswer(class string, cfg expr.Config, pools Pools) (expr.Value, bool) {
	getter, ok := poolGetters[class]
	if !ok {
		return nil, false
	}
	amounts, maxima := pools.Now, pools.Most
	if getter.flagged {
		amounts, maxima = pools.FlaggedNow, pools.FlaggedMost
	}
	if getter.most {
		amounts = maxima
	}
	if !getter.oneList {
		return expr.F32(amounts[0] + amounts[1] + amounts[2]), true
	}
	kind := data.Int(data.Obj(cfg[stuname.M_healthType])[stuname.M_healthType])
	if kind < 0 || kind >= len(amounts) {
		return 0.0, true
	}
	if id, named := poolIdentifier(cfg); named {
		sum := 0.0
		for _, part := range pools.Named {
			if part.ID != id || part.Kind != kind || getter.flagged && part.Temporary {
				continue
			}
			if getter.most {
				sum += part.Most
			} else {
				sum += part.Now
			}
		}
		return expr.F32(sum), true
	}
	return expr.F32(amounts[kind]), true
}

// poolIdentifier is the identifier a per-list evaluator names (m_healthPoolFamily): it reads that list's parts of the pools whose
// state names the same identifier alone, 0 when there is none. CODE: the evaluator 0xCDFCC0 reads the identifier (+0x20,
// 0xF65540 at 0xCDFD4D -> r14) and hands it on as the fifth argument of the per-list helper 0xD1AC30 (0xCDFE41), which passes
// it to the component's slot +0x70 (r8 at 0xD1AEF5, call 0xD1AF00): the interface carries it. The client's own slot
// (0x5C0530, vtable 0x260F630; +0x78 0x5BFEE0 and +0x80 0x5BFBA0 alike) never reads it and sums every part of the kind, so
// the filter is the server's, and the owner's client predicts with the whole list (runtime.poolNatives leaves a named read
// out of the sent switches). DATA and the user's retail fact (2026-11-14, "rally only gives 50 temp armor instead of 100"):
// Brigitte's Rally armour 0x12C1 n4 reads its own armour parts this way (#520, identifier 0x0D800000000032B3, the one its
// HealthPool n6 names) to stop at the cap #14162 (100); read as the whole armour list, a hero's own armour counted
// (Brigitte's 50: her Rally stopped at 50 more, a Reinhardt's 200: none). LIVE 2026-11-15: Brigitte 200 -> 300, an allied
// Reinhardt 500 -> 600, no real statescript row.
func poolIdentifier(cfg expr.Config) (uint64, bool) {
	o := data.Obj(cfg["m_healthPoolFamily"])
	if o == nil || o["$"] != "STUConfigVarIdentifier" {
		return 0, false
	}
	// A null identifier names no part: the whole list. CODE: the list slot +0x70 (0x5C0530) sums every part of the kind and
	// never reads its third argument. Zenyatta's Discord 0x176 n90 (pool 0 of #1606 > 0, null identifier) read 0 for a living
	// target, so the server skipped the orb's flight (n10) that the client ran (live key 0020-901, 2026-11-14).
	id := data.GUID(o["m_identifier"])
	return id, id != 0
}

// MadePools are the made entities' pools as a body's graphs read them (package entities' Set).
type MadePools interface {
	// Pools are a made entity's pools now and their maxima (health, armour, shields); false for an entity that is none
	// or has none.
	Pools(entity uint32) (now, most [3]float64, ok bool)
}

// MadeWithoutPools is made entities a graph can ask whether an entity is there and has no health component: none at all, or
// none with a part yet.
type MadeWithoutPools interface {
	HasNoPools(entity uint32) bool
}

// madePools is a pool getter of a made entity that a config var names, in every graph: 0x0095 makes a barrier and reads its
// STUConfigVarGetEntityHealth into #586 for as long as it stands.
func (w *BodyWorld) madePools(class string, cfg expr.Config, entity uint32) (expr.Value, bool) {
	made, ok := w.Made.(MadePools)
	if !ok {
		return nil, false
	}
	now, most, ok := made.Pools(entity)
	if !ok {
		return nil, false
	}
	return PoolAnswer(class, cfg, WholePools(now, most))
}

// NoPools is what a per-list evaluator answers for a null id and for an entity without the component: 0
// (the client's 0xd1ac30 and its siblings return 0 before any slot is read). The three sums do the same for a null id
// (PROVEN: 0xd177c0 @0xd17ace, 0xd18110 @0xd18406 and 0xd17e00 @0xd180f6 write 0 and succeed). For an entity found
// without component 51 a sum's helper succeeds without writing (0xd183ba -> 0xd183dd), so the evaluator writes its own
// unset stack slot: 0 here (HYPOTHESIS). Moira's orb 1E60 and Ashe's/Baptiste's 2533/29A9 read the flagged sums of a made
// entity with no pools (graph 10FF) and had no answer (sw1 sweep).
func NoPools(class string) (expr.Value, bool) {
	if IsHealthClass(class) {
		return 0.0, true
	}
	return nil, false
}

// poolNative answers the pool getters: a made entity from its pools, the body and its partner (GetOwner) from the body's
// component. The pool operand of the per-list slots is 0 for health, 1 for armour and 2 for shields, and a higher one
// answers 0, as the null id does. An entity that is not held here stays unknown, as the client's lookup fails.
func (w *BodyWorld) poolNative(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if !IsPoolClass(class) || instance == nil {
		return nil, false
	}
	named := cfg["m_entity"]
	entity := expr.ToEntity(instance.Evaluate(named, nil))
	if named != nil {
		if v, ok := w.madePools(class, cfg, entity); ok {
			return v, true
		}
		if entity == expr.InvalidEntity {
			return NoPools(class)
		}
	}
	if !w.isSelf(entity) {
		if w.AI.Pools != nil {
			if pools, ok := w.AI.Pools(entity); ok {
				return PoolAnswer(class, cfg, pools)
			}
		}
		if w.BodyPools != nil {
			if pools, ok := w.BodyPools(entity); ok {
				return PoolAnswer(class, cfg, pools)
			}
		}
		if made, ok := w.Made.(MadeWithoutPools); ok && made.HasNoPools(entity) {
			return NoPools(class)
		}
		return nil, false
	}
	if !w.HasPools {
		// Before any HealthPool state of the body began, its component 51 holds no part, or the body has none yet: the
		// per-list helpers give 0 either way (0xd1ac30: entity found, no component -> 0 @0xd1af22; a component's list
		// slot +0x70 adds up its parts, none). Graph 0033 n66 asks shields now < shields max at creation (lg2).
		return NoPools(class)
	}
	return PoolAnswer(class, cfg, w.Pools)
}
