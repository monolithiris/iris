// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Rocket Punch's hit is graph 0D07, which the punch (0D06 node 16) launches on what it hit: its damage 50 to 100, its
// push 15 to 30 m/s along the punch (velocity mod node 58) and its wall impact 50 to 150 (ModifyHealth node 17, when
// its wall test node 43 or its body tests find something in its 0.5 s), each by the charge (#215, 0.15 to 0.45 s of
// dash; DATA).

// pressVersus is pressing for Doomfist while the other player's client sends empty commands, as a client does: the
// graphs launched on the other's body run on its commands.
func (a *bench) pressVersus(doom, other *Player, buttons, held, ticks int) {
	for i := 0; i < ticks; i++ {
		for _, p := range []*Player{doom, other} {
			frame := uint32(200000)
			if p.lastCommand != nil {
				frame = p.lastCommand.Frame
			}
			b := 0
			if p == doom && i < held {
				b = buttons
			}
			p.TakeCommands([]commands.Command{{Frame: frame + 1, Buttons: b, Subframe: commands.NoSubframe}})
		}
		a.run(0.016)
	}
}

// The punch's charges: a tap and a full charge (1.4 s).
const (
	punchTap  = 2
	punchFull = 90
)

// stageZ is where Doomfist stands on the test stage along z, and wallBehind a wall across the stage gap metres behind
// a target standing 3 m in front of him.
const stageZ = 42.1474609375 + 30 // port: + outOfSpawnRoom's 30 m

func wallBehind(gap float64) block {
	z := stageZ + 3 + gap
	return block{40, 70, 1, 6, z, z + 1}
}

func TestDoomfistsRocketPunchKnocksTheTargetBack(t *testing.T) {
	moved := map[int]float64{}
	for _, held := range []int{punchTap, punchFull} {
		a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
		start := other.mover.Position
		a.pressVersus(doom, other, doomPunch, held, held+120)
		p := other.mover.Position
		moved[held] = p[2] - start[2]
		if side := math.Abs(p[0] - start[0]); side > 0.01 {
			t.Errorf("charge %d: %.2f m to the side, want along the punch", held, side)
		}
	}
	if tap, full := moved[punchTap], moved[punchFull]; tap < 3 || tap > 8 || full < 8 || full > 15 || full < tap+3 {
		t.Fatalf("knocked back %.2f m by a tap and %.2f m by a full charge, want about 5.5 and 11", tap, full)
	}
}

// A tap punch (10 frames held, 0D06 st5's Wait #215 near its 0.15 s least) dashes as far and hits as far behind a slow link.
// The dash's drive and gravity (node 76 st42, node 80 st44) are server-only: the server's graph moves the body, whatever the
// owner's client can predict. MEASURED before the fix: a client 8 frames behind the records (Stream.HoldLag 8 to 10 at
// OW174_NET_SIM 100,15,0.01, live 2026-11-15 07:14 tp1_d6_1) had the server run the dash's last 8 frames without them
// (Match.endServerOnlyAhead, removed), so the tap went 1.88 m instead of 6.30 and missed a target 5 m ahead that it hits with
// no lag (reach 8 m); live, 5 of 5 taps hit a Roadhog 6 m ahead at 0 ms and the taps at 100,15 missed it.
func TestDoomfistsTapPunchReachesAsFarBehindASlowLink(t *testing.T) {
	dash := map[int]float64{}
	for _, trip := range []int{0, 10} {
		a, doom, other := doomVersus(t, [3]float64{0, 0, 6})
		a.ackDelay(doom, trip, nil)
		a.pressVersus(doom, other, 0, 0, 60) // the client has the body's chunks, trip ticks late
		before := pr109HealthOf(a, other)
		a.pressVersus(doom, other, doomPunch, 10, 130)
		if lost := before - pr109HealthOf(a, other); lost != 50 {
			t.Errorf("round trip %d ticks: the target 6 m ahead lost %v, want the tap's 50", trip, lost)
		}
		a, doom, other = doomVersus(t, [3]float64{30, 0, 0}) // nobody in the way
		a.ackDelay(doom, trip, nil)
		a.pressVersus(doom, other, 0, 0, 60) // the client has the body's chunks, trip ticks late
		start := doom.mover.Position
		a.pressVersus(doom, other, doomPunch, 10, 130)
		dash[trip] = doom.mover.Position[2] - start[2]
	}
	if math.Abs(dash[10]-dash[0]) > 0.01 || dash[0] < 6 {
		t.Errorf("the tap dashed %.2f m with no lag and %.2f m 10 ticks behind, want the same, over 6 m", dash[0], dash[10])
	}
}

