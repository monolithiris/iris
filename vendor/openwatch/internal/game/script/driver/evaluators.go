// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The evaluators of an entity's team (0xceedc0) and of an entity filter (0xcf4340), and what goes with them.
const (
	teamClass     = expr.TeamClass
	filterClass   = expr.FilterClass
	petOwnerClass = expr.PetOwnerClass
	// bareFilterClass is a filter evaluated as a value (its own evaluator 0xcca530)
	bareFilterClass = "STUConfigVarFilter"
)

// FilterTest is the client's one filter test, 0xd0da20: the masks, then the condition, then the tag lists. The entity-filter
// evaluator asks it (vt+0x150, 0xcf4340) and so does the delivery of a message (0x1b91d70). Each caller has its own knowledge
// and its own use for an answer that is not settled. Word and Tags say false for an entity not known; nil knows none.
type FilterTest struct {
	// Asker is who asks: a graph's body, a made entity, the receiver of a message.
	Asker uint32
	// Word is an entity's filter word (component 26).
	Word func(entity uint32) (uint64, bool)
	// AskerWord is the asker's word where it is another one than Word gives; nil: Word.
	AskerWord func() (uint64, bool)
	// Tags are an entity's target tags.
	Tags func(entity uint32) ([]uint64, bool)
	// Condition evaluates m_condition with the candidate as parameter 8; nil: nobody can.
	Condition func(condition any, candidate uint32) expr.Value
	// Eval is a tag list that is not a plain tag, read as a reference (slot 5, EvaluateRef): the client's tag collector
	// 0xdb2c10 (called by the tag test 0xd0ec70 for the three lists, filter +0x58/+0x60/+0x68) walks the config var with
	// the container iterator 0x1b7e940/0x1b7f680/0x1b7f700, every item, never its value (slot 4: the first item of a
	// STUConfigVarArray list).
	Eval func(value any) expr.Value
	// Hostile is the client's Entity_IsHostile (0xc1cf60) of the asking entity and a candidate, which the mask test 0xBCAAE0
	// asks for the relation masks when the candidate's word has no spectator bit, for the pairs the two words do not settle
	// (runtime.PassesMasks: an asker of no team, the free-for-all team); false where it is not known, and nil knows none.
	Hostile func(asker, candidate uint32) (hostile, known bool)
	// Ungated says the client builds an entity without component 97 (clientcomp.FilterGate), which the test refuses for any
	// filter that sets a mask but any kind (0xd0dbee) before it reads the word; nil, or false: the entity has it.
	Ungated func(entity uint32) bool
}

// askerWord is the asker's own filter word.
func (t FilterTest) askerWord() (uint64, bool) {
	if t.AskerWord != nil {
		return t.AskerWord()
	}
	if t.Word == nil {
		return 0, false
	}
	return t.Word(t.Asker)
}

// Masks is the mask test; pass counts only when it is settled. A filter with no mask, or with "any kind" alone, needs no
// word, and the relation masks need both. It is not settled when a word it needs is not known, when a mask is not a
// number, or the client would go further than the words (see runtime.PassesMasks).
func (t FilterTest) Masks(filter data.Object, candidate uint32) (pass, settled bool) {
	masks, _, masksRead, _ := runtime.FilterParts(filter)
	return t.masks(masks, masksRead, candidate)
}

// ReadMasks is Masks of a filter whose masks are read already (runtime.FilterMasks, read true).
func (t FilterTest) ReadMasks(masks [6]uint64, candidate uint32) (pass, settled bool) {
	return t.masks(masks, true, candidate)
}

// masks is Masks of a filter already read.
func (t FilterTest) masks(masks [6]uint64, masksRead bool, candidate uint32) (pass, settled bool) {
	if !masksRead {
		return false, false
	}
	if masks[1]|masks[2]|masks[3]|masks[4]|masks[5] == 0 && (masks[0] == 0 || masks[0] == runtime.AnyKind) {
		return true, true
	}
	// CODE 0xd0dbd6..0xd0dc0d: r15 = the six masks or'ed; kinds (+0x20) not 0x3FFFFFFF, no component 0x61 on the candidate
	// (0x182c470) and r15 set: false (0xd0dbad), whatever the word and the relation
	if masks[0] != runtime.AnyKind && t.Ungated != nil && t.Ungated(candidate) {
		return false, true
	}
	if t.Word == nil {
		return false, false
	}
	word, known := t.Word(candidate)
	if !known {
		return false, false
	}
	if masks[3]|masks[4]|masks[5] == 0 || candidate == t.Asker {
		return runtime.PassesMasks(masks, word, 0, candidate == t.Asker)
	}
	// 0xBCAAE0 asks Entity_IsHostile for a candidate without the spectator bit: Hostile where it is given, which settles
	// what the two words alone leave open or read wrong (a candidate of no team that the asker owns is no enemy)
	if t.Hostile != nil && word&runtime.SpectatorBit == 0 {
		if hostile, ok := t.Hostile(t.Asker, candidate); ok {
			return runtime.PassesMasksAs(masks, word, runtime.Relation(hostile, false)), true
		}
	}
	if asker, askerKnown := t.askerWord(); askerKnown {
		if pass, settled := runtime.PassesMasks(masks, word, asker, false); settled {
			return pass, true
		}
	}
	// the relation not known: settled only where the candidate's word refuses it whatever the relation (an asker of no team)
	return runtime.PassesMasks(masks, word, 0, false)
}

