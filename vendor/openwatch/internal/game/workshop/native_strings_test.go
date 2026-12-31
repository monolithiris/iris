// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
)

// messageRule shows Small Message(Event Player, <value>).
func messageRule(name string, value workshop.TreeNode) workshop.TreeRule {
	return workshop.TreeRule{Name: name, Event: workshop.TreeEvent{Event: 1, Player: -1},
		Actions: []workshop.TreeElement{{Index: 81, Nodes: []workshop.TreeNode{{ValueIndex: 0x4C0F}, value}}}}
}

const nullValue = 0x0D80000000004E63

// cannedString is String(<the built-in string of the index>, 7, Null, Null).
func cannedString(index uint64) workshop.TreeNode {
	return workshop.TreeNode{ValueIndex: 0x519B, Stream: []uint64{14, index, 12, 0x0D80000000004876, 6, 0x40E00000, 12, nullValue, 12, nullValue, 12, nullValue}}
}

// A String value names its text by index: the lobby reads it from the install, and a match without one has it from the script.
func TestNativeWorkshopReadsItsBuiltInStrings(t *testing.T) {
	store := scripttest.Graphs(t)
	src := gamedatatest.Source(t)
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(src)
	if err != nil {
		t.Fatal(err)
	}
	const index = 3 // the one live scripts name most
	want, err := names.String(cat.Canned[index])
	if err != nil || want == "" {
		t.Fatalf("built-in string %d = %q, %v", index, want, err)
	}
	script := &workshop.NativeScript{Tree: &workshop.Tree{Rules: []workshop.TreeRule{messageRule("Text", cannedString(index))}}, Text: names.String}
	if _, _, _, err := workshop.CompileNative(store, scripttest.Names(), script); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	var match workshop.NativeScript
	if err := json.Unmarshal(raw, &match); err != nil {
		t.Fatal(err)
	}
	if match.Canned[index] != want {
		t.Fatalf("the script keeps %q, want %q", match.Canned[index], want)
	}
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), &match)
	if err != nil {
		t.Fatal(err)
	}
	textual, _, err := workshop.Compile(cat, store, names, scripttest.Names(), &workshop.Script{Rules: []workshop.TextRule{{
		Name: "Text", Event: []string{"Ongoing - Each Player", "All", "All"},
		Actions: []workshop.Stmt{{Left: &workshop.Expr{Name: "Small Message", Call: true, Args: []*workshop.Expr{
			{Name: "Event Player"},
			{Name: "String", Call: true, Args: []*workshop.Expr{{Str: &want}, {Num: new(7.0)}, {Name: "Null"}, {Name: "Null"}, {Name: "Null"}}},
		}}}},
	}}})
	if err != nil || len(textual.Rules) != 1 {
		t.Fatalf("the same rule as text: %d rules, %v", len(textual.Rules), err)
	}
	got, same := x.Rules[0].Actions[0].Args[1].Eval(workshop.Event{X: x}), textual.Rules[0].Actions[0].Args[1].Eval(workshop.Event{X: textual})
	if got != same || got == expr.Value("") {
		t.Errorf("the message = %q, as text %q", got, same)
	}
}

func TestNativeScriptTakes128Subroutines(t *testing.T) {
	rows := make([]jamcodec.Message, 129)
	for i := range rows {
		rows[i] = jamcodec.Message{"+0x1D0": uint64(4), "+0x150": jamcodec.Message{"+0x0": "Sub" + strconv.Itoa(i)}}
	}
	script, err := workshop.NativeScriptFromParts(&workshop.Tree{}, rows[:128])
	if err != nil {
		t.Fatal(err)
	}
	if script.Subroutines[99] != "Sub99" || script.Subroutines[127] != "Sub127" {
		t.Errorf("subroutines 99 and 127 = %q, %q", script.Subroutines[99], script.Subroutines[127])
	}
	if _, err := workshop.NativeScriptFromParts(&workshop.Tree{}, rows); err == nil {
		t.Error("a 129th subroutine was taken")
	}
}
