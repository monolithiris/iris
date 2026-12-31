// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"openwatch/internal/game/script/expr"
)

// Catches: an expression reader that only knows the call form (the later editors write a + b, a == b, !a, a && b, a ? b : c,
// x[i]), wrong precedence (* over +, comparison under arithmetic, && over ||), names cut at their dots, colons or dashes
// ("D.Va", "Soldier: 76", "Create In-World Text"), member access after a call, a bare condition not read as "== True".
func TestTheTextReaderReadsTheInfixForm(t *testing.T) {
	t.Parallel()
	s := &Script{GlobalVars: map[int]string{0: "Score"}, PlayerVars: map[int]string{3: "hits"}}
	for _, c := range []struct{ in, want string }{
		{"1 + 2 * 3", "Add(1, Multiply(2, 3))"},
		{"(1 + 2) * 3", "Multiply(Add(1, 2), 3)"},
		{"Global.Score + 0.200 >= 5 && !Is Alive(Event Player) || True", "Or(And(Compare(Add(Global.Score, 0.2), >=, 5), Not(Is Alive(Event Player))), True)"},
		{"Event Player.hits[2] == -1", "Compare(Value In Array(Event Player.hits, 2), ==, -1)"},
		{"Global.Score ? Hero(Soldier: 76) : Hero(D.Va)", "If-Then-Else(Global.Score, Hero(Soldier: 76), Hero(D.Va))"},
		{"Players In Slot(0, Team 1).hits", "Players In Slot(0, Team 1).hits"},
		{"Global.B", "Global.B"},
		{"-Facing Direction Of(Event Player)", "Multiply(Facing Direction Of(Event Player), -1)"},
		{"2 ^ 3 % 4", "Modulo(Raise To Power(2, 3), 4)"},
		{"Custom String(\"a, (b)\", 1)", "Custom String(\"a, (b)\", 1)"},
		{"Eye Position(Event Player)\n\t\t\t+ Facing Direction Of(Event Player) * 2", "Add(Eye Position(Event Player), Multiply(Facing Direction Of(Event Player), 2))"},
	} {
		if got := s.parseExpr(c.in).String(); got != c.want {
			t.Errorf("%q: %s, want %s", c.in, got, c.want)
		}
	}
	src := `variables {
global:
0: Score
}
rule("r") { event { Ongoing - Global; } conditions { Is Alive(Event Player); Global.Score < 3; }
actions { Global.Score[1] += 2; If(Global.Score == 1); Wait(1, Ignore Condition); End; } }`
	sc, err := ParseText(src)
	if err != nil {
		t.Fatal(err)
	}
	r := sc.Rules[0]
	if len(r.Conditions) != 2 || r.Conditions[0].Op != "==" || r.Conditions[0].Right.Name != "True" || r.Conditions[1].Op != "<" ||
		r.Conditions[1].Left.String() != "Global.Score" {
		t.Errorf("conditions %+v", r.Conditions)
	}
	if a := r.Actions[0]; a.Op != "+=" || a.Left.String() != "Value In Array(Global.Score, 1)" || len(r.Actions) != 4 {
		t.Errorf("actions %+v", r.Actions)
	}
}

