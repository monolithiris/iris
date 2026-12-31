// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: a message from a body or a controller to an entity of the mode's run that the match does not host (a map object
// modescript runs beside the mode graph, startMode) going nowhere: Match.deliver reached the mode entity of the run and then
// the hosted objects only, while a hosted object's message already reached the run (objectHost.Send). In the install the
// callout's receivers (0xC08: 0xE8E, 0x1225, CTF's 0xCDE, Lucioball's 0xD57 and 0x1A52) are all on definitions with flag S, which
// the match hosts; a placed entity the match does not host (no object table here, so Ilios's control points) runs in the run, and
// the callout a body sends it (STUStatescriptActionCallOutInWorldTarget, 0x5AD n165) reaches its entry (0xE8E n163) the same.
func TestABodysMessageReachesAnEntityOfTheModesRun(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Objects = nil })
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.step()
	mode := a.m.modePlay.mode
	if mode == nil {
		t.Fatal("the mode's graph does not run")
	}
	var target uint32
	var comp *runtime.Component
	var entry *graph.Node
	var message uint64
	for i := uint32(0); i < 0x4000 && entry == nil; i++ {
		e := 0x80000000 | i
		c := mode.Object(e)
		if c == nil || !mode.Has(e) {
			continue
		}
		if _, hosted := a.m.byID[e]; hosted {
			t.Fatalf("entity %08X is both hosted and in the run", e)
		}
		for _, inst := range c.Instances() {
			for _, n := range inst.Graph.Nodes {
				if n.Class == "STUStatescriptEntryGameMessage" && !n.ClientOnly {
					if m := inst.MessageOf(n); m == a.m.deps.Names.CalledOut() {
						target, comp, entry, message = e, c, n, m
						break
					}
				}
			}
			if entry != nil {
				break
			}
		}
	}
	if entry == nil {
		t.Fatal("no object of the run waits for the callout on Ilios")
	}
	ran := false
	comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if node == entry {
			ran = true
		}
	}
	taken := a.m.deliver(target, message, nil, 0x80001234)
	a.step() // a message's entry runs in the receiver's next step
	if !taken || !ran {
		t.Fatalf("message %016X to %08X of the run: taken %v, its entry n%d ran %v", message, target, taken, entry.Pos, ran)
	}
}
