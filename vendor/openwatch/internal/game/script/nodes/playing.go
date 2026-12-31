// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"sort"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// PlayingAnim is the animation an entity's statescript plays now: the alias (m_anim m_animAlias) and the category
// (m_animCategory m_category) of the StateAnim (STUStatescriptStateAnim) of the component that is on and began last, and the
// component's blend-tree sets that may answer it, slot 3 first (as the hook's hand asks them, PosedNodeInWorld). The client
// reads a hard point in the skeleton's current pose (: a hard point on a bone, word +0x28
// not -1, is its local frame times the bone's matrix of the skeleton instance [model component +0x6F0] +0x28, PROVEN);
// which clip that pose is, the animation graph's choice from the playing aliases, is HYPOTHESIS: the last begun StateAnim's
// whose clip is a pose (match.entityPose). False when no StateAnim with an alias is on.
func PlayingAnim(c *runtime.Component) (alias, category uint64, sets []uint64, ok bool) {
	playing, sets := PlayingAnims(c)
	if len(playing) == 0 {
		return 0, 0, nil, false
	}
	return playing[0].Alias, playing[0].Category, sets, true
}

// Playing is a StateAnim that is on: its alias and category, and how far into its clip it is (seconds since it began, by its speed).
type Playing struct {
	Alias, Category uint64
	Seconds         float64
}

// PlayingAnims are the StateAnims of the component that are on, the last begun first (PlayingAnim), and its sets as PlayingAnim
// gives them: a delta clip plays over what is under it (match.entityPose), so more than the last one can pose a body.
func PlayingAnims(c *runtime.Component) (playing []Playing, sets []uint64) {
	if c == nil {
		return nil, nil
	}
	var begun []int
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active {
			continue
		}
		var p Playing
		if cfg := s.Node.Field(stuname.M_anim); cfg != nil {
			p.Alias = literalGUID(s, cfg, "m_animAlias")
		}
		if p.Alias == 0 {
			continue
		}
		if cfg := s.Node.Field(stuname.M_animCategory); cfg != nil {
			p.Category = literalGUID(s, cfg, "m_category")
		}
		speed := 1.0
		if cfg := s.Node.Field("m_speedScalar"); cfg != nil {
			speed = expr.ToFloat(s.Evaluate(cfg, false), 1)
		}
		p.Seconds = float64(s.Now()-s.Start) / 1000 * speed
		at := sort.SearchInts(begun, -s.Begun)
		begun = slices.Insert(begun, at, -s.Begun)
		playing = slices.Insert(playing, at, p)
	}
	if len(playing) == 0 {
		return nil, nil
	}
	for slot := 3; slot >= 0; slot-- {
		if set := c.AnimSets[slot]; set != 0 {
			sets = append(sets, set)
		}
	}
	return playing, sets
}

// PlayingClock is the last begun StateAnim's alias, how long ago it began and the time it plays its clip over (m_playOverDuration,
// else the clip's length: anim.OnEnter), both in ms; false when no StateAnim with an alias is on.
func PlayingClock(c *runtime.Component) (alias uint64, elapsedMS, playMS int, ok bool) {
	if c == nil {
		return 0, 0, 0, false
	}
	begun := -1
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active || s.Begun <= begun {
			continue
		}
		cfg := s.Node.Field(stuname.M_anim)
		if cfg == nil {
			continue
		}
		a := literalGUID(s, cfg, "m_animAlias")
		if a == 0 {
			continue
		}
		alias, elapsedMS, begun, ok = a, c.Now-s.Start, s.Begun, true
		playMS = 0
		if h, is := s.H.(*anim); is {
			playMS = h.playMS
		}
	}
	return alias, elapsedMS, playMS, ok
}