// Catches: blocks linked to the wrong action (an If's false branch, an Else If chain, a While's way back, a Break's exit), and
// an End without a block refused, a block left open not closed at the end.
func TestFlowBlocksLink(t *testing.T) {
	t.Parallel()
	k := func(kinds ...int) []Call {
		out := make([]Call, len(kinds))
		for i, kd := range kinds {
			out[i].Flow.Kind = kd
		}
		return out
	}
	// 0 If, 1 x, 2 Else If, 3 x, 4 Else, 5 x, 6 End, 7 While, 8 Break, 9 End
	acts := k(FlowIf, FlowNone, FlowElseIf, FlowNone, FlowElse, FlowNone, FlowEnd, FlowWhile, FlowBreak, FlowEnd)
	acts, err := link(acts, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := []int{acts[0].Flow.Jump, acts[2].Flow.Jump, acts[2].Flow.End, acts[4].Flow.End, acts[6].Flow.Jump, acts[7].Flow.End, acts[9].Flow.Jump, acts[8].Flow.End}
	want := []int{2, 4, 6, 6, -1, 9, 7, 9}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("jumps %v, want %v", got, want)
			break
		}
	}
	for _, bad := range [][]Call{k(FlowElse, FlowEnd), k(FlowBreak)} {
		if _, err := link(bad, 0); err == nil {
			t.Errorf("%v linked", bad)
		}
	}
	// an End without a block does nothing (5D4FX, FBZHE)
	if lone, err := link(k(FlowEnd), 0); err != nil || lone[0].Flow.Kind != FlowSkip {
		t.Errorf("lone End: %v %v", lone, err)
	}
	// a Continue outside a loop does nothing (a comment's carrier)
	if lone, err := link(k(FlowContinue), 0); err != nil || lone[0].Flow.Kind != FlowSkip {
		t.Errorf("lone Continue: %v %v", lone, err)
	}
	// an If left open at the end of the actions is closed there
	if open, err := link(k(FlowIf, FlowNone), 0); err != nil || len(open) != 3 || open[0].Flow.Jump != 2 {
		t.Errorf("open If: %v %v", open, err)
	}
}