// Rest is the test past the masks: the condition, then the tag lists. It is not settled, and passes as nothing refused, for a
// condition nobody can evaluate, a list that holds something else than tags, and a candidate whose tags are not known.
func (t FilterTest) Rest(filter data.Object, candidate uint32) (pass, settled bool) {
	_, lists, _, _ := runtime.FilterParts(filter)
	return t.rest(filter, lists, candidate)
}

// dynamicClass is the config var of a bare variable, whose evaluation fails when the variable is not held (rest).
const dynamicClass = "STUConfigVarDynamic"

// rest is Rest of a filter whose tag lists are already read.
func (t FilterTest) rest(filter data.Object, lists [3]any, candidate uint32) (pass, settled bool) {
	if condition := filter["m_condition"]; condition != nil {
		if t.Condition == nil {
			return true, false
		}
		// 0x1B8D970 -> 0x90BFC0 tests the condition with ss_value_truthy's default 1 (0xF64940), which it keeps only when the
		// evaluation fails: a bare dynamic variable the store does not hold (STUConfigVarDynamic slot 4, 0x1B76650, returns 0
		// when 0x1BA3C80 finds nothing) passes (0x1158 n57's #14653, written by n69 only after n9's true subgraph ran n57). An
		// expression that reads a variable nobody wrote succeeds with the empty value (type 255: op 15 at 0x1B80C30, op 8),
		// and the truth of type 255 is false whatever the default (byte table 0xF64B4E = 9 -> 0xF64A1D): it refuses
		// (0x0EE3 n118's #596 and #9161 of a hero that holds neither)
		value := t.Condition(condition, candidate)
		if value == nil && data.Str(data.Obj(condition)["$"]) != dynamicClass || value != nil && !expr.Truthy(value) {
			return false, true
		}
	}
	if lists == [3]any{} {
		return true, true
	}
	if t.Tags == nil || t.Eval == nil {
		return true, false
	}
	carried, known := t.Tags(candidate)
	if !known {
		return true, false
	}
	var tags [3][]uint64
	for i, list := range lists {
		if list == nil {
			continue
		}
		found, ok := tagsOf(list, t.Eval)
		if !ok {
			return true, false
		}
		tags[i] = found
	}
	return tagsPass(tags, carried), true
}

// Run is the whole test. A step that refuses does so whatever is open in the others; a pass is settled only when every step
// is and the filter has no field the server cannot read. No filter passes everything.
func (t FilterTest) Run(filter data.Object, candidate uint32) (pass, settled bool) {
	if filter == nil {
		return true, true
	}
	masks, lists, masksRead, restRead := runtime.FilterParts(filter)
	pass, settled = t.masks(masks, masksRead, candidate)
	if settled && !pass {
		return false, true
	}
	restPass, restSettled := t.rest(filter, lists, candidate)
	if !restPass {
		return false, true
	}
	return true, settled && restSettled && restRead
}

// Entities is what a world knows of entities for the team and the filter evaluators; each of its functions may be nil.
type Entities struct {
	Asker     uint32
	Word      func(entity uint32) (uint64, bool)
	AskerWord func() (uint64, bool)
	Facts     func(entity uint32) (EntityFacts, bool)
	// FactTags is Facts' Tags and second answer alone, made without the facts; nil: Facts.
	FactTags func(entity uint32) ([]uint64, bool)
	// Teams is the team of an entity Word does not know (BodyWorld.Teams); nil: none.
	Teams func(entity uint32) (team int, known bool)
}

// Team is STUConfigVarGetTeam of m_target. The client asks for component 26 (0xd25400), and 0x5d9570 takes the lowest bit set
// from 23 to 27 for team 0 to 4, -1 with none or without the component. An entity whose word is not known may be either, so it
// is not settled.
func (e Entities) Team(target uint32) (expr.Value, bool) {
	if expr.NoEntity(target) {
		return -1, true
	}
	if e.Word != nil {
		if word, known := e.Word(target); known {
			return runtime.TeamOf(word), true
		}
	}
	if e.Teams != nil {
		if team, known := e.Teams(target); known {
			return team, true
		}
	}
	return nil, false
}

