// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/gamehost"
)

// The buff/debuff matrix (hk20): a stock caster uses one ability at a stock target 6 m ahead (a training bot of the
// target's team, or a second player where the target must act), and the cell is what the target then carries against the
// expectation from the graphs. The factors are the combat modifiers (STUStatescriptStateCombatModFilter, combat/mods.go)
// on the target's body script, each kind as Scaled reads it: (1 + added) x the factors.
//
// Expectations, by effect (graph nodes from the parsed graphs; hk20 scan of every CombatModFilter node):
// - Biotic Grenade on an enemy: C72 n17 healing taken (0x31A) factor 0 (m_modification int 0) -> heal blocked.
// - Biotic Grenade on a teammate: B99 n8 healing taken factor 1.5.
// - Nano Boost (aura 0x04A..269, graph 0x0B9F): n34 damage dealt (0x317) added +0.5 (strikes without 0x3FCE), n33
// damage taken (0x318) added -0.5 -> dealt x1.5, taken x0.5.
// - Orb of Discord (graph 0x178): n12 damage taken added (STUConfigVarIsEntityAIBot() ? STUConfigVarGetAITuningValue() : 0.25), the fallback 0.25
// in this data -> taken x1.25.
// - Mercy's damage boost (graph 0x6C): n18 damage dealt added = instance var #174 (strikes without 0x3FCE) -> x1.3.
// - Amp It Up: no combat modifier (the heal factors stay 1); the song's own heal amount rises. Measured only: Crossfade
// to the heal song, a teammate 6 m off at 80 rises 32 in the 2 s watch, 98 with Amp It Up (~x3); the expected factor
// from the song graph is OPEN (not cited yet), so Amp and AmpBase check nothing.
// - Sleep Dart: the target starts 0x0BDE (the dart's hit) and the status 0x224E; 0x224E is still on 2.8 s after the
// dart with no damage (SleepKept) and gone after the caster's rifle hits (Sleep: damage wakes).
// - Resurrect: TestMercysResurrectRevivesTheDeadAlly (0xCA n56/n114, allies at health 0 within #1648 = 5 m) is the cell.
// - Hack: the target starts the hack status 0x0B1F; that it blocks abilities and that sleep stops a channelled
// ultimate is TestHk20Interrupts.
type hk20Row struct {
	name, caster string
	enemy        bool
	// buttons the caster holds for press seconds (ult: fill the ultimate first; confirm: a primary tap after 0.15 s,
	// Nano Boost's n89).
	buttons int
	press   float64
	ult     bool
	confirm bool
	pitch   int
	// pre is a button tapped 0.3 s before the press (Lúcio's Crossfade to his heal song); hold keeps the press held
	// while the cell is watched (Mercy's beam); wake fires the caster's primary after the watch and wants the target's
	// status graphs gone (damage ends the sleep).
	pre  int
	hold bool
	wake int // 1: fire and want the status gone; 2: the control, no fire, the status kept
	// want: the factors [dealt, taken, healing dealt, healing taken] (NaN: not checked).
	want [4]float64
}

var hk20NaN = math.NaN()

