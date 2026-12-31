// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
)

// The two Seismic Slam tests of glorp-doom 6218cf3db (doomfist_slamhit_test.go) with their helpers (doomVersus,
// doomAgainst, bench.press of its doomfist_test.go), ported as they are; the helpers carry a pr109 prefix, as our tree
// has a healthOf of its own (of a scene). Both pass on our search without the PR's search.go, statuses.go and pickups.go
// changes (s176). Its rules against ours and the client:
// - The PR walks the ground only when m_disablePathingCheck is set. That field is m_disablePathingCheck, at +0x100 of the
// Shockwave config; the wave's update never reads +0x100 (its only readers are, which ORs
// it over the entity's active Shockwaves into bit 1 of a component word +0x60, and), and its walk loop
// calls for every candidate of an unticked wave. Ours walks
// every unticked wave (query.walks), so Meteor Strike's 0C51 n15 (no m_disablePathingCheck) walks as in the client.
// - The PR tests the level cone only for an unticked wave; ours (s125b) for every Shockwave, as builds the
// shape before the +0x190 test.
// - The PR's sight test looks at 0.3 and 0.6 of the height; ours (query.visibleAt) runs the client's rays, hard points
// and shares of.
// - The PR's ModifyHealth Reentry (a once state left on gives again): our modifyHealthState has no state left on after an
// empty direct hit; its test passes without it.
const pr109DoomSlam = 0x10 // Seismic Slam (graph 2855)

// pr109DoomVersus is Doomfist (team 0) and a Reaper (team 1) standing where offset says from him (yaw 0: along +z), on the
// test stage's floor with the blocks.
func pr109DoomVersus(t *testing.T, offset [3]float64, blocks ...block) (a *bench, doom, other *Player) {
	game := practice([2]int{1, 1})
	library := func(game catalog.GameMap) *collision.Library { return stageLibrary(t, game, blocks...) }
	a = newBenchWith(t, game, func(d *Deps) { d.Collision = library(game) })
	doom = a.join(1, "Doom", 0)
	other = a.join(2, "Target", 1)
	a.spawn(doom)
	a.spawn(other)
	a.pick(doom, heroNamed(t, "Doomfist"))
	a.pick(other, heroNamed(t, "Reaper"))
	a.run(1)
	here := doom.mover.Position
	other.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.run(0.2)
	return a, doom, other
}

