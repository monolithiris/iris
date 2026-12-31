// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"encoding/json"
	"strings"
	"testing"
)

func reactionList(t *testing.T, text string) any {
	t.Helper()
	var v any
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Catches: a mission enemy with no death or flinch: the engine picks from STUAIHitReaction, shaped as 0xE54 n31's.
func TestAHitPicksItsReactionByDeathTagsAndDamage(t *testing.T) {
	t.Parallel()
	list := parseReactions(reactionList(t, `[
		{"m_reactTypeID": "0x0D80000000002560", "m_triggerType": {"$": "STUAIHitReactionTriggerType_Range", "m_min": {"m_value": 60}, "m_max": {"m_value": 80}}, "m_damageTrackHoldTime": {"m_value": 0.25}},
		{"m_reactTypeID": "0x0D80000000002639", "m_requiresDeath": {"m_value": 1}, "m_associatedDmgTags": ["0x0D80000000000551"], "m_triggerType": {"$": "STUAIHitReactionTriggerType_Always", "m_triggerPriority": {"m_priority": "0x0240000000000003"}}},
		{"m_reactTypeID": "0x0D80000000002596", "m_requiresDeath": {"m_value": 1}, "m_triggerType": {"$": "STUAIHitReactionTriggerType_Always", "m_triggerPriority": {"m_priority": "0x0240000000000002"}}}
	]`))
	if r, ok := chooseReaction(list, true, false, 30, 10, nil); !ok || r.id&0xFFFF != 0x2596 {
		t.Errorf("an untagged kill took %#x, %v; want the plain death 2596", r.id, ok)
	}
	if r, ok := chooseReaction(list, true, false, 30, 10, []uint64{0x0D80000000000551}); !ok || r.id&0xFFFF != 0x2639 {
		t.Errorf("a tagged kill took %#x, %v; want the tagged death 2639", r.id, ok)
	}
	if r, ok := chooseReaction(list, false, false, 70, 10, nil); !ok || r.id&0xFFFF != 0x2560 {
		t.Errorf("a heavy hit took %#x, %v; want 2560", r.id, ok)
	}
	if _, ok := chooseReaction(list, false, false, 20, 10, nil); ok {
		t.Error("a light hit reacted")
	}
}

// Catches: a Trooper's close death (0x35B3, tag 0x35B2) played for a kill from across the room: 0x1231 n6 gives it
// m_distance {m_maxRange 6.5}, read as the attacker's distance (INFERRED, no client code), the rest falling to 0x2596.
func TestAHitReactionsDistanceWindowHoldsItToTheAttackersRange(t *testing.T) {
	t.Parallel()
	const tag = 0x0D800000000035B2
	list := parseReactions(reactionList(t, `[
		{"m_reactTypeID": "0x0D800000000035B3", "m_requiresDeath": {"m_value": 1}, "m_associatedDmgTags": ["0x0D800000000035B2"], "m_distance": {"$": "AIHitReactionDistance", "m_maxRange": {"m_value": 6.5}, "m_minRange": null}, "m_triggerType": {"$": "STUAIHitReactionTriggerType_Always", "m_triggerPriority": null}},
		{"m_reactTypeID": "0x0D80000000002596", "m_requiresDeath": {"m_value": 1}, "m_triggerType": {"$": "STUAIHitReactionTriggerType_Always", "m_triggerPriority": null}}
	]`))
	if r, ok := chooseReaction(list, true, false, 80, 4, []uint64{tag}); !ok || r.id&0xFFFF != 0x35B3 {
		t.Errorf("a tagged kill at 4 m took %#x, %v; want the close death 35B3", r.id, ok)
	}
	if r, ok := chooseReaction(list, true, false, 80, 12, []uint64{tag}); !ok || r.id&0xFFFF != 0x2596 {
		t.Errorf("a tagged kill at 12 m took %#x, %v; want the plain death 2596", r.id, ok)
	}
	near := parseReactions(reactionList(t, `[{"m_reactTypeID": "0x0D80000000002560", "m_distance": {"m_minRange": {"m_value": 3}, "m_maxRange": null}, "m_triggerType": {"$": "STUAIHitReactionTriggerType_Always"}}]`))
	if _, ok := chooseReaction(near, false, false, 50, 2, nil); ok {
		t.Error("a hit from 2 m took a reaction whose m_minRange is 3")
	}
	if _, ok := chooseReaction(near, false, false, 50, 30, nil); !ok {
		t.Error("a hit from 30 m missed a reaction with no m_maxRange")
	}
}

// Catches: a unit flinching at a hit its hit reactions say not to react to: 0x1231 n6's m_globalDoNotReactToDamageTags lists the
// tag 0x7E3 (STUDoNotReactDamageTag); a death still reacts unless the entry's m_alsoIgnoreDeathReacts is set.
func TestAHitWithADoNotReactTagMakesNoReaction(t *testing.T) {
	t.Parallel()
	const tag = 0x0D800000000007E3
	list := reactionList(t, `[{"$": "STUDoNotReactDamageTag", "m_doNotReactTag": {"$": "STUConfigVarIdentifier", "m_identifier": "0x0D800000000007E3"}, "m_alsoIgnoreDeathReacts": {"m_value": 0}}]`)
	if !ignoredFor(list, false, []uint64{tag}) {
		t.Error("a tagged hit that did not kill reacted")
	}
	if ignoredFor(list, true, []uint64{tag}) {
		t.Error("a tagged kill made no death reaction with m_alsoIgnoreDeathReacts 0")
	}
	if ignoredFor(list, false, []uint64{0x0D80000000000551}) {
		t.Error("a hit without the tag was ignored")
	}
	all := reactionList(t, `[{"$": "STUDoNotReactDamageTag", "m_doNotReactTag": {"m_identifier": "0x0D800000000007E3"}, "m_alsoIgnoreDeathReacts": {"m_value": 1}}]`)
	if !ignoredFor(all, true, []uint64{tag}) {
		t.Error("a tagged kill reacted with m_alsoIgnoreDeathReacts 1")
	}
}

// The part damage of a body that is gone for good is let go of, a body still there keeps its own. Catches: every made body's
// part groups kept for the match.
func TestThePartDamageOfAGoneBodyIsLetGo(t *testing.T) {
	c := &Combat{
		partsWorn:   map[partGroupKey]float64{{1, 4, 0}: 30, {1, 4, 1}: 80, {2, 4, 0}: 10},
		partsBroken: map[partGroupKey]bool{{1, 4, 1}: true, {2, 4, 0}: true},
	}
	c.ForgetParts(func(entity uint32) bool { return entity == 1 })
	if len(c.partsWorn) != 1 || c.partsWorn[partGroupKey{2, 4, 0}] != 10 || len(c.partsBroken) != 1 || !c.partsBroken[partGroupKey{2, 4, 0}] {
		t.Errorf("worn %v, broken %v; want body 2's only", c.partsWorn, c.partsBroken)
	}
}
