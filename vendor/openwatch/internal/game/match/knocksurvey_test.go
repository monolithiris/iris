// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
)

// knockStep holds buttons for ticks (aim +z, level).
type knockStep struct{ buttons, ticks int }

// knockCase is one displacement ability against a standing training bot gap metres ahead.
type knockCase struct {
	hero, ability string
	gap           float64
	ult           bool
	steps         []knockStep
	want          string // the data (hpres / graph) amount
}

// knockOutcome is what a case did to the bot: the farthest it went along +z, toward the hero (-z), up, and the health it lost.
type knockOutcome struct{ away, toward, up, planar, lost float64 }

func runKnockCase(t *testing.T, c knockCase) knockOutcome {
	t.Helper()
	a, p, b, frame := knockBotScene(t, c.hero, c.gap, knockTune(t, c))
	raiseHero(a, p, c)
	if c.ult {
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatalf("%s: fill ultimate: %v", c.hero, err)
		}
	}
	pitch := knockAim(c, eyeOf(p)[1], b.Position[1]+volumesMiddle((arena{a.m}).BotVolumes(b)))
	vitals := func() float64 {
		// The combat holds a body's pools from its first hit on (vitalsOf); before it the bot is whole (its hero's health).
		pools, ok := a.m.bodyPools(b.Entity)
		if !ok {
			return b.Health
		}
		return pools.Now[0] + pools.Now[1] + pools.Now[2]
	}
	from, health := b.Position, vitals()
	var o knockOutcome
	for _, s := range c.steps {
		for i := 0; i < s.ticks; i++ {
			frame++
			command := knockCommand(frame, s)
			command.Pitch = pitch
			p.TakeCommands([]commands.Command{command})
			a.run(0.016)
			d := [3]float64{b.Position[0] - from[0], b.Position[1] - from[1], b.Position[2] - from[2]}
			o.away = math.Max(o.away, d[2])
			o.toward = math.Max(o.toward, -d[2])
			o.up = math.Max(o.up, d[1])
			o.planar = math.Max(o.planar, math.Hypot(d[0], d[2]))
			health = math.Max(health, vitals())
		}
	}
	o.lost = health - vitals()
	return o
}

const (
	btnAbility2 = 0x10
	kbCrouch    = 0x80 // logical button 12
)

// knockHeights are the survey cases whose hero starts higher than the bot, on the bench given a floor (knockTune).
// Piledriver: 0x160A n54 starts on #9570, which Stack n0 sets only behind RayCast n95 (3.5 m down from STUConfigVarGetEntityBasePosition() +
// 0.25) finding no ground (n96 !#2413e); the bare bench has no collision for a statescript cast (BodyWorld.Collision nil:
// the cast never runs and #2413 is never written), and its jump is under 3.5 m. Ball starts 6 m over the floor.
var knockHeights = map[string]float64{"Piledriver": 6}

// knockFloors are the survey cases that need a floor to land on: Concussion Mine (0x0F9B) sticks to a surface (0x096B n57)
// and is detonated where it lies. The press reaches it as in the client's data: Junkrat's 0x096A LogicalButton n4 (logical
// button 29, the secondary) going down -> SetVar n29 -> n46 (the mine #5875 valid) -> SendGameMessage n22 0x3F to #5875 ->
// the mine's 0x096B EntryGameMessage n0 -> SetVars n44..n45 -> n16 (!#478) -> state n5: TrackTargets n1, ModifyHealth n2
// (push 15, floor 15, centre the mine), Wait 0.1 n4 -> n3.
var knockFloors = map[string]bool{"Concussion Mine": true}

// knockTune gives the bench a floor at the training bots' feet (y 2) for a case in knockHeights or knockFloors; nil for the others.
func knockTune(t testing.TB, c knockCase) func(*Deps) {
	if knockHeights[c.ability] == 0 && !knockFloors[c.ability] {
		return nil
	}
	// The Practice Range's training bots stand at y 2 (their spots); the floor is put there too, so that the bot's flight
	// mover does not drop a metre before the push (floorLibrary's own floor is at y 1).
	const lo, hi, y = -400.0, 400.0, 2.0
	library := solidLibrary(t, practice([2]int{1, 0}), []collision.Triangle9{
		{lo, y, lo, lo, y, hi, hi, y, hi},
		{lo, y, lo, hi, y, hi, hi, y, lo},
	})
	return func(d *Deps) { d.Collision = library }
}

// raiseHero lifts the hero by the case's knockHeights (none for the others), then lets it fall a tick.
func raiseHero(a *bench, p *Player, c knockCase) {
	if up := knockHeights[c.ability]; up > 0 {
		q := p.mover.Position
		p.mover.Relocate([3]float64{q[0], q[1] + up, q[2]})
		a.run(0.016)
	}
}

// knockCommand is a survey step's command for frame.
func knockCommand(frame uint32, s knockStep) commands.Command {
	return commands.Command{Frame: frame, Buttons: s.buttons, Subframe: commands.NoSubframe}
}