// Catches: the server's values computing the wrong thing (vector arithmetic, angles, array values, string formatting).
func TestTheServerValuesCompute(t *testing.T) {
	t.Parallel()
	ev := Event{}
	v := func(name string, a ...expr.Value) expr.Value {
		for len(a) < 6 {
			a = append(a, nil)
		}
		return builtins[name](ev, a)
	}
	near := func(name string, got expr.Value, want float64) {
		if math.Abs(expr.Float(got)-want) > 1e-4 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	a, b := expr.Vec3{X: 1, Y: 2, Z: 3}, expr.Vec3{X: 4, Y: 6, Z: 3}
	near("Distance Between", v("Distance Between", a, b), 5)
	if got := v("Add", a, b); got != (expr.Vec3{X: 5, Y: 8, Z: 6}) {
		t.Errorf("Add %v", got)
	}
	if got := v("Multiply", a, 2.0); got != (expr.Vec3{X: 2, Y: 4, Z: 6}) {
		t.Errorf("Multiply %v", got)
	}
	near("Divide by 0", v("Divide", 1.0, 0.0), 0)
	near("Modulo", v("Modulo", -7.0, 3.0), -1)
	d := v("Direction From Angles", 90.0, 0.0).(expr.Vec3)
	near("Direction From Angles 90 x", d.X, 1)
	near("Horizontal Angle From Direction", v("Horizontal Angle From Direction", expr.Vec3{X: 1}), 90)
	near("Vertical Angle From Direction (up)", v("Vertical Angle From Direction", expr.Vec3{Y: 1}), -90)
	near("Angle Between Vectors", v("Angle Between Vectors", expr.Vec3{X: 1}, expr.Vec3{Z: 1}), 90)
	// the client's text (0DE...BEBA): wrapped within +/- 180, positive when the second angle is greater
	near("Angle Difference 170 -170", v("Angle Difference", 170.0, -170.0), 20)
	near("Angle Difference -170 170", v("Angle Difference", -170.0, 170.0), -20)
	near("Angle Difference 0 190", v("Angle Difference", 0.0, 190.0), -170)
	near("Angle Difference 10 30", v("Angle Difference", 10.0, 30.0), 20)
	// the client's text (0DE...C415, C457): a negative base is 0; Modify's Raise To Power is 0 for a variable of 0 or less
	near("Raise To Power -2 2", v("Raise To Power", -2.0, 2.0), 0)
	near("Raise To Power 2 3", v("Raise To Power", 2.0, 3.0), 8)
	near("Modify Raise To Power 0 2", modifyValue(ev, "Raise To Power", 0.0, 2.0), 0)
	near("Modify Raise To Power -2 2", modifyValue(ev, "Raise To Power", -2.0, 2.0), 0)
	near("Modify Raise To Power 2 3", modifyValue(ev, "Raise To Power", 2.0, 3.0), 8)
	// the client's texts: Null is "Equivalent to the real number 0 for the purposes of comparison"; String Length is "0 if the
	// value is not a string"; Array Slice gives "fewer elements if the specified range exceeds the bounds"; Custom String's
	// "double curly braces" bypass the replacement; Ray Cast Hit Normal is "from End Pos to Start Pos if no hit occurs"
	for _, c := range []struct {
		a, b expr.Value
		op   string
		want bool
	}{{0.0, expr.Entity{}, "==", true}, {expr.Entity{}, 0.0, "==", true}, {expr.Entity{}, nil, "==", true},
		{expr.Entity{ID: 5}, expr.Entity{}, "!=", true}, {1.0, expr.Entity{}, "==", false}} {
		if got := v("Compare", c.a, c.op, c.b); got != c.want {
			t.Errorf("Compare(%v, %s, %v) = %v, want %v", c.a, c.op, c.b, got, c.want)
		}
	}
	// Catches: a text without a limit, which a loop with no Wait doubled to megabytes (#795).
	text := expr.Value("é")
	for range 14 {
		text = v("Custom String", "{0}{1}", text, text)
	}
	if s := text.(string); len(s) != maxText || !utf8.ValidString(s) {
		t.Errorf("a text doubled 14 times has %d bytes (valid %v), want %d", len(s), utf8.ValidString(s), maxText)
	}
	odd := v("Custom String", "a{0}", text).(string)
	if len(odd) != maxText-1 || !utf8.ValidString(odd) {
		t.Errorf("a cut inside a character leaves %d bytes (valid %v), want %d", len(odd), utf8.ValidString(odd), maxText-1)
	}
	if s := v("String Replace", strings.Repeat("a", 3000), "a", "bc").(string); s != strings.Repeat("bc", maxText/2) {
		t.Errorf("String Replace past the limit gives %d bytes, want the first %d of the whole", len(s), maxText)
	}
	if s := v("String Replace", "banana", "a", "").(string); s != "bnn" {
		t.Errorf("String Replace with nothing = %q, want bnn", s)
	}
	// Null is a number in arithmetic too. Catches: Null + True was the vector (1, 1, 1), so a loop that counts from Null never ended (#792).
	for _, c := range []struct {
		name      string
		got, want expr.Value
	}{{"Null + True", v("Add", expr.Entity{}, true), 1.0}, {"Null - 2", v("Subtract", expr.Entity{}, 2.0), -2.0},
		{"3 * Null", v("Multiply", 3.0, expr.Entity{}), 0.0}, {"Null / 4", v("Divide", expr.Entity{}, 4.0), 0.0},
		{"Null + Null", v("Add", expr.Entity{}, expr.Entity{}), 0.0}, {"Modify Null Add True", modifyValue(ev, "Add", expr.Entity{}, true), 1.0}} {
		if c.got != c.want { // the kind too: near takes a vector's X
			t.Errorf("%s = %#v, want the number %v", c.name, c.got, c.want)
		}
	}
	if got := v("Add", expr.Entity{}, expr.Vec3{X: 1, Y: 2, Z: 3}); got != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
		t.Errorf("Null + a vector = %v, want the vector", got)
	}
	near("String Length of a number", v("String Length", 123.0), 0)
	near("String Length", v("String Length", "abc"), 3)
	if got := v("Array Slice", expr.Array{1.0, 2.0, 3.0}, -1.0, 2.0); !expr.Equal(got, expr.Array{1.0}) {
		t.Errorf("Array Slice(Array(1, 2, 3), -1, 2) = %v, want [1]", got)
	}
	if got := v("Custom String", "{{0}} is {0}", 5.0); got != "{0} is 5" {
		t.Errorf("Custom String with double braces = %q, want %q", got, "{0} is 5")
	}
	if got := v("Ray Cast Hit Normal", expr.Vec3{}, expr.Vec3{Z: 10}); got != (expr.Vec3{Z: -1}) {
		t.Errorf("Ray Cast Hit Normal with no hit = %v, want (0, 0, -1)", got)
	}
	near("Count Of", v("Count Of", expr.Array{1.0, 2.0, 3.0}), 3)
	near("Index Of Array Value", v("Index Of Array Value", expr.Array{1.0, 2.0, 3.0}, 3.0), 2)
	if got := v("Remove From Array", expr.Array{1.0, 2.0, 3.0, 2.0}, 2.0); len(got.(expr.Array)) != 2 {
		t.Errorf("Remove From Array %v", got)
	}
	if got := v("Array Slice", expr.Array{1.0, 2.0, 3.0, 4.0}, 1.0, 2.0); len(got.(expr.Array)) != 2 || got.(expr.Array)[0] != 2.0 {
		t.Errorf("Array Slice %v", got)
	}
	if got := v("Custom String", "{0} has {1} at {2}", "A", 2.5, a); got != "A has 2.50 at (1.00, 2.00, 3.00)" {
		t.Errorf("Custom String %q", got)
	}
	// the client's text of a value, which Custom String writes
	// each input with: an integer within 1.19e-5 of one, else two decimals; an array's first element; Null "0"
	for _, c := range []struct {
		v    expr.Value
		want string
	}{
		{7.0, "7"}, {-3.0, "-3"}, {1.0 / 3, "0.33"}, {2.000001, "2"}, {2.5, "2.50"}, {0.1, "0.10"}, {-0.004, "-0.00"},
		{1e6, "1000000"}, {true, "True"}, {expr.Array{3.0, 4.0}, "3"}, {expr.Array{}, "0"}, {expr.Entity{}, "0"},
		{expr.Color(0x80FF4020), "(32, 64, 255, 128)"},
	} {
		if got := v("Custom String", "{0}", c.v); got != c.want {
			t.Errorf("Custom String(%v) = %q, want %q", c.v, got, c.want)
		}
	}
	if got := v("Compare", 3.0, "<", 5.0); got != true {
		t.Errorf("Compare %v", got)
	}
	arr := Literal{V: expr.Array{3.0, 1.0, 2.0}}
	elem := call{f: builtins["Current Array Element"]}
	sorted := lazyBuiltins["Sorted Array"](ev, []Value{arr, elem})
	if s := sorted.(expr.Array); s[0] != 1.0 || s[2] != 3.0 {
		t.Errorf("Sorted Array %v", s)
	}
	gt := call{f: builtins["Compare"], args: []Value{elem, Literal{V: ">"}, Literal{V: 1.5}}}
	if f := lazyBuiltins["Filtered Array"](ev, []Value{arr, gt}).(expr.Array); len(f) != 2 {
		t.Errorf("Filtered Array %v", f)
	}
	if lazyBuiltins["Is True For All"](ev, []Value{arr, gt}) != false || lazyBuiltins["Is True For Any"](ev, []Value{arr, gt}) != true {
		t.Errorf("Is True For All/Any")
	}
}

