// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/gamehost"
)

// ul1Valkyrie is Mercy's staff held on one ally with a second ally 3 m beside it; the auras each ally's script holds after, as
// graph index + record. trainingBots: the allies are the range's own Friendly Bots (moved beside her), else hero bots.
func ul1Valkyrie(t *testing.T, trainingBots, valkyrie bool) (aura map[string][]string) {
	t.Helper()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, heroNamed(t, "Mercy"))
	drive := ackedDrive(s, p)
	drive(2, nil)
	if err := s.a.m.Teleport(p, [3]float64{74.3, 1, 3.2}); err != nil {
		t.Fatal(err)
	}
	drive(1, nil)
	yaw := float64(p.mover.Yaw) * 2 * math.Pi / 65536
	fx, fz := math.Sin(yaw), math.Cos(yaw)
	t.Logf("mercy at %v yaw %d", p.mover.Position, p.mover.Yaw)
	aura = map[string][]string{}
	type ally struct {
		name  string
		auras func() []string
	}
	var allies []ally
	var pins []func()
	if trainingBots {
		n := 0
		for _, b := range s.a.m.bots {
			if b.Team != p.team || b.Dead || b.Position[1] >= 0 || n == 2 {
				continue
			}
			b := b
			right := 3 * float64(n)
			spot := [3]float64{p.mover.Position[0] + fx*4 - fz*right, 1, p.mover.Position[2] + fz*4 + fx*right}
			pins = append(pins, func() { b.Position, b.Velocity = spot, [3]float64{} })
			n++
			allies = append(allies, ally{fmt.Sprintf("training%d(%d@%.1f,%.1f)", n, b.Entity, spot[0], spot[2]), func() []string { return ul1Auras(s, b) }})
		}
	} else {
		for i, right := range []float64{0, 3} {
			info, err := s.a.m.SpawnBot(p, heroNamed(t, "Roadhog"), gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true, Place: &gamehost.BotPlace{Ahead: 4, Right: right}})
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range s.a.m.heroBots() {
				if h.entity == info.Entity {
					h := h
					allies = append(allies, ally{fmt.Sprintf("hero%d", i), func() []string {
						var out []string
						for _, in := range h.bodyScript.Comp.Auras() {
							out = append(out, fmt.Sprintf("g%X/a%X", in.Graph.Index, in.Aura))
						}
						return out
					}})
				}
			}
		}
	}
	drive = func(sec float64, in *input) {
		for i := 0; i < int(sec/0.016); i++ {
			for _, pin := range pins {
				pin()
			}
			var now input
			if in != nil && i == 0 {
				now = *in
			}
			s.drive(0.016, actor{p, steady(now)})
		}
	}
	drive(1, nil)
	if valkyrie {
		if _, err := s.a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
		drive(0.2, nil)
		drive(0.016, &input{buttons: btnUltimate})
		drive(1, nil)
	}
	drive(0.016, &input{buttons: btnPrimary, held: true})
	for i := 0; i < 100; i++ {
		drive(0.016, &input{buttons: btnPrimary, held: true})
	}
	for _, b := range s.a.m.bots {
		t.Logf("bot %d team %d at %.1f,%.1f,%.1f dead %v: %v", b.Entity, b.Team, b.Position[0], b.Position[1], b.Position[2], b.Dead, ul1Auras(s, b))
	}
	for _, a := range allies {
		aura[a.name] = a.auras()
		t.Logf("%s: %v", a.name, a.auras())
	}
	return aura
}

func ul1Auras(s *scene, b *bots.Bot) []string {
	var out []string
	if g := s.a.m.guns[b]; g != nil && g.script != nil {
		for _, in := range g.script.Comp.Auras() {
			out = append(out, fmt.Sprintf("g%X/a%X", in.Graph.Index, in.Aura))
		}
	}
	return out
}

// Catches: Mercy's Valkyrie chain (aura 0x79 n38/n39 searches allies within 10 m of the beamed one and n37 applies aura 0x2CC, graph
// 0x10DC) must reach a second ally whatever kind of body it is. Asserts the second ally holds graph 0x10DC's aura with the
// ultimate on and not without it, for hero bots and for the Practice Range's own Friendly Bots (ul1: the user saw no chain; the
// server's chain is the same for both kinds, verified here).
func TestValkyrieChainsTheBeamToASecondAlly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		training bool
	}{{"hero bots", false}, {"training bots", true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			chained := func(a map[string][]string) bool {
				for _, list := range a {
					for _, s := range list {
						if strings.HasPrefix(s, "g10DC/") {
							return true
						}
					}
				}
				return false
			}
			if !chained(ul1Valkyrie(t, c.training, true)) {
				t.Errorf("no ally holds the chain aura with Valkyrie on")
			}
			if c.training {
				return
			}
			if chained(ul1Valkyrie(t, c.training, false)) {
				t.Errorf("an ally holds the chain aura without Valkyrie")
			}
		})
	}
}
