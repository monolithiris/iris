// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"runtime"
	"runtime/pprof"
	"testing"
)

// Heap with every hero body's graphs decoded (what a long-running server holds once everyone was picked).
func TestRosterGraphsHeap(t *testing.T) {
	d := testDeps(t)
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	before := heap()
	n := 0
	for _, h := range d.Heroes.All() {
		for _, b := range d.Graphs.Bodies() {
			if b.Hero != h.GUID {
				continue
			}
			for _, bg := range b.Graphs {
				if bg.Graph >= 0 {
					d.Graphs.Graph(bg.Graph)
					n++
				}
			}
			if b.Manager >= 0 {
				d.Graphs.Graph(b.Manager)
			}
			for _, w := range b.Weapons {
				if w >= 0 {
					d.Graphs.Graph(w)
				}
			}
		}
	}
	after := heap()
	t.Logf("roster graphs=%d heap before=%d MB after=%d MB (+%d MB)", n, before>>20, after>>20, (after-before)>>20)
	if p := os.Getenv("PF3_PROF"); p != "" {
		f, _ := os.Create(p)
		pprof.Lookup("heap").WriteTo(f, 0)
		f.Close()
	}
}
