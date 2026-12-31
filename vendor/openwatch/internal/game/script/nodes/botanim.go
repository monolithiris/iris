// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// The GUID types (bits 52 up) the bot animation resolver checks: an animation alias (0x0C8, stock +1 ==
// 0x14) and an animation category (0x028, +1 == 0x15).
const (
	botAnimAliasType    = 0x0C8
	botAnimCategoryType = 0x028
)

// The tag ids the stock resolvers ask.
const (
	botAnimCategoryTag = 10644
	botAnimHeightTag   = 10645
)

// The tag ids STUStatescriptActionFindAnimation_SearchMode_HitReaction's resolver asks: the exact tags 9692 (the hit category), 9701 / 9702 (its m_startStanceCategory /
// m_endStanceCategory) and the range tags 9689 (the direction m_damageVectorWS points, in the entity's frame), 9619 (the direction the entity
// moves in its frame) and 13473 (its speed).
const (
	botAnimHitCategoryTag = 9692
	botAnimFirstTag       = 9701
	botAnimSecondTag      = 9702
	botAnimDirectionTag   = 9689
	botAnimMoveTag        = 9619
	botAnimSpeedTag       = 13473
)

// botAnimHitCategories are 's seven categories and the weight each listed id adds to
// its category; the first category of the highest sum wins, and no weight leaves none.
var botAnimHitCategories = [7]struct {
	category uint64
	weight   int
}{{guidname.AnimCategoryHitRight, 1}, {guidname.AnimCategoryHitLeft, 1}, {guidname.AnimCategoryHitLeftArm, 2}, {guidname.AnimCategoryHitRightArm, 2},
	{guidname.AnimCategoryHitLeftLeg, 2}, {guidname.AnimCategoryHitRightLeg, 2}, {guidname.AnimCategoryHitHeavy, 8}}

// botAnimHitCategory is: the category of an 0x0DA id (a switch of 34 cases), 0x028:20D for any other (0 included).
// 0DA:01, 02, 05 and 06 are on no model of the 1.74 install: they share the legs' categories, and their names say only that.
func botAnimHitCategory(id uint64) uint64 {
	switch id {
	case guidname.HitPartRightLeg01, guidname.HitPartRightLeg05, guidname.HitPartRightLeg:
		return guidname.AnimCategoryHitRightLeg
	case guidname.HitPartLeftLeg02, guidname.HitPartLeftLeg06, guidname.HitPartLeftLeg:
		return guidname.AnimCategoryHitLeftLeg
	case guidname.HitPartRightArm:
		return guidname.AnimCategoryHitRightArm
	case guidname.HitPartLeftArm:
		return guidname.AnimCategoryHitLeftArm
	case guidname.HitPartHead:
		return guidname.AnimCategoryHitHeavy
	case guidname.HitPartRightBack, guidname.HitPartRightFront:
		return guidname.AnimCategoryHitRight
	case guidname.HitPartLeftBack, guidname.HitPartLeftFront:
		return guidname.AnimCategoryHitLeft
	}
	return guidname.AnimCategoryHitReaction
}

// The thresholds of: a squared length past botAnimTiny has a direction, a squared speed past
// botAnimMoving counts as moving; botAnimDegrees is (180 / pi in float32).
const (
	botAnimTiny    = float32(1.1920929e-4) // 0x38FA0000
	botAnimMoving  = float32(0.25)
	botAnimDegrees = float32(57.29578)
)