// Catches: the export's Workshop Settings not kept for the Workshop Setting values (settings { workshop { Name: value } }).
func TestTheExportsWorkshopSettingsAreKept(t *testing.T) {
	t.Parallel()
	s, err := ParseText("settings\n{\n\tworkshop\n\t{\n\t\tRound Count: 7\n\t\tHard Mode: On\n\t}\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	if s.Workshop["Round Count"] != "7" || s.Workshop["Hard Mode"] != "On" {
		t.Errorf("workshop settings %v", s.Workshop)
	}
	x := &Executor{Settings: s.Workshop}
	ev := Event{X: x}
	if got := setting("integer")(ev, []expr.Value{"Game", "Round Count", 3.0}); got != 7.0 {
		t.Errorf("Workshop Setting Integer %v, want 7", got)
	}
	if got := setting("toggle")(ev, []expr.Value{"Game", "Hard Mode", false}); got != true {
		t.Errorf("Workshop Setting Toggle %v, want true", got)
	}
	if got := setting("combo")(ev, []expr.Value{"Game", "Missing", 2.0, expr.Array{}}); got != 2.0 {
		t.Errorf("Workshop Setting Combo %v, want its default 2", got)
	}
}

// Catches: the old export's Compare(x, !=, y) unread. An operator standing alone as an argument failed the parse, so the whole
// action was one unknown name and its rule went unbound (2DK1M's Skip If(Compare(..., !=, Event Player), 1)).
func TestTheOldExportsCompareReadsItsOperator(t *testing.T) {
	t.Parallel()
	s := &Script{GlobalVars: map[int]string{0: "A"}}
	for _, op := range []string{"==", "!=", "<=", ">=", "<", ">"} {
		e := s.parseExpr("Skip If(Compare(Player Variable(Event Player, A), " + op + ", 1), 1)")
		if !e.Call || len(e.Args) != 2 || !e.Args[0].Call || e.Args[0].Name != "Compare" || len(e.Args[0].Args) != 3 ||
			e.Args[0].Args[1].Name != op {
			t.Errorf("%s: %s", op, e)
		}
	}
}

