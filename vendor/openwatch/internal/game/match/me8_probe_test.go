// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestMe8DefinitionProbe prints the graphs, components and children of the definitions ME8_DEFS names (hex indexes).
func TestMe8DefinitionProbe(t *testing.T) {
	t.Parallel()
	list := os.Getenv("ME8_DEFS")
	if list == "" {
		t.Skip("probe")
	}
	deps := testDeps(t)
	var walk func(def uint64, depth int)
	walk = func(def uint64, depth int) {
		e, ok := deps.Graphs.Definition(def)
		if !ok {
			t.Logf("%*s%016X: no definition", depth*2, "", def)
			return
		}
		var gs []int
		for _, g := range e.Graphs {
			gs = append(gs, g.Graph)
		}
		t.Logf("%*s%016X graphs=%v comps=%v children=%d", depth*2, "", def, gs, e.Components, len(e.Children))
		for _, c := range e.Children {
			walk(c, depth+1)
		}
	}
	var idx uint64
	for _, f := range strings.Split(list, ",") {
		if _, err := fmt.Sscanf(f, "%X", &idx); err == nil {
			walk(0x0400000000000000|idx, 0)
		}
	}
}