// playBotAnimation is STUStatescriptActionFindAnimation "Play a bot animation" (scriptedit), an action of the PvE enemy bodies' graphs (0E20 0E54 0E62
// 0EA4 0F65 0F68 0F8E 13FB 14D1 1CB7). The client's exec slot is the shared empty function: the server resolves the animation
// and writes it for the graph's next StateAnim (0xE54 n41 writes #9687, n42 asks #9687 != AnimAlias(), n40 plays m_anim =
// #9687 under the category #10162).
//
// CODE: the spec m_searchMode (+0xA0) is resolved by its class into
// {alias, category, entry}; the alias goes to m_out_AnimAlias (+0xC0) and the category to m_out_AnimCategory (+0xC8), both always written
// (an empty asset when nothing resolves).
// - STUStatescriptActionFindAnimation_SearchMode_AnimAlias: its +0x8 (m_animAlias) evaluated, kept only as an alias; the
// sets are asked slot 3 first and the first that lists the alias gives the one
// candidate: that alias, with the first entry of the set's tagged table (animset.Tagged, +0x118) for it.
// - STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance: the query asks every set (slot 3
// down to 0, every answer kept) for the tagged entries with the exact tags {its +0x8 m_performanceID (the request's identifier),
// any} and {10644, its +0x10 m_spawnAnimCategory (a category)} and the range tag {10645, the height from its +0x18 m_spawnPosWS to its
// +0x20 m_targetPosWS (y)}; each candidate scores + and only the best stay
// (walked from the last; a lower one is swapped out by the last).
// - STUStatescriptActionFindAnimation_SearchMode_HitReaction: the same query with the
// exact tags {its +0x8 m_reactID (the request), any}, {9692, the hit category}, {9701, its +0x20 m_startStanceCategory} and {9702,
// its +0x28 m_endStanceCategory} and the range tags {9689, the direction} while m_damageVectorWS points
// somewhere, {9619, the move direction} and {13473, the speed} while the entity has a movement component (28). The
// direction: m_damageVectorWS (+0x10) flattened (x, 0, z), negated, turned into the entity's frame (the inverse of its world
// rotation), atan2f(x, z) * 57.29578 (0 when its x and z are tiny). The move direction and the speed: the movement's
// velocity in its frame the same way and its length, both 0 unless the squared speed is past 0.25. The
// hit category: every id of the list m_hitPartLabels (+0x18; a single value is a list of one) mapped by adds its
// category's weight (botAnimHitCategories), the first of the highest sum wins; none: 0x205 when the direction's x in the
// frame is positive, else 0x206; no m_hitPartLabels at all: of nothing, 0x20D. Each candidate scores (9702 exact << 7) +
// 96 * (9701 exact) + (9692 exact << 6) + (9619 range << 7) + (13473 range << 6) + (9689 range << 4), the ranges at the
// values above (0 for one not asked), and only the best stay as for STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance. Its m_target (+0x30, an entity
// the world's table holds replaces the instance's entity) is unset in every node (DATA) and the server answers no other
// entity's sets: the instance's entity. HYPOTHESIS (s18-bot-anim-movement): every entity the world answers a velocity for
// has the movement component (the node runs on PvE bodies only).
//
// m_overrideForEntityDef (+0xB0, only F8E n2): an entity definition; walks its component map for
// the first STUModelComponent and loads the set it names (+0x28 of the component);
// the resolvers then ask that set alone, and with no such set the spec is
// dropped. HYPOTHESIS (s18-bot-anim-definition-set): that set is
// the component's m_animBlendTreeSet (graph.Store.ModelBlendSet; the runtime component's +0x28 is not the schema's +0x8, but
// what the query reads of the asset, +0x118 and +0x198, are a set's).
//
// then takes candidate m_randomSeed (evaluated) mod count when there are several, else the first; the category is the
// entry's exact tag 0x2994 (10644), else m_opt_AnimCategory when that is a category. With a chosen entry, each m_out_Metadata
// item (STUStatescriptActionFindAnimation_OutputMetaData) whose m_id (low 32 bits) is one of the entry's exact ids gets the category its word names (0 for none),
// else one of its range ids gets the range in seconds (int16 / 64): a float for a range of one value, else the vector (low,
// high, 0); an id the entry has neither way is not written. When any of m_out_AnimDuration (+0xD0),
// m_out_StartMainPosMS (+0xD8), m_out_EndMainPosMS (+0xE0) is set, fills the clip facts of the alias under the category:
// the first clip node the set's tree plays (its STUAnimGameData_AnimationData: m_animDuration, the length, goes to m_out_AnimDuration) and
// the first and last vectors of a 0x110-byte record of that node to m_out_StartMainPosMS / m_out_EndMainPosMS; all zero with no alias.
// HYPOTHESIS (s18-bot-anim-clip): the clip node finds is the clip animset.Set.ClipAt resolves (no parameters held).
// OPEN: the 0x110-byte record: with an alias the two vectors are not
// written.
// HYPOTHESIS (s17-bot-anim-alias): the animation component's four sets are the component's AnimSets (slot 0 the model's own
// set), as for the Anim state's length; refuted by a body whose StateAnim plays an alias its applied sets do not list after
// this node.
func playBotAnimation(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	var cands []botAnimCandidate
	if spec := data.Obj(node.Fields["m_searchMode"]); spec != nil {
		sets, ok := botAnimSets(inst), true
		if def := node.Fields["m_overrideForEntityDef"]; def != nil {
			// an id of 0 (or a var that gives none) keeps the entity's sets
			if definition := botAnimGUID(inst.Evaluate(def, caller)); definition != 0 {
				sets, ok = botAnimDefinitionSet(inst, definition)
			}
		}
		if ok {
			switch data.Str(spec["$"]) {
			case "STUStatescriptActionFindAnimation_SearchMode_AnimAlias":
				cands = botAnimByAlias(inst, sets, spec, caller)
			case "STUStatescriptActionFindAnimation_SearchMode_HitReaction":
				cands = botAnimByDirection(inst, sets, spec, caller)
			case "STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance":
				cands = botAnimByHeight(inst, sets, spec, caller)
			}
		}
	}
	var pick botAnimCandidate
	if len(cands) > 0 {
		i := 0
		if cfg := node.Fields["m_randomSeed"]; len(cands) > 1 && cfg != nil {
			if v := expr.Int(inst.Evaluate(cfg, caller)); v != 0 {
				i = v % len(cands)
				if i < 0 {
					i += len(cands)
				}
			}
		}
		pick = cands[i]
	}
	category := uint64(0)
	if pick.entry != nil {
		category = pick.entry.Category(botAnimCategoryTag)
	}
	if cfg := node.Fields["m_opt_AnimCategory"]; category == 0 && cfg != nil {
		if g := assetOf(inst.Evaluate(cfg, caller)); g>>52 == botAnimCategoryType {
			category = g
		}
	}
	if target, ok := expr.Lvalue(node.Fields["m_out_AnimAlias"]); ok {
		inst.Write(target, true, expr.Asset{GUID: pick.alias})
	}
	if target, ok := expr.Lvalue(node.Fields["m_out_AnimCategory"]); ok {
		inst.Write(target, true, expr.Asset{GUID: category})
	}
	if pick.entry != nil {
		for _, item := range data.Lst(node.Fields["m_out_Metadata"]) {
			o := data.Obj(item)
			if v, ok := botAnimTagValue(pick.entry, uint32(data.GUID(o["m_id"]))); ok {
				if target, ok := expr.Lvalue(o["m_out"]); ok {
					inst.Write(target, true, v)
				}
			}
		}
	}
	botAnimClipFacts(inst, node, pick, category)
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// botAnimTagValue is what a chosen entry holds under a tag id for an m_out_Metadata item: the category of an
// exact tag, else the seconds of a range tag (one float for an even range, else (low, high, 0)); false for neither.
func botAnimTagValue(e *animset.Tagged, id uint32) (expr.Value, bool) {
	if i := slices.Index(e.ExactIDs, id); i >= 0 {
		return expr.Asset{GUID: e.Category(id)}, true
	}
	i := slices.Index(e.RangeIDs, id)
	if i < 0 {
		return nil, false
	}
	var r uint32
	if i < len(e.Ranges) {
		r = e.Ranges[i]
	}
	lo, hi := int16(r), int16(r>>16)
	if lo == hi {
		return float64(float32(lo) * 0.015625), true
	}
	return expr.Vec3{X: float64(float32(min(lo, hi)) * 0.015625), Y: float64(float32(max(lo, hi)) * 0.015625)}, true
}

// botAnimClipFacts writes 's clip facts when the node asks any: m_out_AnimDuration the length of the clip the alias plays under
// the category in the candidate's set, and m_out_StartMainPosMS / m_out_EndMainPosMS the zero vector with no alias (OPEN with one: not written).
func botAnimClipFacts(inst *runtime.Instance, node *graph.Node, pick botAnimCandidate, category uint64) {
	length, vectors := node.Fields["m_out_AnimDuration"], [2]any{node.Fields["m_out_StartMainPosMS"], node.Fields["m_out_EndMainPosMS"]}
	if length == nil && vectors[0] == nil && vectors[1] == nil {
		return
	}
	seconds := float32(0)
	if pick.alias != 0 && pick.set != nil {
		if clip, ok := pick.set.ClipAt(pick.alias, category, nil); ok {
			seconds = pick.set.Seconds[clip]
		}
	}
	if target, ok := expr.Lvalue(length); ok {
		inst.Write(target, true, float64(seconds))
	}
	if pick.alias != 0 {
		return
	}
	for _, cfg := range vectors {
		if target, ok := expr.Lvalue(cfg); ok {
			inst.Write(target, true, expr.Vec3{})
		}
	}
}

// botAnimCandidate is an alias a resolver found, the tagged entry behind it (nil for none) and the set that answered.
type botAnimCandidate struct {
	alias uint64
	entry *animset.Tagged
	set   *animset.Set
}

// botAnimSets are the entity's blend-tree sets, slot 3 first.
func botAnimSets(inst *runtime.Instance) []*animset.Set {
	graphs := inst.Comp.Graphs()
	if graphs == nil {
		return nil
	}
	var out []*animset.Set
	for slot := 3; slot >= 0; slot-- {
		if set := inst.Comp.AnimSets[slot]; set != 0 {
			if s := graphs.BlendSet(set); s != nil {
				out = append(out, s)
			}
		}
	}
	return out
}

// botAnimDefinitionSet is the set of m_overrideForEntityDef's definition (its model component's); false when it names none the data has.
func botAnimDefinitionSet(inst *runtime.Instance, definition uint64) ([]*animset.Set, bool) {
	graphs := inst.Comp.Graphs()
	if graphs == nil || definition == 0 {
		return nil, false
	}
	s := graphs.BlendSet(graphs.ModelBlendSet(definition))
	if s == nil {
		return nil, false
	}
	return []*animset.Set{s}, true
}

// botAnimByAlias is the candidate of an STUStatescriptActionFindAnimation_SearchMode_AnimAlias spec: its alias, from the first set that lists it.
func botAnimByAlias(inst *runtime.Instance, sets []*animset.Set, spec data.Object, caller *runtime.State) []botAnimCandidate {
	alias := assetOf(inst.Evaluate(spec["m_animAlias"], caller))
	if alias>>52 != botAnimAliasType {
		return nil
	}
	for _, s := range sets {
		if !slices.Contains(s.Aliases, alias) {
			continue
		}
		c := botAnimCandidate{alias: alias, set: s}
		for k := range s.Tagged {
			if s.Tagged[k].Alias == alias {
				c.entry = &s.Tagged[k]
				break
			}
		}
		return []botAnimCandidate{c}
	}
	return nil
}

// botAnimQuery asks every set for the tagged entries and keeps the best scored, walked from the last as and
// do: a higher score drops what was kept after it, a lower one is swapped out by the last.
func botAnimQuery(sets []*animset.Set, exact []animset.Exact, within []animset.Within,
	score func(*animset.Set, *animset.Tagged) int) []botAnimCandidate {
	var list []botAnimCandidate
	for _, s := range sets {
		for _, e := range s.Query(exact, within) {
			list = append(list, botAnimCandidate{alias: e.Alias, entry: e, set: s})
		}
	}
	best := -1
	for i := len(list) - 1; i >= 0; i-- {
		c := list[i]
		switch v := score(c.set, c.entry); {
		case v > best:
			best = v
			list = list[:i+1]
		case v < best:
			last := len(list) - 1
			list[i] = list[last]
			list = list[:last]
		}
	}
	return list
}

// botAnimByHeight are the best candidates of an STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance spec: the tagged entries of every set that carry the
// request's identifier and the category tag (counting as the spec's category) and whose height range holds the height.
func botAnimByHeight(inst *runtime.Instance, sets []*animset.Set, spec data.Object, caller *runtime.State) []botAnimCandidate {
	request := botAnimID(inst.Evaluate(spec["m_performanceID"], caller))
	if request == 0 {
		return nil
	}
	category := assetOf(inst.Evaluate(spec["m_spawnAnimCategory"], caller))
	from, _ := inst.Evaluate(spec["m_spawnPosWS"], caller).(expr.Vec3)
	to, _ := inst.Evaluate(spec["m_targetPosWS"], caller).(expr.Vec3)
	height := float32(to.Y) - float32(from.Y)
	exact := []animset.Exact{{ID: request}, {ID: botAnimCategoryTag, Value: category}}
	within := []animset.Within{{ID: botAnimHeightTag, X: height}}
	return botAnimQuery(sets, exact, within, func(s *animset.Set, e *animset.Tagged) int {
		return s.RangeScore(e, botAnimHeightTag, height)<<6 + s.ExactScore(e, botAnimCategoryTag, category)<<6
	})
}

// botAnimByDirection are the best candidates of an STUStatescriptActionFindAnimation_SearchMode_HitReaction spec.
func botAnimByDirection(inst *runtime.Instance, sets []*animset.Set, spec data.Object, caller *runtime.State) []botAnimCandidate {
	request := botAnimID(inst.Evaluate(spec["m_reactID"], caller))
	if request == 0 {
		return nil
	}
	entity := inst.Comp.Entity
	yaw := botAnimYaw(inst, entity)
	var within []animset.Within
	var local [3]float32 // the direction in the entity's frame, zero when it points nowhere
	var direction, moving, speed float32
	v, _ := inst.Evaluate(spec["m_damageVectorWS"], caller).(expr.Vec3) // , the zero vector by default
	if flat := [3]float32{float32(v.X), 0, float32(v.Z)}; flat[0]*flat[0]+flat[2]*flat[2] > botAnimTiny {
		local = botAnimToFrame([3]float32{-flat[0], 0, -flat[2]}, yaw)
		direction = botAnimAngle(local)
		within = append(within, animset.Within{ID: botAnimDirectionTag, X: direction})
	}
	if velocity, ok := botAnimVelocity(inst, entity); ok {
		v := [3]float32{float32(velocity.X), float32(velocity.Y), float32(velocity.Z)}
		if sq := v[0]*v[0] + v[1]*v[1] + v[2]*v[2]; sq > botAnimMoving {
			moving = botAnimAngle(botAnimToFrame(v, yaw))
			speed = float32(math.Sqrt(float64(sq)))
		}
		within = append(within, animset.Within{ID: botAnimMoveTag, X: moving}, animset.Within{ID: botAnimSpeedTag, X: speed})
	}
	hit := botAnimHitCategory(0) // m_hitPartLabels unset: fails and maps nothing to 0x20D
	if cfg := spec["m_hitPartLabels"]; cfg != nil {
		value := inst.EvaluateRef(cfg, caller) // : the var's vt+0x28 read, a list whole
		items, isList := value.(expr.Array)
		if !isList {
			items = expr.Array{value}
		}
		var sums [len(botAnimHitCategories)]int
		for _, item := range items {
			c := botAnimHitCategory(botAnimGUID(item))
			for k, h := range botAnimHitCategories {
				if c == h.category {
					sums[k] += h.weight
				}
			}
		}
		hit = 0
		for k, best := 0, 0; k < len(sums); k++ {
			if sums[k] > best {
				best, hit = sums[k], botAnimHitCategories[k].category
			}
		}
		if hit == 0 {
			hit = guidname.AnimCategoryHitLeft
			if local[0] > 0 {
				hit = guidname.AnimCategoryHitRight
			}
		}
	}
	first := assetOf(inst.Evaluate(spec["m_startStanceCategory"], caller))
	second := assetOf(inst.Evaluate(spec["m_endStanceCategory"], caller))
	exact := []animset.Exact{{ID: request}, {ID: botAnimHitCategoryTag, Value: hit}, {ID: botAnimFirstTag, Value: first},
		{ID: botAnimSecondTag, Value: second}}
	return botAnimQuery(sets, exact, within, func(s *animset.Set, e *animset.Tagged) int {
		return s.ExactScore(e, botAnimSecondTag, second)<<7 + 96*s.ExactScore(e, botAnimFirstTag, first) +
			s.ExactScore(e, botAnimHitCategoryTag, hit)<<6 + s.RangeScore(e, botAnimMoveTag, moving)<<7 +
			s.RangeScore(e, botAnimSpeedTag, speed)<<6 + s.RangeScore(e, botAnimDirectionTag, direction)<<4
	})
}

// botAnimYaw is the entity's facing in radians (the world's STUConfigVarGetEntityYaw answer, degrees), 0 when the world gives none.
func botAnimYaw(inst *runtime.Instance, entity uint32) float64 {
	if w, ok := inst.Comp.World.(runtime.Asked); ok && w.Asks() {
		if v, ok := w.Fact("STUConfigVarGetEntityYaw", entity, nil, inst); ok && v != nil {
			return expr.Float(v) * math.Pi / 180
		}
	}
	return 0
}

// botAnimVelocity is the entity's velocity as the world answers it (expr.VelocityClass); false when the world answers none.
func botAnimVelocity(inst *runtime.Instance, entity uint32) (expr.Vec3, bool) {
	if w, ok := inst.Comp.World.(runtime.Asked); ok && w.Asks() {
		if v, ok := w.Fact(expr.VelocityClass, entity, nil, inst); ok {
			if v3, ok := v.(expr.Vec3); ok {
				return v3, true
			}
		}
	}
	return expr.Vec3{}, false
}

// botAnimToFrame turns a world vector into the frame of an entity that faces yaw (forward (sin yaw, 0, cos yaw)): the inverse
// of its rotation, as applies the conjugate quaternion.
func botAnimToFrame(v [3]float32, yaw float64) [3]float32 {
	s, c := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	return [3]float32{v[0]*c - v[2]*s, v[1], v[0]*s + v[2]*c}
}

// botAnimAngle is a frame vector's angle about up, atan2f(x, z) * 57.29578, 0 when its x and z are tiny.
func botAnimAngle(v [3]float32) float32 {
	if v[0]*v[0]+v[2]*v[2] <= botAnimTiny {
		return 0
	}
	return float32(math.Atan2(float64(v[0]), float64(v[2]))) * botAnimDegrees
}

// botAnimGUID is a value's id as reads it: an asset's GUID, a list's first item's, else 0.
func botAnimGUID(v expr.Value) uint64 {
	switch x := v.(type) {
	case expr.Asset:
		return x.GUID
	case expr.Array:
		if len(x) > 0 {
			return botAnimGUID(x[0])
		}
	}
	return 0
}

// botAnimID is the low 32 bits of a value as the resolver's hands it: an asset's GUID or an integer.
func botAnimID(v expr.Value) uint32 {
	if a, ok := v.(expr.Asset); ok {
		return uint32(a.GUID)
	}
	return uint32(expr.Int(v))
}

func registerBotAnimation(r *runtime.Registry) {
	r.Handler(playBotAnimation, "STUStatescriptActionFindAnimation")
}
