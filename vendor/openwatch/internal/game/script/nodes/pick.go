// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// How a graph picks an entity, as the spawn manager 0C8F picks a respawn point: FindEntities (STUStatescriptStateFindEntities)
// keeps a list of the entities that fit, PickEntity (STUStatescriptStateArrayPicker) takes one of a list.
//
// FindEntities' begin 0xd3fe50 only subscribes to the frame's update. The update 0xd3fe60 empties m_out_Entities and fills it
// again, so the list follows the tags (a phase change gives a team's spawns another tag). Each of the three lists is a tag or a
// list of tags, gathered without repeats by 0xd4e9a0: m_acceptTargetTags (+0xf0, any), m_requireTargetTags (+0xf8, all) and
// m_rejectTargetTags (+0x100, none). An entity passes the test 0xdb5310 when the
// "any" list is empty or the entity has one of its tags, and it has every tag of the "all" list, and none of the "none" list.
// After the tag search (0xdb3850), the update (0xd3fe60) applies m_filter at +0x108 to each result through component vt+0x150.
// Without tags it starts with the world's entities and applies the same filter. The C++ server's documents name
// m_requireTargetTags a count; the client reads it as the "all" list. A world with no tagged entities (a hero's body) runs the
// state as a plain one.

// TagFilter is the three tag lists of a search.
type TagFilter struct {
	Any, All, None []uint64
}

// Passes reports whether an entity with these tags passes the lists.
func (f TagFilter) Passes(tags []uint64) bool {
	has := func(tag uint64) bool { return slices.Contains(tags, tag) }
	if len(f.Any) > 0 && !slices.ContainsFunc(f.Any, has) {
		return false
	}
	for _, tag := range f.All {
		if !has(tag) {
			return false
		}
	}
	return !slices.ContainsFunc(f.None, has)
}

// TaggedWorld is a world that finds its entities by their tags.
type TaggedWorld interface {
	// TaggedEntities are the entities that pass the filter, in the world's order.
	TaggedEntities(f TagFilter) []uint32
}