var hk20Rows = []hk20Row{
	{"AntiHeal", "Ana", true, btnAbility2, 0.05, false, false, 0, 0, false, 0, [4]float64{hk20NaN, hk20NaN, hk20NaN, 0}},
	{"GrenadeHeal", "Ana", false, btnAbility2, 0.05, false, false, 0, 0, false, 0, [4]float64{hk20NaN, hk20NaN, hk20NaN, 1.5}},
	{"Nano", "Ana", false, btnUltimate, 0.05, true, true, 0, 0, false, 0, [4]float64{1.5, 0.5, hk20NaN, hk20NaN}},
	{"Discord", "Zenyatta", true, btnAbility2, 0.05, false, false, 0, 0, false, 0, [4]float64{hk20NaN, 1.25, hk20NaN, hk20NaN}},
	{"MercyBoost", "Mercy", false, btnSecondary, 0.5, false, false, 0, 0, true, 0, [4]float64{1.3, hk20NaN, hk20NaN, hk20NaN}},
	{"AmpBase", "Lúcio", false, 0, 0.05, false, false, 0, btnShift, false, 0, [4]float64{hk20NaN, hk20NaN, hk20NaN, hk20NaN}},
	{"Amp", "Lúcio", false, btnAbility2, 0.05, false, false, 0, btnShift, false, 0, [4]float64{hk20NaN, hk20NaN, hk20NaN, hk20NaN}},
	{"SleepKept", "Ana", true, btnShift, 0.05, false, false, 0, 0, false, 2, [4]float64{hk20NaN, hk20NaN, hk20NaN, hk20NaN}},
	{"Sleep", "Ana", true, btnShift, 0.05, false, false, 0, 0, false, 1, [4]float64{hk20NaN, hk20NaN, hk20NaN, hk20NaN}},
	{"Hack", "Sombra", true, btnSecondary, 1.5, false, false, 0, 0, false, 0, [4]float64{hk20NaN, hk20NaN, hk20NaN, hk20NaN}},
}

func hk20Graphs(p *Player) []int {
	var out []int
	if p.bodyScript == nil {
		return out
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph != nil && !inst.Stopped && !slices.Contains(out, inst.Graph.Index) {
			out = append(out, inst.Graph.Index)
		}
	}
	slices.Sort(out)
	return out
}

func hk20ActiveMods(p *Player) []string {
	var out []string
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Stopped || inst.Graph == nil || inst.Graph.Index == 0x33 {
			continue
		}
		for _, st := range inst.States() {
			if st.Active && st.Node.Class == "STUStatescriptStateCombatModFilter" {
				out = append(out, fmt.Sprintf("%X/n%d", inst.Graph.Index, st.Node.Pos))
			}
		}
	}
	return out
}

func hk20Factors(p *Player) [4]float64 {
	var f [4]float64
	for k := range f {
		m := combat.ModsOf(p.bodyScript.Comp, k, nil, 0, 0)
		f[k] = (1 + m.Add[k]) * m.Mul[k]
	}
	return f
}

func hk20Yaw(p, b *Player) int {
	dx, dz := b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2]
	return wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
}

// hk20Cast spawns the caster and a target bot 6 m ahead and plays the row's press; it returns the scene, the caster, the
// target and the target's graphs before the press.
func hk20Cast(t *testing.T, r hk20Row) (*scene, *Player, *Player, []int, []int) {
	deps := testDeps(t)
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", heroGUID(t, deps, r.caster), 0})
	p := s.order[0]
	team := gamehost.BotSelf
	if r.enemy {
		team = gamehost.BotEnemy
	}
	b := spawnBotOf(t, s, p, strikeHero, gamehost.BotOptions{Team: team})
	s.drive(1, actor{p, steady(input{})})
	// out of the spawn room: an enemy's room hurts the bot, a teammate's heals him (match/points.go roomHeal)
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(b, p, [3]float64{0, 0, 6})
	yaw := hk20Yaw(p, b)
	s.drive(0.3, actor{p, steady(input{yaw: yaw, pitch: r.pitch})})
	if !r.enemy { // a teammate at full health takes no heal: hurt him first
		s.a.m.combat.VitalsOf(b).Damage(120)
	}
	if r.pre != 0 {
		s.drive(0.05, actor{p, steady(input{buttons: r.pre, held: true, yaw: yaw, pitch: r.pitch})})
		s.drive(0.3, actor{p, steady(input{yaw: yaw, pitch: r.pitch})})
	}
	before, mine := hk20Graphs(b), hk20Graphs(p)
	if r.ult {
		if _, err := s.a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
	}
	s.drive(r.press, actor{p, steady(input{buttons: r.buttons, held: true, yaw: yaw, pitch: r.pitch})})
	if r.confirm {
		s.drive(0.15, actor{p, steady(input{yaw: yaw, pitch: r.pitch})})
		s.drive(0.05, actor{p, steady(input{buttons: btnPrimary, held: true, yaw: yaw, pitch: r.pitch})})
	}
	return s, p, b, before, mine
}

