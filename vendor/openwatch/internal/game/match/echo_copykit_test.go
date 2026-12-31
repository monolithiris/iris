// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
)

// dkPresses are the inputs the kit sweep plays, in order: a held fire for 1 s, a 3-tick press for the rest.
var dkPresses = []struct {
	name    string
	buttons int
	held    bool
	ult     bool
}{
	{"primary", btnPrimary, true, false},
	{"secondary", btnSecondary, true, false},
	{"shift", btnShift, false, false},
	{"e", btnAbility2, false, false},
	{"reload", btnReload, false, false},
	{"melee", btnMelee, false, false},
	{"ult", btnUltimate, false, true},
}

// dkNew is s76New with the caster's hero given: Echo for the copy's run, the copied hero for the control run.
func dkNew(t *testing.T, me, foe string, log ...*me5Log) *s73Scene {
	t.Helper()
	sizes := [2]int{2, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		if len(log) > 0 {
			d.Log = log[0]
		}
		d.Bots = &bots.Table{}
		d.Collision = modelFloorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, me), 0}, {"Charlie", heroNamed(t, "Reinhardt"), 0}, {"Bravo", heroNamed(t, foe), 1}}
	x := &s73Scene{scene: s, lost: map[*Player]map[int]bool{}, acks: map[*Player]int{}, drops: map[*Player]int{}}
	for i, h := range who {
		p := s.a.join(uint64(i+1), h.name, h.team)
		s.order = append(s.order, p)
		x.lost[p] = map[int]bool{}
		x.views = append(x.views, x.s73View(t, p))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	x.me, x.ally, x.foe = s.order[0], s.order[1], s.order[2]
	x.idle(1)
	s.placeFrom(x.me, x.me, [3]float64{0, 0, 30})
	s.placeFrom(x.ally, x.me, [3]float64{-4, 0, 0})
	s.placeFrom(x.foe, x.me, [3]float64{0, 0, 8})
	x.idle(0.5)
	return x
}

// dkAim is the caster's yaw and pitch at the foe's middle from the eye of what the controls act on (a copy's, not Echo's
// parked body under it).
func dkAim(x *s73Scene) (int, int) {
	mv, _ := x.me.steered()
	at := x.foe.mover.Position
	at[1] += bodyMiddle(x.scene, x.foe)
	eye := mv.Position
	eye[1] += eyeHeightOf(mv)
	dx, dy, dz := at[0]-eye[0], at[1]-eye[1], at[2]-eye[2]
	return int(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)), int(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi))
}

// dkRun plays dkPresses on what the caster's controls act on and gives, per press, the graphs begun on it that were off
// before the press (os1Graphs) and whether the foe lost health. copy: the caster is Echo and first duplicates the foe.
func dkRun(t *testing.T, hero string, copy bool) map[string]string {
	t.Helper()
	me := hero
	if copy {
		me = "Echo"
	}
	x := dkNew(t, me, hero)
	if copy {
		if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
			t.Fatal(err)
		}
		x.idle(0.2)
		yaw, pitch := x.aim(x.foe)
		x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
		x.play(1.6, input{yaw: yaw, pitch: pitch})
		if x.me.driven() == nil {
			t.Fatalf("Echo drives no copy of %s", hero)
		}
	} else {
		x.idle(1.65)
	}
	x.idle(1.5) // past a made body's first second (D.Va's mech holds its stack 1 s once controlled: 0x276 n57)
	// the idles left the command frames behind the tick; a client's run ahead of it. A driven body's shot is local (no lease)
	// and lives Bound frames from its frame, so a lagging frame ended it at once (projectiles.step)
	x.scene.frames[x.me] = uint32(x.a.tick)
	x.play(0.2, input{})
	out := map[string]string{}
	for _, p := range dkPresses {
		if copy && x.me.driven() == nil {
			out[p.name] = "(copy over)"
			continue
		}
		if p.ult {
			if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
				t.Fatal(err)
			}
			x.idle(0.1)
		}
		before := os1Graphs(x.me)
		hp := healthOf(x.scene, x.foe)
		yaw, pitch := dkAim(x)
		begun := map[int]bool{}
		n := 3
		if p.held {
			n = 62
		}
		for i := 0; i < 75; i++ {
			in := input{yaw: yaw, pitch: pitch}
			if i < n {
				in.buttons = p.buttons
			}
			x.play(0.016, in)
			for g := range os1Graphs(x.me) {
				if !before[g] {
					begun[g] = true
				}
			}
		}
		var gs []string
		seen := map[int]bool{}
		for g := range begun {
			if gi := g >> 16; !seen[gi] && gi != 0x1544 && gi != 0x19EB {
				seen[gi] = true
				gs = append(gs, fmt.Sprintf("%04X", gi))
			}
		}
		sort.Strings(gs)
		hit := ""
		if healthOf(x.scene, x.foe) < hp {
			hit = " hit"
		}
		if os.Getenv("DUPKIT_HP") != "" {
			hit += fmt.Sprintf(" (foe %.0f->%.0f)", hp, healthOf(x.scene, x.foe))
		}
		out[p.name] = strings.Join(gs, " ") + hit
		x.idle(0.3)
		x.scene.frames[x.me] = uint32(x.a.tick)
	}
	return out
}