func registerPick(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &bridge{runtime.Base{State: s}} }, stuname.STUStatescriptStateBridge)
	r.State(func(s *runtime.State) runtime.Hooks { return &findEntities{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateFindEntities)
	r.State(func(s *runtime.State) runtime.Hooks { return &pickEntity{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateArrayPicker)
}

// findEntities is FindEntities, in a TaggedWorld.
type findEntities struct {
	runtime.Base
	found []uint32 // the list this activation wrote last; nil: none yet
}

func (f *findEntities) OnEnter() {
	f.found = nil
	if _, ok := f.Inst.Comp.World.(TaggedWorld); ok {
		f.refresh()
		f.Ticks()
	}
}

func (f *findEntities) Tick() {
	f.refresh()
	f.Base.Tick()
}

// refresh searches again and writes the list when it is another one than before; the first of an activation is written even
// when it is empty.
func (f *findEntities) refresh() {
	world, ok := f.Inst.Comp.World.(TaggedWorld)
	if !ok {
		return
	}
	tags := TagFilter{Any: tagsOf(f.State, stuname.M_acceptTargetTags), All: tagsOf(f.State, stuname.M_requireTargetTags), None: tagsOf(f.State, stuname.M_rejectTargetTags)}
	hasTags := len(tags.Any) > 0 || len(tags.All) > 0 || len(tags.None) > 0
	var found []uint32
	listed := false
	if filter, ok := f.Field("m_filter").(data.Object); ok {
		if lister, ok := world.(EntityLister); ok {
			if matches, ok := lister.ListEntities(f.Inst, tags, hasTags, filter); ok {
				found, listed = matches, true
			}
		}
	}
	if !listed && hasTags {
		found = world.TaggedEntities(tags)
	}
	if f.found != nil && slices.Equal(found, f.found) {
		return
	}
	if found == nil {
		found = []uint32{}
	}
	f.found = found
	if target, ok := expr.Lvalue(f.Field(stuname.M_out_Entities)); ok {
		f.Inst.Write(target, true, entityArray(found))
	}
}

// tagsOf are the tags a field names, each once: a tag, or a list of them.
func tagsOf(s *runtime.State, field string) []uint64 {
	value := s.EvalField(field, false)
	items, isList := value.(expr.Array)
	if !isList {
		items = expr.Array{value}
	}
	var tags []uint64
	for _, item := range items {
		if tag, ok := item.(expr.Asset); ok && tag.GUID != 0 && !slices.Contains(tags, tag.GUID) {
			tags = append(tags, tag.GUID)
		}
	}
	return tags
}

// pickEntity is PickEntity: each link into its m_pick plug takes one candidate of m_array at random and puts it in
// m_out_PickedValue, passing over the ones it took in the last m_timeBeforeIndexCanBePickedAgain seconds (3 s in both states of
// 0C8F). The client's enter 0xd43000 only empties that memory (+0x1c8 = 0), the plug handler is 0xd43010 (vt+0x198) and the pick
// 0xd4f130, with the memory at +0x1c0 as a list of {index, time}.
type pickEntity struct {
	runtime.Base
	recent []recentPick
}

// recentPick is a remembered pick: the candidate's place in the list and when (ms) it was taken.
type recentPick struct{ index, at int }

func (p *pickEntity) OnEnter() { p.recent = nil }

// PlugEnter: the pick plug is an STUStatescriptInputPlugExecute, which begins nothing.
func (p *pickEntity) PlugEnter(inputPath string) bool {
	if inputPath != stuname.M_pick {
		return p.Base.PlugEnter(inputPath)
	}
	if p.Active {
		p.pick()
	}
	return true
}

func (p *pickEntity) pick() {
	memory := 0 // ms a pick is remembered
	if seconds := p.EvalField(stuname.M_timeBeforeIndexCanBePickedAgain, false); seconds != nil {
		memory = secondsToMS(seconds)
	}
	now := p.Now()
	oldest, age := 0, 0
	for i := len(p.recent) - 1; i >= 0; i-- {
		switch since := now - p.recent[i].at; {
		case since > memory:
			p.recent = slices.Delete(p.recent, i, i+1)
		case since >= age:
			oldest, age = i, since
		}
	}
	candidates, isList := p.EvalFieldRef(stuname.M_array, false).(expr.Array)
	if !isList {
		if single := p.EvalFieldRef(stuname.M_array, false); single != nil {
			candidates = expr.Array{single}
		}
	}
	give := func(value expr.Value) {
		if target, ok := expr.Lvalue(p.Field(stuname.M_out_PickedValue)); ok {
			p.Inst.Write(target, true, value)
		}
		p.Inst.Follow(p.Node, stuname.M_onPick, p.State)
	}
	n := len(candidates)
	if n == 0 {
		give(nil)
		return
	}
	if len(p.recent) >= n && oldest < len(p.recent) { // all are remembered: the oldest pick may come again
		p.recent = slices.Delete(p.recent, oldest, oldest+1)
	}
	index := p.Inst.Context(nil).Rand().IntRange(0, n-1)
	for step := range n {
		if at := (index + step) % n; p.remembered(at) < 0 {
			index = at
			break
		}
	}
	if memory > 0 {
		if i := p.remembered(index); i >= 0 {
			p.recent[i].at = now
		} else {
			p.recent = append(p.recent, recentPick{index, now})
		}
	}
	give(candidates[index])
}

// remembered is where the memory holds a candidate's index, -1 when it does not.
func (p *pickEntity) remembered(index int) int {
	return slices.IndexFunc(p.recent, func(r recentPick) bool { return r.index == index })
}

// bridge is STUStatescriptStateBridge: while it is on, a link into m_inPlug goes on out of m_outPlug (vt+0x198 = 0x1b97e10,
// PassInputWhileBegun; the out plug is the member 8C4782E9). Off, it stops there; neither begins the state.
type bridge struct{ runtime.Base }

func (b *bridge) PlugEnter(inputPath string) bool {
	if inputPath != "m_inPlug" {
		return b.Base.PlugEnter(inputPath)
	}
	if b.Active {
		b.Inst.Follow(b.Node, "m_outPlug", b.State)
	}
	return true
}
