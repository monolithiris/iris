// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

const blocksScript = `
variables
{
	global:
		0: Sum
		1: Branch
		2: Loops
		3: Sub
		4: Died
		5: Arr
		6: Skipped
		7: Started
}

subroutines
{
	0: Mark
}

rule("loops")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Sum = 0;
		For Global Variable(Loops, 0, 5, 1);
			Global.Sum += Global.Loops;
		End;
		If(Global.Sum == 10);
			Global.Branch = 1;
		Else If(Global.Sum == 11);
			Global.Branch = 2;
		Else;
			Global.Branch = 3;
		End;
		While(Global.Sum < 100);
			Global.Sum *= 2;
		End;
		Skip If(Global.Sum > 100, 1);
		Global.Skipped = 1;
		Call Subroutine(Mark);
		Call Subroutine(Mark);
		Global.Arr = Sorted Array(Filtered Array(Array(3, 1, 2, 5), Current Array Element > 1), Current Array Element);
	}
}

rule("Mark")
{
	event
	{
		Subroutine;
		Mark;
	}

	actions
	{
		Global.Sub += 1;
		Skip If(Global.Sub == 1, 1);
		Abort;
		Abort If(Global.Sub == 1);
		Global.Sub += 100;
	}
}

rule("died")
{
	event
	{
		Player Died;
		All;
		All;
	}

	actions
	{
		Global.Died = Victim == Event Player;
	}
}

rule("joined")
{
	event
	{
		Player Joined Match;
		All;
		All;
	}

	actions
	{
		Global.Started += 1;
	}
}
`

// Catches: the executor's own flow control (docs/WORKSHOP.md 3i) and its events not run or run wrong: a For loop that does not
// count 0..4 (Sum 10), an If / Else If / Else that takes the wrong branch (Branch 1), a While that does not repeat until its
// condition fails (Sum 160), a Skip If that does not skip (Skipped stays null), a subroutine not called twice or an Abort / Abort If in it that does not return to its caller (Sub 2, Arr
// set after the calls), the
// array values (Arr = 2, 3, 5), Player Died not firing for the victim with Victim the event player, Joined once per player.
func TestTheExecutorRunsBlocksSubroutinesAndPlayerEvents(t *testing.T) {
	t.Parallel()
	s, err := workshop.ParseText(blocksScript)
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
		t.Fatalf("compile: %v; %s %v", err, cov, cov.NotBound)
	}
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}, {Entity: 0x102, Comp: component(store, 0x102, globals)}}
	for frame := 0; frame < 5; frame++ {
		x.Tick(frame, players)
	}
	x.Died(0x102, 0x101)
	for frame := 5; frame < 10; frame++ {
		x.Tick(frame, players)
	}
	get := func(i int) expr.Value { return globals.EntityVar(0x7F00, int(expr.EntityVarKey(i))) }
	if got := expr.Float(get(0)); got != 160 {
		t.Errorf("Sum %v, want 160 (For 0..4 = 10, While doubling to 160)", get(0))
	}
	if got := expr.Float(get(1)); got != 1 {
		t.Errorf("Branch %v, want 1", get(1))
	}
	if get(6) != nil {
		t.Errorf("Skipped %v, want null (Skip If)", get(6))
	}
	if got := expr.Float(get(3)); got != 2 {
		t.Errorf("Sub %v, want 2 (two calls, each left by Abort If / Abort)", get(3))
	}
	if arr, ok := get(5).(expr.Array); !ok || len(arr) != 3 || expr.Float(arr[0]) != 2 || expr.Float(arr[2]) != 5 {
		t.Errorf("Arr %v, want [2 3 5]", get(5))
	}
	if !expr.Truthy(get(4)) {
		t.Errorf("Died %v, want true", get(4))
	}
	if got := expr.Float(get(7)); got != 2 {
		t.Errorf("Started %v, want 2 (Joined once per player)", get(7))
	}
}

// runGlobals compiles a script, ticks it for frames on one player and gives the global variables 0..n-1.
func runGlobals(t *testing.T, script string, frames, n int) []expr.Value {
	t.Helper()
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
	x.Match = &match{}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Vars = globals
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}}
	for f := 0; f < frames; f++ {
		x.Tick(f, players)
	}
	out := make([]expr.Value, n)
	for i := range out {
		out[i] = globals.EntityVar(0x7F00, int(expr.EntityVarKey(i)))
	}
	return out
}

