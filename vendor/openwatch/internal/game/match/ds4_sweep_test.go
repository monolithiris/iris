// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/commands"
)

// ds4 sweep (probe, DS4_SWEEP=<csv path>): every hero x every ability button, the button held for holdTicks on a flat floor
// lag 0 and at lag 4 (two commands per packet every other tick). Per run: the frames the owner is corrected (ServerMoves) with
// their cause (the server-only movement state, a held state, or another reason: an unpredicted move, an undecided apply frame,
// the wait for the end's acknowledgement), the distance the body moved while corrected, the whole move (self-knock with no
// stick input), and the worst lag-4-vs-lag-0 place difference.
var ds4Buttons = []struct {
	name    string
	buttons int
	ult     bool
	pitch   int
}{{"primary", 0x01, false, 0}, {"primary_down", 0x01, false, 6000}, {"secondary", 0x02, false, 0}, {"secondary_down", 0x02, false, 6000}, {"shift", 0x08, false, 0},
	{"shift_down", 0x08, false, 6000}, {"e", 0x10, false, 0}, {"ult", 0x20, true, 0}, {"crouch", 0x80, false, 0}}

const ds4Ticks, ds4Hold = 150, 40

type ds4Result struct {
	pos    map[uint32][3]float64
	sm     map[uint32]bool
	causes map[string]int
}

func ds4Run(t *testing.T, hero uint64, buttons int, ult bool, pitch int, lag, batch int) ds4Result {
	t.Helper()
	sizes := [2]int{1, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", hero, 0})
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	if ult {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatalf("fill: %v", err)
		}
		s.a.run(0.016)
	}
	r := ds4Result{pos: map[uint32][3]float64{}, sm: map[uint32]bool{}, causes: map[string]int{}}
	s.a.onTick = func() {
		f := a.queue.LastFrame()
		r.pos[f] = a.mover.Position
		if !(correctionPlayer{a}).ServerMoves() {
			return
		}
		r.sm[f] = true
		_, script := a.steered()
		cause := ""
		moves := script.Comp.Names().ServerMoveClasses()
		held := script.Comp.Names().ServerPositionClasses()
		for _, inst := range script.Comp.Instances() {
			for _, st := range inst.States() {
				if !st.Active || st.Node == nil {
					continue
				}
				if st.Node.ServerOnly && moves[st.Node.Class] {
					cause = fmt.Sprintf("move g%X:n%d %s", inst.Graph.Index, st.Node.Pos, st.Node.Class)
				} else if held[st.Node.Class] && cause == "" {
					cause = fmt.Sprintf("held g%X:n%d %s", inst.Graph.Index, st.Node.Pos, st.Node.Class)
				}
			}
		}
		if cause == "" {
			cause = "other"
		}
		r.causes[cause]++
	}
	base := uint32(s.a.tick)
	if a.lastCommand != nil {
		base = a.lastCommand.Frame
	}
	var pending [][]commands.Command
	var made []int
	for i := 0; i < ds4Ticks+lag+batch+2; i++ {
		if i < ds4Ticks {
			b := 0
			if i < ds4Hold {
				b = buttons
			}
			pending = append(pending, []commands.Command{{Frame: base + uint32(i) + 1, Buttons: b, Pitch: pitch, Subframe: commands.NoSubframe}})
			made = append(made, i)
		}
		if i%batch == 0 {
			n := 0
			for n < len(pending) && made[n]+lag <= i {
				n++
			}
			if n > 0 {
				var cmds []commands.Command
				for _, row := range pending[:n] {
					cmds = append(cmds, row...)
				}
				a.TakeCommands(cmds)
				pending, made = pending[n:], made[n:]
			}
		}
		s.a.run(0.016)
	}
	off := ds4Result{pos: map[uint32][3]float64{}, sm: map[uint32]bool{}, causes: r.causes}
	for f, p := range r.pos {
		off.pos[f-base] = p
	}
	for f := range r.sm {
		off.sm[f-base] = true
	}
	return off
}

func TestDs4Sweep(t *testing.T) {
	t.Parallel()
	out := os.Getenv("DS4_SWEEP")
	if out == "" {
		t.Skip("probe")
	}
	only := os.Getenv("DS4_HEROES") // comma list of names, empty = all
	deps := testDeps(t)
	var mu sync.Mutex
	var rows []string
	t.Run("all", func(t *testing.T) {
		for _, h := range deps.Heroes.All() {
			h := h
			if only != "" && !strings.Contains(","+only+",", ","+h.Name+",") {
				continue
			}
			t.Run(h.Name, func(t *testing.T) {
				t.Parallel()
				for _, b := range ds4Buttons {
					r0 := ds4Run(t, h.GUID, b.buttons, b.ult, b.pitch, 0, 1)
					r4 := ds4Run(t, h.GUID, b.buttons, b.ult, b.pitch, 4, 2)
					sm0, sm4, smDist, lagMM := 0, 0, 0.0, 0.0
					for f := uint32(1); f <= ds4Ticks; f++ {
						if r0.sm[f] {
							sm0++
							if p, ok := r0.pos[f-1]; ok {
								smDist += unitDist(p, r0.pos[f])
							}
						}
						if r4.sm[f] {
							sm4++
						}
						if p, ok := r4.pos[f]; ok {
							if d := unitDist(p, r0.pos[f]); d > lagMM {
								lagMM = d
							}
						}
					}
					var cs []string
					for c, n := range r0.causes {
						cs = append(cs, fmt.Sprintf("%s x%d", c, n))
					}
					sort.Strings(cs)
					row := fmt.Sprintf("%s,%s,%d,%d,%.0f,%.0f,%.0f,%s", h.Name, b.name, sm0, sm4, smDist*1000,
						unitDist(r0.pos[1], r0.pos[ds4Ticks])*1000, lagMM*1000, strings.Join(cs, "; "))
					mu.Lock()
					rows = append(rows, row)
					mu.Unlock()
				}
			})
		}
	})
	sort.Slice(rows, func(i, j int) bool {
		var a, b int
		fmt.Sscanf(strings.Split(rows[i], ",")[2], "%d", &a)
		fmt.Sscanf(strings.Split(rows[j], ",")[2], "%d", &b)
		if a != b {
			return a > b
		}
		return rows[i] < rows[j]
	})
	body := "hero,ability,corrected_frames,corrected_frames_lag4,corrected_move_mm,total_move_mm,lag4_vs_lag0_max_mm,causes\n" + strings.Join(rows, "\n") + "\n"
	if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
