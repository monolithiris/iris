// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

const flowScript = `
rule("flow")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}
	conditions
	{
		Is Between Rounds == True;
	}
	actions
	{
		Set Move Speed(Event Player, 100);
		Wait(0.250, Ignore Condition);
		%s;
		Set Gravity(Event Player, 100);
	}
}
`

// runFlow runs flowScript with the flow action for one player between rounds for 100 frames and gives how many times Set
// Move Speed's and Set Gravity's graphs started.
func runFlow(t *testing.T, flow string) (speed, gravity int) {
	t.Helper()
	s, err := workshop.ParseText(fmt.Sprintf(flowScript, flow))
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.Bound) != 1 {
		t.Fatalf("%s: compile: %v, %s %v", flow, err, cov, cov.NotBound)
	}
	x.Match = &match{betweenRounds: true}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}}
	for frame := 0; frame < 100; frame++ {
		x.Tick(frame, players)
	}
	return x.Ran[names.Actions["Set Move Speed"]], x.Ran[names.Actions["Set Gravity"]]
}

// The Workshop flow actions Abort and Loop are graphs (catalogue 0x155 entries 6/7/88..93: 0x1377 "Loop", 0x1378 "Loop If
// Condition Is True", 0x1D9F "Loop If", 0x1DA0 "Loop If Condition Is False", 0x1DA6 "Abort", 0x1DA1 "Abort If", 0x1DA2/0x1DA3
// "Abort If Condition Is True/False") whose only own node is STUStatescriptActionAbortCGLogicAction / STUStatescriptActionLoopCGLogicAction (byte fields m_onlyIfConditionIsTrue = the "True"
// form, m_onlyIfConditionIsFalse = the "False" form). Catches: the nodes run as plain actions (Abort goes on to Set Gravity, Loop never
// restarts), the condition forms ignored or swapped (the rule's condition holds throughout).
func TestTheWorkshopFlowNodesStopOrRestartTheRule(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		flow          string
		loops, aborts bool
	}{
		{"Abort", false, true},
		{"Abort If(True)", false, true},
		{"Abort If(False)", false, false},
		{"Abort If Condition Is True", false, true},
		{"Abort If Condition Is False", false, false},
		{"Loop", true, true},
		{"Loop If(True)", true, true},
		{"Loop If(False)", false, false},
		{"Loop If Condition Is True", true, true},
		{"Loop If Condition Is False", false, false},
	} {
		speed, gravity := runFlow(t, c.flow)
		if (speed > 1) != c.loops || (gravity == 0) != c.aborts {
			t.Errorf("%s: Set Move Speed ran %d, Set Gravity %d; want loops %v (speed > 1), stops %v (no gravity)", c.flow, speed, gravity, c.loops, c.aborts)
		}
	}
}

// Catches: no budget for the actions of one tick across threads. Twelve rules that loop with no Wait ran stepBudget actions each,
// every tick (the tick grew with rules times players). With the shared budget a tick runs at most that many, the rules go on in
// the next tick, and the executor logs it once.
func TestRulesThatLoopWithoutWaitShareOneBudgetATick(t *testing.T) {
	t.Parallel()
	script := "variables\n{\n\tglobal:\n\t\t0: A\n}\n" + strings.Repeat(`
rule("spin")
{
	event
	{
		Ongoing - Global;
	}
	actions
	{
		While(True);
			Global.A += 1;
		End;
	}
}
`, 12)
	s, err := workshop.ParseText(script)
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
	var over []string
	x.Logf = func(format string, args ...any) {
		if line := fmt.Sprintf(format, args...); strings.Contains(line, "the rules ran") {
			over = append(over, line)
		}
	}
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}}
	a := func() float64 { return expr.Float(globals.EntityVar(0x7F00, expr.EntityVarKey(0))) }
	var budget float64
	for f := 0; f < 5; f++ {
		was := a()
		x.Tick(f, players)
		if len(over) == 1 && budget == 0 {
			fmt.Sscanf(over[0], "workshop: the rules ran %g", &budget)
		}
		// three actions a pass (While, the add, End): a tick past the budget added about a third of it, one more for each of
		// the twelve threads that a budget cut mid-pass
		if ran := a() - was; budget == 0 || ran <= 0 || ran > budget/3+12 {
			t.Fatalf("tick %d: A went up by %v, want 1 to %v (the budget's third); log %q", f, ran, budget/3+12, over)
		}
	}
	if len(over) != 1 {
		t.Fatalf("logged %q, want one line", over)
	}
}
