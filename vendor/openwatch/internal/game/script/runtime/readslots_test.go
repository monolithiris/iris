// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// TestReadSlotTableDrivesFieldReads walks every fact of the stock read-slot table: the fact wins over either call-site
// choice, and a pair the table lacks keeps the call site's choice.
func TestReadSlotTableDrivesFieldReads(t *testing.T) {
	t.Parallel()
	n, refs := 0, 0
	ReadSlotFacts(func(class, field string, byRef bool) {
		n++
		if byRef {
			refs++
		}
		if got, ok := StockReadsRef(class, field); !ok || got != byRef {
			t.Errorf("%s.%s: StockReadsRef = %v, %v; want %v", class, field, got, ok, byRef)
		}
		for _, site := range []bool{false, true} {
			if ReadsRef(class, field, site) != byRef {
				t.Errorf("%s.%s: call site %v overrides the stock slot (ref %v)", class, field, site, byRef)
			}
		}
	})
	if n < 600 || refs < 15 {
		t.Fatalf("table has %d facts, %d by reference; want the gr1 scan (623 / 15)", n, refs)
	}
	// Watch (STUStatescriptStateWatch) compares its watched list whole: slot 5 +0x28 via.
	if r, ok := StockReadsRef(stuname.STUStatescriptStateWatch, stuname.M_watchedVal); !ok || !r {
		t.Errorf("Watch " + stuname.M_watchedVal + " not by reference")
	}
	// Repeat (STUStatescriptActionRepeat) reads its count by value.
	if r, ok := StockReadsRef(stuname.STUStatescriptActionRepeat, stuname.M_count); !ok || r {
		t.Errorf("Repeat count not by value")
	}
	for _, site := range []bool{false, true} {
		if ReadsRef("STU_NOTSCANNED", "m_value", site) != site {
			t.Errorf("unscanned pair does not keep the call site's choice %v", site)
		}
	}
}

func TestStateFieldReadsKeepTheConsumersSlot(t *testing.T) {
	i := newInstance(NewComponent(Config{Names: scripttest.Names()}), 1, &graph.Graph{}, nil, -1)
	list := expr.Array{3.5, 2.0}
	i.FindVar(expr.InstanceScope, 10, true).SetBase(list)
	varValue := data.Object{"$": "STUConfigVarDynamic", "m_identifier": 10}
	wait := &State{Inst: i, Node: &graph.Node{Class: "STUStatescriptStateWait", Fields: data.Object{"m_timeout": varValue}}}
	if got := wait.EvalFieldRef("m_timeout", false); !expr.Same(got, 3.5) {
		t.Errorf("Wait timeout = %#v, want 3.5 (value slot)", got)
	}
	watch := &State{Inst: i, Node: &graph.Node{Class: stuname.STUStatescriptStateWatch, Fields: data.Object{stuname.M_watchedVal: varValue}}}
	if got := watch.EvalField(stuname.M_watchedVal, false); !expr.Same(got, list) {
		t.Errorf("Watch value = %#v, want %#v (reference slot)", got, list)
	}
}
