// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/expr"
)

// s79 (community report from the public server: "Repair packs not consistently applying"). The Practice Range's pads (0x216
// large, 0x217 small, each playing the pack graph 0x46 with its heal #0xC7 and respawn time #0x180): a hurt body's graph 0x33
// finds the pickup volume (STUStatescriptStateTrackRegisteredItems, radius 0.7, 0.5 m above the pad) and sends the pad 0x643; the pad heals it, drops
// the pack and brings it back after the respawn time. Each case moves the bodies along a path each tick (the bench has no
// floor at the pad, the path is the place) while their commands run their graphs, and checks: a hurt body crossing the pad
// at walking or running speed, jumping over it or standing on it is healed the pack's amount and the pack goes; a body at
// full health leaves it; of two hurt bodies on it at once one is healed; the pack is back after its respawn time.
type s79PackCase struct {
	name  string
	large bool
	speed float64 // m/s across the pad; 0 stands on it
	arc   float64 // the top of a jump's arc over the pad, m (0: walking)
	full  bool    // the body is at full health
	two   bool    // two hurt bodies on the pad at once
	// open: logged, not asserted. A 1 m arc passes the volume (0.7 m about pad + 0.5 m) untouched by the standing capsule
	// (mover.StandingCapsule: the engine body at the feet + the lift); whether the client's body touches it there is not read.
	open bool
}

var s79PackCases = []s79PackCase{
	{name: "SmallStand", speed: 0},
	{name: "SmallWalk", speed: 2.75},
	{name: "SmallRun", speed: 5.5},
	{name: "SmallFast", speed: 9},
	{name: "SmallJump", speed: 5.5, arc: 1, open: true},
	{name: "SmallHop", speed: 5.5, arc: 0.3},
	{name: "SmallHop6", speed: 5.5, arc: 0.6},
	{name: "SmallFull", speed: 0, full: true},
	{name: "SmallTwo", two: true},
	{name: "LargeStand", large: true},
	{name: "LargeWalk", large: true, speed: 2.75},
	{name: "LargeRun", large: true, speed: 5.5},
	{name: "LargeHop", large: true, speed: 5.5, arc: 0.6},
	{name: "LargeJump", large: true, speed: 5.5, arc: 1, open: true},
	{name: "LargeFull", large: true, full: true},
	{name: "LargeTwo", large: true, two: true},
}

func TestS79HealthPacksApply(t *testing.T) {
	t.Parallel()
	for _, c := range s79PackCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{2, 0}), serverOnly(nil))
			ps := []*Player{a.join(1, "A", 0), a.join(2, "B", 0)}
			for _, p := range ps {
				a.spawn(p)
				a.pick(p, strikeHero)
			}
			run := func(seconds float64) { // the bodies' graphs run on their commands
				for end := a.now + seconds; a.now < end; {
					for _, p := range ps {
						frame := uint32(a.tick) + 1
						if p.lastCommand != nil && p.lastCommand.Frame >= frame {
							frame = p.lastCommand.Frame + 1
						}
						p.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
					}
					a.step()
				}
			}
			run(3)
			root := packs.SmallRoot
			if c.large {
				root = packs.LargeRoot
			}
			var pad *mapobjs.Runner
			for _, r := range padsOf(a) {
				if _, ok := r.Runs(root); ok {
					pad = r
					break
				}
			}
			if pad == nil {
				t.Fatalf("no pad %X", root)
			}
			heal, respawn := expr.Float(pad.Var(packs.HealVar)), expr.Float(pad.Var(packs.Respawn))
			at, _, _ := pad.Pose()
			away := [3]float64{at[0] + 30, at[1], at[2]}
			// the path: from 2 m before the pad to 2 m past it along +x at speed, or on it
			start := a.now
			pathOf := func(i int) [3]float64 {
				if c.speed == 0 {
					return at
				}
				d := -2 + c.speed*(a.now-start)
				y := at[1]
				if c.arc > 0 && math.Abs(d) < 2 {
					y += c.arc * (1 - (d/2)*(d/2)) // the arc's top over the pad
				}
				return [3]float64{at[0] + d, y, at[2] + 0.01*float64(i)}
			}
			movers := []*Player{ps[0]}
			if c.two {
				movers = ps
			}
			a.onTick = func() {
				for i, p := range ps {
					if i < len(movers) {
						p.mover.Relocate(pathOf(i))
					} else {
						p.mover.Relocate(away)
					}
				}
			}
			run(0.1)
			if !packs.Here(pad) {
				t.Fatal("the pack is not there before the case")
			}
			subs, missing := map[*Player]float64{}, map[*Player]float64{}
			for _, p := range movers {
				if !c.full {
					hurtBody(a, p, 150)
				}
				sub0, _ := a.m.combat.Resolve(p.body)
				missing[p] = sub0.Vitals.MostTotal() - sub0.Vitals.Total()
				sub, _ := a.m.combat.Resolve(p.body)
				subs[p] = sub.Vitals.Total()
			}
			start = a.now
			took := -1.0
			for a.now-start < 1.5 {
				run(0.016)
				if took < 0 && !packs.Here(pad) {
					took = a.now - start
				}
			}
			var healed []float64
			for _, p := range movers {
				sub, _ := a.m.combat.Resolve(p.body)
				healed = append(healed, sub.Vitals.Total()-subs[p])
			}
			t.Logf("S79PACK %s | heal %.0f respawn %.0f | taken at %.2f s | healed %v of %v missing", c.name, heal, respawn, took, healed, missing[ps[0]])
			switch {
			case c.open:
				return
			case c.full:
				if took >= 0 || healed[0] != 0 {
					t.Errorf("%s: a body at full health took the pack (healed %.0f)", c.name, healed[0])
				}
				return
			case c.two:
				n := 0
				for _, h := range healed {
					if h > 0 {
						n++
						if want := min(heal, missing[movers[0]]); h != want {
							t.Errorf("%s: healed %.0f, want the pack's %.0f", c.name, h, heal)
						}
					}
				}
				if n != 1 || took < 0 {
					t.Errorf("%s: %d bodies healed (taken %v), want one", c.name, n, took >= 0)
				}
			default:
				if want := min(heal, missing[ps[0]]); took < 0 || healed[0] != want {
					t.Errorf("%s: taken %v, healed %.0f, want taken and %.0f (the pack's %.0f, %.0f missing)", c.name, took >= 0, healed[0], want, heal, missing[ps[0]])
				}
			}
			if took < 0 {
				return
			}
			// the respawn: everyone away, the pack is back after its time and not before
			a.onTick = func() {
				for _, p := range ps {
					p.mover.Relocate(away)
				}
			}
			gone := start + took
			for !packs.Here(pad) && a.now-gone < respawn+3 {
				run(0.1)
			}
			back := a.now - gone
			t.Logf("S79PACK %s | back after %.2f s (respawn %.0f)", c.name, back, respawn)
			if math.Abs(back-respawn) > 0.25 {
				t.Errorf("%s: the pack came back after %.2f s, want its %.0f", c.name, back, respawn)
			}
		})
	}
}