// A target the punch's body brushes past, 0.8 m to the side of its line, is hit: node 14's cone (0D06 st6, 0.7 m wide 3 m
// ahead) takes a body by the angle to its capsule's surface, not to its centre line, which it passed through.
func TestDoomfistsRocketPunchHitsATargetItBrushes(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0.8, 0, 7})
	start := other.mover.Position
	a.pressVersus(doom, other, doomPunch, punchFull, punchFull+120)
	if moved := other.mover.Position[2] - start[2]; moved < 3 {
		t.Fatalf("the target 0.8 m to the side moved %.2f m along the punch, want knocked back", moved)
	}
}

func TestDoomfistsRocketPunchSlamsTheTargetIntoAWall(t *testing.T) {
	for _, c := range []struct {
		name  string
		held  int
		wall  bool
		lost  float64
		dying bool
	}{
		{"a tap, no wall: the punch", punchTap, false, 50, false},
		{"a tap into a wall: the punch and the impact", punchTap, true, 100, false},
		{"a full charge, no wall: the punch", punchFull, false, 100, false},
		{"a full charge into a wall: 100 and 150 kill a 250 hero", punchFull, true, 250, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var blocks []block
			if c.wall {
				blocks = append(blocks, wallBehind(1.5))
			}
			a, doom, other := doomVersus(t, [3]float64{0, 0, 3}, blocks...)
			before := pr109HealthOf(a, other)
			a.pressVersus(doom, other, doomPunch, c.held, c.held+120)
			if lost := before - pr109HealthOf(a, other); math.Abs(lost-c.lost) > 0.01 {
				t.Errorf("took %v, want %v", lost, c.lost)
			}
			if dead := a.m.combat.IsDead(other); dead != c.dying {
				t.Errorf("dead %v, want %v", dead, c.dying)
			}
		})
	}
}

// A training bot is knocked back (a mover carries it) and slammed into a wall as a player is. Into the wall it stops
// where 0D07's wall test first meets the wall, not at the wall: the test looks 0.6 m
// (m_traceDist) beyond the capsule, and the impact's ModifyHealth (node 17) ends at once, so its hold (node 42: node 41's
// MovementMod for 0.1 s, then StopScript) begins there. With the wall 1.5 m behind the bot's middle and a 0.5 m capsule
// that is after 0.4 m, and it cannot pass the 1 m where it would touch the wall.
func TestDoomfistsRocketPunchKnocksATrainingBotIntoAWall(t *testing.T) {
	for _, c := range []struct {
		name         string
		wall         bool
		lost         float64
		closer, most float64 // the least and the most it moves, metres
	}{
		{"no wall", false, 50, 4, math.Inf(1)},
		{"a wall 1.5 m behind", true, 100, 0.4, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var blocks []block
			if c.wall {
				blocks = append(blocks, wallBehind(1.5))
			}
			game := practice([2]int{1, 0})
			a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game, blocks...) })
			doom := a.join(1, "Doom", 0)
			a.spawn(doom)
			a.pick(doom, guidname.HeroDoomfist)
			a.run(1)
			outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
			var bot *bots.Bot
			for _, b := range a.m.bots {
				if b.Team == 1 && !b.Walking() && !b.Shooter() {
					bot = b
					break
				}
			}
			if bot == nil {
				t.Fatal("the Practice Range has no standing red bot")
			}
			here := doom.mover.Position
			bot.Position = [3]float64{here[0], here[1], here[2] + 3}
			a.run(0.2)
			start := bot.Position
			// port: main's standing bot walks back to its post after a knock, so its farthest point is the knock's
			moved := math.Inf(-1)
			for i := 0; i < punchTap+120; i++ {
				b := 0
				if i < punchTap {
					b = doomPunch
				}
				a.press(doom, b, 1, 1, 0, 0)
				moved = max(moved, bot.Position[2]-start[2])
			}
			if moved < c.closer || moved > c.most {
				t.Errorf("moved %.2f m, want %v to %v", moved, c.closer, c.most)
			}
			if lost := bot.Health - a.m.combat.Vitals(bot.Entity).Total(); math.Abs(lost-c.lost) > 0.01 {
				t.Errorf("took %v, want %v", lost, c.lost)
			}
		})
	}
}

