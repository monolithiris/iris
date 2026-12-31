// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// TestStepEntity: keep the least id above the current one (the greatest below it), else wrap to the
// least (greatest) of all, the current one included; none passed: the invalid entity.
func TestStepEntity(t *testing.T) {
	ids := []uint32{0x105, 0x10A, 0x120}
	cases := []struct {
		current uint32
		prev    bool
		want    uint32
	}{
		{0, false, 0x105}, {0x105, false, 0x10A}, {0x10B, false, 0x120}, {0x120, false, 0x105},
		{0, true, 0x120}, {0x120, true, 0x10A}, {0x10A, true, 0x105}, {0x105, true, 0x120},
	}
	for _, c := range cases {
		if got := driver.StepEntity(ids, c.current, c.prev); got != c.want {
			t.Errorf("StepEntity(%X, prev %v) = %X, want %X", c.current, c.prev, got, c.want)
		}
	}
	if got := driver.StepEntity([]uint32{0x105}, 0x105, false); got != 0x105 {
		t.Errorf("a lone entity steps to itself: got %X", got)
	}
	if got := driver.StepEntity(nil, 0x105, true); got != expr.InvalidEntity {
		t.Errorf("nothing passed: got %X, want the invalid entity", got)
	}
}

// stepLister lists fixed entities and keeps the filter it was asked.
type stepLister struct {
	ids    []uint32
	filter data.Object
}

func (l *stepLister) ListEntities(_ *runtime.Instance, _ nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	l.filter = filter
	return l.ids, !hasTags
}

// TestEntityStepClasses: STUConfigVarGetGameModeParticipantBodyNext / STUConfigVarGetGameModeParticipantBodyPrev answer through the world's one-shot search with their own m_filter;
// without m_currentBody the walk starts from the invalid id (the least / greatest of all).
func TestEntityStepClasses(t *testing.T) {
	filter := data.Object{"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": float64(1), "m_acceptBitmask": float64(1073741823)}
	l := &stepLister{ids: []uint32{0x105, 0x10A, 0x120}}
	inst := &runtime.Instance{}
	for class, want := range map[string]uint32{driver.NextEntityClass: 0x105, driver.PrevEntityClass: 0x120} {
		v, ok := driver.EntityStep(expr.Config{"$": class, "m_filter": filter}, inst, l)
		if !ok || expr.ToEntity(v) != want {
			t.Errorf("%s = %v (%v), want entity %X", class, v, ok, want)
		}
		if l.filter == nil || l.filter["m_requiresRelativeBitmask"] != float64(1) {
			t.Errorf("%s: the search was not asked the class's filter: %v", class, l.filter)
		}
	}
	if _, ok := driver.EntityStep(expr.Config{"$": "STUConfigVarGameParticipantsBodyList"}, inst, l); ok {
		t.Error("another class is answered")
	}
}