// Catches: a hero's kit that does something else when Echo's Duplicate copies it. Each press of the copy must begin the
// graphs and hurt the foe as the same press of the hero itself does (DUPKIT_HEROES=a,b picks heroes; all by default).
func TestEchosCopyPlaysEachHerosKitAsTheHeroDoes(t *testing.T) {
	if os.Getenv("DUPKIT") == "" {
		t.Skip("probe: DUPKIT=1 runs it (about 30 heroes, two scenes each)")
	}
	var heroes []string
	if want := os.Getenv("DUPKIT_HEROES"); want != "" {
		heroes = strings.Split(want, ",")
	} else {
		for _, h := range testDeps(t).Heroes.All() {
			if h.Name != "Echo" && h.Name != "" {
				heroes = append(heroes, h.Name)
			}
		}
		slices.Sort(heroes)
	}
	for _, hero := range heroes {
		t.Run(hero, func(t *testing.T) {
			own, cp := dkRun(t, hero, false), dkRun(t, hero, true)
			for _, p := range dkPresses {
				if own[p.name] != cp[p.name] {
					o, c := strings.Fields(own[p.name]), strings.Fields(cp[p.name])
					var missing, extra []string
					for _, g := range o {
						if !slices.Contains(c, g) {
							missing = append(missing, g)
						}
					}
					for _, g := range c {
						if !slices.Contains(o, g) {
							extra = append(extra, g)
						}
					}
					t.Errorf("%s %-9s copy lacks [%s] copy adds [%s]", hero, p.name, strings.Join(missing, " "), strings.Join(extra, " "))
				}
			}
		})
	}
}

// Catches: Echo's copy of D.Va that keeps her in the mech when its Self-Destruct goes off. The mech's 0x0B2F n17 tells "the
// primary possessed of my controller" (message 0x16C) to eject; D.Va's pilot is that body (0x26A n20 leaves slot 2 alone),
// and Echo's copy is it only because Duplicate's control state makes the copy primary (0x19EB n3 m_becomePrimary). Without
// slot 2 the message went to Echo's parked body: no eject, and the controls stayed in a mech about to blow.
func TestEchosCopyOfDVaEjectsIntoTheCopyOnSelfDestruct(t *testing.T) {
	t.Parallel()
	x := dkNew(t, "Echo", "D.Va")
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.2)
	yaw, pitch := x.aim(x.foe)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	x.idle(1.5)
	mech := x.me.driven()
	if mech == nil {
		t.Fatal("Echo drives no copy of D.Va's mech")
	}
	pilot := mech.pet.Maker
	if got := x.a.m.pawnOf(x.me); got != pilot {
		t.Fatalf("Echo's primary possessable is %08X, want the copy's pilot %08X", got, pilot)
	}
	// as D.Va's own [mech, mech, pilot]: looking through the pilot put the camera inside the mech, with the pilot's gun on the HUD
	if got, want := x.me.possessionSlots(), [3]uint32{mech.pet.ID, mech.pet.ID, pilot}; got != want {
		t.Errorf("in the mech Echo controls, looks through and is %08X, want %08X", got, want)
	}
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.1)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1, input{yaw: yaw, pitch: pitch})
	d := x.me.driven()
	if d == nil || d.pet.ID != pilot {
		got := uint32(0)
		if d != nil {
			got = d.pet.ID
		}
		t.Fatalf("after Self-Destruct Echo drives %08X, want the copy's pilot %08X", got, pilot)
	}
	if got, want := x.me.possessionSlots(), [3]uint32{pilot, pilot, pilot}; got != want {
		t.Errorf("out of the mech Echo controls, looks through and is %08X, want %08X", got, want)
	}
	x.idle(17)
	if x.me.driven() != nil || x.a.m.pawnOf(x.me) != x.me.body {
		t.Errorf("after the Duplicate Echo still drives %v and her primary is %08X, not her body %08X", x.me.driven() != nil, x.a.m.pawnOf(x.me), x.me.body)
	}
	if got, want := x.me.possessionSlots(), [3]uint32{x.me.body, x.me.body, x.me.body}; got != want {
		t.Errorf("after the Duplicate Echo controls, looks through and is %08X, want her own body %08X", got, want)
	}
}

// Catches: Echo's copy of Roadhog whose Chain Hook hit (30 damage) but pulled nothing. The target's hooked graph 0x1C9 pulls it
// to the hook's sender (n0 StateMoveTo, m_destinationEntity #40 = m_out_Sender of n59), here the copy; the world framed a
// player's own body and a bot, not a body pet, so the MoveTo had no frame and the target stayed 8 m out (scriptFrame).
func TestEchosCopyOfRoadhogHooksItsTargetIn(t *testing.T) {
	t.Parallel()
	x := dkNew(t, "Echo", "Roadhog")
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.2)
	yaw, pitch := dkAim(x)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	x.idle(1.5)
	copyBody := x.me.driven()
	if copyBody == nil {
		t.Fatal("Echo drives no copy of Roadhog")
	}
	x.scene.frames[x.me] = uint32(x.a.tick) // the idles left the frames behind the tick (dkRun)
	x.play(0.2, input{})
	yaw, pitch = dkAim(x)
	x.play(0.05, input{buttons: btnShift, yaw: yaw, pitch: pitch})
	x.play(1, input{yaw: yaw, pitch: pitch})
	a, b := copyBody.mover.Position, x.foe.mover.Position
	if d := math.Hypot(a[0]-b[0], a[2]-b[2]); d > 4 {
		t.Errorf("the hooked foe stands %.2f m from the copy, want it pulled in to about 3 m", d)
	}
}
