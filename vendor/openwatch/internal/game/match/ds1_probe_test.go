// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// ds1 probe (temporary): the same command stream played at lag 0 and at a typical lag (commands 4 ticks late, two per
// packet every other tick); per command frame the server body's place after it ran. The client predicts each command when
// it sends it, so a server whose place for a frame depends on when the command arrived disagrees with the client.
type probeCase struct {
	name   string
	hero   uint64
	victim bool // an enemy Roadhog 10 m ahead
	ticks  int
	in     func(i int) input
}

func probeRun(t *testing.T, c probeCase, lag, batch int) (map[uint32][3]float64, map[uint32][3]float64, map[uint32]bool) {
	t.Helper()
	sizes := [2]int{1, 0}
	who := []sceneHero{{"Alpha", c.hero, 0}}
	if c.victim {
		sizes = [2]int{1, 1}
		who = append(who, sceneHero{"Bravo", tankHero, 1})
	}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, who...)
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	var e *Player
	if c.victim {
		e = s.order[1]
		s.placeFrom(e, a, [3]float64{0, 0, 10})
	}
	own, vic, sm := map[uint32][3]float64{}, map[uint32][3]float64{}, map[uint32]bool{}
	s.a.onTick = func() {
		f := a.queue.LastFrame()
		own[f] = a.mover.Position
		if (correctionPlayer{a}).ServerMoves() {
			sm[f] = true
		}
		if e != nil {
			vic[f] = e.mover.Position
			if (correctionPlayer{e}).ServerMoves() {
				probeVicSM[c.name]++
				if probeVicSM[c.name] == 3 && lag == 0 {
					for _, inst := range e.bodyScript.Comp.Instances() {
						for _, st := range inst.States() {
							if st.Active && st.Node != nil && (st.Node.ServerOnly || inst.Graph.Index < 0x10000) {
								if inst.Graph.Index != 0x1CB && inst.Graph.Index != 0x15 && inst.Graph.Index != 0x4B && inst.Graph.Index != 0x1CA {
									fmt.Printf("DS1VIC f%d g0x%X %s so=%v\n", f, inst.Graph.Index, st.Node.Class, st.Node.ServerOnly)
								}
							}
						}
					}
				}
			}
		}
	}
	base := uint32(s.a.tick)
	if a.lastCommand != nil {
		base = a.lastCommand.Frame
	}
	ebase := base
	if e != nil && e.lastCommand != nil {
		ebase = e.lastCommand.Frame
	}
	type sent struct {
		p   *Player
		cmd commands.Command
	}
	var pending [][]sent
	var made []int
	for i := 0; i < c.ticks+lag+batch+2; i++ {
		if i < c.ticks {
			in := c.in(i)
			b := in.buttons
			if !in.held && i > 0 {
				b = 0
			}
			row := []sent{{a, commands.Command{Frame: base + uint32(i) + 1, Buttons: b, Forward: in.forward, Right: in.side, Yaw: in.yaw, Pitch: in.pitch, Subframe: commands.NoSubframe}}}
			if e != nil {
				row = append(row, sent{e, commands.Command{Frame: ebase + uint32(i) + 1, Subframe: commands.NoSubframe}})
			}
			pending = append(pending, row)
			made = append(made, i)
		}
		// deliver the rows made at least lag ticks ago; with batch > 1 only every batch-th tick, all due ones at once
		if i%batch == 0 {
			n := 0
			for n < len(pending) && made[n]+lag <= i {
				n++
			}
			if n > 0 {
				byP := map[*Player][]commands.Command{}
				order := []*Player{}
				for _, row := range pending[:n] {
					for _, sc := range row {
						if _, ok := byP[sc.p]; !ok {
							order = append(order, sc.p)
						}
						byP[sc.p] = append(byP[sc.p], sc.cmd)
					}
				}
				for _, p := range order {
					p.TakeCommands(byP[p])
				}
				pending, made = pending[n:], made[n:]
			}
		}
		s.a.run(0.016)
	}
	off := map[uint32][3]float64{}
	for f, p := range own {
		off[f-base] = p
	}
	voff := map[uint32][3]float64{}
	for f, p := range vic {
		voff[f-ebase] = p
	}
	smoff := map[uint32]bool{}
	for f := range sm {
		smoff[f-base] = true
	}
	return off, voff, smoff
}

var probeVicSM = map[string]int{}

func dist3(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

func TestDs1Probe(t *testing.T) {
	t.Parallel()
	if os.Getenv("DS1_PROBE") == "" {
		t.Skip("probe")
	}
	cases := []probeCase{
		{"genji_strike", strikeHero, false, 60, func(i int) input { return input{buttons: btnShift} }},
		{"rein_charge", chargeHero, false, 150, func(i int) input { return input{buttons: btnShift} }},
		{"hog_hook", tankHero, true, 90, func(i int) input { return input{buttons: btnShift} }},
		{"soldier_helix", guidname.HeroSoldier76, false, 60, func(i int) input { return input{buttons: btnSecondary, pitch: 6000} }},
		{"tracer_recall", guidname.HeroTracer, false, 400, func(i int) input {
			if i < 220 {
				return input{}
			}
			if i < 290 {
				return input{forward: 127, held: true}
			}
			if i == 290 {
				return input{buttons: 0x10, held: true}
			}
			return input{}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o0, v0, s0 := probeRun(t, c, 0, 1)
			o4, v4, s4 := probeRun(t, c, 4, 2)
			worst, wf, vworst, vwf, diffFrames := 0.0, uint32(0), 0.0, uint32(0), 0
			start, end := o0[1], o0[uint32(c.ticks)]
			for f := uint32(1); f <= uint32(c.ticks); f++ {
				p0, ok0 := o0[f]
				p4, ok4 := o4[f]
				if ok0 && ok4 {
					if d := dist3(p0, p4); d > 0.001 {
						diffFrames++
						if d > worst {
							worst, wf = d, f
						}
					}
				}
				if a, ok := v0[f]; ok {
					if b, ok := v4[f]; ok {
						if d := dist3(a, b); d > vworst {
							vworst, vwf = d, f
						}
					}
				}
			}
			sm0, sm4 := 0, 0
			first0 := -1
			for f := uint32(1); f <= uint32(c.ticks); f++ {
				if s0[f] {
					sm0++
					if first0 < 0 {
						first0 = int(f)
					}
				}
				if s4[f] {
					sm4++
				}
			}
			if len(v0) > 0 {
				fmt.Printf("DS1 %s victim moved %.3f m (frame 1 %v -> %v), victim servermoves ticks (both runs) %d\n", c.name, dist3(v0[1], v0[uint32(c.ticks)]), v0[1], v0[uint32(c.ticks)], probeVicSM[c.name])
			}
			if c.name == "tracer_recall" {
				fmt.Printf("DS1 tracer walk %.3f m, at E %v, end %v, rest %v\n", dist3(o0[220], o0[290]), o0[290], o0[400], o0[220])
			}
			fmt.Printf("DS1 %s moved %.3f m | lag4 vs lag0: worst %.1f mm at frame %d, %d frames differ | victim worst %.1f mm at %d | servermoves frames lag0 %d (first %d) lag4 %d\n",
				c.name, dist3(start, end), worst*1000, wf, diffFrames, vworst*1000, vwf, sm0, first0, sm4)
		})
	}
}
