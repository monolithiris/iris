// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// tagsOf is a tag list's tags: one tag (STUConfigVarTargetTag), or the tags a config var gives; false for a value that is not
// tags.
func tagsOf(value any, eval func(any) expr.Value) ([]uint64, bool) {
	if o, ok := value.(data.Object); ok && o["$"] == "STUConfigVarTargetTag" {
		if guid := data.GUID(o["m_targetTag"]); guid != 0 {
			return []uint64{guid}, true
		}
		return nil, runtime.FilterFieldEmpty(o)
	}
	if o, ok := value.(data.Object); ok && o["$"] == "STUConfigVarArray" && o["m_expression"] == nil {
		// a list of config vars (Blizzard's ray filter 0x065E n2): each item a tag list of its own
		var out []uint64
		for _, item := range data.Lst(o["m_configVars"]) {
			tags, ok := tagsOf(item, eval)
			if !ok {
				return nil, false
			}
			out = append(out, tags...)
		}
		return out, true
	}
	var out []uint64
	var add func(v expr.Value) bool
	add = func(v expr.Value) bool {
		switch x := v.(type) {
		case nil:
			return true
		case expr.Asset:
			out = append(out, x.GUID)
			return true
		case expr.Array:
			for _, item := range x {
				if !add(item) {
					return false
				}
			}
			return true
		}
		return false
	}
	ok := add(eval(value)) // before the return: add appends to out
	return out, ok
}

// tagsPass is the tag lists' test: one of the first list's tags (or none asked), all of the second's, none of the
// third's.
func tagsPass(lists [3][]uint64, carried []uint64) bool {
	anyOf := len(lists[0]) == 0
	for _, tag := range lists[0] {
		anyOf = anyOf || slices.Contains(carried, tag)
	}
	for _, tag := range lists[1] {
		if !slices.Contains(carried, tag) {
			return false
		}
	}
	for _, tag := range lists[2] {
		if slices.Contains(carried, tag) {
			return false
		}
	}
	return anyOf
}

