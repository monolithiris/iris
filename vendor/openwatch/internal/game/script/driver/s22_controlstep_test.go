// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// controlLister is a stepLister that also walks as the stock step does: players with the bodies they control.
type controlLister struct {
	stepLister
	pairs  []driver.Controlled
	asked  data.Object
	called bool
}

func (l *controlLister) ListControlled(_ *runtime.Instance, filter data.Object) ([]driver.Controlled, bool) {
	l.asked, l.called = filter, true
	return l.pairs, true
}

// TestEntityStepWalksControlledBodies: keys the walk on the walk entity's own id against the
// cursor (StepCursor), and answers the body its component 44 control slot names (+0xb0 at
// ), asking m_filter of that body. Catches: a step that answers the player's own entity, orders by the body's id, or
// drops the filter.
func TestEntityStepWalksControlledBodies(t *testing.T) {
	// players 0x10 / 0x20 / 0x30 control bodies whose ids run the other way
	pairs := []driver.Controlled{{Player: 0x10, Body: 0x900}, {Player: 0x20, Body: 0x800}, {Player: 0x30, Body: 0x700}}
	filter := data.Object{"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": float64(1)}
	cases := []struct {
		class   string
		current uint32
		want    uint32
	}{
		{driver.NextEntityClass, 0, 0x900},    // nothing current: the least player id
		{driver.NextEntityClass, 0x15, 0x800}, // the least player id above the current id
		{driver.NextEntityClass, 0x30, 0x900}, // wrap round
		{driver.PrevEntityClass, 0x25, 0x800}, // the greatest player id below
		{driver.PrevEntityClass, 0x10, 0x700}, // wrap round backwards
	}
	for class, want := range map[string]uint32{driver.NextEntityClass: 0x900, driver.PrevEntityClass: 0x700} {
		l := &controlLister{pairs: pairs}
		l.ids = []uint32{0x700, 0x800, 0x900} // the one-shot search would answer bodies by their own ids
		v, ok := driver.EntityStep(expr.Config{"$": class, "m_filter": filter}, &runtime.Instance{}, l)
		if !ok || !l.called || expr.ToEntity(v) != want {
			t.Errorf("%s from none = %v (handled %v, walk asked %v), want %X", class, v, ok, l.called, want)
		}
		if l.asked == nil || l.asked["m_requiresRelativeBitmask"] != float64(1) {
			t.Errorf("%s: the walk was not asked the class's m_filter: %v", class, l.asked)
		}
	}
	for _, c := range cases {
		if got := driver.StepControlled(pairs, c.current, c.class == driver.PrevEntityClass); got != c.want {
			t.Errorf("StepControlled(%s, %X) = %X, want %X", c.class, c.current, got, c.want)
		}
	}
	if got := driver.StepControlled(nil, 0x10, false); got != expr.InvalidEntity {
		t.Errorf("no controlled body: got %X, want the invalid entity", got)
	}
}

// TestStepCursorStandsABodyForItsPossessor: turns the current entity into the id the walk
// compares: an entity with component 43 its possessor's (when that carries component 44), one without 43 its own when it
// carries 44, anything else 0. Catches: a body compared by its own id, so a step back from it lands on itself (bodies whose
// ids sort just after their players') or a step forward stays (just before).
func TestStepCursorStandsABodyForItsPossessor(t *testing.T) {
	facts := map[uint32]driver.EntityFacts{
		0x10: {Player: true, Controller: 0x10}, 0x11: {Possessable: true, Controller: 0x10},
		0x20: {Player: true, Controller: 0x20}, 0x21: {Possessable: true, Controller: 0x20},
		0x30: {Possessable: true},                             // no possessor
		0x40: {Possessable: true, Controller: 0x41}, 0x41: {}, // a possessor without component 44
		0x50: {}, // neither 43 nor 44
	}
	lookup := func(e uint32) (driver.EntityFacts, bool) { f, ok := facts[e]; return f, ok }
	for current, want := range map[uint32]uint32{0x11: 0x10, 0x21: 0x20, 0x20: 0x20, 0x30: 0, 0x40: 0, 0x50: 0, 0x99: 0, 0: 0} {
		if got := driver.StepCursor(current, lookup); got != want {
			t.Errorf("StepCursor(%X) = %X, want %X", current, got, want)
		}
	}
	pairs := []driver.Controlled{{Player: 0x10, Body: 0x11}, {Player: 0x20, Body: 0x21}, {Player: 0x30, Body: 0x31}}
	for _, c := range []struct {
		from uint32
		prev bool
		want uint32
	}{{0x11, false, 0x21}, {0x21, false, 0x31}, {0x21, true, 0x11}, {0x11, true, 0x31}} {
		if got := driver.StepControlled(pairs, driver.StepCursor(c.from, lookup), c.prev); got != c.want {
			t.Errorf("step from %X (prev %v) = %X, want %X", c.from, c.prev, got, c.want)
		}
	}
}
