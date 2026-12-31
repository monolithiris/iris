// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
)

// syntheticArena loads the OpenWatch synthetic Workshop test script.
func syntheticArena(t *testing.T) (string, *workshop.Script) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "synthetic_arena.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := workshop.ParseText(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), s
}

// Catches: a text parser that loses rules, the variables block, statements, nested calls, numbers or the event lines: every
// `rule("` of the file is a rule (disabled ones flagged), player variable 0 is DemoFlag, and "jump interact spawn bot"
// reads as 3 conditions and 3 actions with Create Dummy Bot's 5 arguments and Wait's 0.25.
func TestTheSyntheticArenaParses(t *testing.T) {
	t.Parallel()
	raw, s := syntheticArena(t)
	all := len(regexp.MustCompile(`(?m)^(disabled )?rule\("`).FindAllString(raw, -1))
	disabled := len(regexp.MustCompile(`(?m)^disabled rule\("`).FindAllString(raw, -1))
	gotDisabled := 0
	for _, r := range s.Rules {
		if r.Disabled {
			gotDisabled++
		}
	}
	if len(s.Rules) != all || gotDisabled != disabled {
		t.Errorf("rules %d (disabled %d), file has %d (%d)", len(s.Rules), gotDisabled, all, disabled)
	}
	if s.GlobalVars[0] != "RoundCounter" || s.PlayerVars[0] != "DemoFlag" {
		t.Errorf("variables global=%v player=%v", s.GlobalVars, s.PlayerVars)
	}
	var r *workshop.TextRule
	for i := range s.Rules {
		if s.Rules[i].Name == "jump interact spawn bot" {
			r = &s.Rules[i]
		}
	}
	if r == nil || len(r.Conditions) != 3 || len(r.Actions) != 3 || len(r.Event) != 3 || r.Event[0] != "Ongoing - Each Player" {
		t.Fatalf("rule %+v", r)
	}
	if a := r.Actions[0].Left; a.Name != "Create Dummy Bot" || len(a.Args) != 5 || a.Args[0].String() != "Hero(Baptiste)" || *a.Args[2].Num != -1 {
		t.Errorf("action 0 %s", a)
	}
	if w := r.Actions[1].Left; w.Name != "Wait" || *w.Args[0].Num != 0.25 || w.Args[1].Name != "Ignore Condition" {
		t.Errorf("action 1 %s", w)
	}
	if c := r.Conditions[0]; c.Op != "==" || c.Left.String() != "Is Button Held(Event Player, Button(Jump))" || c.Right.Name != "True" {
		t.Errorf("condition 0 %s %s %s", c.Left, c.Op, c.Right)
	}
	for _, r := range s.Rules {
		for _, a := range r.Actions {
			if a.Op == "=" && (a.Left.Of == nil || (a.Left.Of.Name != "Event Player" && a.Left.Of.Name != "Global")) {
				t.Errorf("rule %q: assignment target %s", r.Name, a.Left)
			}
		}
	}
}

// match is the match state the values read in the run: both players spawned, 0x101 holds Primary Fire, between rounds from a frame.
type match struct {
	held          uint64
	betweenRounds bool
	health        float64
	team          uint64
	heroes        []uint64
}

func (m *match) Spawned(uint32) bool                { return true }
func (m *match) Alive(uint32) bool                  { return true }
func (m *match) ButtonHeld(p uint32, b uint64) bool { return p == 0x101 && b == m.held }
func (m *match) BetweenRounds() bool                { return m.betweenRounds }
func (m *match) Host() uint32                       { return 0x101 }
func (m *match) OnTeam(p uint32, team uint64) bool  { return true }
func (m *match) Hero(uint32) uint64                 { return 0 }
func (m *match) UsingAbility(uint32, int) bool      { return false }
func (m *match) Health(uint32) float64              { return m.health }
func (m *match) UltimatePercent(uint32) float64     { return 100 }
func (m *match) Slot(p uint32) int                  { return int(p) - 0x101 }
func (m *match) TeamOf(uint32) uint64               { return m.team }
func (m *match) AllowedHeroes(uint32) []uint64      { return m.heroes }

