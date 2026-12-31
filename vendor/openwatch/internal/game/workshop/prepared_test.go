// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

func TestPreparedWorkshopRunsBoundTextAfterJSONRoundTrip(t *testing.T) {
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	s, err := workshop.PrepareText(cat, store, names, scripttest.Names(), `variables
{
	global:
		3: Results
		4: Count
}
subroutines
{
	0: Fill
}
rule("Importación")
{
	event { Ongoing - Global; }
	actions
	{
		Global.Results = Array(Custom String("¡Hola!"), 4, 6);
		Call Subroutine(Fill);
	}
}
rule("Fill rule")
{
	event { Subroutine; Fill; }
	actions
	{
		If(Count Of(Global.Results) == 3);
			Global.Count = Evaluate Once(Value In Array(Global.Results, 1)) + Value In Array(Global.Results, 2);
		End;
	}
}`)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"Count Of", "Value In Array", "Ongoing - Global", "Set Global Variable", "Call Subroutine", "Evaluate Once"} {
		if strings.Contains(string(wire), source) {
			t.Fatalf("prepared payload contains source operation or event name %q", source)
		}
	}
	var room workshop.NativeScript
	if err := json.Unmarshal(wire, &room); err != nil {
		t.Fatal(err)
	}
	x, _, cov, err := workshop.CompileNative(store, scripttest.Names(), &room)
	if err != nil {
		t.Fatal(err)
	}
	if len(cov.Bound) != 2 || room.Tree.Rules[0].Name != "Importación" {
		t.Fatalf("coverage %v display tree %+v", cov, room.Tree)
	}
	g := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	c := component(store, g.Entity, g)
	x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
	x.Vars = g
	x.Tick(0, nil)
	if got, ok := g.EntityVar(g.Entity, int(expr.EntityVarKey(3))).(expr.Array); !ok || len(got) != 3 || got[0] != "¡Hola!" {
		t.Errorf("global slot 3 = %v, want [¡Hola! 4 6]", got)
	}
	if got := g.EntityVar(g.Entity, int(expr.EntityVarKey(4))); got != 10.0 {
		t.Errorf("global slot 4 = %v, want 10", got)
	}
}

func TestPrepareTextRejectsAnOversizedExportBeforeReadingTheCatalogue(t *testing.T) {
	_, err := workshop.PrepareText(nil, nil, nil, nil, strings.Repeat(" ", workshop.MaxTextBytes+1))
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("prepare error = %v, want the text export size limit", err)
	}
}

func TestPrepareTextSkipsUnsupportedWorkshopRules(t *testing.T) {
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := workshop.PrepareText(cat, store, names, scripttest.Names(), `rule("Valid")
{
	event { Ongoing - Global; }
	actions { Global.A = 2; }
}
rule("Unsupported")
{
	event { Ongoing - Global; }
	actions { Global.B = OpenWatch Unknown Function(); }
}`)
	if err != nil {
		t.Fatal(err)
	}
	exec, _, coverage, err := workshop.CompileNative(store, scripttest.Names(), prepared)
	if err != nil {
		t.Fatal(err)
	}
	if len(exec.Rules) != 1 || exec.Rules[0].Name != "Valid" {
		t.Fatalf("executable rules = %+v, want Valid", exec.Rules)
	}
	if !strings.Contains(coverage.NotBound["Unsupported"], "OpenWatch Unknown Function") {
		t.Fatalf("skipped rules = %v, want a warning for Unsupported", coverage.NotBound)
	}
}

func TestPreparedWorkshopFormatsTheAuthoredEnumToken(t *testing.T) {
	cat, store := catalogue(t)
	source := gamedatatest.Source(t)
	names, err := cat.LoadNames(source)
	if err != nil {
		t.Fatal(err)
	}
	local := func(guid uint64) string {
		raw, err := source.OpenLocalized(guid, "esMX")
		if err != nil {
			t.Fatal(err)
		}
		return workshop.ReadString(raw)
	}
	custom := local(cat.Values[names.Values["Custom String"]].Name)
	color := local(cat.Values[names.Values["Color"]].Name)
	red := local(names.Members["Red"][0].Name)
	if red == "Red" {
		t.Fatalf("fixture needs a different esMX name for Red")
	}
	text := fmt.Sprintf(`regla("Color")
{
	evento { En curso - Global; }
	acciones { Establecer variable global(A, %s("{0}", %s(%s))); }
}`, custom, color, red)
	room, err := workshop.PrepareText(cat, store, names, scripttest.Names(), text)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(room)
	if err != nil {
		t.Fatal(err)
	}
	room = &workshop.NativeScript{}
	if err := json.Unmarshal(wire, room); err != nil {
		t.Fatal(err)
	}
	x, _, _, err := workshop.CompileNative(store, scripttest.Names(), room)
	if err != nil {
		t.Fatal(err)
	}
	g := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	c := component(store, g.Entity, g)
	x.Global = &workshop.Player{Entity: c.Entity, Comp: c}
	x.Vars = g
	x.Tick(0, nil)
	if got := g.EntityVar(g.Entity, int(expr.EntityVarKey(0))); got != red {
		t.Fatalf("formatted color = %v, want the authored %q", got, red)
	}
}
