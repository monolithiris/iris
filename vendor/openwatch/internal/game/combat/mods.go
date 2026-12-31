// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The combat modifiers (STUStatescriptStateCombatModFilter), as Gibraltar reads them: a modifier that is on scales what its
// entity deals or takes, by its kind m_combatMod (an identifier from DamageDealt on), m_operation 1 a factor (else added to
// the sum), its value m_modification evaluated in its instance, and two lists of strike tags: a strike counts when it has one
// of m_damageTags's (an empty list: any strike) and none of m_rejectDamageTags's. The common body graph's four modifiers (0033
// n32..n35: a factor of the player's #9529, #9533, #9524, #9534, the hero settings Damage Dealt, Damage Received, Healing
// Dealt and Healing Received) count too: 0033 starts each only when its setting has a value (n36..n39, IsValueSpecified).
// Gibraltar left them out, so a custom game's setting did nothing. reads the same fields otherwise
// (m_rejectDamageTags's 0x3FCE an outgoing damage, m_enableAdditiveDamageReductionLimitWhileActive an incoming one, m_instigatorEntity the entity credited): not shown by the
// client's data either way.

// The kinds of modifier.
const (
	DamageDealt = iota
	DamageTaken
	HealingDealt
	HealingTaken
)

const (
	modClass = "STUStatescriptStateCombatModFilter"
	// creditField names the entity a modifier credits, which is told what the modifier added (tellAmplified).
	creditField = stuname.M_instigatorEntity
)

// Mods are the modifiers that are on, by kind: the sum of the added ones and the product of the factors; Count is how
// many were read, Unread how many have a value the server cannot give.
type Mods struct {
	Add, Mul      [4]float64
	Count, Unread int
	// Credits are the added dealt modifiers (damage or healing) that name an entity to tell (m_instigatorEntity): who is
	// credited with what the modifier adds. A modifier that names none, and a factor, credit nobody.
	Credits []Credit
	// Healing-taken effects credit their caster for the healing their factors add.
	healingTaken []Credit
}

// Credit records a modifier's increase and the entity it credits.
type Credit struct {
	Amount float64
	Entity uint32
}

// NewMods is no modifier: nothing added, every factor 1.
func NewMods() Mods { return Mods{Mul: [4]float64{1, 1, 1, 1}} }

// ModsOf are the modifiers of a kind that are on in a component and that a strike with these tags from source to target
// meets (0: no such entity): its tags, and the modifier's filter on the other party (admits: the source for a taken kind,
// the target for a dealt one).
func ModsOf(comp *runtime.Component, kind int, tags []uint64, source, target uint32) Mods {
	m := NewMods()
	if comp == nil {
		return m
	}
	meets := func(list data.List) bool {
		for _, item := range list {
			if slices.Contains(tags, data.GUID(item)) {
				return true
			}
		}
		return false
	}
	for _, inst := range comp.Instances() {
		if inst.Stopped {
			continue
		}
		for _, state := range inst.States() {
			node := state.Node
			if !state.Active || node.Class != modClass {
				continue
			}
			k := data.GUID(node.Fields[stuname.M_combatMod]) - guidname.IdentifierModFirst
			if k != uint64(kind) {
				continue
			}
			need, refuse := data.Lst(node.Fields[stuname.M_damageTags]), data.Lst(node.Fields[stuname.M_rejectDamageTags])
			if (len(need) != 0 && !meets(need)) || meets(refuse) {
				continue
			}
			if !admits(state, kind == DamageTaken || kind == HealingTaken, source, target) {
				continue
			}
			var x float64
			switch v := state.Evaluate(node.Fields[stuname.M_modification], false).(type) {
			case float64:
				x = v
			case int:
				x = float64(v)
			default:
				m.Unread++
				continue
			}
			if data.Int(node.Fields[stuname.M_operation]) == 1 {
				m.Mul[kind] = float64(m.Mul[kind] * x)
				if kind == HealingTaken && x > 1 && (inst.Launched || inst.Aura != 0) {
					// Biotic Grenade's 0B99 n8 inherits the caster from the launch.
					credit := inst.Instigator
					if cfg := node.Fields[creditField]; cfg != nil {
						credit = expr.ToEntity(inst.EvaluateOwned(cfg))
					}
					if expr.ValidEntity(credit) {
						m.healingTaken = append(m.healingTaken, Credit{Amount: x - 1, Entity: credit})
					}
				}
			} else {
				m.Add[kind] += x
				if credit := expr.ToEntity(state.Inst.EvaluateOwned(node.Fields[creditField])); (kind == DamageDealt || kind == HealingDealt) && expr.ValidEntity(credit) {
					m.Credits = append(m.Credits, Credit{Amount: x, Entity: credit})
				}
			}
			m.Count++
		}
	}
	return m
}

// The filters a combat modifier tests the other party of a strike or heal against, after commit
// ae71a630 (nodes/combatmods.go CombatMod.Admits): m_receivedDamageFilter (the state's +312) the source for a taken kind, m_outgoingDamageFilter
// (+304) the target for a dealt kind.
const (
	sourceFilterField = stuname.M_receivedDamageFilter
	targetFilterField = stuname.M_outgoingDamageFilter
)