// EntityFacts are what the entity filters read of an entity: its filter word (component 26 as the asking body's client
// has it), its tags, its owner, and what the evaluators that ask about another entity read, the pawn's among them.
type EntityFacts struct {
	Word uint64
	// Ungated says the client builds the entity without component 97 (clientcomp.FilterGate): every filter with a mask set but
	// any kind refuses it (FilterTest.Ungated).
	Ungated bool
	Tags    []uint64
	// Owner is the player entity whose body or entity it is, 0 for none (a training bot).
	Owner uint32
	// Player says the entity carries component 44, a player's possession data. Pawn is the primary possessable that component names
	// now, the player's body, 0 for none and for an entity that is no player.
	Player bool
	Pawn   uint32
	// Controlled is the body that component names as controlled (slot 0, +0xd0: a held control, else the pawn), 0 for none.
	Controlled uint32
	// ViewTarget is the entity that component names as the view target (slot 1, +0xd4): what the player's client looks
	// through, a spectator's watched body or its own camera. It answers expr.ViewTargetClass.
	ViewTarget uint32
	// Controller is the player entity that controls the entity (component 44: a player's body and its player entity give the
	// player's entity), 0 for none; Bot says the entity carries component 92, an AI's (a training bot). They answer
	// STUConfigVarGetPrimaryPossessorEntity and STUConfigVarIsEntityAIBot of an entity other than the body (Fact), after LeSqueed's vm-casc-parser commit 4976153d
	// (driver.Other's Controller and Bot).
	Controller uint32
	Bot        bool
	// Possessable says the client builds the entity with component 43 (STUPossessableComponent in its definition: a hero's
	// body, a pet a controller plays): the name builder 0xDA3F80 reaches the entity's controller only through it (0xDA402C,
	// 0xDA405B), so a unit's body, whose definition has none, is not named by its controller (EntityName).
	Possessable bool
	// AIHero is the hero the match sends in the entity's component 92 (STUAIBot +0xD8: an AI's controller, aiControllerCreate),
	// 0 for none: the hero the client's naming service 0x660040 names the entity by (EntityName).
	AIHero uint64
	// AIUnflagged answers STUConfigVarIsEntityFullAITeamMember: the entity's definition has component 92 with m_isNotFullTeammate clear (graph.Body.AIUnflagged).
	AIUnflagged bool
	// PetMaster is the owner its pet component (72) names, 0 for an entity without one: a made entity's master. It answers
	// STUConfigVarGetPetMaster of any entity the match knows (0xce2cf0 -> 0xd1bee0, dq15/dq16).
	PetMaster uint32
	// Velocity is the velocity of the entity's mover (a player's body, a training bot), nil for an entity without one the
	// match moves. It answers STUConfigVarGetEntityVelocityVector of an entity other than the body: the client's evaluator 0xCF28B0 reads the named
	// entity's mover state, not only its own (Guardian Angel's lead 0x6E n116 reads the ally's).
	Velocity *[3]float64
	// Hero is the hero a player's entity or body plays (STUConfigVarGetEntityHero, 0xcdf220: component 75 +0xd0, 0 before the first
	// pick), nil for any other entity.
	Hero *uint64
	// Pools are the health component (51) of a body the match runs combat for, nil for any other entity: the pool getters
	// (natives_health.go) a made entity's graph asks of a body (Moira's orb 10FF, sw1).
	Pools *Pools
	// Place is the feet of a player's body (its mover's position) or a training bot (its movement's) the match moves, nil for
	// any other entity: the position an entity value stands for in the graphs' vector arithmetic (Position) and STUConfigVarGetEntityPosition
	// of another entity, as the body's own is its mover's (Origin).
	Place *[3]float64
	// Radius is STUConfigVarGetEntityCollisionRadius's answer for the entity, nil for one without a mover the match knows. CODE, the client's evaluator
	// 0xCEEAD0 -> 0xD17470: the entity's mover (component 0x1F) block's float +0x434 (StandRadius), +0x440 (CrouchRadius) while
	// the mover state's flag 2 is set, times max(state +0x1C scale, a constant): mover.StanceHeight's radius (scale 1,
	// HYPOTHESIS as mover/cast.go). The native answer 1 stays for an entity the match moves none of.
	Radius *float64
	// KnockScale is the knockback scale of the entity's mover (its mods' scalar 0x1A, 1 with none), nil for an entity the
	// match moves none of: STUConfigVarGetEntityKnockbackScalar of another entity (0xCDAD70 reads the named entity's, 1.0 without one).
	KnockScale *float64
	// SpeedScale is the speed scale of the entity's mover (its mods' speed scalar, 1 with none), nil for an entity the match
	// moves none of: STUConfigVarGetEntityVisualMovementSpeedScalar of another entity (0xCD3570 reads the named entity's mover +0x4D8).
	SpeedScale *float64
	// GravityScale is the gravity scale of the entity's mover (component 0x1F +0x4A0), nil for an entity the match moves none
	// of: STUConfigVarGetGravity (expr.GravityClass) gives the mover's gravity vector from it, (0, -10, 0) without one.
	GravityScale *float64
	// Yaw is the way a body the match moves faces, in radians (forward (sin yaw, 0, cos yaw)), nil for any other entity. The
	// forward and left axes of another entity's transform (STUConfigVarGetEntityForwardVector 0xccdd80, STUConfigVarGetEntityLeftVector 0xce8460: rows 2 and 0 of
	// the matrix 0xd1b5e0 fills) answer from it, as the body's own do from its facing (axisNative).
	Yaw *float64
	// Name is the BattleTag the match sends in the entity's component 29 (a player's entity, a training bot's notice
	// controller), nil for an entity without component 29. It answers STUConfigVarGetEntityHeroName and STUConfigVarGetEntityName of a held entity
	// (expr.EntityPlayerNameClass, expr.EntityNameClass; HYPOTHESIS for the client's component step, gp3).
	Name *string
	// Eye is the height of the eye over the feet of an entity the match moves, nil for any other: the client's eye (0xD1A410) is row 3 of the
	// transform plus row 1 times 0xD9F3F0's height, the mover's (stance, spring and offset), 1.55 with no mover.
	Eye *float64
	// View is the way a body the match has commands for looks (its view component, 0xC5E040), nil for any other: STUConfigVarGetEntityFacingVector with the pitch.
	View *expr.Vec3
	// Pitch is the pitch word of an entity's movement state (+0x42, STUConfigVarGetEntityVisualPitchInDegrees), nil for an entity the match moves none of.
	Pitch *int
	// HeadAim answers STUConfigVarGetAIFacingVector (0xCDD220 -> host entity vt+0x240 = 0xD15800) of an entity whose blend set has the aim parameter
	// updater (STUAnimParamUpdater_Turret, Torbjorn's turret): the updater's yaw and pitch (block +0x30/+0x34 as 0xC158B0 decodes the record's
	// pose bytes) turned into a direction (0x18496E0: row 2 of the identity turned about x by +0x34, then about y by +0x30) and
	// that through the entity's transform. Nil for any other entity: 0xD15800 then writes its default, the zero vector.
	HeadAim *expr.Vec3
	// Slot is the signed byte at +0xF2 of the entity's component 74 (the hero select participant, field 2: the player's slot,
	// world.components' s8), nil for an entity without component 74. It answers STUConfigVarGetEntitySlot (0xCF2120: the byte, -1 for a held
	// entity without the component, no value for an id that names no held entity).
	Slot *int
	// OnFire answers STUConfigVarHasHighlightStat of a player's body or entity (0xCD2370 -> 0xDA6910: its player record, component 43 or 44; +0x1D2), nil for an
	// entity without a player record: the client writes no value for that one either (0xCD26E5), so null is its answer.
	OnFire *bool
}

