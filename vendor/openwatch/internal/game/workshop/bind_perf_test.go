// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

func TestBoundBuiltinOnlyStoresExplicitArguments(t *testing.T) {
	s := &Script{}
	b := &Binder{Names: &Names{}}
	e := s.parseExpr(`Custom String("{0}|{1}|{4}|{5}", Evaluate Once(Event Player), If-Then-Else(False, Health(Event Player), "safe"))`)
	v, err := b.value(e)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(v.(call).args); got != 3 {
		t.Errorf("stored %d expressions for 3 explicit arguments", got)
	}
	// The nil MatchState inside this value would panic if the unchosen branch read Health.
	ev := Event{Player: 43, Match: struct{ MatchState }{}}
	if got := Freeze(v, Event{Player: 42}).Eval(ev); got != "Entity 42|safe||{5}" {
		t.Fatalf("frozen Custom String = %q, want %q", got, "Entity 42|safe||{5}")
	}

	extra := s.parseExpr(`Custom String("{6}", 1, 2, 3, 4, 5, 6, "extra")`)
	v, err = b.value(extra)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Eval(ev); got != "extra" {
		t.Fatalf("Custom String with extra arguments = %q, want extra", got)
	}
}

func TestBuiltinCanReturnItsArgumentSlice(t *testing.T) {
	v := call{
		f:       func(_ Event, args []expr.Value) expr.Value { return expr.Array(args) },
		args:    []Value{EventPlayer{}},
		minArgs: 6,
	}
	first := v.Eval(Event{Player: 42}).(expr.Array)
	second := v.Eval(Event{Player: 43}).(expr.Array)
	if first[0] != (expr.Entity{ID: 42}) || second[0] != (expr.Entity{ID: 43}) {
		t.Fatalf("arguments are %v and %v, want distinct players", first, second)
	}
}

func BenchmarkBoundWorkshopValues(b *testing.B) {
	s := &Script{}
	binder := &Binder{Names: &Names{}}
	for _, c := range []struct {
		name, source string
	}{
		{"EventPlayer", "Event Player"},
		{"NestedArithmetic", "Add(Current Array Index, Multiply(3, 2))"},
		{"ArrayPredicate", "Is True For Any(Array(1, 2, 3, 4, 5, 6), Current Array Element > 5)"},
		{"FrozenText", `Custom String("Player: {0}", Evaluate Once(Event Player))`},
	} {
		v, err := binder.value(s.parseExpr(c.source))
		if err != nil {
			b.Fatal(err)
		}
		ev := Event{Player: 42, Index: 3}
		v = Freeze(v, ev)
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				v.Eval(ev)
			}
		})
	}
}