// Catches: Custom Color sent as an unresolved call, which Create Icon's colour reads plain (an empty icon, live 2026-11-10),
// then as an int, which the parameter read clamped to 0. It is the colour value: a byte per channel, R low, A high.
func TestACustomColorIsAColourValue(t *testing.T) {
	for _, c := range []struct {
		in   [4]float64
		want expr.Color
	}{
		{[4]float64{255, 255, 255, 255}, 0xFFFFFFFF},
		{[4]float64{255, 128, 213, 255}, 0xFFD580FF},
		{[4]float64{77, 255, 166, 0}, 0x00A6FF4D},
		{[4]float64{300, -5, 0, 0}, 0x000000FF},
	} {
		if got := customColor(Event{}, []expr.Value{c.in[0], c.in[1], c.in[2], c.in[3]}); got != c.want {
			t.Errorf("Custom Color%v = %v, want %#x", c.in, got, c.want)
		}
	}
}

type objectiveMatch struct {
	MatchState
	on map[uint32]bool
}

func (m objectiveMatch) OnObjective(p uint32) bool { return m.on[p] }

// Catches: All Players On / Not On Objective unbound (a rule naming them never ran) or the two filters swapped.
func TestAllPlayersOnObjectiveSplitsThePlayers(t *testing.T) {
	t.Parallel()
	ev := Event{Players: []uint32{1, 2, 3}, Match: objectiveMatch{on: map[uint32]bool{2: true}}}
	on := builtins["All Players On Objective"](ev, []expr.Value{nil}).(expr.Array)
	off := builtins["All Players Not On Objective"](ev, []expr.Value{nil}).(expr.Array)
	if len(on) != 1 || on[0] != (expr.Entity{ID: 2}) || len(off) != 2 || off[0] != (expr.Entity{ID: 1}) || off[1] != (expr.Entity{ID: 3}) {
		t.Errorf("on %v, off %v", on, off)
	}
}

type buttonMatch struct {
	MatchState
	held uint64
}

func (m buttonMatch) ButtonHeld(_ uint32, b uint64) bool { return b == m.held }

// Catches: Is Firing Primary false while the button is held, in a script that never names Primary Fire (the member's id was
// known only once the binder had bound that member).
func TestIsFiringPrimaryKnowsTheButtonUnnamed(t *testing.T) {
	t.Parallel()
	x := &Executor{memberNames: map[uint64]string{0x10: "Primary Fire", 0x11: "Secondary Fire"}}
	ev, p := Event{X: x, Match: buttonMatch{held: 0x10}}, []expr.Value{expr.Entity{ID: 1}}
	if !expr.Truthy(builtins["Is Firing Primary"](ev, p)) || expr.Truthy(builtins["Is Firing Secondary"](ev, p)) {
		t.Errorf("Is Firing Primary %v, Is Firing Secondary %v with Primary Fire held; want true, false",
			builtins["Is Firing Primary"](ev, p), builtins["Is Firing Secondary"](ev, p))
	}
}