// hk20Watch plays up to 2 s after the press and keeps the first tick whose factors differ from 1 (else the last), with
// every graph the target started in that time and its active modifiers then.
func hk20Watch(s *scene, p, b *Player, r hk20Row, before []int) (f [4]float64, mods []string, started []string, h0, h1 float64) {
	h0 = healthOf(s, b)
	yaw := hk20Yaw(p, b)
	seen := map[string]bool{}
	got := false
	for i := 0; i < 125; i++ {
		in := input{yaw: yaw, pitch: r.pitch}
		if r.hold {
			in.buttons, in.held = r.buttons, true
		}
		s.drive(0.016, actor{p, steady(in)})
		for _, g := range hk20New(before, hk20Graphs(b)) {
			if !seen[g] {
				seen[g] = true
				started = append(started, g)
			}
		}
		if got {
			continue
		}
		f, mods = hk20Factors(b), hk20ActiveMods(b)
		if len(mods) > 0 {
			got = true
		}
	}
	return f, mods, started, h0, healthOf(s, b)
}

func hk20New(before, after []int) []string {
	var out []string
	for _, g := range after {
		if !slices.Contains(before, g) {
			out = append(out, fmt.Sprintf("%X", g))
		}
	}
	return out
}

// TestHk20BuffMatrix runs one subtest per effect and logs its row; a cell off its expectation fails unless listed in
// hk20Open.
func TestHk20BuffMatrix(t *testing.T) {
	t.Parallel()
	for _, r := range hk20Rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			s, p, b, before, mine := hk20Cast(t, r)
			f, mods, started, h0, h1 := hk20Watch(s, p, b, r, before)
			verdict := "ok"
			for k, w := range r.want {
				if !math.IsNaN(w) && math.Abs(f[k]-w) > 1e-3 {
					verdict = "FAULT"
				}
			}
			t.Logf("MATRIX %s | %s factors dealt %.2f taken %.2f heal-dealt %.2f heal-taken %.2f | mods %s | started %s | health %.0f -> %.0f | caster started %s",
				r.name, verdict, f[0], f[1], f[2], f[3], strings.Join(mods, ","), strings.Join(started, ","), h0, h1, strings.Join(hk20New(mine, hk20Graphs(p)), ","))
			if r.wake > 0 {
				asleep := hk20New(before, hk20Graphs(b))
				yaw := hk20Yaw(p, b)
				// A sleeper lies on the floor (the sleep clip 0x3702's volumes are under 0.35 m), so the shot that wakes him aims down at
				// him, as a client's crosshair does; a level one goes over him.
				gap := math.Hypot(b.mover.Position[0]-p.mover.Position[0], b.mover.Position[2]-p.mover.Position[2])
				down := int(math.Round(math.Atan2(eyeOf(p)[1]-b.mover.Position[1]-bodyMiddle(s, b), gap) / (2 * math.Pi) * 65536))
				fire := input{buttons: btnPrimary, held: true, yaw: yaw, pitch: down}
				if r.wake == 2 {
					fire = input{yaw: yaw, pitch: down}
				}
				s.drive(0.5, actor{p, steady(fire)})
				s.drive(0.3, actor{p, steady(input{yaw: yaw, pitch: down})})
				left := hk20New(before, hk20Graphs(b))
				t.Logf("MATRIX %s wake | asleep %v, after the caster's fire %v, health %.0f", r.name, asleep, left, healthOf(s, b))
				if len(asleep) == 0 || (r.wake == 1) == (len(left) > 0) {
					verdict = "FAULT"
				}
			}
			if verdict == "FAULT" && !hk20Open[r.name] {
				t.Errorf("%s: factors %v, want %v", r.name, f, r.want)
			}
		})
	}
}

