// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

func TestNativeWorkshopRunsTheCapturedEditorRuleWithoutLocaleNames(t *testing.T) {
	store := scripttest.Graphs(t)
	script := &workshop.NativeScript{Tree: &workshop.Tree{Rules: []workshop.TreeRule{{
		Name:  "Paste test",
		Event: workshop.TreeEvent{Event: 1, Player: -1},
		Conditions: []workshop.TreeElement{{Nodes: []workshop.TreeNode{
			{ValueIndex: 0x4BC9, Stream: []uint64{12, 0x0D80000000004C0F, 12, 0x0D800000000074D2, 20, 0x0D80000000004BAA}},
			{},
			{ValueIndex: 0x4878},
		}}},
		Actions: []workshop.TreeElement{
			{Index: 81, Nodes: []workshop.TreeNode{
				{ValueIndex: 0x4C0F},
				{ValueIndex: 0x5C14, Stream: []uint64{11, 0, 12, 0x0D80000000004C0F, 12, 0x0D80000000004E63, 12, 0x0D80000000004E63}, Strings: []string{"¡Hola {0}!"}},
			}},
			{Index: 48, Nodes: []workshop.TreeNode{
				{ValueIndex: 0x4C0F},
				{ValueIndex: 0x4876, Stream: []uint64{6, 0x43160000}},
			}},
		},
	}}}}
	x, _, coverage, err := workshop.CompileNative(store, scripttest.Names(), script)
	if err != nil {
		t.Fatal(err)
	}
	if len(coverage.Bound) != 1 {
		t.Fatalf("bound rules = %v", coverage.Bound)
	}
	x.Match = &nativeButtonMatch{}
	c := component(store, 0x101, &runtime.BaseWorld{})
	p := []workshop.Player{{Entity: c.Entity, Comp: c, Actions: c, Driven: true}}
	x.Tick(0, p)
	for _, inst := range c.Instances() {
		if inst.Graph.Index != 0x1D7B {
			continue
		}
		args, ok := inst.FindVar(expr.InstanceScope, workshop.ArgsVar, false).Value().(expr.Array)
		text, _ := args[1].(*expr.ClientText) // a Custom String: the clients format it, the server keeps its own text
		if !ok || len(args) != 2 || args[0] != (expr.Entity{ID: 0x101}) || text == nil || text.Text != "¡Hola Entity 257!" {
			t.Fatalf("Small Message arguments = %v", args)
		}
		if speed := x.Rules[0].Actions[1].Args[1].Eval(workshop.Event{}); speed != 150.0 {
			t.Errorf("move speed = %v, want 150", speed)
		}
		return
	}
	t.Fatalf("Small Message did not run. Fired %d action graphs %v", x.Fired, x.Ran)
}

type nativeButtonMatch struct{ match }

func (nativeButtonMatch) ButtonHeld(player uint32, button uint64) bool {
	return player == 0x101 && button == 0x0D80000000004BAA
}

