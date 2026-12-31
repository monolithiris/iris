// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"sync"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// startStateCov records every statescript state begin of the process (graph index, node position, count) while
// OPENWATCH_STATECOV names a file; the returned func writes it as TSV (graph hex, pos, class, begins). The games of a sweep
// run in parallel, so begins are not attributed to a hero here: cmd/statecov joins them per hero by graph refs.
func startStateCov(t *testing.T) func() {
	path := os.Getenv("OPENWATCH_STATECOV")
	if path == "" {
		return func() {}
	}
	type key struct{ graph, pos int }
	var mu sync.Mutex
	seen := map[key]int{}
	class := map[key]string{}
	runtime.BeginHook = func(inst *runtime.Instance, node *graph.Node) {
		if inst == nil || inst.Graph == nil || node == nil {
			return
		}
		k := key{inst.Graph.Index, node.Pos}
		mu.Lock()
		seen[k]++
		class[k] = node.Class
		mu.Unlock()
	}
	return func() {
		runtime.BeginHook = nil
		mu.Lock()
		defer mu.Unlock()
		keys := make([]key, 0, len(seen))
		for k := range seen {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return keys[i].graph < keys[j].graph || keys[i].graph == keys[j].graph && keys[i].pos < keys[j].pos
		})
		f, err := os.Create(path)
		if err != nil {
			t.Errorf("statecov: %v", err)
			return
		}
		w := bufio.NewWriter(f)
		fmt.Fprintln(w, "graph\tpos\tclass\tbegins")
		for _, k := range keys {
			fmt.Fprintf(w, "%X\t%d\t%s\t%d\n", k.graph, k.pos, class[k], seen[k])
		}
		if err := w.Flush(); err != nil {
			t.Errorf("statecov: %v", err)
		}
		f.Close()
		t.Logf("statecov: %d states begun -> %s", len(keys), path)
	}
}
