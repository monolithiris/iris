// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
)

const (
	beamEffects    = 0x8543             // the Beam Effects extension's identifier (0x1D5)
	mercyHealBeam  = 0x03000000000038DB // its Mercy Heal Beam
	createBeamEnum = 0x0D80000000005C57 // the effect enum of Create Beam Effect
)

func extensionRow(id uint64) jamcodec.Message {
	return jamcodec.Message{"+0x1D0": uint64(6), "+0x1C8": id}
}

// setupExtensions sends the tree through 20300 and returns the extension ids the client reads at the GameSetup's +0x48.
func setupExtensions(t *testing.T, tree *workshop.Tree) []uint32 {
	t.Helper()
	sch := nativeWireSchemas(t, "game_schemas_174.json")
	const crc, id = 0xC77F6403, 20300
	wire, err := sch.Encode(crc, id, jamcodec.Message{"+0x80": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": tree.Setup()}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := sch.Decode(crc, id, wire, true)
	if err != nil {
		t.Fatal(err)
	}
	back, err := workshop.SetupTree(jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(got, "+0x80"), "+0x0"), "+0x0"))
	if err != nil {
		t.Fatal(err)
	}
	return back.Extensions
}

// An upload with a Workshop Extension keeps its rules, and the client is told of the extension.
func TestNativeWorkshopKeepsItsExtensions(t *testing.T) {
	rule := nativeWireRule(0, "Rule")
	rule["+0x1D1"] = true
	first, again, last := extensionRow(beamEffects), extensionRow(beamEffects), extensionRow(0x8510)
	first["+0x1D1"], again["+0x1D1"], last["+0x1D1"] = true, true, false
	rows := []jamcodec.Message{rule, first, again, last}
	tree, err := workshop.DecodeNativeRules(rows)
	if err != nil {
		t.Fatal(err)
	}
	script, err := workshop.NativeScriptFromParts(tree, rows)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(script) // the lobby hands the script to the match as JSON
	if err != nil {
		t.Fatal(err)
	}
	var match workshop.NativeScript
	if err := json.Unmarshal(raw, &match); err != nil {
		t.Fatal(err)
	}
	if len(match.Tree.Rules) != 1 {
		t.Errorf("%d rules, want 1", len(match.Tree.Rules))
	}
	if got := setupExtensions(t, match.Tree); !slices.Equal(got, []uint32{beamEffects, 0x8510}) {
		t.Errorf("the client's extensions = %X, want 8543 and 8510", got)
	}
}

func TestNativeWorkshopRefusesMalformedExtensions(t *testing.T) {
	many := make([]jamcodec.Message, 33) // 447520 takes 32 at most
	for i := range many {
		many[i] = extensionRow(uint64(i + 1))
	}
	for name, rows := range map[string][]jamcodec.Message{
		"no id": {{"+0x1D0": uint64(6)}}, "zero": {extensionRow(0)}, "wide": {extensionRow(1 << 32)}, "too many": many,
	} {
		if script, err := workshop.NativeScriptFromParts(&workshop.Tree{}, rows); err == nil {
			t.Errorf("%s: accepted as %+v", name, script)
		}
	}
}

// An extension's effect is a member of its action's enum, held as the effect's own GUID.
func TestNativeWorkshopReadsAnExtensionsEffect(t *testing.T) {
	store := scripttest.Graphs(t)
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	action, param := beamAction(t, cat)
	script := func(effect uint64) *workshop.NativeScript {
		var nodes []workshop.TreeNode
		for _, p := range cat.Actions[action].Params {
			node := workshop.TreeNode{ValueIndex: 0x4C0F} // Event Player
			if i := slices.IndexFunc(cat.Members, func(m workshop.Member) bool { return p.Class == workshop.EnumParam && m.Enum == p.Type }); i >= 0 {
				node = workshop.TreeNode{Value: cat.Members[i].ID}
			}
			nodes = append(nodes, node)
		}
		nodes[param] = workshop.TreeNode{Value: effect}
		return &workshop.NativeScript{Tree: &workshop.Tree{Rules: []workshop.TreeRule{{
			Name: "Beam", Event: workshop.TreeEvent{Event: 1, Player: -1},
			Actions: []workshop.TreeElement{{Index: int32(action), Nodes: nodes}},
		}}}}
	}
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), script(mercyHealBeam))
	if err != nil {
		t.Fatal(err)
	}
	if got := x.Rules[0].Actions[0].Args[param].Eval(workshop.Event{}); got != (expr.Asset{GUID: mercyHealBeam}) {
		t.Errorf("the effect = %v, want %X", got, uint64(mercyHealBeam))
	}
	if _, _, _, err := workshop.CompileNative(store, scripttest.Names(), script(0x030000000000394F)); err == nil {
		t.Error("a Create Effect sound was taken as a beam")
	}
}

// beamAction is the action and the parameter that take a beam effect.
func beamAction(t *testing.T, cat *workshop.Catalogue) (action, param int) {
	t.Helper()
	for _, a := range cat.Actions {
		for i, p := range a.Params {
			if p.Class == workshop.EnumParam && p.Type == createBeamEnum {
				return a.Index, i
			}
		}
	}
	t.Fatal("no action takes a beam effect")
	return 0, 0
}

// A text export's extensions block reaches the client, and the effects it names bind.
func TestTextWorkshopKeepsItsExtensions(t *testing.T) {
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
	const text = `extensions
{
	Beam Effects
	No Such Extension
}

rule("Beam")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	actions
	{
		Create Beam Effect(All Players(All Teams), Mercy Heal Beam, Event Player, Event Player, Color(White), Visible To);
	}
}
`
	script, err := workshop.PrepareText(cat, store, names, scripttest.Names(), text)
	if err != nil {
		t.Fatal(err)
	}
	if got := setupExtensions(t, script.Tree); !slices.Equal(got, []uint32{beamEffects}) {
		t.Errorf("the client's extensions = %X, want 8543", got)
	}
	if skipped := script.Prepared.Skipped; len(skipped) != 1 || !strings.Contains(skipped["No Such Extension"], "extension") {
		t.Errorf("skipped %v, want only the unknown extension", skipped)
	}
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), script)
	if err != nil {
		t.Fatal(err)
	}
	if got := x.Rules[0].Actions[0].Args[1].Eval(workshop.Event{}); got != (expr.Asset{GUID: mercyHealBeam}) {
		t.Errorf("the effect = %v, want %X", got, uint64(mercyHealBeam))
	}
}

func TestTextWorkshopReadsLocalizedExtensions(t *testing.T) {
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
	const locale = "deDE"
	if _, err := src.OpenLocalized(0x0DE000000000C7B4, locale); err != nil {
		t.Skipf("no %s text assets: %v", locale, err)
	}
	text := func(id uint64) string {
		raw, err := src.OpenLocalized(id, locale)
		if err != nil {
			t.Fatal(err)
		}
		return workshop.ReadString(raw)
	}
	export := fmt.Sprintf("%s\n{\n\t%s\n}\n%s(\"Regel\") { %s { %s; } %s { %s(A, 17); } }",
		text(0x0DE0000000012971), text(cat.Extensions[0].Name), text(0x0DE000000000C7B4), text(0x0DE000000000C7B5),
		text(cat.Events[0].Name), text(0x0DE000000000C7B7), text(cat.Actions[0].Name))
	script, err := workshop.PrepareText(cat, store, names, scripttest.Names(), export)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(script.Tree.Extensions, []uint32{cat.Extensions[0].ID}) {
		t.Errorf("%q gave the extensions %X, skipped %v", export, script.Tree.Extensions, script.Prepared.Skipped)
	}
}
