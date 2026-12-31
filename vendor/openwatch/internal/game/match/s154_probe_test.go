// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/world"
)

// s154 probe (no assertions): Zenyatta (a player) casts Harmony on an ally and Discord at a foe after firing; logs every difference
// between the ally's and the foe's client view of his body (vars, states, RM items) and the 0x2F3/0x176/0x777/0x178 RM items each got.
func TestS154ProbeZenOrbViews(t *testing.T) {
	t.Parallel()
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	zen := heroNamed(t, "Zenyatta")
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = lib },
		sceneHero{"Zen", zen, 0}, sceneHero{"Ally", tankHero, 0}, sceneHero{"Foe", tankHero, 1})
	s.acked = map[*Player]int{}
	lib.Wait()
	z, ally, foe := s.order[0], s.order[1], s.order[2]
	s.placeFrom(z, z, [3]float64{0, 0, 30})
	s.placeFrom(ally, z, [3]float64{3, 0, 8})
	s.placeFrom(foe, z, [3]float64{-3, 0, 8})
	ally.seen.add(z.body, true)
	foe.seen.add(z.body, true)
	idle := func(sec float64, in input) {
		s.drive(sec, actor{z, steady(in)}, actor{ally, steady(input{})}, actor{foe, steady(input{})})
	}
	at := func(p *Player) input {
		yaw, pitch, _ := toward(z, [3]float64{p.mover.Position[0], p.mover.Position[1] + 1, p.mover.Position[2]})
		return input{yaw: yaw, pitch: pitch, held: true}
	}
	idle(0.5, at(ally))
	va, vf := viewOf(t, s.a, ally), viewOf(t, s.a, foe)
	press := at(ally)
	press.buttons, press.held = btnShift, false
	idle(0.05, press)
	idle(1, at(foe))
	press = at(foe)
	press.buttons, press.held = btnAbility2, false
	idle(0.05, press)
	idle(2, at(foe))
	t.Logf("server 2F3 target? harmony %v discord %v", nil, discordVar(z, 1606))
	ea, ef := va.Entity(z.body), vf.Entity(z.body)
	if ea == nil || ef == nil || ea.Body == nil || ef.Body == nil {
		t.Fatalf("no body: %v %v", ea, ef)
	}
	t.Logf("ally instances %v foe instances %v", ea.Body.Instances, ef.Body.Instances)
	gi := func(b map[int]int, inst int) int { return b[inst] }
	var lines []string
	for k, v := range ea.Body.Vars {
		w := ef.Body.Vars[k]
		if fmt.Sprint(v) != fmt.Sprint(w) {
			lines = append(lines, fmt.Sprintf("var g%04X #%d ally=%v foe=%v", gi(ea.Body.Instances, k[0]), k[1], v, w))
		}
	}
	for k, w := range ef.Body.Vars {
		if _, ok := ea.Body.Vars[k]; !ok {
			lines = append(lines, fmt.Sprintf("var g%04X #%d ally=- foe=%v", gi(ef.Body.Instances, k[0]), k[1], w))
		}
	}
	for k, v := range ea.Body.States {
		if ef.Body.States[k] != v {
			lines = append(lines, fmt.Sprintf("state g%04X s%d ally=%v foe=%v", gi(ea.Body.Instances, k[0]), k[1], v, ef.Body.States[k]))
		}
	}
	for k, w := range ef.Body.States {
		if _, ok := ea.Body.States[k]; !ok && w {
			lines = append(lines, fmt.Sprintf("state g%04X s%d ally=- foe=%v", gi(ef.Body.Instances, k[0]), k[1], w))
		}
	}
	runs := func(c *clientview.Client) map[string]int {
		m := map[string]int{}
		for _, r := range c.Runs() {
			if r.Node != nil {
				m[fmt.Sprintf("%08X g%04X n%d", r.Entity, r.Graph, r.Node.Pos)]++
			}
		}
		return m
	}
	ra, rf := runs(va), runs(vf)
	for k, n := range ra {
		if rf[k] != n {
			lines = append(lines, fmt.Sprintf("run %s ally=%d foe=%d", k, n, rf[k]))
		}
	}
	for k, n := range rf {
		if _, ok := ra[k]; !ok {
			lines = append(lines, fmt.Sprintf("run %s ally=0 foe=%d", k, n))
		}
	}
	count := func(p *Player) map[string]int {
		m := map[string]int{}
		for _, u := range s.a.boxes[p].entities {
			if u.Op == world.OpCreate {
				m["create"]++
			}
			if u.Entity == z.body && u.Chunk != nil {
				m["zenchunks"]++
			}
		}
		return m
	}
	lines = append(lines, fmt.Sprintf("ally %v foe %v", count(ally), count(foe)))
	sort.Strings(lines)
	for _, l := range lines {
		t.Log(l)
	}
	for name, v := range map[string]*clientview.Client{"ally": va, "foe": vf} {
		defs := map[string]int{}
		for _, id := range v.IDs() {
			if e := v.Entity(id); e != nil && e.Definition != 0 {
				defs[fmt.Sprintf("%04X", e.Definition&0xFFFF)]++
			}
		}
		t.Logf("%s defs %v", name, defs)
		for _, r := range v.Runs() {
			if r.Node != nil && (r.Graph == 0x2F3 || r.Graph == 0x176 || r.Graph == 0x777 || r.Graph == 0x178 || r.Graph == 0x1B9 || r.Graph == 0x45) {
				t.Logf("%s run t%d %08X g%04X n%d %s", name, r.Tick, r.Entity, r.Graph, r.Node.Pos, r.Node.Class)
			}
		}
	}
	t.Logf("g0164 #350 ally=%v foe=%v #351 ally=%v foe=%v", va.Var(z.body, 0x164, 350), vf.Var(z.body, 0x164, 350), va.Var(z.body, 0x164, 351), vf.Var(z.body, 0x164, 351))
}
