// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// HeroFilterWorld is a world whose hero select asks the "Filter categories" states (heroselect.FilterClass) that are on for an
// entity (its component 74's list): SetHeroFilter adds the state or gives it new lists, and a nil filter takes it off.
type HeroFilterWorld interface {
	SetHeroFilter(entity uint32, key *runtime.State, f *heroselect.Filter)
}

func registerHeroFilter(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &heroFilter{Base: runtime.Base{State: s}} }, heroselect.FilterClass)
	r.Handler(heroSwitchTrainingComplete, "STUStatescriptActionHeroSelectTrainingComplete")
}

func heroSwitchTrainingComplete(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if w, ok := inst.Comp.World.(interface{ CompleteHeroSwitchTraining() }); ok {
		w.CompleteHeroSwitchTraining()
	}
	return noOp(inst, node, caller)
}

// heroFilter is heroselect.FilterClass: the begin (an enter: a state that is on is on the list once) puts the state on its entity's list with empty lists and keeps it ticking,
// every tick builds the four lists again, the end takes it off.
type heroFilter struct {
	runtime.Base
	entity  uint32             // the entity whose list holds the state; 0: none
	recheck runtime.Recheck    // the last Tick's reads of the lists
	filter  *heroselect.Filter // the filter they gave
}

var _ runtime.Releaser = (*heroFilter)(nil)

func (h *heroFilter) OnEnter() {
	h.off()
	h.recheck.Forget()
	world, ok := h.Inst.Comp.World.(HeroFilterWorld)
	if !ok || !expr.ValidEntity(h.Inst.Comp.Entity) {
		return
	}
	h.entity = h.Inst.Comp.Entity
	world.SetHeroFilter(h.entity, h.State, &heroselect.Filter{})
	h.Ticks()
}

func (h *heroFilter) Tick() {
	if h.entity == 0 {
		return
	}
	if world, ok := h.Inst.Comp.World.(HeroFilterWorld); ok {
		// the lists, evaluated again only when a read of the last evaluation answers otherwise (runtime.Recheck); nothing
		// changes a filter given to the list
		if !h.recheck.Same(h.State) {
			h.recheck.Record(h.State, func() {
				h.filter = &heroselect.Filter{
					Allow:           h.ids(heroselect.FieldAllow, heroselect.FieldAllowCount),
					Block:           h.ids(heroselect.FieldBlock, heroselect.FieldBlockCount),
					Only:            h.ids(heroselect.FieldOnly, heroselect.FieldOnlyCount),
					BlockCategories: h.ids(heroselect.FieldBlockCategories, heroselect.FieldBlockCatCount),
				}
			})
		}
		world.SetHeroFilter(h.entity, h.State, h.filter)
	}
}

// ids is one list: every item of the list config var (walked whole, EvaluateRef), id 0 left out, cut to the ids that occur at
// least as often as the count field says (an int, 1 when it has no value).
func (h *heroFilter) ids(list, count string) []uint64 {
	var out []uint64
	if cfg := h.Field(list); cfg != nil {
		for _, id := range expr.Tags(h.EvaluateRef(cfg, false)) {
			if id != 0 {
				out = append(out, id)
			}
		}
	}
	n := 1
	if cfg := h.Field(count); cfg != nil {
		n = expr.ToInt(h.Evaluate(cfg, false), 1)
	}
	return heroselect.KeepRepeated(out, n)
}

func (h *heroFilter) OnEnd(finished bool) { h.off() }

// Release implements runtime.Releaser: a statescript that runs no more filters nothing.
func (h *heroFilter) Release() { h.off() }

func (h *heroFilter) off() {
	if h.entity == 0 {
		return
	}
	entity := h.entity
	h.entity = 0
	if world, ok := h.Inst.Comp.World.(HeroFilterWorld); ok {
		world.SetHeroFilter(entity, h.State, nil)
	}
}
