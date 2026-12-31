// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// ds2 probe (temporary): the active states of every graph of the thrower and the victim, printed when they change.
func ds2States(p *Player) map[string]bool {
	out := map[string]bool{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil {
				out[fmt.Sprintf("g%X:n%d:%s", inst.Graph.Index, st.Node.Pos, strings.TrimPrefix(st.Node.Class, "STUStatescriptState"))] = true
			}
		}
	}
	return out
}

func ds2Diff(tag string, f int, old, cur map[string]bool) {
	var on, off []string
	for k := range cur {
		if !old[k] {
			on = append(on, k)
		}
	}
	for k := range old {
		if !cur[k] {
			off = append(off, k)
		}
	}
	sort.Strings(on)
	sort.Strings(off)
	if len(on)+len(off) > 0 {
		fmt.Printf("DS2 %s t%d +[%s] -[%s]\n", tag, f, strings.Join(on, " "), strings.Join(off, " "))
	}
}

func wrap(f func(), n *int) func() { return func() { f(); *n++ } }

func TestDs2Probe(t *testing.T) {
	t.Parallel()
	if os.Getenv("DS2_PROBE") == "" {
		t.Skip("probe")
	}
	hero := tankHero
	if h := os.Getenv("DS2_HERO"); h != "" {
		fmt.Sscanf(h, "%x", &hero)
	}
	ticks := 90
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	fmt.Printf("DS2 start a %v e %v\n", a.mover.Position, e.mover.Position)
	oa, oe := ds2States(a), ds2States(e)
	tick := 0
	s.a.onTick = func() {
		ca, ce := ds2States(a), ds2States(e)
		ds2Diff("A", tick, oa, ca)
		ds2Diff("E", tick, oe, ce)
		oa, oe = ca, ce
		if tick >= 18 && tick <= 38 {
			line := ""
			for _, inst := range e.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0x1C9 {
					for _, v := range inst.Vars() {
						if v.ID == 2413 || v.ID == 2814 || v.ID == 2823 || v.ID == 2824 || v.ID == 40 || v.ID == 1946 {
							line += fmt.Sprintf(" i%d=%v", v.ID, v.Base())
						}
					}
				}
			}
			for _, v := range e.bodyScript.Comp.EntityVars() {
				if v.ID == 478 || v.ID == 2024 {
					line += fmt.Sprintf(" e%d=%v", v.ID, v.Base())
				}
			}
			fmt.Printf("DS2V t%d%s\n", tick, line)
		}
		if tick%10 == 0 {
			fmt.Printf("DS2 t%d a %v e %v\n", tick, a.mover.Position, e.mover.Position)
		}
	}
	s.a.onTick = wrap(s.a.onTick, &tick)
	s.drive(float64(ticks)*0.016, actor{a, steady(input{buttons: btnShift})}, actor{e, steady(input{})})
}