// pr109Press sends ticks of commands with buttons held for the first held ticks, the view at yaw and pitch.
func pr109Press(a *bench, p *Player, buttons, held, ticks, yaw, pitch int) {
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < ticks; i++ {
		b := 0
		if i < held {
			b = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

func pr109HealthOf(a *bench, p *Player) float64 { return a.m.combat.VitalsOf(p).Total() }

// pr109SlamHitCase is a target for the Seismic Slam's wave (0B27 node 95): where it stands from his landing (x aside, y up,
// z ahead), the blocks it needs (from the landing), and how fast it walks (m/s, along z) from there.
type pr109SlamHitCase struct {
	name     string
	at       [3]float64
	blocks   func(land [3]float64) []block
	speed    float64
	clientIn bool // the client's search takes it, by the part of its rule that is read
	read     bool // the client's answer follows from its rule as read; false: it is not known (a walking target's pose)
}

// pr109SlamHitLoss slams Doomfist from the floor (no target on the way), finds his landing, then slams again with the
// target placed from that landing: the health it lost.
func pr109SlamHitLoss(t *testing.T, c pr109SlamHitCase) float64 {
	t.Helper()
	slam := func(target *[3]float64, speed float64, blocks ...block) (float64, [3]float64) {
		a, doom, other := pr109DoomVersus(t, [3]float64{200, 0, 0}, blocks...)
		before := pr109HealthOf(a, other)
		var land [3]float64
		for i := 0; i < 150; i++ {
			if target != nil {
				other.mover.Relocate([3]float64{target[0], target[1], target[2] + speed*0.016*float64(i-60)})
			}
			b := 0
			if i >= 2 && i < 6 {
				b = pr109DoomSlam
			}
			pr109Press(a, doom, b, 1, 1, 0, 0)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0xB27 && land == ([3]float64{}) && inst.State(58) != nil && inst.State(58).Active {
					land = doom.mover.Position
				}
			}
		}
		return before - pr109HealthOf(a, other), land
	}
	_, land := slam(nil, 0)
	if land == ([3]float64{}) {
		t.Fatal("Doomfist did not land")
	}
	var blocks []block
	if c.blocks != nil {
		blocks = c.blocks(land)
	}
	target := [3]float64{land[0] + c.at[0], land[1] + c.at[1], land[2] + c.at[2]}
	lost, _ := slam(&target, c.speed, blocks...)
	return lost
}

// PR #109's TestDoomfistsSlamWaveTakesWhatTheClientsSearchTakes: the wave against targets at the edges of its area
// (radius 8 + the target's radius, 30 degrees each side to the body's surface, level at the centre's height; the sight test
// and the ground walk with 1.45 m each way). 33 degrees is in: a client probe of (2026-12-07) kept Anas
// 33.2 and 34.0 degrees off by their centres (query.coneAngle).
func TestDoomfistsSlamWaveTakesWhatTheClientsSearchTakes(t *testing.T) {
	t.Parallel()
	a, _, other := pr109DoomVersus(t, [3]float64{200, 0, 0})
	md, err := a.m.deps.Movers.Data(other.bodyGUID())
	if err != nil {
		t.Fatal(err)
	}
	r := float64(md.StandRadius)
	at := func(degrees, metres float64) [3]float64 {
		rad := degrees * math.Pi / 180
		return [3]float64{metres * math.Sin(rad), 0, metres * math.Cos(rad)}
	}
	step := func(up, ahead float64) func([3]float64) []block {
		return func(land [3]float64) []block {
			return []block{{land[0] - 2, land[0] + 2, 1, land[1] + up, land[2] + ahead - 1.5, land[2] + ahead + 1.5}}
		}
	}
	cases := []pr109SlamHitCase{
		{name: "ahead 5 m", at: at(0, 5), clientIn: true, read: true},
		{name: "radius edge in (8 + r - 0.1)", at: at(0, 8+r-0.1), clientIn: true, read: true},
		{name: "radius edge out (8 + r + 0.1)", at: at(0, 8+r+0.1), read: true},
		{name: "27 degrees at 5 m", at: at(27, 5), clientIn: true, read: true},
		{name: "33 degrees at 5 m", at: at(33, 5), clientIn: true, read: true},
		{name: "40 degrees at 5 m", at: at(40, 5), read: true},
		{name: "behind a 0.6 m wall (sight over it)", at: at(0, 5), clientIn: true, read: true,
			blocks: func(land [3]float64) []block {
				return []block{{land[0] - 3, land[0] + 3, 1, 1.6, land[2] + 3, land[2] + 3.3}}
			}},
		{name: "1.0 m up a step at 5 m", at: [3]float64{0, 1.0, 5}, blocks: step(1.0, 5), clientIn: true, read: true},
		{name: "1.4 m up a step at 5 m", at: [3]float64{0, 1.4, 5}, blocks: step(1.4, 5), clientIn: true, read: true},
		{name: "1.6 m up a step at 5 m", at: [3]float64{0, 1.6, 5}, blocks: step(1.6, 5), read: true},
		{name: "2.5 m up a ledge at 5 m", at: [3]float64{0, 2.5, 5}, blocks: step(2.5, 5), read: true},
		{name: "1.0 m up at 25 degrees, 4 m", at: [3]float64{4 * math.Sin(25*math.Pi/180), 1.0, 4 * math.Cos(25*math.Pi/180)},
			blocks: func(land [3]float64) []block {
				return []block{{land[0] + 0.2, land[0] + 3.5, 1, land[1] + 1.0, land[2] + 2.5, land[2] + 5}}
			}, clientIn: true, read: true},
		{name: "walking away at 5 m/s from 6 m", at: at(0, 6), speed: 5},
	}
	differ := 0
	for _, c := range cases {
		lost := pr109SlamHitLoss(t, c)
		hit := lost > 0
		mark := ""
		if c.read && hit != c.clientIn {
			mark = "  <- differs from the client's rule"
			differ++
		}
		t.Logf("%-38s server hit %-5v (lost %3.0f), client by its read rule %v (read %v)%s", c.name, hit, lost, c.clientIn, c.read, mark)
	}
	if differ > 0 {
		t.Errorf("%d read cases differ from the client's rule", differ)
	}
}

// PR #109's TestDoomfistsSlamDirectHitAfterAnEmptySlam: a slam whose direct-hit search (0B27 st60) finds no one, then a
// slam with the target at the landing: the second's direct hit must take health.
func TestDoomfistsSlamDirectHitAfterAnEmptySlam(t *testing.T) {
	t.Parallel()
	a, doom, other := pr109DoomVersus(t, [3]float64{200, 0, 0})
	var lost [2]float64
	for k, ahead := range []float64{12, 0.6} {
		before := pr109HealthOf(a, other)
		var land [3]float64
		for i := 0; i < 600; i++ { // longer than the slam's cooldown
			if land != ([3]float64{}) {
				other.mover.Relocate([3]float64{land[0], land[1], land[2] + ahead})
			}
			b := 0
			if i >= 2 && i < 6 {
				b = pr109DoomSlam
			}
			pr109Press(a, doom, b, 1, 1, 0, 0)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0xB27 && land == ([3]float64{}) && inst.State(58) != nil && inst.State(58).Active {
					land = doom.mover.Position
				}
			}
		}
		if land == ([3]float64{}) {
			t.Fatalf("slam %d: Doomfist did not land", k+1)
		}
		lost[k] = before - pr109HealthOf(a, other)
		other.mover.Relocate([3]float64{200, 0, 0})
	}
	if lost[0] != 0 || lost[1] <= 0 {
		t.Errorf("lost %v; want nothing from the slam 12 m off, then the direct hit's damage", lost)
	}
}