// Catches: a Skip count that is negative or NaN sets the next action before the first one, and the rule panics. The match then
// stops every Workshop rule. A negative or NaN count skips nothing (the next action runs); one past the end skips the rest.
func TestASkipWithANegativeOrNaNCountDoesNotPanic(t *testing.T) {
	t.Parallel()
	const next = 1
	for _, c := range []struct {
		count float64
		runs  int
	}{{-5, 1}, {math.NaN(), 1}, {0, 1}, {1, 0}, {math.Inf(1), 0}} {
		x := &Executor{Ran: map[int]int{}, Rules: []Rule{{Name: "skip", Actions: []Call{
			{Flow: Flow{Kind: FlowSkip, Count: Literal{V: c.count}}},
			{Action: next, Flow: Flow{Kind: FlowSetVar, Var: VarRead{Global: true}, Value: Literal{V: 1.0}}},
		}}}}
		key := threadKey{0, 0}
		th := &thread{frames: []callFrame{{rule: 0}}}
		x.threads = map[threadKey]*thread{key: th}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("Skip(%v) panicked: %v", c.count, r)
				}
			}()
			x.run(key, th, 0)
		}()
		if x.Ran[next] != c.runs {
			t.Errorf("Skip(%v): the next action ran %d times, want %d", c.count, x.Ran[next], c.runs)
		}
	}
}

// Catches: Random Integer with a bound past int64 (Inf, NaN, 1e19) giving rand a negative range and panicking, or answering
// outside its bounds.
func TestRandomIntegerWithAHugeBoundDoesNotPanic(t *testing.T) {
	t.Parallel()
	f := builtins["Random Integer"]
	inf, nan := math.Inf(1), math.NaN()
	for _, c := range []struct{ lo, hi, min, max float64 }{
		{0, inf, 0, 1 << 63},
		{0, nan, 0, 0},
		{nan, 5, 0, 5},
		{5, nan, 0, 5},
		{-inf, -1, -(1 << 63), -1},
		{-1, -inf, -(1 << 63), -1},
		{0, 1e19, 0, 1 << 63},
		{-inf, inf, -(1 << 63), 1 << 63},
		{0, 1e17, 0, 1e17},
		{3, 3, 3, 3},
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("Random Integer(%v, %v) panicked: %v", c.lo, c.hi, r)
				}
			}()
			for range 8 {
				if got := expr.Float(f(Event{}, []expr.Value{c.lo, c.hi})); got < c.min || got > c.max || got != math.Round(got) {
					t.Errorf("Random Integer(%v, %v) = %v, want a whole number in [%v, %v]", c.lo, c.hi, got, c.min, c.max)
				}
			}
		}()
	}
}

// Catches: Random Integer giving up on a valid range wider than 2^62 (or one whose width does not fit int64) and returning
// the low bound every time.
func TestRandomIntegerDrawsAcrossAValidLargeRange(t *testing.T) {
	t.Parallel()
	f := builtins["Random Integer"]
	for _, c := range []struct{ lo, hi float64 }{
		{0, 1 << 62},
		{-(1 << 62), 1 << 62},
		{-(1 << 63), 1 << 62},
		{-(1 << 63), math.Nextafter(1<<63, 0)},
	} {
		lows := 0
		for range 24 {
			got := expr.Float(f(Event{}, []expr.Value{c.lo, c.hi}))
			if got < c.lo || got > c.hi || got != math.Round(got) {
				t.Fatalf("Random Integer(%v, %v) = %v, want a whole number in the range", c.lo, c.hi, got)
			}
			if got == c.lo {
				lows++
			}
		}
		if lows == 24 {
			t.Errorf("Random Integer(%v, %v) returned the low bound on all 24 calls", c.lo, c.hi)
		}
	}
}