// admits reports whether a modifier's state applies to a strike or heal from source to target: for a taken kind its source
// passes the state's source filter, for a dealt kind its target passes its target filter, each tested as the client's filter
// test does (runtime.EntityFilterer: the masks, the condition with the party as parameter 8 in the state's instance, the tag
// lists).
//
// (the modifier state's answer for a kind), after ae71a630's reading: a state of another kind (+272) does not
// answer; for the taken kinds 0x318 and 0x31A, when the strike has a valid source or target and +312 is set, the component's
// filter test is given the source (*a7) and +312, and a failure leaves the modifier out; for the dealt kinds
// 0x317 and 0x319 the same with the target (*a8) and +304; only then the tag lists +232 and +248, and the value +296.
// The filter is skipped only when neither party is valid (valid: not the invalid id and the low 29
// bits not all set); with one valid party the other, valid or not, goes to the filter test (the source loaded,
// the call), so a strike with no source on a valid target (a health pack, a spawn room) is tested too.
// MEASURED (vm's reading): of the install's 57 CombatModFilter nodes, 0x3A3 n107 (a factor 0 on damage taken from strikes
// tagged 0x3EF, 0x302 or 0x20EC while the deflection is on) and 0x636 n187 write m_receivedDamageFilter, none m_outgoingDamageFilter; 0x3A3's
// condition is the source in front of the body, so a strike from behind is not taken away. An invalid party does not pass
// a filter: the filter test answers 1 only with no filter record; with one it
// looks the candidate up in the entity map by its id, and a candidate it does not find, as the invalid id
// never is, ends with 0 (after an optional UI subscription that does not change the answer), so the modifier is
// left out. A valid party's filter the world cannot answer is not tested (logged once).
func admits(state *runtime.State, taken bool, source, target uint32) bool {
	field, party := targetFilterField, target
	if taken {
		field, party = sourceFilterField, source
	}
	filter, ok := state.Node.Fields[field].(data.Object)
	if !ok || runtime.FilterFieldEmpty(filter) || !expr.ValidEntity(source) && !expr.ValidEntity(target) {
		return true
	}
	if !expr.ValidEntity(party) {
		return false
	}
	inst := state.Inst
	if f, ok := inst.Comp.World.(runtime.EntityFilterer); ok {
		if pass, known := f.PassesFilter(filter, party, inst); known {
			return pass
		}
	}
	if w := inst.Warn(state.Node); w != nil {
		w.Once("combatmod-filter", "a combat modifier's filter on the other party of a strike is not answered by its world (%#x): it applies", party)
	}
	return true
}

// Scaled is an amount of damage or healing under its dealer's modifiers and its target's: (1 + added) times the factors
// on each side, the dealer's never below 0, the target's never below 0 for a heal and never below half for damage unless
// one of its damage taken factors is 0 (Gibraltar's floors; where they come from it does not say).
func Scaled(amount float64, heal bool, by, on *Mods) float64 {
	a, b := DamageDealt, DamageTaken
	if heal {
		a, b = HealingDealt, HealingTaken
	}
	out := float64((1.0 + by.Add[a]) * by.Mul[a])
	if !(0.0 < out) {
		out = 0.0
	}
	in := float64((1.0 + on.Add[b]) * on.Mul[b])
	if heal {
		if !(0.0 < in) {
			in = 0.0
		}
	} else if on.Mul[b] == 0.0 {
		in = 0.0
	} else if !(0.5 < in) {
		in = 0.5
	}
	return float64(amount * out * in)
}

// ModScale is the factor the modifiers of a dealer's component and a target's put on a strike or a heal with these tags
// from the entity source to the entity target (nil components: none; 0: no entity); 1 when neither has one.
func ModScale(by, on *runtime.Component, heal bool, tags []uint64, source, target uint32) float64 {
	scale, _ := modScaleBy(by, on, heal, tags, source, target)
	return scale
}

// modScaleBy is ModScale with the dealer's modifiers the strike or heal met.
func modScaleBy(by, on *runtime.Component, heal bool, tags []uint64, source, target uint32) (float64, Mods) {
	dealt, taken := DamageDealt, DamageTaken
	if heal {
		dealt, taken = HealingDealt, HealingTaken
	}
	a, b := ModsOf(by, dealt, tags, source, target), ModsOf(on, taken, tags, source, target)
	if a.Count == 0 && b.Count == 0 && a.Unread == 0 && b.Unread == 0 {
		return 1, a
	}
	a.healingTaken = b.healingTaken
	return Scaled(1.0, heal, &a, &b), a
}

// tagsOf are a ModifyHealth package's tags (m_modifyHealthTags's STUStatescriptModifyHealthTag {m_modifyHealthTag}), evaluated.
func tagsOf(state *runtime.State, modify data.Object) []uint64 {
	var tags []uint64
	for _, item := range data.Lst(modify[stuname.M_modifyHealthTags]) {
		if asset, ok := state.Evaluate(data.Obj(item)[stuname.M_modifyHealthTag], false).(expr.Asset); ok && asset.GUID != 0 {
			tags = append(tags, asset.GUID)
		}
	}
	return tags
}
