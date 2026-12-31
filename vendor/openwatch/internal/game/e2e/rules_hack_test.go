// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stu/stuname"
)

// The hack of a health pack: the EMP's search (0x0B31 pos 40) takes a pad's target tag 0x29C as a pack and gives it the status
// 0x0B1F, which writes the hacker to 0x18FC and lasts 60 s; the pack's graph 0x46 lets only that team take it. And the
// stealth's detection, which must not take a pad.

const (
	hackStatusGraph = 0x0B1F
	detectionGraph  = 0x0C9B
	detectionNode   = 128
	detectedVar     = 0x305E

	hackWalk        = 40.0 // seconds at most to reach the pad
	stealthCooldown = 10.0 // after the script's own stealth ended (a press at 6.4 s was refused)
)

// hackRun is what the script did to hack a pad.
type hackRun struct {
	hacker  *game
	pad     mapobjs.Object
	body    uint32 // the hacker's at the cast
	cast    int    // the tick of the ultimate, 0 for none
	why     string // why there was none
	stealth [2]int // the ticks of the two presses of ability 1 beside the pad
	waited  float64
}

// playHack walks Sombra to a health pack and hacks it with the EMP, after a stealth beside it.
func (r *run) playHack(w *collision.World) error {
	g := r.stealthy
	if g == nil || w == nil {
		return nil
	}
	h := &hackRun{hacker: g, why: "no health pack can be reached"}
	r.hack = h
	for _, o := range r.games {
		o.command = servertest.Command{Yaw: o.command.Yaw}
	}
	index := slices.Index(r.games, g)
	var path [][3]float64
	place, ok := r.placeOf(index)
	for end := r.seconds() + hackWalk; !ok && r.seconds() < end; place, ok = r.placeOf(index) {
		if err := r.step(); err != nil {
			return err
		}
	}
	graphs := r.s.deps.Graphs
	first, placed := graphs.FirstEntity(r.spec.MapGUID)
	if ok && placed {
		mode, _ := graphs.Mode(r.spec.ModeGUID)
		pads := packs.Pads(graphs, mode, r.spec.MapGUID, first)
		slices.SortStableFunc(pads, func(a, b mapobjs.Object) int {
			return cmp.Compare(groundDistance(place, a.Position), groundDistance(place, b.Position))
		})
		for _, pad := range pads {
			if !g.Has(pad.Entity()) {
				continue
			}
			if p, ok := pathSearch(w, place, func(x, y, z float64) bool { // on the pad's floor, not on one over or under it
				at := [3]float64{x, y, z}
				return groundDistance(at, pad.Position) <= 0.75 && besidePad(at, pad.Position)
			}, 0); ok {
				h.pad, h.why, path = pad, "", p
				break
			}
		}
	}
	if h.why != "" {
		r.note("no hack: %s", h.why)
		return nil
	}
	start, next := r.seconds(), 0
	ready := r.stealthAt[1] + ticksOf(stealthCooldown)
	for {
		place, ok := r.placeOf(index)
		switch {
		case ok && besidePad(place, h.pad.Position) && r.tick < ready:
			g.command = servertest.Command{Yaw: g.command.Yaw}
		case !ok || !besidePad(place, h.pad.Position):
			if r.seconds()-start >= hackWalk {
				h.why = "the pad was not reached in time"
				r.note("no hack: %s", h.why)
				return nil
			}
			if ok {
				g.command.Yaw, g.command.Forward = followPath(path, &next, place), 127
			}
		default:
			g.command = servertest.Command{Yaw: g.command.Yaw}
			h.waited = r.seconds() - start
			for i, wait := range []float64{2, 1} {
				h.stealth[i] = r.tick
				r.press(g, shift, 2, "ability 1")
				if err := r.until(r.seconds() + wait); err != nil {
					return err
				}
			}
			u, err := r.fillUltimate(g)
			if err != nil {
				return fmt.Errorf("fill Sombra's EMP: %w", err)
			}
			if u.Hero != "Sombra" {
				return fmt.Errorf("%s plays %s before the EMP, want Sombra", g.name, u.Hero)
			}
			if body, ok := g.ownBody(); ok {
				h.body = body.ID
			}
			r.press(g, ultimate, 2, "the ultimate")
			h.cast = r.tick
			return r.until(r.seconds() + 5)
		}
		if err := r.step(); err != nil {
			return err
		}
	}
}

// besidePad reports whether a place is within reach of a pad.
func besidePad(place, pad [3]float64) bool {
	return groundDistance(place, pad) < 1.5 && math.Abs(place[1]-pad[1]) < 1.5
}