// PlayingClockEvaluates reports whether PlayingClock of the component may evaluate an expression, which can have effects
// (a variable read tells a watched run or feeds a link): an Anim state that is on has an m_anim with no literal m_animAlias
// (literalGUID evaluates it then). False: PlayingClock only reads.
func PlayingClockEvaluates(c *runtime.Component) bool {
	if c == nil {
		return false
	}
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active {
			continue
		}
		if cfg := s.Node.Field(stuname.M_anim); cfg != nil && data.GUID(data.Obj(cfg)["m_animAlias"]) == 0 {
			return true
		}
	}
	return false
}

// PlayingStart is where in its play the Anim state PlayingClock names began: m_startTime (+0x138 of the node, request +0x14),
// in seconds, or with fraction (m_startTimeIsUnitTime, the byte +0x1C0, request +0x36) a fraction of the play. CODE: the setup
// fills the play request; makes the clip's phase min(1, (start + elapsed) / duration), or elapsed / duration + start
// with the byte set (a start under 0 counts as 0; elapsed is the time the state has played, +0x348 ms). 0, false for none.
func PlayingStart(c *runtime.Component) (start float64, fraction bool) {
	if c == nil {
		return 0, false
	}
	begun := -1
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active || s.Begun <= begun {
			continue
		}
		cfg := s.Node.Field("m_anim")
		if cfg == nil || literalGUID(s, cfg, "m_animAlias") == 0 {
			continue
		}
		begun, start, fraction = s.Begun, 0, false
		if h, is := s.H.(*anim); is {
			start, fraction = max(h.start, 0), h.fraction
		}
	}
	return start, fraction
}

// PlayingMovesEntity reports whether the newest Anim state on that plays the alias plays its clip as the entity's animated mover (m_usage
// STUStatescriptAnimUsage_AnimatedMoverCtrl, about its m_anchorEntity): the clip's root track moves the entity, not its skeleton.
// DATA: the install's graphs have two such states, the escape dropship's landing and lift-off (0x146E n10, n13).
func PlayingMovesEntity(c *runtime.Component, alias uint64) bool {
	if c == nil {
		return false
	}
	begun, moves := -1, false
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active || s.Begun <= begun {
			continue
		}
		cfg := s.Node.Field("m_anim")
		if cfg == nil || alias == 0 || literalGUID(s, cfg, "m_animAlias") != alias {
			continue
		}
		begun = s.Begun
		moves = data.Str(data.Obj(s.Node.Field("m_usage"))["$"]) == "STUStatescriptAnimUsage_AnimatedMoverCtrl"
	}
	return moves
}

// additiveSlot is STUPlayAnimSlot ADDITIVE_ACTION: a clip played there is added to the pose of the others. CODE: the client's movement
// state has a layer for each slot (six), and its reader takes the fourth layer's alias for the parameter 0x91.
const additiveSlot = 3

// PlayingLayer is PlayingClock with the state's loop: for a looping Anim state (m_looping, which never ends on its own) playMS is
// its clip's length at its speed (0 when no set answers the alias) and loop is true. It leaves out the clips of the additive slot,
// which are no pose of their own: the escape dropship begins one (0x146E n14) over its lift-off.
func PlayingLayer(c *runtime.Component) (alias uint64, elapsedMS, playMS int, loop, ok bool) {
	if c == nil {
		return 0, 0, 0, false, false
	}
	begun := -1
	for _, s := range c.StatesOf("STUStatescriptStateAnim") {
		if !s.Active || s.Begun <= begun || data.Int(s.Node.Field("m_playAnimSlot")) == additiveSlot {
			continue
		}
		cfg := s.Node.Field("m_anim")
		if cfg == nil {
			continue
		}
		a := literalGUID(s, cfg, "m_animAlias")
		if a == 0 {
			continue
		}
		alias, elapsedMS, begun, ok = a, c.Now-s.Start, s.Begun, true
		playMS, loop = 0, false
		if h, is := s.H.(*anim); is {
			playMS = h.playMS
			if h.loop {
				playMS, loop = h.loopMS, true
			}
		}
	}
	return alias, elapsedMS, playMS, loop, ok
}

