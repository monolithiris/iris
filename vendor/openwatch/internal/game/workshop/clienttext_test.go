// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/workshop"
)

// workshopInput is input i of a Workshop value map (0x4932), nil when absent.
func workshopInput(t *testing.T, m expr.Map, i int) expr.Value {
	t.Helper()
	in, ok := m.Get(expr.Asset{GUID: 0x0D80000000004932}).(expr.Array)
	if !ok || i >= len(in) {
		t.Fatalf("value map %#v has no input %d", m, i)
	}
	return in[i]
}

// workshopValueOf is the value a Workshop value map names (0x229A).
func workshopValueOf(m expr.Map) uint64 {
	a, _ := m.Get(expr.Asset{GUID: 0x0D8000000000229A}).(expr.Asset)
	return a.GUID
}

// Catches: a Custom String sent to the clients as the server's English text (the value Number over "slot 1 hero Ana"), where
// stock sends the value map that each client resolves itself (graph 0x1B4A's Custom String 0x5C14 formats input 0 with inputs
// 1..3 through STUConfigVarGetCGLogicStringFromValue, which writes a hero by its STUHero m_externalName, a team,
// button, map or mode by its own text, in the client's language). Create HUD Text's header now goes as that map: the text as
// it is, each argument the value Number over its value (a hero, a team, a button), a nested Custom String as its own map; the
// server still reads its own text. Its other parameters (a plain Number sort order, the Null subheader) keep their forms.
func TestACustomStringGoesToTheClientsAsTheValueTheyFormat(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(`rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create HUD Text(All Players(All Teams), Custom String("{0} {1} {2}", Hero(Ana), All Teams, Custom String("{0}!", Button(Crouch))), Null, Null, Left, 3, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v; %v", err, cov.NotBound)
	}
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	c := component(store, 0x101, globals)
	x.Tick(0, []workshop.Player{{Entity: 0x101, Comp: c, Actions: c, Driven: true}})
	var args expr.Array
	for _, inst := range c.Instances() {
		if inst.Graph.Index == 0x1D8A && inst.Section == 0 {
			args, _ = inst.FindVar(expr.InstanceScope, workshop.ArgsVar, false).Value().(expr.Array)
		}
	}
	if len(args) != 11 {
		t.Fatalf("Create HUD Text's 0x4933 = %#v", args)
	}
	text, ok := args[1].(*expr.ClientText)
	if !ok {
		t.Fatalf("the header is %#v, want a text the clients format", args[1])
	}
	if text.Text != "Ana All Teams Crouch!" {
		t.Errorf("the server's own text = %q, want %q", text.Text, "Ana All Teams Crouch!")
	}
	sent := statescript.ClientValue(nil, workshop.ArgsVar, args, nil).(expr.Array)
	header, ok := sent[1].(expr.Map)
	if !ok || workshopValueOf(header) != 0x0D80000000005C14 || !statescript.ValueSendable(header) {
		t.Fatalf("the header goes as %#v, want the sendable value map of Custom String", sent[1])
	}
	if got := workshopInput(t, header, 0); got != "{0} {1} {2}" {
		t.Errorf("input 0 = %#v, want the text as it is", got)
	}
	for i, want := range []string{"Ana", "All Teams"} {
		m, ok := workshopInput(t, header, i+1).(expr.Map)
		if !ok || workshopValueOf(m) != 0x0D80000000004876 {
			t.Fatalf("input %d = %#v, want the value Number over %s", i+1, workshopInput(t, header, i+1), want)
		}
		if a, ok := workshopInput(t, m, 0).(expr.Asset); !ok || a.GUID == 0 {
			t.Errorf("input %d's Number holds %#v, want the record or member of %s, not its text", i+1, workshopInput(t, m, 0), want)
		}
	}
	nested, ok := workshopInput(t, header, 3).(expr.Map)
	if !ok || workshopValueOf(nested) != 0x0D80000000005C14 || workshopInput(t, nested, 0) != "{0}!" {
		t.Fatalf("input 3 = %#v, want the nested Custom String's own map", workshopInput(t, header, 3))
	}
	if b, ok := workshopInput(t, nested, 1).(expr.Map); !ok || workshopValueOf(b) != 0x0D80000000004876 {
		t.Errorf("the nested Custom String's input 1 = %#v, want the value Number over the button", workshopInput(t, nested, 1))
	}
	if sort, ok := sent[5].(expr.Map); !ok || workshopValueOf(sort) != 0x0D80000000004876 || workshopInput(t, sort, 0) != 3.0 {
		t.Errorf("the sort order goes as %#v, want the value Number over 3", sent[5])
	}
	if sent[2] != nil || sent[3] != nil {
		t.Errorf("the Null subheader and text go as %#v, %#v, want nothing", sent[2], sent[3])
	}
}

// mapMatch is a match on a map and mode (their records, as the match's catalogue holds them).
type mapMatch struct {
	*match
	mapGUID, modeGUID uint64
}

func (m mapMatch) MapAndMode() (uint64, uint64) { return m.mapGUID, m.modeGUID }

// Catches: Current Map and Current Game Mode sent inside a Custom String as the server's English names (the text script's
// values, values.go), which every client printed in English; stock writes a map from its 002 record (reading
// its 09F header's text) and a mode from its 0C5 record, in the client's language. A hero input beside them stays its record.
func TestACustomStringSendsTheMapAndModeAsTheirRecords(t *testing.T) {
	t.Parallel()
	for _, inputs := range []string{"Current Map, Current Game Mode", "Evaluate Once(Current Map), Evaluate Once(Current Game Mode)"} {
		t.Run(inputs, func(t *testing.T) { customStringMapAndMode(t, inputs) })
	}
}

func customStringMapAndMode(t *testing.T, inputs string) {
	s, err := workshop.ParseText(strings.Replace(`rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create HUD Text(All Players(All Teams), Custom String("{0} {1} {2}", INPUTS, Hero(Ana)), Null, Null, Left, 3, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
	}
}
`, "INPUTS", inputs, 1))
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v; %v", err, cov.NotBound)
	}
	const mapGUID, modeGUID = 0x080000000000005B, 0x023000000000001E
	x.Match = mapMatch{match: &match{}, mapGUID: mapGUID, modeGUID: modeGUID}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	c := component(store, 0x101, globals)
	x.Tick(0, []workshop.Player{{Entity: 0x101, Comp: c, Actions: c, Driven: true}})
	var args expr.Array
	for _, inst := range c.Instances() {
		if inst.Graph.Index == 0x1D8A && inst.Section == 0 {
			args, _ = inst.FindVar(expr.InstanceScope, workshop.ArgsVar, false).Value().(expr.Array)
		}
	}
	if len(args) != 11 {
		t.Fatalf("Create HUD Text's 0x4933 = %#v", args)
	}
	sent := statescript.ClientValue(nil, workshop.ArgsVar, args, nil).(expr.Array)
	header, ok := sent[1].(expr.Map)
	if !ok || workshopValueOf(header) != 0x0D80000000005C14 {
		t.Fatalf("the header goes as %#v, want the value map of Custom String", sent[1])
	}
	for i, want := range []uint64{mapGUID, modeGUID} {
		m, ok := workshopInput(t, header, i+1).(expr.Map)
		if !ok || workshopValueOf(m) != 0x0D80000000004876 {
			t.Fatalf("input %d = %#v, want the value Number", i+1, workshopInput(t, header, i+1))
		}
		if a, ok := workshopInput(t, m, 0).(expr.Asset); !ok || a.GUID != want {
			t.Errorf("input %d's Number holds %#v, want the record %016X", i+1, workshopInput(t, m, 0), want)
		}
	}
	hero, _ := workshopInput(t, header, 3).(expr.Map)
	if a, ok := workshopInput(t, hero, 0).(expr.Asset); !ok || a.GUID>>52 != 0x02E {
		t.Errorf("the hero input holds %#v, want Ana's hero record", workshopInput(t, hero, 0))
	}
}

// headerArgs is Create HUD Text's 0x4933 on c's instance of its graph (0x1D8A).
func headerArgs(t *testing.T, c *runtime.Component) expr.Array {
	t.Helper()
	var args expr.Array
	for _, inst := range c.Instances() {
		if inst.Graph.Index == 0x1D8A && inst.Section == 0 {
			args, _ = inst.FindVar(expr.InstanceScope, workshop.ArgsVar, false).Value().(expr.Array)
		}
	}
	if len(args) != 11 {
		t.Fatalf("Create HUD Text's 0x4933 = %#v", args)
	}
	return args
}

// Catches: an Evaluate Once over a Custom String inside a reevaluated HUD text. Frozen after the action ran, it turned into
// the parameter's client text at any depth, which the Custom String around it wrote as "0" and String Length read as 0, and
// the frame's reevaluation sent that. On the first run the same input went as the server's English text, not its own map.
// Now the nested form is the nested Custom String's own map on the first run and after the freeze, and any other value over
// it (String Length, outside the Custom String path) reads the text as before.
func TestANestedEvaluateOnceOverACustomStringKeepsItsOwnMap(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(`rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create HUD Text(All Players(All Teams), Custom String("{0} {1} {2}", Evaluate Once(Custom String("{0}!", Button(Crouch))), String Length(Evaluate Once(Custom String("ab"))), Hero(Ana)), Null, Null, Left, 3, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v; %v", err, cov.NotBound)
	}
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	comp := component(store, 0x101, globals)
	settings := component(store, 0x7F00, globals) // the settings (mode) entity: the action graphs run on its component
	players := []workshop.Player{{Entity: 0x101, Comp: comp, Actions: settings}}
	for frame, when := range []string{"the first run", "the reevaluation"} {
		if frame > 0 {
			comp.RunFrame(frame, nil)
			settings.RunFrame(frame, nil)
		}
		x.Tick(frame, players)
		if x.Lasting() != 1 {
			t.Fatalf("%s: lasting %d, want the HUD text kept and reevaluated", when, x.Lasting())
		}
		args := headerArgs(t, settings)
		text, ok := args[1].(*expr.ClientText)
		if !ok {
			t.Fatalf("%s: the header is %#v, want a text the clients format", when, args[1])
		}
		if text.Text != "Crouch! 2 Ana" {
			t.Errorf("%s: the server's own text = %q, want %q", when, text.Text, "Crouch! 2 Ana")
		}
		header, ok := statescript.ClientValue(nil, workshop.ArgsVar, args, nil).(expr.Array)[1].(expr.Map)
		if !ok || workshopValueOf(header) != 0x0D80000000005C14 {
			t.Fatalf("%s: the header goes as %#v, want the value map of Custom String", when, args[1])
		}
		nested, ok := workshopInput(t, header, 1).(expr.Map)
		if !ok || workshopValueOf(nested) != 0x0D80000000005C14 || workshopInput(t, nested, 0) != "{0}!" {
			t.Fatalf("%s: input 1 = %#v, want the nested Custom String's own map", when, workshopInput(t, header, 1))
		}
		length, ok := workshopInput(t, header, 2).(expr.Map)
		if !ok || workshopValueOf(length) != 0x0D80000000004876 || workshopInput(t, length, 0) != 2.0 {
			t.Errorf("%s: input 2 = %#v, want the value Number over 2 (String Length of \"ab\")", when, workshopInput(t, header, 2))
		}
	}
}