// knockCases: buttons from hpres_1029 (78 = ability 1, 79 = ability 2, 7A = ultimate, 5E = primary, 4D = crouch).
var knockCases = []knockCase{
	{"Pharah", "Concussive Blast", 4, false, []knockStep{{btnAbility2, 1}, {0, 120}}, "0 dmg, push"},
	{"Junkrat", "Concussion Mine", 11, false, []knockStep{{btnShift, 1}, {0, 50}, {btnSecondary, 1}, {0, 90}}, "120, push"}, // thrown level, it sticks to the floor at the bot's feet (~11 m, landed by tick 42); his secondary detonates it (knockFloors)
	{"Lúcio", "Soundwave", 2, false, []knockStep{{btnSecondary, 1}, {0, 90}}, "push"},
	{"Reinhardt", "Charge", 4, false, []knockStep{{btnShift, 1}, {0, 150}}, "pin 300 / 50 impact, carry"},
	{"Roadhog", "Chain Hook", 8, false, []knockStep{{btnShift, 1}, {0, 90}}, "30, pull"},
	{"Brigitte", "Whip Shot", 5, false, []knockStep{{btnShift, 1}, {0, 90}}, "70, push"},
	{"Brigitte", "Shield Bash", 5, false, []knockStep{{btnSecondary, 20}, {btnSecondary | btnPrimary, 2}, {0, 60}}, "5, push"},
	{"Winston", "Primal Rage punch", 2, true, []knockStep{{btnUltimate, 1}, {0, 80}, {btnPrimary, 1}, {0, 60}}, "40, push"},
	{"Wrecking Ball", "Piledriver", 3, false, []knockStep{{btnJump, 1}, {0, 20}, {kbCrouch, 1}, {0, 90}}, "dyn, lift"},
	{"Doomfist", "Rising Uppercut", 2, false, []knockStep{{btnShift, 1}, {0, 90}}, "50, lift"},
	{"Doomfist", "Seismic Slam", 13, false, []knockStep{{btnAbility2, 1}, {0, 90}}, "dyn, pull"},
	{"Orisa", "Halt!", 6, false, []knockStep{{btnSecondary, 1}, {0, 30}, {btnSecondary, 1}, {0, 60}}, "0, pull"},
	{"Zarya", "Graviton Surge", 5, true, []knockStep{{btnUltimate, 1}, {0, 180}}, "5/tick, pull"},
}

// TestKnockSurvey (OW_KB_SURVEY=<csv>) measures every displacement ability against a Practice Range training bot.
func TestKnockSurvey(t *testing.T) {
	t.Parallel()
	out := os.Getenv("OW_KB_SURVEY")
	if out == "" {
		t.Skip("set OW_KB_SURVEY=<csv path>")
	}
	var sb strings.Builder
	sb.WriteString("hero,ability,away_m,toward_m,up_m,planar_m,lost,data\n")
	for _, c := range knockCases {
		o := runKnockCase(t, c)
		fmt.Fprintf(&sb, "%s,%s,%.2f,%.2f,%.2f,%.2f,%.1f,%s\n", c.hero, c.ability, o.away, o.toward, o.up, o.planar, o.lost, c.want)
	}
	if err := os.WriteFile(out, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + sb.String())
}

// TestKnockDiag (OW_KB_DIAG=<ability>) lists the hero's and the bot's graph states that ever ran during one survey case.
func TestKnockDiag(t *testing.T) {
	t.Parallel()
	want := os.Getenv("OW_KB_DIAG")
	if want == "" {
		t.Skip("set OW_KB_DIAG=<ability>")
	}
	for _, c := range knockCases {
		if c.ability != want {
			continue
		}
		a, p, b, frame := knockBotScene(t, c.hero, c.gap, nil)
		if c.ult {
			a.m.FillUltimate(p, 1)
		}
		seen := map[string]bool{}
		for _, s := range c.steps {
			for i := 0; i < s.ticks; i++ {
				frame++
				p.TakeCommands([]commands.Command{knockCommand(frame, s)})
				a.run(0.016)
				for _, inst := range p.bodyScript.Comp.Instances() {
					for _, v := range inst.Vars() {
						if v.ID == 476 {
							seen[fmt.Sprintf("var476 %#x %v", inst.Graph.Index, v.Base())] = true
						}
					}
					for _, st := range inst.States() {
						if st.Active {
							seen[fmt.Sprintf("hero %#x n%d %s", inst.Graph.Index, st.Node.Pos, st.Node.Class)] = true
						}
					}
				}
				if g := a.m.guns[b]; g != nil && g.script != nil {
					for _, inst := range g.script.Comp.Instances() {
						for _, st := range inst.States() {
							if st.Active {
								seen[fmt.Sprintf("bot %#x n%d %s", inst.Graph.Index, st.Node.Pos, st.Node.Class)] = true
							}
						}
					}
				}
			}
		}
		keys := make([]string, 0, len(seen))
		for k := range seen {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		t.Log("\n" + strings.Join(keys, "\n"))
	}
}