// StackCategory is the animation category the entity's stacks hold: the m_value of the last begun StateStack entry on whose
// value is an animation category (GUID type 0x028; Reinhardt's Barrier Field 0x95 n119 pushes 0x...CA on #1273 while held);
// 0 for none. HYPOTHESIS (hk9): the blend tree's category selectors (Reinhardt's set 0x44 alias 0x...80044099 n0, parameter
// 0x800000B5) read this category. CODE (hk10): the instance's parameter values
// are filled by from an override table first, then the
// movement getter, then; so the category
// 0xB5's selector meets must come from the override table; who writes it (the StateStack's #1273?) is not traced.
func StackCategory(c *runtime.Component) uint64 {
	if c == nil {
		return 0
	}
	begun, category := -1, uint64(0)
	for _, s := range c.StatesOfAny("stack classes", "STUStatescriptStateStack", stuname.STUStatescriptStateStackAnimParam) { // stack.go's two classes
		st, ok := s.H.(*stackState)
		if !ok || !s.Active || s.Begun <= begun {
			continue
		}
		if a, ok := st.value.(expr.Asset); ok && a.GUID>>52 == 0x028 {
			begun, category = s.Begun, a.GUID
		}
	}
	return category
}

// BaseSets are the entity's applied blend-tree sets, top slot first (PlayingAnim's order).
func BaseSets(c *runtime.Component) []uint64 {
	var sets []uint64
	if c == nil {
		return nil
	}
	for slot := 3; slot >= 0; slot-- {
		if set := c.AnimSets[slot]; set != 0 {
			sets = append(sets, set)
		}
	}
	return sets
}

// PoseCategoryOff says the entity's graphs pose its model by an animation category (a StateStack whose m_value is a category
// asset, GUID type 0x028) and none of those stacks is on: the model stands in its unposed (folded) form. DATA: Brigitte's
// barrier pet 0x2284 (graph 0x0EE4) is made with her ability 0x0EE3 n45's subgraph (n161 -> n8 Pet) at spawn and lives on;
// only its raised branch (n29 #40.id(13588) true) begins n33, a Stack of the category 0x...CA (the barrier hold, Reinhardt's
// category) on #1273 (0x4F9, remote-synced), while the lowered branch (n38 -> n69) sets 0x20F8 alone. Its one hit mesh is skinned
// to its bone 2756, posed by that animation. HYPOTHESIS (fx1c): the client's lowered pet stops no
// cast (the pet's clips are not read on the server, so the folded pose is taken as no shape at all).
func PoseCategoryOff(c *runtime.Component) bool {
	if c == nil {
		return false
	}
	declared := false
	for _, inst := range c.Instances() {
		for _, n := range categoryStacksOf(inst.Graph) {
			declared = true
			if s := inst.NodeState(n); s != nil && s.Active {
				return false
			}
		}
	}
	return declared
}

// categoryStacks are, by graph, its Stack states of a constant animation category: a cast asks PoseCategoryOff of every made entity
// and the graphs do not change. A sync.Map, as the matches running at the same time share the graphs.
var categoryStacks sync.Map // *graph.Graph -> []*graph.Node

func categoryStacksOf(g *graph.Graph) []*graph.Node {
	if found, ok := categoryStacks.Load(g); ok {
		return found.([]*graph.Node)
	}
	var stacks []*graph.Node
	for _, n := range g.Nodes {
		if n.Class == stackClass && n.State != graph.NoState && categoryValue(n.Fields["m_value"]) {
			stacks = append(stacks, n)
		}
	}
	categoryStacks.Store(g, stacks)
	return stacks
}

// stackClass is the StateStack's node class (stack.go).
const stackClass = "STUStatescriptStateStack"

// categoryValue says a node's m_value config is a constant animation category (an asset of GUID type 0x028).
func categoryValue(v any) bool {
	o, ok := v.(data.Object)
	if !ok {
		return false
	}
	for _, f := range o {
		if g := data.GUID(f); g != 0 && g>>52 == 0x028 {
			return true
		}
	}
	return false
}
