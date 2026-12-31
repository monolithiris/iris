// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// practiceRobots are the Practice Range's and the tutorial's robots with their own walking speed and health (DATA). The tutorial's two have no gun.
var practiceRobots = []practiceRobot{
	{guidname.HeroTrainingBot16B, 4.5, 200, true}, {guidname.HeroFriendlyBot16C, 5.5, 225, true}, {guidname.HeroFriendlyBot16D, 5.5, 225, true},
	{guidname.HeroTrainingBot16E, 6, 200, true}, {guidname.HeroTrainingBot16F, 4.5, 200, false}, {guidname.HeroTrainingBot170, 4.5, 200, false},
}

type practiceRobot struct {
	hero   uint64
	speed  float64
	health float64
	gun    bool
}

// helloOption is the wheel's HELLO, helloStimulus the line it asks for, and the robots' own line for it.
const (
	helloOption    uint64 = 0x0A9000000000016B
	helloStimulus  uint64 = 0x0EE00000000001CF
	robotHelloLine uint64 = 0x0760000000008189
	waveGraph             = 0x341
	waveState             = 6 // the wave's full-body animation, n11
)

// Catches: a practice robot left out of the heroes a player and a bot can be, one that crawls by the keys (0x1403, 0x143E and 0x146E: friction 15,
// acceleration 1) or whose client moves it by another body than the server, one with no gun, no wheel or no voice.
func TestAPlayersPracticeRobotWalksFiresAndSaysHello(t *testing.T) {
	t.Parallel()
	for _, c := range practiceRobots {
		t.Run(fmt.Sprintf("%03X", c.hero&0xFFF), func(t *testing.T) {
			t.Parallel()
			library := floorLibrary(t, practice([2]int{2, 1}))
			s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision, d.Log = library, warnLog{t} },
				sceneHero{"Alpha", chargeHero, 0}, sceneHero{"Bravo", chargeHero, 0})
			p, ally, m := s.order[0], s.order[1], s.a.m
			view, other := viewOf(t, s.a, p), viewOf(t, s.a, ally)
			s.a.ackDelay(p, pingTrip, nil)
			watch := actor{ally, steady(input{})}
			m.SwitchHero(p, c.hero)
			s.drive(2, actor{p, steady(input{})}, watch)
			hero, ok := m.deps.Spawnable.Get(c.hero)
			if !ok || p.hero.GUID != c.hero || !p.hasBody {
				t.Fatalf("the player plays %s", p.hero.Name)
			}
			if v := m.combat.VitalsOf(p); v.Most != [3]float64{c.health, 0, 0} {
				t.Errorf("health %v, want %.0f", v.Most, c.health)
			}
			if own, seen := view.Entity(p.body), other.Entity(p.body); own == nil || own.Definition != uint32(p.keyedBodyGUID()) || seen == nil || seen.Definition != uint32(hero.Body) {
				t.Errorf("the player's client has the body %+v, the ally's %+v", own, seen)
			}
			foe := spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Roadhog"), gamehost.BotOptions{Passive: true})
			s.placeFrom(p, p, [3]float64{0, 0, 30})
			s.placeFrom(foe, p, [3]float64{0, 0, 9})
			s.drive(0.5, actor{p, steady(input{})}, watch)
			whole := m.combat.VitalsOf(foe).Total()
			s.drive(3, actor{p, steady(input{buttons: fireBit, held: true})}, watch)
			if took := whole - m.combat.VitalsOf(foe).Total(); took > 0 != c.gun {
				t.Errorf("3 s of fire took %.0f from the foe ahead; it has a gun: %v", took, c.gun)
			}
			top := 0.0
			for range 62 {
				s.drive(0.016, actor{p, steady(input{side: 127})}, watch)
				top = max(top, math.Hypot(p.mover.Velocity[0], p.mover.Velocity[2]))
			}
			if math.Abs(top-c.speed) > 0.05 {
				t.Errorf("it walks at %.2f m/s, want %.1f", top, c.speed)
			}
			if p.keyedBodyGUID() != p.ownBodyGUID() {
				if cap := view.Entity(p.entity).Body.Vars[[2]int{0, speedCapVar}]; !view.State(p.body, speedCapGraph, 1) || cap == nil {
					t.Errorf("the player's client is told no speed: the cap is %v", cap)
				}
			}
			s.drive(0.2, actor{p, steady(input{buttons: commands.Jump, held: true})}, watch)
			if !p.mover.Airborne() {
				t.Error("it does not jump")
			}
			s.drive(2, actor{p, steady(input{})}, watch)
			sent := len(s.a.boxes[p].sent)
			m.WheelChoice(p, jamcodec.Message{"+0x78": helloOption})
			s.drive(2, actor{p, steady(input{})}, watch)
			spoke, waved := false, false
			for _, out := range s.a.boxes[p].sent[sent:] {
				spoke = spoke || out.id == messages.VoiceLineID && jamcodec.UintAt(jamcodec.MessageAt(out.value, "+0x78"), "+0x0") == uint64(p.body) &&
					jamcodec.UintAt(out.value, "+0x88") == helloStimulus && jamcodec.UintAt(out.value, "+0x90") == robotHelloLine
			}
			for _, e := range view.Edges(p.body, waveGraph, waveState) {
				waved = waved || e.On
			}
			if !spoke || !waved {
				t.Errorf("its Hello: voice %v, wave %v", spoke, waved)
			}
		})
	}
}