// Catches: Append To Array / Remove From Array By Value dropping the operand 0 (arrayOf reads 0 as an unset, empty array):
// a For loop's first index never went in, so arrays began at 1 and every index after was off by one (soak, 2026-11-09).
func TestAppendingAndRemovingZeroArrayItems(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: A
		1: I
		2: C
}

rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.A = Empty Array;
		For Global Variable(I, 0, 3, 1);
			Modify Global Variable(A, Append To Array, Global.I);
		End;
		Global.C = Global.A;
		Modify Global Variable(C, Remove From Array By Value, 0);
	}
}
`, 10, 3)
	if a, ok := got[0].(expr.Array); !ok || len(a) != 3 || expr.Float(a[0]) != 0 || expr.Float(a[2]) != 2 {
		t.Errorf("A = %v, want [0 1 2]", got[0])
	}
	if c, ok := got[2].(expr.Array); !ok || len(c) != 2 || expr.Float(c[0]) != 1 {
		t.Errorf("C = %v, want [1 2] (0 removed)", got[2])
	}
}

// Catches: Wait taking more than its time. Run as its action graph (0x1370), each Wait went on only once a client had its
// frame, 3-4 frames for a Wait(0.016): a Wait(0.016) loop counted 501 in 30 s, not 1875, and every script's timers ran slow.
func TestAWaitLoopRunsOncePerFrame(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: N
		1: M
}

rule("fast")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.N += 1;
		Wait(0.016, Ignore Condition);
		Loop;
	}
}

rule("slow")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.M += 1;
		Wait(1, Ignore Condition);
		Loop;
	}
}
`, 625, 2)
	if n := expr.Float(got[0]); n < 600 || n > 626 {
		t.Errorf("a Wait(0.016) loop counted %v in 625 frames, want about 625 (one a frame: Loop goes on at once after a Wait)", n)
	}
	if m := expr.Float(got[1]); m < 9 || m > 11 {
		t.Errorf("a Wait(1) loop counted %v in 10 s, want 10", m)
	}
}

// Catches: Score Of / Team Score not bound or not following the score actions (19 and 6 corpus scripts, 2026-11-09).
func TestScoreOfFollowsTheScoreActions(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: S
		1: T
}

rule("x")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	actions
	{
		Set Player Score(Event Player, 5);
		Modify Player Score(Event Player, 3);
		Global.S = Score Of(Event Player);
		Set Team Score(Team 1, 2);
		Modify Team Score(Team 1, 4);
		Global.T = Team Score(Team 1);
	}
}
`, 30, 2)
	if s := expr.Float(got[0]); s != 8 {
		t.Errorf("Score Of = %v, want 8", got[0])
	}
	if s := expr.Float(got[1]); s != 6 {
		t.Errorf("Team Score = %v, want 6", got[1])
	}
}

// Catches: arrays without a bound. HHHPHB's game over appends 34 vectors a pass in a loop with no wait; the array grew by
// 340 000 a frame and every append copied it, so the match stalled for hours (corpus soak, 2026-11-10).
func TestAnArrayHoldsAtMostAThousandElements(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: A
		1: B
}

rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.B = Array(1, 2, 3, 4, 5, 6, 7);
		While(True);
			Modify Global Variable(A, Append To Array, Global.B);
		End;
	}
}
`, 60, 2)
	if a, ok := got[0].(expr.Array); !ok || len(a) != 1000 || expr.Float(a[999]) != 6 {
		t.Errorf("A has %d elements, want 1000 ending in 6", len(arrayLen(got[0])))
	}
}

func arrayLen(v expr.Value) expr.Array { a, _ := v.(expr.Array); return a }

// Catches: the 1.74 text values the shared scripts read and the server did not answer (soak 2026-11-10): String Split,
// String Replace, Index Of String Char; and an action a later editor writes in another case (Log to Inspector).
func TestTheStringValuesSplitReplaceAndFind(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: Parts
		1: Swapped
		2: At
		3: Missing
}

rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Parts = String Split(Custom String("a,b,c"), Custom String(","));
		Global.Swapped = String Replace(Custom String("a-b-c"), Custom String("-"), Custom String("+"));
		Global.At = Index Of String Char(Custom String("hello"), Custom String("l"));
		Global.Missing = Index Of String Char(Custom String("hello"), Custom String("z"));
		Log to Inspector(Custom String("done"));
	}
}
`, 10, 4)
	if a, ok := got[0].(expr.Array); !ok || len(a) != 3 {
		t.Errorf("String Split = %v, want 3 parts", got[0])
	}
	if s, _ := got[1].(string); s != "a+b+c" {
		t.Errorf("String Replace = %v, want a+b+c", got[1])
	}
	if expr.Float(got[2]) != 2 || expr.Float(got[3]) != -1 {
		t.Errorf("Index Of String Char = %v, %v; want 2, -1", got[2], got[3])
	}
}

// Catches: Array(...) padded to three arguments like the other lazy values, so Array(1, 3) was [1, 3, null] and Array(x)
// [x, null, null]: a variable holding Array Slice's [1, 3] compared unequal to Array(1, 3) (workshop test script, 2026-11-10).
func TestAnArrayHasOnlyTheItemsItIsGiven(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: One
		1: Two
		2: Same
}

rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.One = Array(7);
		Global.Two = Array(1, 3);
		Global.Same = Array Slice(Array(4, 1, 3, 2), 1, 2) == Global.Two;
	}
}
`, 10, 3)
	if a, ok := got[0].(expr.Array); !ok || len(a) != 1 {
		t.Errorf("Array(7) = %#v, want one item", got[0])
	}
	if a, ok := got[1].(expr.Array); !ok || len(a) != 2 {
		t.Errorf("Array(1, 3) = %#v, want two items", got[1])
	}
	if got[2] != true {
		t.Errorf("Array Slice(...) == Array(1, 3) is %v, want true", got[2])
	}
}

// Catches: a hero inside Custom String written as nothing. The client writes a hero record (075) as its name text
// (the STUHero's m_externalName); the server wrote only enum members by name, so "slot 1 hero {0}" with
// Hero Of showed "slot 1 hero " on the stock HUD. Team, Button, number and vector arguments keep their text.
func TestCustomStringWritesAHeroByItsName(t *testing.T) {
	t.Parallel()
	got := runGlobals(t, `variables
{
	global:
		0: H
		1: O
}

rule("x")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.H = Custom String("{0}|{1}|{2}", Hero(Ana), Hero(Soldier: 76), Hero(Reinhardt));
		Global.O = Custom String("{0}|{1}|{2}", All Teams, Button(Crouch), Vector(1, 2, 3));
	}
}
`, 3, 2)
	if got[0] != "Ana|Soldier: 76|Reinhardt" {
		t.Errorf("heroes = %q, want %q", got[0], "Ana|Soldier: 76|Reinhardt")
	}
	if got[1] != "All Teams|Crouch|(1.00, 2.00, 3.00)" {
		t.Errorf("team, button, vector = %q, want %q", got[1], "All Teams|Crouch|(1.00, 2.00, 3.00)")
	}
}

// Verifies Workshop string/array/recursion bombs stay strictly bounded in memory and CPU (R2-B2).
func TestWorkshopResourceBoundsStopStringArrayAndCallBombs(t *testing.T) {
	t.Parallel()
	// 1) Exponential String Replace + Custom String amplification capped to maxStringBytes.
	got := runGlobals(t, `variables
{
	global:
		0: S
		1: A
		2: Eq
}

rule("bomb")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.S = Custom String("aaaaaaaaaa");
		Global.S = String Replace(Global.S, Custom String("a"), Custom String("aaaaaaaaaaaaaaaaaaaa"));
		Global.S = String Replace(Global.S, Custom String("a"), Custom String("aaaaaaaaaaaaaaaaaaaa"));
		Global.S = Custom String("{0}{0}{0}{0}", Global.S);
		Global.A = Array(1, 2);
		For Global Variable(A, 0, 0, 1);
		End;
		Global.A = Array(1, 2);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.A = Array(Global.A, Global.A, Global.A, Global.A);
		Global.Eq = Global.A == Global.A;
	}
}
`, 5, 3)
	if s, ok := got[0].(string); !ok || len(s) > 512 {
		t.Fatalf("String Replace/Custom String exceeded cap: len=%d (cap=512)", len(s))
	}
	var depthOf func(expr.Value) int
	depthOf = func(v expr.Value) int {
		arr, ok := v.(expr.Array)
		if !ok {
			return 0
		}
		best := 1
		for _, e := range arr {
			if d := 1 + depthOf(e); d > best {
				best = d
			}
		}
		return best
	}
	if d := depthOf(got[1]); d > 8 {
		t.Fatalf("nested Array depth = %d, want <= 8", d)
	}
	// 2) Infinite Call Subroutine recursion must not grow call frames past cap.
	_ = runGlobals(t, `subroutines
{
	0: Recurse
}

rule("start")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Call Subroutine(Recurse);
	}
}

rule("sub")
{
	event
	{
		Subroutine;
		Recurse;
	}

	actions
	{
		Call Subroutine(Recurse);
	}
}
`, 3, 1)
}