// Passes is STUConfigVarGetEntityPassesFilter: whether m_entity passes m_filter for the asker, settled where the test is.
// The client's 0xcf4340 always answers: the filter test 0xd0da20 passes when there is no filter record before it looks the
// entity up (world vt+0x168), and an entity the world does not find fails.
func (e Entities) Passes(cfg expr.Config, instance *runtime.Instance) (pass, settled bool) {
	return e.PassesOf(cfg, expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)), instance)
}

// PassesOf is Passes of the entity m_entity gave where it was evaluated: inside a list's choice (STUConfigVarArrayChoose) m_entity
// reads the element under test (#142), which the instance alone does not hold (0x1CB n255's GetEntityPassesFilter of #142).
func (e Entities) PassesOf(cfg expr.Config, target uint32, instance *runtime.Instance) (pass, settled bool) {
	filter := data.Obj(cfg["m_filter"])
	if filter == nil {
		return true, true
	}
	if !expr.ValidEntity(target) {
		return false, true
	}
	return e.Test(instance).Run(filter, target)
}

// Answer is the value of a team or filter class; false for another class, without an instance and where the test does not
// settle.
func (e Entities) Answer(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if instance == nil {
		return nil, false
	}
	switch class {
	case teamClass:
		return e.Team(expr.ToEntity(instance.Evaluate(cfg["m_target"], nil)))
	case filterClass:
		if pass, settled := e.Passes(cfg, instance); settled {
			return pass, true
		}
	case bareFilterClass:
		// a filter as a value (client 0xcca530): 0xd25690 asks the host entity's vt+0x150 (FilterTest, as 0xcf4340 does)
		// with the candidate id from the GetOwner chain (0xd0d9b0 +0xb0, as 0xceffe0): whether the host passes its own filter
		if pass, settled := e.Test(instance).Run(cfg, instance.Comp.Entity); settled {
			return pass, true
		}
	}
	return nil, false
}

// Test is the filter test of an instance asking for the entities. It stays small enough to inline: a caller that only runs the test
// then keeps these functions on its stack, and every candidate of a search asks for a test.
func (e Entities) Test(instance *runtime.Instance) FilterTest {
	t := FilterTest{
		Asker: e.Asker, Word: e.Word, AskerWord: e.AskerWord, Hostile: e.hostile,
		Eval:      func(v any) expr.Value { return instance.EvaluateRef(v, nil) },
		Condition: func(condition any, candidate uint32) expr.Value { return conditionOf(instance, condition, candidate) },
	}
	if e.Facts != nil {
		t.Tags, t.Ungated = e.tags, e.ungated
	}
	return t
}

func conditionOf(instance *runtime.Instance, condition any, candidate uint32) expr.Value {
	defer instance.WithParam(runtime.CandidateParam, expr.Entity{ID: candidate})()
	return instance.Evaluate(condition, nil)
}

func (e Entities) tags(entity uint32) ([]uint64, bool) {
	if e.FactTags != nil {
		return e.FactTags(entity)
	}
	facts, known := e.Facts(entity)
	return facts.Tags, known
}

func (e Entities) ungated(entity uint32) bool {
	facts, known := e.Facts(entity)
	return known && facts.Ungated
}

// hostile is the relation the words do not settle (an asker of no team or unknown, the free-for-all team): Entity_IsHostile on the
// two parties, as query.Passes asks it (p110_word2)
func (e Entities) hostile(asker, candidate uint32) (bool, bool) {
	if e.Word == nil {
		return false, false
	}
	word, known := e.Word(candidate)
	if !known {
		return false, false
	}
	a := Party{Entity: asker, Root: asker, Team: -1}
	if w, ok := (FilterTest{Asker: e.Asker, Word: e.Word, AskerWord: e.AskerWord}).askerWord(); ok {
		a = WordParty(asker, w)
	}
	b := WordParty(candidate, word)
	if e.Facts != nil {
		if f, ok := e.Facts(asker); ok {
			a.Root = f.owner(asker)
		}
		if f, ok := e.Facts(candidate); ok {
			b.Root = f.owner(candidate)
		}
	}
	return IsHostile(a, b), true
}

// entities is what the body's world knows: its own filter word (Filter), and the match's facts of everybody else.
func (w *BodyWorld) entities() Entities {
	return Entities{
		Asker:     w.body,
		Word:      w.wordOf,
		AskerWord: func() (uint64, bool) { return w.wordOf(w.body) },
		Facts:     w.FilterFacts,
		FactTags:  w.FilterTags,
		Teams:     w.Teams,
	}
}

var _ runtime.EntityFilterer = (*BodyWorld)(nil)