// Rocket Punch hits one target: 0D06 node 14 (st6, TrackTargets) keeps at most one (m_maxNumberOfTargets = 1), nearest first
// (m_sortTargetsBy = 2, not the by-angle order), and its find ends the dash (transition to node 15, then node 166 ends st10
// through its m_onDeferredPlug) and launches 0D07 on #375[0] alone (node 16). Two training bots in his path, side by side
// (0.4 m either side, 4 m ahead) or one behind the other (4 m and 6 m): one is knocked, the nearer, and he stops short
// of it.
func TestDoomfistsRocketPunchHitsOneTarget(t *testing.T) {
	for _, c := range []struct {
		name  string
		ahead [2]float64 // each bot's metres ahead of him
		near  int        // the bot that must be hit; -1: either
	}{
		{"side by side", [2]float64{4, 4}, -1},
		{"one behind the other", [2]float64{4, 6}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			game := practice([2]int{1, 0})
			a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
			doom := a.join(1, "Doom", 0)
			a.spawn(doom)
			a.pick(doom, guidname.HeroDoomfist)
			a.run(1)
			outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
			var two []*bots.Bot
			for _, b := range a.m.bots {
				if b.Team == 1 && !b.Walking() && !b.Shooter() && len(two) < 2 {
					two = append(two, b)
				}
			}
			if len(two) < 2 {
				t.Fatal("the Practice Range has fewer than two standing red bots")
			}
			here := doom.mover.Position
			for i, b := range two {
				b.Position = [3]float64{here[0] + 0.8*float64(i) - 0.4, here[1], here[2] + c.ahead[i]}
			}
			a.run(0.2)
			starts := [2][3]float64{two[0].Position, two[1].Position}
			a.press(doom, doomPunch, punchFull, punchFull+120, 0, 0)
			var hit []int
			for i, b := range two {
				if moved := b.Position[2] - starts[i][2]; moved > 3 {
					hit = append(hit, i)
				} else if moved > 0.01 || b.Health != a.m.combat.Vitals(b.Entity).Total() {
					t.Errorf("bot %d not knocked but moved %.2f m or was damaged", i, moved)
				}
			}
			if len(hit) != 1 || (c.near >= 0 && hit[0] != c.near) {
				t.Fatalf("bots knocked %v, want one (want %d: -1 either)", hit, c.near)
			}
			if gone := doom.mover.Position[2] - here[2]; gone >= c.ahead[hit[0]] {
				t.Errorf("he dashed %.2f m, past the bot he hit (%.0f m ahead)", gone, c.ahead[hit[0]])
			}
		})
	}
}

// A target punched toward stairs (stairsFrom, 0.7 m behind it) is not slammed into a wall: 0D07's wall test (node 43,
// the client's) sweeps the body's capsule, which meets the mover's ramp over the steps, not the steps.
func TestDoomfistsRocketPunchDoesNotSlamATargetIntoStairs(t *testing.T) {
	a, doom, other := doomVersusOn(t, [3]float64{0, 0, 3}, stairsFrom(t, 3.7))
	before := pr109HealthOf(a, other)
	a.pressVersus(doom, other, doomPunch, punchTap, punchTap+120)
	if lost := before - pr109HealthOf(a, other); math.Abs(lost-50) > 0.01 {
		t.Errorf("took %v, want the punch's 50 alone", lost)
	}
}