// CarriesTag reports whether an entity carries a target tag, from its definition's tags (FilterFacts): the runtime asks it for
// STUConfigVarDoesEntityHaveTag (InstanceContext.HasTag) when the world keeps no directory of tags. false, false for an entity the match does not
// know.
func (w *BodyWorld) CarriesTag(entity uint32, tag uint64) (has, known bool) {
	if w.FilterFacts == nil {
		return false, false
	}
	facts, known := w.FilterFacts(entity)
	if !known {
		// stock 0xce5890: an entity the world does not hold (lookup vt+0x60 -> vt+0x168 null at 0xce592d) writes false and
		// succeeds (0xce5932 -> 0xce5ba0 al=1), the null id included
		return false, true
	}
	return slices.Contains(facts.Tags, tag), true
}

// carriesTag answers STUConfigVarDoesEntityHaveTag, whether an entity carries a target tag (ConfigVar_25ECB55F_EntityHasTag client routine),
// from its definition's tags; false, false for an entity the match does not know.
func (w *BodyWorld) carriesTag(cfg expr.Config, instance *runtime.Instance) (bool, bool) {
	if instance == nil {
		return false, false
	}
	return w.CarriesTag(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)), data.GUID(cfg["m_tagToMatch"]))
}

// The config vars that ask how the entities of m_target and m_source stand to each other: the client's Entity_IsHostile (0xC1CF60),
// and Entity_TeamsFriendly (0xC1C0E0) for the class 0xCEAD90.
const (
	HostileClass  = "STUConfigVarIsHostileTo"
	FriendlyClass = "STUConfigVarIsAlliedTo"
)

// relation is holds of the two entities a relation class names, the target first. It is not settled when the match does not know both,
// nor with m_omniscient, for which the client looks at the target's team alone and the server has no answer.
func relation(cfg expr.Config, instance *runtime.Instance, facts func(uint32) (EntityFacts, bool),
	holds func(a, b uint32, factsA, factsB EntityFacts) bool) (answer, settled bool) {
	if instance == nil || facts == nil || expr.Truthy(instance.Evaluate(cfg["m_omniscient"], nil)) {
		return false, false
	}
	a := expr.ToEntity(instance.Evaluate(cfg["m_target"], nil))
	b := expr.ToEntity(instance.Evaluate(cfg[stuname.M_source], nil))
	factsA, knownA := facts(a)
	factsB, knownB := facts(b)
	if !knownA || !knownB {
		return false, false
	}
	return holds(a, b, factsA, factsB), true
}