// Catches: names that do not resolve through the 0x0DE strings (action 0 is "Set Global Variable", event 1 "Ongoing - Each
// Player", the six comparison symbols are the condition graph's operator members), a binder that maps the script to the wrong
// catalogue entries, and an executor that does not run the bound rules: over 120 frames with two spawned players, "reset cooldowns"
// fires once per player (Set Ability Cooldown's graph started 3 x 2), "fire triggers melee" only for the player holding
// Primary Fire (Press Button once), "between rounds reset" not until the match is between rounds, then once per player.
func TestTheSyntheticArenaBindsAndRuns(t *testing.T) {
	t.Parallel()
	_, s := syntheticArena(t)
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	if i := names.Actions["Set Global Variable"]; i != 0 || names.Events["Ongoing - Each Player"] != workshop.EventOngoingEachPlayer {
		t.Fatalf("Set Global Variable = action %d, Ongoing - Each Player = event %d", i, names.Events["Ongoing - Each Player"])
	}
	probe, err := workshop.NewExecutor(cat, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := probe.OpsByBehaviour(component(store, 1, &runtime.BaseWorld{}), operators(t, store, cat))
	t.Logf("operators %v", ops)
	for _, sym := range []string{"==", "!=", "<", "<=", ">", ">="} {
		if ops[sym] == 0 {
			t.Errorf("operator %q has no member among the condition graph's cases", sym)
		}
	}
	for _, n := range []string{"Primary Fire", "Jump", "Interact", "Ability 1", "All Teams", "Team 1"} {
		t.Logf("member %q: %+v", n, names.Members[n])
	}
	for _, n := range []string{"Button", "Hero", "Team"} {
		if i, ok := names.Values[n]; ok {
			t.Logf("value %q params %+v", n, cat.Values[i].Params)
		}
	}
	b := &workshop.Binder{Cat: cat, Names: names, Ops: ops, Heroes: workshop.HeroNames(store)}
	for _, n := range []string{"Ana", "D.Va", "Soldier: 76", "Baptiste"} {
		if b.Heroes[n] == 0 {
			t.Errorf("hero %q has no record", n)
		}
	}
	rules, cov := b.Bind(s)
	t.Logf("coverage: %s", cov)
	if len(cov.NotBound) != 0 || len(cov.Unknown) != 0 { // ws6: every enabled rule binds (23/23)
		t.Errorf("rules bound %d, not bound %v, unknown names %v", len(cov.Bound), cov.NotBound, cov.Unknown)
	}
	t.Logf("actions with graph %v", cov.GraphActions)
	t.Logf("values evaluated %v of %v", cov.EvalValues, cov.KnownValues)
	for n, why := range cov.NotBound {
		t.Logf("not bound %q: %s", n, why)
	}
	m := &match{}
	if ms := names.Members["Primary Fire"]; len(ms) > 0 {
		m.held = ms[0].ID
	}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x, err := workshop.NewExecutor(cat, store, rules)
	if err != nil {
		t.Fatal(err)
	}
	x.Match = m
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}, {Entity: 0x102, Comp: component(store, 0x102, globals)}}
	fired := map[string]int{}
	x.Logf = func(f string, a ...any) {
		if len(a) >= 2 {
			if name, ok := a[1].(string); ok {
				fired[name]++
			}
		}
	}
	for frame := 0; frame < 120; frame++ {
		if frame == 60 {
			m.betweenRounds = true
		}
		x.Tick(frame, players)
		if frame == 59 && fired["between rounds reset"] != 0 {
			t.Errorf("between rounds reset fired %d times before the match was between rounds", fired["between rounds reset"])
		}
	}
	t.Logf("fired %v; graphs started %v", fired, x.Ran)
	want := map[string]int{"reset cooldowns": 2, "fire triggers melee": 1, "between rounds reset": 2, "global round counter": 1}
	for n, w := range want {
		if fired[n] != w {
			t.Errorf("rule %q fired %d times, want %d", n, fired[n], w)
		}
	}
	if got := x.Ran[names.Actions["Set Ability Cooldown"]]; got != 6 {
		t.Errorf("Set Ability Cooldown graph started %d times, want 6", got)
	}
	if got := x.Ran[names.Actions["Press Button"]]; got != 1 {
		t.Errorf("Press Button graph started %d times, want 1", got)
	}
	for _, p := range players {
		if n := len(p.Comp.Instances()); n != 0 {
			t.Errorf("player %08X: %d instances left", p.Entity, n)
		}
	}
}

// Catches: a rule name with escaped quotes ending at the first \" (4J1T6: "Setup deadpool (so he can't \"die\")"), so the
// whole export failed to parse.
func TestARuleNameMayHoldEscapedQuotes(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText("rule(\"can't \\\"die\\\"\")\n{\n\tevent\n\t{\n\t\tOngoing - Global;\n\t}\n}\n\nrule(\"b\")\n{\n\tevent\n\t{\n\t\tOngoing - Global;\n\t}\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Rules) != 2 || s.Rules[0].Name != `can't "die"` {
		t.Errorf("rules %d, first %q; want 2, can't \"die\"", len(s.Rules), s.Rules[0].Name)
	}
}