var hk20Open = map[string]bool{}

// hk20Pair joins a caster and a target player (enemies), out of the spawn rooms, the target 6 m ahead facing the caster.
func hk20Pair(t *testing.T, caster, target string) (*scene, *Player, *Player) {
	deps := testDeps(t)
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(dd *Deps) { dd.Collision = modelFloorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, deps, caster), 0}, sceneHero{"Bravo", heroGUID(t, deps, target), 1})
	me, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && me.handingOver(); i++ {
		s.drive(0.1, actor{me, steady(input{})}, actor{foe, steady(input{})})
	}
	s.placeFrom(me, me, [3]float64{0, 0, 30})
	s.placeFrom(foe, me, [3]float64{0, 0, 6})
	s.drive(1, actor{me, steady(input{})}, actor{foe, steady(input{yaw: 32768})})
	return s, me, foe
}

// TestHk20Interrupts: a hacked target cannot start an ability (Hack: the status 0x0B1F on the target), and a channelled
// ultimate (Reaper's Death Blossom, graph 0x44) stops when its owner is put to sleep (Ana's Sleep Dart: status 0x0BDE).
// Each case runs with and without the interrupt; the cell is whether the target's graph runs after it.
func TestHk20Interrupts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, caster   string
		buttons        int
		press          float64
		ability, graph int
		node           int // the state that is on while the ability runs (-1: the graph runs at all)
		ult            bool
		interruptFirst bool
	}{
		// Wraith Form's IsPhased stack 0x20 n11 (#530); Death Blossom's aura volley graph 0x45 (fx16_death_blossom_test.go)
		{"HackBlocksWraith", "Sombra", btnSecondary, 1.5, btnShift, 0x20, 11, false, true},
		{"SleepEndsBlossom", "Ana", btnShift, 0.05, btnUltimate, 0x45, -1, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runs := [2]bool{}
			for i, interrupt := range []bool{false, true} {
				s, me, foe := hk20Pair(t, c.caster, "Reaper")
				yaw := hk20Yaw(me, foe)
				cast := func() {
					if interrupt {
						s.drive(c.press, actor{me, steady(input{buttons: c.buttons, held: true, yaw: yaw})}, actor{foe, steady(input{yaw: 32768})})
						s.drive(0.5, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{yaw: 32768})})
					}
				}
				use := func() {
					if c.ult {
						if _, err := s.a.m.FillUltimate(foe, 1); err != nil {
							t.Fatal(err)
						}
					}
					s.drive(0.05, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{buttons: c.ability, held: true, yaw: 32768})})
					s.drive(0.3, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{yaw: 32768})})
				}
				if c.interruptFirst {
					cast()
					use()
				} else {
					use()
					cast()
				}
				runs[i] = hk20Running(foe, c.graph, c.node)
				t.Logf("MATRIX %s interrupt=%v | target graphs %X | runs %X: %v", c.name, interrupt, hk20Graphs(foe), c.graph, runs[i])
			}
			if !runs[0] {
				t.Errorf("%s: graph %X never ran without the interrupt (no reference)", c.name, c.graph)
			} else if runs[1] && !hk20Open[c.name] {
				t.Errorf("%s: graph %X still runs after the interrupt", c.name, c.graph)
			}
		})
	}
}

// hk20Running reports whether a graph runs on the player and, for node >= 0, that node's state is on.
func hk20Running(p *Player, graph, node int) bool {
	if node < 0 {
		return runsGraph(p, graph)
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Stopped || inst.Graph == nil || inst.Graph.Index != graph {
			continue
		}
		if st := inst.NodeState(inst.Graph.Node(node)); st != nil && st.Active {
			return true
		}
	}
	return false
}