// Catches: a player in an NPC body without the communication wheel, or with two of them (0x11F8 runs the heroes' 0x4B itself).
func TestAPlayedNPCHasTheWheelOnce(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NPC || h.NoMover {
			continue
		}
		t.Run(fmt.Sprintf("%03X_%s", h.GUID&0xFFF, h.Name), func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Log = warnLog{t} }, sceneHero{"Alpha", chargeHero, 0})
			p := s.order[0]
			view := viewOf(t, s.a, p)
			s.a.ackDelay(p, pingTrip, nil)
			s.a.m.SwitchHero(p, h.GUID)
			s.drive(1, actor{p, steady(input{})})
			wheels := 0
			for _, inst := range p.bodyScript.Comp.Instances() {
				if inst.Graph.Index == comms.WheelGraph {
					wheels++
				}
			}
			const screen = 40 // n251, whose client-only states show the wheel
			if wheels != 1 || !view.State(p.body, comms.WheelGraph, screen) {
				t.Errorf("%d wheels on the server, the player's client shows one: %v", wheels, view.State(p.body, comms.WheelGraph, screen))
			}
			if got := view.Var(p.body, comms.WheelGraph, 0x8EE); got != 3.0 { // 0x4B's own schema
				t.Errorf("the wheel's #0x8EE is %v on the player's client, want 3", got)
			}
		})
	}
}

// Catches: a robot bot that stands with its gun down, as its own AI, which perceives nobody (0xC10 n4), has it, or that does not come back;
// and the range's own robots taking a target of their own.
func TestAPlayersRobotBotFightsAndComesBack(t *testing.T) {
	t.Parallel()
	for _, c := range practiceRobots {
		t.Run(fmt.Sprintf("%03X", c.hero&0xFFF), func(t *testing.T) {
			t.Parallel()
			library := floorLibrary(t, practice([2]int{1, 1}))
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", strikeHero, 0})
			p, m := s.order[0], s.a.m
			foe := spawnBotOf(t, s, p, c.hero)
			s.drive(1, actor{p, steady(input{})})
			s.placeFrom(p, p, [3]float64{0, 0, 30})
			s.placeFrom(foe, p, [3]float64{0, 0, 9})
			whole := m.combat.VitalsOf(p).Total()
			least := whole
			for range 5 * 62 {
				s.drive(0.016, actor{p, steady(input{})})
				least = min(least, m.combat.VitalsOf(p).Total())
			}
			if least < whole != c.gun {
				t.Errorf("it hurts the player 9 m ahead by %.0f; it has a gun: %v", whole-least, c.gun)
			}
			body := foe.body
			if !m.combat.KillByWorld(foe) {
				t.Fatal("the world's kill did not land")
			}
			s.drive(15, actor{p, steady(input{})})
			if !foe.hasBody || foe.body == body || m.combat.IsDead(foe) {
				t.Errorf("15 s after its death it is not back")
			}
		})
	}
}

// Catches: the Practice Range's own robots changed by the ones a player can be: they stay the map's bots.
func TestTheRangesOwnRobotsStayTheMaps(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	kinds := map[uint64]int{}
	for _, b := range a.m.bots {
		kinds[b.Hero]++
		if b.Entity < bots.Entity {
			t.Errorf("%s is %08X", b.Name, b.Entity)
		}
	}
	if kinds[guidname.HeroTrainingBot16B] != 7 || kinds[guidname.HeroTrainingBot16E] != 4 || kinds[guidname.HeroFriendlyBot16C] != 3 || kinds[guidname.HeroFriendlyBot16D] != 1 {
		t.Errorf("the range's robots: %v", kinds)
	}
}

// Catches: another unit's bot handled as a robot: the AI of B.O.B., the Zomnic, the Detonator and the Shock-Tire suspends its perception, which is
// no perception range of 0, and an enemy B.O.B. then fired with no order of his AI.
func TestOnlyARobotsBotKeepsThePeace(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NPC || h.NoMover {
			continue
		}
		t.Run(fmt.Sprintf("%03X_%s", h.GUID&0xFFF, h.Name), func(t *testing.T) {
			t.Parallel()
			s, p := botScene(t, chargeHero)
			b := spawnBotOf(t, s, p, h.GUID)
			s.drive(1, actor{p, steady(input{})})
			robot := slices.ContainsFunc(practiceRobots, func(r practiceRobot) bool { return r.hero == h.GUID })
			if b.bot.brain == nil || b.bot.brain.keepsPeace(b) != robot {
				t.Errorf("the bot is handled as a robot: %v, want %v", !robot, robot)
			}
		})
	}
}