// nameOf is a combatant's name for a test's message, "nobody" for none.
func nameOf(c combat.Combatant) string {
	if c == nil {
		return "nobody"
	}
	return c.Name()
}

// practiceBot is the Practice Range's first standing red bot, put 3 m in front of Doomfist on the test stage.
func practiceBot(t *testing.T) (*bench, *Player, *bots.Bot) {
	t.Helper()
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Walking() && !b.Shooter() {
			here := doom.mover.Position
			b.Position = [3]float64{here[0], here[1], here[2] + 3}
			a.run(0.2)
			return a, doom, b
		}
	}
	t.Fatal("the Practice Range has no standing red bot")
	return nil, nil, nil
}

// Orisa's Fortify (ability 1, graph 0CF4) holds her knockback scale at 0 while it lasts (node 16, st8: mod 26 set to 0);
// Junkrat's trap is the status record whose graph 09BC sets it to 0 on what it catches (node 1).
const (
	fortify = 0x08
)

// uppercutSeen is what a body saw of the graph the uppercut's hit launches on it (0DD8 node 22: 0E7D), which credits the
// push itself at its start (node 11, STUStatescriptActionSetKnockerback, no gate) and clears the body's speed for a frame (node 5, through
// watchPushes): whether the knock (Match.knockback, at the dealer's command, before 0E7D runs) had credited the push by
// node 11, and whether node 5 is what marked the body pushed.
type uppercutSeen struct{ knockCredited, markedByClear bool }

func seeUppercut(comp *runtime.Component, credited, marked func() bool) *uppercutSeen {
	seen := &uppercutSeen{}
	next := comp.Ran
	comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		was := marked()
		if inst.Graph.Index == 0x0E7D && node.Pos == 11 {
			seen.knockCredited = credited()
		}
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index == 0x0E7D && node.Pos == 5 && !was && marked() {
			seen.markedByClear = true
		}
	}
	return seen
}

// The trap's status graph (09BC) branches on whether the body it caught stands on the ground (node 5, st4: a
// BooleanSwitch on #545), which a training bot's script is told before each update (botGun.step, SetContacts): a
// standing bot takes the true branch (node 4, st3: mod 32 times 0). Its own graphs that ask its knockback scale get the
// trap's 0 (node 1, st0: mod 26 set to 0), answered when asked (BodyWorld.KnockScaleOf).
func TestATrappedStandingTrainingBotTakesTheTrapsGroundBranch(t *testing.T) {
	a, doom, bot := practiceBot(t)
	host := a.m.statusHost(bot).script.Comp
	if host.ApplyAura(runtime.Aura{Record: guidname.AuraJunkratTrap, Sender: doom.body, Instigator: doom.body}) == nil {
		t.Fatal("the trap's status refused")
	}
	a.run(0.05)
	for _, st := range []int{0, 4, 3} {
		if s := stateOn(host, 0x09BC, st); s == nil || !s.Active {
			t.Errorf("09BC st%d is not on: want the trap's mods and its ground branch on a standing bot", st)
		}
	}
	scale := expr.Config{"$": "STUConfigVarGetEntityKnockbackScalar", "m_entity": map[string]any{"$": "STUConfigVarGetOwner"}}
	for _, inst := range host.Instances() {
		if inst.Aura == 0 { // an aura's owner() is its sender
			if v := inst.Evaluate(scale, nil); v != 0.0 {
				t.Errorf("the trapped bot's knockback scale asked in %04X: %v, want 0", inst.Graph.Index, v)
			}
			break
		}
	}
}

// hammerPush is aura 0x3D, graph 00F8, which Reinhardt's hammer (0048 node 18) applies: its node 3 adds #1018 times
// 10 m/s (STUStatescriptActionMovementModOp_Add_Vec, kind 1) to the velocity of the body it is on.
const hammerPush uint64 = guidname.AuraHammerPush