func TestNativeWorkshopRunsANumericSlotAndSkipsDisabledNodes(t *testing.T) {
	store := scripttest.Graphs(t)
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &workshop.NativeScript{
		Tree: &workshop.Tree{Rules: []workshop.TreeRule{{
			Name: "Array assignment",
			Conditions: []workshop.TreeElement{
				{Disabled: true, Index: -1},
				{Nodes: []workshop.TreeNode{
					{ValueIndex: 0x4876, Stream: []uint64{6, 0x40000000}},
					{A: 4},
					{ValueIndex: 0x4876, Stream: []uint64{6, 0x3F800000}},
				}},
			},
			Actions: []workshop.TreeElement{
				{Disabled: true, Index: -1},
				{Nodes: []workshop.TreeNode{
					{A: 3},
					{ValueIndex: 0x4FDA, Stream: []uint64{
						16, 2, 12, 0x4876, 6, 0x3F800000, 12, 0x4876, 6, 0x40000000,
					}},
				}},
			},
		}, {Disabled: true, Event: workshop.TreeEvent{Event: -1}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	c := component(store, g.Entity, g)
	x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
	x.Vars = g
	x.Tick(0, nil)
	if got, ok := g.EntityVar(g.Entity, int(expr.EntityVarKey(3))).(expr.Array); !ok || len(got) != 2 || got[0] != 1.0 || got[1] != 2.0 {
		t.Fatalf("global slot 3 = %v, want [1 2]", got)
	}
}

func TestNativeWorkshopRefusesToRunAPartialTree(t *testing.T) {
	store := scripttest.Graphs(t)
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &workshop.NativeScript{
		Tree: &workshop.Tree{Rules: []workshop.TreeRule{
			{Name: "Valid"},
			{Name: "Truncated", Actions: []workshop.TreeElement{{Nodes: []workshop.TreeNode{
				{A: 3}, {ValueIndex: 0x4876, Stream: []uint64{6}},
			}}}},
		}},
	})
	if x != nil || err == nil || !strings.Contains(err.Error(), "Truncated") || !strings.Contains(err.Error(), "truncated value stream") {
		t.Fatalf("executor %v, error %v", x, err)
	}
}

func TestNativeWorkshopCallsTheExactSubroutineSlot(t *testing.T) {
	store := scripttest.Graphs(t)
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &workshop.NativeScript{
		Subroutines: map[int]string{2: "Same name", 9: "Same name"},
		Tree: &workshop.Tree{Rules: []workshop.TreeRule{
			{Name: "Caller", Actions: []workshop.TreeElement{{Index: 146, Nodes: []workshop.TreeNode{{A: 9}}}}},
			{Name: "First subroutine", Event: workshop.TreeEvent{Event: 11, Player: 2},
				Actions: []workshop.TreeElement{{Nodes: []workshop.TreeNode{{A: 3}, {ValueIndex: 0x4876, Stream: []uint64{6, 0x40000000}}}}}},
			{Name: "Second subroutine", Event: workshop.TreeEvent{Event: 11, Player: 9},
				Actions: []workshop.TreeElement{{Nodes: []workshop.TreeNode{{A: 3}, {ValueIndex: 0x4876, Stream: []uint64{6, 0x41100000}}}}}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	c := component(store, g.Entity, g)
	x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
	x.Vars = g
	x.Tick(0, nil)
	if got := g.EntityVar(g.Entity, int(expr.EntityVarKey(3))); got != 9.0 {
		t.Fatalf("global slot 3 = %v, want 9", got)
	}
}

func TestNativeWorkshopUsesTheNumericComboOverride(t *testing.T) {
	store := scripttest.Graphs(t)
	words := []uint64{5, 0}
	stringValue := func(index uint64) []uint64 {
		return []uint64{12, 0x5C14, 11, index, 12, 0x4E63, 12, 0x4E63, 12, 0x4E63}
	}
	words = append(words, stringValue(0)...)
	words = append(words, stringValue(1)...)
	words = append(words, 5, 0, 12, 0x4FDA, 16, 2)
	words = append(words, stringValue(2)...)
	words = append(words, stringValue(3)...)
	words = append(words, 5, 0)
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &workshop.NativeScript{
		Workshop: map[string]workshop.NativeWorkshopSetting{"Language": {Kind: workshop.NativeWorkshopCombo, Number: 1}},
		Tree: &workshop.Tree{Rules: []workshop.TreeRule{{Name: "Read setting",
			Actions: []workshop.TreeElement{{Nodes: []workshop.TreeNode{
				{A: 3}, {ValueIndex: 0x7F4E, Stream: words, Strings: []string{"User settings", "Language", "1", "2"}},
			}}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	c := component(store, g.Entity, g)
	x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
	x.Vars = g
	x.Tick(0, nil)
	if got := g.EntityVar(g.Entity, int(expr.EntityVarKey(3))); got != 1.0 {
		t.Fatalf("global slot 3 = %v, want combo index 1", got)
	}
}

// Catches also: a script that names a map by its own id (the client's editor sends both forms) refused as a whole (#796).
func TestNativeWorkshopComparesTheCurrentMapAndModeByGUID(t *testing.T) {
	store := scripttest.Graphs(t)
	for _, king := range []uint64{0x07900000000000D4, guidname.MapKingsRow} {
		x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &workshop.NativeScript{
			Tree: &workshop.Tree{Rules: []workshop.TreeRule{{
				Name: "Match selectors",
				Conditions: []workshop.TreeElement{
					{Nodes: []workshop.TreeNode{
						{ValueIndex: 0x6937},
						{},
						{ValueIndex: 0x6931, Stream: []uint64{17, king}},
					}},
					{Nodes: []workshop.TreeNode{
						{ValueIndex: 0x6C36},
						{},
						{ValueIndex: 0x6C35, Stream: []uint64{18, 0x0230000000000010}},
					}},
				},
			}}},
		})
		if err != nil {
			t.Fatalf("map %016X: %v", king, err)
		}
		x.Match = &nativeMapMatch{}
		c := component(store, 0x7F00, &runtime.BaseWorld{})
		x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
		x.Tick(0, nil)
		if x.Fired != 1 {
			t.Fatalf("map %016X: rules fired = %d, want 1", king, x.Fired)
		}
	}
}

type nativeMapMatch struct{ match }

func (nativeMapMatch) MapAndMode() (uint64, uint64) {
	return guidname.MapKingsRow, guidname.ModeSkirmish
}