// hostileBetween is the client's Entity_IsHostile (IsHostile) on the two entities' words and owners.
func hostileBetween(a, b uint32, factsA, factsB EntityFacts) bool {
	pa, pb := WordParty(a, factsA.Word), WordParty(b, factsB.Word)
	pa.Root, pb.Root = factsA.owner(a), factsB.owner(b)
	return IsHostile(pa, pb)
}

// Party is one side of Entity_IsHostile: the entity, the root its owners lead to (the player whose entity it is, the master of
// a made one; itself with none), its team (client routine: 0 to 3, 4 the free-for-all one, -1 none), its neutral bit (28,
// 0xc1f000) and its group (Group).
type Party struct {
	Entity, Root uint32
	Team         int
	Neutral      bool
	// Group is the entity id the client's component 96 of the party holds at +0x90, which 0xc6c0a0 compares (Entity_IsHostile's
	// test of two parties of no team or both of the free-for-all one); 0 for none (the client's invalid id, global 0x3241288, is 0
	// in the dump). Component 73 of the player entity 003:000E, 72 of a pet and 92 of an AI bring it; the server sends it in a
	// free-for-all (world.GroupComponent) but builds every party here with none. That changes no answer: a player's own
	// objects share its root (IsHostile's first test), and no two owners share a group.
	Group uint32
}

// WordParty is the party of an entity of a filter word (component 26), its own root.
func WordParty(entity uint32, word uint64) Party {
	return Party{Entity: entity, Root: entity, Team: runtime.TeamOf(word), Neutral: word&runtime.SpectatorBit != 0}
}

// IsHostile is the client's Entity_IsHostile (0xc1cf60), the one relation the filters and the relation classes read: never two
// of one root (0xc1d7d1), two of no team or both of the free-for-all one whose groups agree (0xc1d7db..0xc1d801: sameGroup,
// 0xc6c0a0; asked only when neither has an owner link the client fails to follow, r15/rsi, which the server's roots never are), two of one team 0 to 3 (0xc1d806..0xc1d81c), or one with the neutral bit (0xc1d81e..0xc1d828); else hostile.
func IsHostile(a, b Party) bool {
	if a.Root == b.Root {
		return false
	}
	if a.Team == b.Team && (a.Team < 0 || a.Team == 4) && sameGroup(a, b) {
		return false
	}
	if a.Team >= 0 && a.Team < 4 && a.Team == b.Team {
		return false
	}
	return !a.Neutral && !b.Neutral
}

// sameGroup is 0xc6c0a0 (CODE, read p110_word3): for each party its component 96 (desc 0xbd3e10: word 1, bit 32), else, with
// component 43, the 96 of its possessor (0xda8520 -> 0xda7f10), else, with component 44, the 96 of its primary possessable
// (0xbd5370, slot +0xd8); false when either has none, or either's +0x90 is the invalid id; else whether the two +0x90 are equal.
// Party.Group stands for the resolved +0x90.
func sameGroup(a, b Party) bool {
	return a.Group != 0 && a.Group == b.Group
}

// friendlyBetween is the client's Entity_TeamsFriendly on the two entities. Two with the neutral bit (0xC1F000) are friendly, one with
// it and one without are not, and any others are when they are not hostile. HYPOTHESIS for the first two: that code is obfuscated,
// and a recorded retail search for friends that finds a spectator for a player, or misses one for another spectator, refutes them.
func friendlyBetween(a, b uint32, factsA, factsB EntityFacts) bool {
	neutralA, neutralB := factsA.Word&runtime.SpectatorBit != 0, factsB.Word&runtime.SpectatorBit != 0
	if neutralA || neutralB {
		return neutralA && neutralB
	}
	return !hostileBetween(a, b, factsA, factsB)
}

// Hostile answers HostileClass from the facts the match gives of an entity; settled is false when it cannot (relation).
func Hostile(cfg expr.Config, instance *runtime.Instance, facts func(uint32) (EntityFacts, bool)) (hostile, settled bool) {
	return relation(cfg, instance, facts, hostileBetween)
}

// Friendly answers FriendlyClass as Hostile does its class.
func Friendly(cfg expr.Config, instance *runtime.Instance, facts func(uint32) (EntityFacts, bool)) (friendly, settled bool) {
	return relation(cfg, instance, facts, friendlyBetween)
}

