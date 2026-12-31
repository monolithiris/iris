// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// GetEntityCurrentPossessable reads component 44 at +0xD0 (the study's runs on a staged entity, table
// STUConfigVarGetEntityCurrentPossessable.entity): a player entity whose controlled body is not its primary one answers the
// controlled body, where the pawn (+0xD8) is the primary one.
func TestTheCurrentPossessableIsTheControlledBody(t *testing.T) {
	w := &BodyWorld{body: 0x10, FilterFacts: func(entity uint32) (EntityFacts, bool) {
		return EntityFacts{Player: true, Pawn: 0x30, Controlled: 0x40}, entity == 0x20
	}}
	if v, ok := w.Fact(expr.CurrentPossessableClass, 0x20, nil, nil); !ok || v != (expr.Entity{ID: 0x40}) {
		t.Fatalf("current possessable: %v %v, want the controlled body 0x40", v, ok)
	}
	if v, ok := w.Fact(expr.PawnClass, 0x20, nil, nil); !ok || v != (expr.Entity{ID: 0x30}) {
		t.Fatalf("pawn: %v %v, want the primary body 0x30", v, ok)
	}
}

func TestPawnAnswersTrackChangesWhileThePlayerIsTheSame(t *testing.T) {
	const controller, first, second = 0xA0000020, 0x40000001, 0x40000002
	pawn := uint32(first)
	w := &BodyWorld{
		FilterFacts: func(uint32) (EntityFacts, bool) { return EntityFacts{}, false },
		PawnFacts: func(entity uint32) (bool, uint32, bool, bool) {
			return true, pawn, entity == controller, true
		},
	}
	old, known := w.pawnOf(controller)
	if !known || old != (expr.Entity{ID: first}) {
		t.Fatalf("initial pawn = %v, %v", old, known)
	}
	for _, pawn = range []uint32{second, second, 0, first} {
		got, known := w.pawnOf(controller)
		if !known || got != (expr.Entity{ID: pawn}) || old != (expr.Entity{ID: first}) {
			t.Fatalf("after setting pawn %X: got %v, known %v, prior answer %v", pawn, got, known, old)
		}
	}
}

func BenchmarkPawnOf(b *testing.B) {
	const controller, pawn = 0xA0000020, 0x40000001
	w := &BodyWorld{
		FilterFacts: func(uint32) (EntityFacts, bool) { return EntityFacts{}, false },
		PawnFacts: func(entity uint32) (bool, uint32, bool, bool) {
			return true, pawn, entity == controller, true
		},
	}
	b.ReportAllocs()
	var got expr.Value
	for b.Loop() {
		got, _ = w.pawnOf(controller)
	}
	if got != (expr.Entity{ID: pawn}) {
		b.Fatalf("pawn = %v", got)
	}
}