// Masks is the mask test of a candidate for the asking entity (FilterTest.Masks of the entities' test): what a world answers as
// a runtime.MaskTester.
func (e Entities) Masks(filter data.Object, candidate uint32) (pass, settled bool) {
	return e.Test(nil).Masks(filter, candidate)
}

// ReadMasks is Masks of a filter whose masks are read already (runtime.FilterMasks, read true).
func (e Entities) ReadMasks(masks [6]uint64, candidate uint32) (pass, settled bool) {
	return e.Test(nil).ReadMasks(masks, candidate)
}

var _ runtime.MaskTester = (*BodyWorld)(nil)

// PassesMasksOf implements runtime.MaskTester: the body's mask test of a candidate (Entities.Masks), which the lists a graph keeps
// ask (p110_word3); not settled for another asker.
func (w *BodyWorld) PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool) {
	if !expr.ValidEntity(candidate) || asker != w.body {
		return false, false
	}
	return w.entities().Masks(filter, candidate)
}

// PassesFilter implements runtime.EntityFilterer: the filter test of the body (FilterTest) for a filter and an entity given
// apart (a combat modifier's filter on the other party of a strike), after LeSqueed's vm-casc-parser commit ae71a630
// (driver/filter.go); known is false where the test does not settle.
func (w *BodyWorld) PassesFilter(filter data.Object, entity uint32, instance *runtime.Instance) (pass, known bool) {
	switch {
	case filter == nil: // 0xD0DA20 answers 1 with no filter record (0xD0DA4F)
		return true, true
	case !expr.ValidEntity(entity): // and 0 for a candidate it finds in no entity map (0xD0DBAD), as combat.admits asks it
		return false, true
	case instance == nil:
		return false, false
	}
	return w.entities().Test(instance).Run(filter, entity)
}

// PassesEntryFilter reports whether a message entry's filter lets the sender through, as the client's delivery tests it
// (0x1b91d70, 0xd0da20): the sender is the candidate and the receiver asks. The masks come first, then the condition, where
// parameter 8 is the candidate and 9 the sender, before the message's own, then the tags. word and facts may be nil. A filter
// that is not settled lets the entry fire.
func PassesEntryFilter(inst *runtime.Instance, filter data.Object, sender uint32, word func(entity uint32) (uint64, bool), facts func(entity uint32) (EntityFacts, bool)) bool {
	if _, _, masksRead, restRead := runtime.FilterParts(filter); !masksRead || !restRead {
		inst.Comp.Warn().Once("entryfilter", "a message entry's filter asks more than the server reads: the entry fires")
	}
	test := Entities{Asker: inst.Comp.Entity, Word: word, Facts: facts}.Test(inst)
	condition := test.Condition
	test.Condition = func(value any, candidate uint32) expr.Value {
		defer inst.WithParam(runtime.SenderParam, expr.Entity{ID: sender})()
		return condition(value, candidate)
	}
	pass, settled := test.Run(filter, sender)
	return pass || !settled
}

// PassesEntryFilter implements runtime.EntryFilterer with what the body's world knows.
func (w *BodyWorld) PassesEntryFilter(inst *runtime.Instance, filter data.Object, sender uint32) bool {
	e := w.entities()
	return PassesEntryFilter(inst, filter, sender, e.Word, e.Facts)
}

// PassesAttachFilter implements nodes.AttachTester: the grapple's attach filter, which the client's attach test 0xCA8730 hands
// whole to the component's filter test (vtable +336, 0xD0DA20), as PassesEntryFilter answers it for the entity a cast met, its
// tags those of a map object the match runs where the facts do not know it (ObjectTags). After LeSqueed's vm-casc-parser
// commits 395eeed9 and 6acc88d3 (nodes/grapple.go attachable: a filter test that cannot settle the entity falls back to its
// tag lists): the hook's and the claw's filter lists the tag 0x0D60000000000356 that only the kill volumes' definitions
// 0x15E6, 0x15E7, 0x1E9B, 0x3DCF and 0x3DD0 carry (MEASURED there over the install's 3528 entity definitions), objects with no
// filter word, so the facts alone never refused them.
func (w *BodyWorld) PassesAttachFilter(inst *runtime.Instance, filter data.Object, entity uint32) bool {
	e := w.entities()
	facts := func(entity uint32) (EntityFacts, bool) {
		if e.Facts != nil {
			if f, known := e.Facts(entity); known {
				return f, true
			}
		}
		if w.ObjectTags == nil {
			return EntityFacts{}, false
		}
		held, known := w.ObjectTags(entity)
		if !known {
			return EntityFacts{}, false
		}
		tags := make([]uint64, 0, len(held))
		for tag, on := range held {
			if on {
				tags = append(tags, tag)
			}
		}
		slices.Sort(tags)
		return EntityFacts{Tags: tags}, true
	}
	return PassesEntryFilter(inst, filter, entity, e.Word, facts)
}