// hostile is Hostile with what the match tells the body of other entities.
func (w *BodyWorld) hostile(cfg expr.Config, instance *runtime.Instance) (bool, bool) {
	return Hostile(cfg, instance, w.FilterFacts)
}

// owner is the player whose entity it is, or the entity itself.
func (f EntityFacts) owner(entity uint32) uint32 {
	if f.Owner != 0 {
		return f.Owner
	}
	return entity
}

// wordOf gives the body's configured Filter when set. The match supplies the word for other entities
// and for bodies that have no configured Filter.
func (w *BodyWorld) wordOf(entity uint32) (uint64, bool) {
	if entity == w.body && w.Filter != 0 {
		return w.Filter, true
	}
	if w.FilterFacts == nil {
		return 0, false
	}
	facts, ok := w.FilterFacts(entity)
	return facts.Word, ok
}

var _ runtime.Tagger = (*BodyWorld)(nil)

// AddTags implements runtime.Tagger: a body's graph gives an entity target tags (an ApplyTargetTags state that begins, an add
// action), which the match keeps (Tags); nothing when it keeps none. After LeSqueed's vm-casc-parser commit 4976153d: the
// client's ApplyTargetTags is a generic state with no code of its own, and before, only the map objects' and the mode's worlds
// kept the tags, so a body's graph's tag (the Biotic Grenade's anti-heal 0x2FB, 0C72 n7) was never held on its target.
func (w *BodyWorld) AddTags(entity uint32, tags []uint64) {
	if w.Tags != nil {
		w.Tags.AddTags(entity, tags)
	}
}

// RemoveTags implements runtime.Tagger: the state that gave the tags ended, or a remove action took them.
func (w *BodyWorld) RemoveTags(entity uint32, tags []uint64) {
	if w.Tags != nil {
		w.Tags.RemoveTags(entity, tags)
	}
}

// FilterTagLists are a filter's three tag lists (any of, all of, none of), evaluated; false when a list is not tags.
func FilterTagLists(filter data.Object, eval func(any) expr.Value) ([3][]uint64, bool) {
	var out [3][]uint64
	_, lists, _, _ := runtime.FilterParts(filter)
	for i, list := range lists {
		if list == nil {
			continue
		}
		tags, ok := tagsOf(list, eval)
		if !ok {
			return [3][]uint64{}, false
		}
		out[i] = tags
	}
	return out, true
}

// TagsPass is the tag lists' test (tagsPass) for the callers outside the package: a sight ray's filter on a made entity.
func TagsPass(lists [3][]uint64, carried []uint64) bool { return tagsPass(lists, carried) }

// FilterTags are the tags a filter's any and all tag lists name (from main, query.markersFor: a search finds a marker by them
// alone); false when the filter names none or a list is not tags.
func FilterTags(filter data.Object, eval func(any) expr.Value) ([]uint64, bool) {
	_, lists, _, _ := runtime.FilterParts(filter)
	var out []uint64
	for _, list := range lists[:2] {
		if list == nil {
			continue
		}
		tags, ok := tagsOf(list, eval)
		if !ok {
			return nil, false
		}
		out = append(out, tags...)
	}
	return out, len(out) > 0
}

// deadBit is the filter word's dead bit (query.DeadBit).
const deadBit = 0x10

// AsksDead reports whether the filter (STUConfigVarFilter) explicitly handles a dead body: a search takes a dead candidate only
// for such a filter (query.Search), and so does a cast through the bodies (EntityStage's corpses). Resurrect
// requires the dead bit. Guardian Angel (006E n15 and n30 on PC and PS4) takes
// living allies or a downed ally whose CanResurrect passes the filter condition.
func AsksDead(filter data.Object) bool {
	if uint64(data.Int(filter[stuname.M_requiresBitmask]))&deadBit != 0 {
		return true
	}
	const canResurrect = 653
	condition := data.Obj(filter["m_condition"])
	expression := data.Obj(condition["m_expression"])
	for _, operand := range data.Lst(expression["m_dynamicVars"]) {
		if ref, ok := expr.Dynamic(operand); ok && ref.Scope == expr.InstanceScope && ref.ID == canResurrect {
			return true
		}
	}
	return false
}