// checkHack: every game is sent the pad's script with the hack's status and its hacker.
func (rep *report) checkHack() *rule {
	r := &rule{name: "emp_hacks_pack", client: "after Sombra's EMP the client's copy of a health pack pad runs the hack's status 0x0B1F and holds the hacker's body in 0x18FC (0x0B31 pos 40, 0x0B32 pos 8, 0x0B1F pos 6 and 14)"}
	h := rep.hack
	if h.cast == 0 {
		r.cannot("no cast", "no EMP was cast beside a pad: %s", h.why)
		return r
	}
	var initial []int
	for _, g := range h.pad.Graphs {
		initial = append(initial, g.Index)
	}
	for _, g := range rep.games {
		r.checked++
		hacked, last := false, ""
		err := rep.bodyChunks(g, h.pad.Entity(), func(d *decode.Decoder) (*decode.ClientBody, error) { return d.NewClientBody(initial), nil },
			func(tick int, b *decode.ClientBody) {
				running := slices.Contains(slices.Collect(maps.Values(b.Instances)), hackStatusGraph)
				hacker := expr.ToEntity(cartValue(b, packs.Hacker))
				if now := fmt.Sprintf("status running %v, hacker %08X", running, hacker); now != last {
					last = now
					rep.hackLines = append(rep.hackLines, fmt.Sprintf("%7.2f s  %s: pad %08X: %s", float64(tick)*server.TickSeconds, g.name, h.pad.Entity(), now))
				}
				hacked = hacked || tick >= h.cast && running && hacker == h.body
			})
		switch {
		case err != nil:
			r.fail("%s's copy of pad %08X cannot be read: %v", g.name, h.pad.Entity(), err)
		case !hacked:
			r.fail("tick %d: %s was never sent pad %08X hacked by %08X (last: %s)", h.cast, g.name, h.pad.Entity(), h.body, last)
		}
	}
	return r
}

// detectionFilter is the filter of the stealth's detection, nil where the data has no such node.
func detectionFilter(graphs *graph.Store) data.Object {
	g := graphs.Graph(detectionGraph)
	if g == nil {
		return nil
	}
	node := g.Node(detectionNode)
	if node == nil || node.Class != "STUStatescriptStateTrackTargets" ||
		data.Int(data.Obj(node.Field(stuname.M_out_Targets))["m_identifier"]) != detectedVar {
		return nil
	}
	return data.Obj(node.Field("m_filter"))
}

// wordOf is the last filter word of an entity the game was sent up to the tick.
func wordOf(g *game, entity uint32, until int) (uint64, bool) {
	var out uint64
	known := false
	g.filterWords(func(tick int, e uint32, word uint64) {
		if e == entity && tick <= until {
			out, known = word, true
		}
	})
	return out, known
}

// holds reports whether a variable's value is the entity or a list with it.
func holds(v expr.Value, entity uint32) bool {
	if list, ok := v.(expr.Array); ok {
		return slices.ContainsFunc(list, func(item expr.Value) bool { return holds(item, entity) })
	}
	return v != nil && expr.ToEntity(v) == entity
}

// checkDetection: the stealth's detection does not take the pad it stands beside.
func (rep *report) checkDetection() *rule {
	r := &rule{name: "detection_takes_no_pad", client: "the stealth's detection (0x0C9B pos 128, its targets 0x305E) takes no health pack pad: the install's filter refuses the pad's word (0xbcaae0; no team counts as enemy, 0xc1cf60); live 2026-10-17: standing near packs revealed the hero"}
	filter := detectionFilter(rep.s.deps.Graphs)
	if filter == nil {
		r.fail("graph %04X has no detection at n%d", detectionGraph, detectionNode)
		return r
	}
	h := rep.hack
	if h.stealth[0] == 0 {
		r.cannot("no stealth", "no stealth beside a pad: %s", h.why)
		return r
	}
	pad := h.pad.Entity()
	for _, g := range rep.games {
		body := h.body
		word := func(entity uint32) (uint64, bool) { return wordOf(g, entity, h.stealth[0]) }
		bodyWord, ofBody := word(body)
		padWord, ofPad := word(pad)
		rep.hackLines = append(rep.hackLines, fmt.Sprintf("%s: before the stealth the pad's word is %016X and the body's %016X", g.name, padWord, bodyWord))
		r.checked++
		switch pass, settled := (driver.FilterTest{Asker: body, Word: word}).Masks(filter, pad); {
		case !ofBody || !ofPad: // the lists are judged all the same
			r.cannot("no word", "%s was sent no word of body %08X (%v) or of pad %08X (%v) before the stealth", g.name, body, ofBody, pad, ofPad)
		case !settled:
			r.cannot("unsettled", "%s: the filter's answer for pad %08X is not settled", g.name, pad)
		case pass:
			r.fail("tick %d: the detection's filter takes pad %08X by the words %s was sent", h.stealth[0], pad, g.name)
		}
		listed := 0
		// the other game's copy of the body holds no variable of it, which is no list with the pad
		err := rep.bodyChunks(g, body, forHero(rep.hero("Sombra")), func(tick int, b *decode.ClientBody) {
			if listed == 0 && tick >= h.stealth[0] && tick <= h.stealth[1] {
				for key, v := range b.Vars {
					if key[1] == detectedVar && holds(v, pad) {
						listed = tick
					}
				}
			}
		})
		if err != nil {
			r.fail("%s's copy of body %08X cannot be read: %v", g.name, body, err)
		}
		if listed != 0 {
			r.fail("tick %d: %s was sent pad %08X in the detection's list", listed, g.name, pad)
		}
	}
	return r
}
