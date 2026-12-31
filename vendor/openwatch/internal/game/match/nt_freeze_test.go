// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/expr"
)

const (
	freezeAmountVar = 6074   // 0xB77 n10: how frozen the entity is, 0 to 1 (#17BA)
	freezeSlowVar   = 23186  // 0x5E7 n22: the slow the mover reads, 1 - #23186
	freezeGraph     = 0x224E // 0x5E7 n23 plays it at #2427 >= 1
)

// freezeFrame is one frame of a foe in Mei's weapon: its speed on the server's mover, what the graphs hold.
type freezeFrame struct {
	at, speed, amount, slow float64
	frozen                  bool
}

func entityFloat(p *Player, id int) float64 {
	v := p.bodyScript.Comp.EntityVar(id, false)
	if v == nil {
		return 0
	}
	return expr.Float(v.Value())
}

// freezeWalk has the foe walk at Mei from `from` m out while press does what it does (given the time since the walk began), for
// seconds, and gives each 0.05 s frame.
func freezeWalk(t *testing.T, from, seconds float64, foe input, ready func(s *scene, mei *Player), press func(at float64) input) []freezeFrame {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"Foe", tankHero, 1})
	a, o := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(o, a, [3]float64{0, 0, from})
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
	if ready != nil {
		ready(s, a)
	}
	walk := actor{o, steady(foe)}
	s.drive(0.3, actor{a, steady(input{held: true})}, walk)
	var frames []freezeFrame
	last := o.mover.Position
	for at := 0.0; at < seconds; at += 0.05 {
		s.drive(0.05, actor{a, steady(press(at))}, walk)
		p := o.mover.Position
		f := freezeFrame{at: at, speed: math.Hypot(p[0]-last[0], p[2]-last[2]) / 0.05, amount: entityFloat(o, freezeAmountVar), slow: entityFloat(o, freezeSlowVar)}
		for _, inst := range o.bodyScript.Comp.Instances() {
			f.frozen = f.frozen || inst.Graph.Index == freezeGraph
		}
		last = p
		if testing.Verbose() {
			fmt.Printf("%.2f speed %.2f amount %.3f slow %.3f frozen %v hp %.0f b77 %v\n", f.at, f.speed, f.amount, f.slow, f.frozen, healthOf(s, o), o.bodyScript.Comp.Running(0xB77) != nil)
		}
		frames = append(frames, f)
	}
	return frames
}

// Catches: the slow's timer (0xB77 n6, 1 s) never begun again by the stream's hits: the amount fell to nothing each second and went
// no higher than about 0.77, so nobody froze. In a held stream a walking foe slows by the data (0x5E7 n22: min(amount, 0.7), 0.2 at
// the first hit and 0.0285 a hit, 0xB77 n31) and freezes at 1 (0.8 / 0.57 s), and the server's mover stands. The freeze holds after
// the stream ends.
func TestMeisStreamSlowsThenFreezesAFoe(t *testing.T) {
	t.Parallel()
	frames := freezeWalk(t, 8.5, 3.5, input{forward: 127, yaw: 32767, held: true}, nil, func(at float64) input {
		if at < 2 {
			return input{buttons: btnPrimary, held: true}
		}
		return input{held: true}
	})
	free := frames[0].speed
	var slowed, frozenAt float64
	for _, f := range frames {
		if f.amount > 0.3 && f.amount < 0.65 && !f.frozen {
			want := free * (1 - f.slow)
			if math.Abs(f.speed-want) > 0.6 {
				t.Errorf("%.2f s: speed %.2f at slow %.3f, want about %.2f (free %.2f)", f.at, f.speed, f.slow, want, free)
			}
			slowed = f.at
		}
		if f.frozen && frozenAt == 0 {
			frozenAt = f.at
		}
	}
	if slowed == 0 {
		t.Fatal("the foe never slowed")
	}
	if frozenAt == 0 || frozenAt > 1.8 {
		t.Fatalf("frozen at %.2f s of the stream, want about 1.4", frozenAt)
	}
	for _, f := range frames {
		if f.at >= frozenAt+0.2 && f.at < 2.5 && (f.speed > 0.01) {
			t.Fatalf("frozen at %.2f s and still moving %.2f m/s at %.2f s", frozenAt, f.speed, f.at)
		}
	}
}

// Catches: a foe in the Blizzard not slowed or frozen. The storm (0x65E n3 aura 04A.169 on who is in it, n16 message 0x73C held on
// them) begins the same 0xB77: n19 on 0x73C runs n32 each 0.2 s: 0.5 at once, 0.04 a step, so 1 in 2.5 s; the foe, standing in
// the storm, is frozen before it ends.
func TestMeisBlizzardSlowsThenFreezesAFoe(t *testing.T) {
	t.Parallel()
	frames := freezeWalk(t, 6, 7, input{held: true}, func(s *scene, mei *Player) {
		if _, err := s.a.m.FillUltimate(mei, 1); err != nil {
			t.Fatal(err)
		}
	}, func(at float64) input {
		if at >= 0.3 && at < 0.4 {
			return input{buttons: btnUltimate, pitch: 4000, held: true}
		}
		return input{pitch: 4000, held: true}
	})
	var firstAmount, frozenAt float64
	for _, f := range frames {
		if f.amount > 0 && firstAmount == 0 {
			firstAmount = f.at
		}
		if f.frozen && frozenAt == 0 {
			frozenAt = f.at
		}
	}
	if firstAmount == 0 {
		t.Fatal("the storm gave the foe no freeze amount")
	}
	if frozenAt == 0 || frozenAt-firstAmount > 3.2 {
		t.Fatalf("slowed from %.2f s, frozen at %.2f s, want about 2.5 s later", firstAmount, frozenAt)
	}
}

// Catches: Blizzard's drone not where anyone sees it. RUN 20261102-235931-d_ult_on_bot: the client's copy A0101871 went 0.06 s after
// it came down, and the made drone's transform stayed at the throw (24.003, 1.3) for its whole 5 s, as component 50's flight state
// places a projectile entity (StuckMoved). 0x65E n0 is a MoveTo 2 m up in 0.2 s, n13's 0.2 s after the landing: made entities' world
// did nothing with it, so the server's stayed on the floor. The copy is what the clients draw: it stays, on the entity's place, and
// goes with it (n19's 4.25 s and the rest: 5.15 s from the landing).
func TestBlizzardsDroneRisesAndItsCopyStandsAtIt(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"Foe", tankHero, 1})
	a, o := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(o, a, [3]float64{0, 0, 6})
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
	drone := func() *entities.Entity {
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x946 {
				return e
			}
		}
		return nil
	}
	copyOf := func() *projectiles.Shot {
		for _, shot := range s.a.m.combat.Projectiles().Shots() {
			if shot.Definition&0xFFFF == 0x946 {
				return shot
			}
		}
		return nil
	}
	ground := a.mover.Position[1]
	var landedAt, highest float64
	var gone, copyGone float64
	for at := 0.0; at < 8; at += 0.05 {
		in := input{pitch: 4000, held: true}
		if at < 0.1 {
			in.buttons = btnUltimate
		}
		s.drive(0.05, actor{a, steady(in)}, actor{o, steady(input{})})
		e := drone()
		if e == nil {
			if landedAt != 0 && gone == 0 {
				gone = at
			}
		} else {
			if landedAt == 0 && e.Position.Y-ground < 0.05 {
				landedAt = at
			}
			if landedAt != 0 {
				highest = max(highest, e.Position.Y-ground)
			}
		}
		shot := copyOf()
		if shot == nil && landedAt != 0 && copyGone == 0 {
			copyGone = at
		}
		if landedAt != 0 && at > landedAt+0.6 && gone == 0 && e != nil {
			if shot == nil {
				t.Fatalf("%.2f s, drone at y %.2f: its copy is gone, nothing draws it (landed %.2f)", at, e.Position.Y, landedAt)
			}
			place := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
			if d := distance3(shot.RestsAt(), place); d > 0.01 {
				t.Fatalf("%.2f s: the copy is told %v, the drone stands at %v", at, shot.RestsAt(), place)
			}
		}
	}
	if landedAt == 0 {
		t.Fatal("the drone never came down")
	}
	if math.Abs(highest-2) > 0.05 {
		t.Errorf("the drone rose to %.2f m over the floor, want 2 (0x65E n0)", highest)
	}
	if gone == 0 || math.Abs(gone-landedAt-5.15) > 0.3 {
		t.Errorf("the drone went at %.2f, landed %.2f: want 5.15 s after", gone, landedAt)
	}
	if copyGone == 0 || copyGone-gone > 0.2 {
		t.Errorf("the copy went at %.2f, the drone at %.2f", copyGone, gone)
	}
}

// Catches: a training bot walking on through the chill and out of the freeze: its walk took no movement mods (origin/Mei-Jessica's
// botWalk). Mei's stream on a walking bot: it slows by the data (0x5E7 n22) and stands once frozen.
func TestAWalkingTrainingBotSlowsAndStandsFrozenInMeisStream(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 0})) }), frames: map[*Player]uint32{}}
	a := s.a.join(1, "Alpha", 0)
	s.order = append(s.order, a)
	s.a.spawn(a)
	s.a.pick(a, heroNamed(t, "Mei"))
	var b *bots.Bot
	for _, c := range s.a.m.bots {
		if c.Team != 0 && !c.Dead && c.Health > 0 && !c.Shooter() && !c.Walking() {
			b = c
			break
		}
	}
	if b == nil {
		t.Fatal("no training bot")
	}
	if br := s.a.m.brains[b.NoticeEntity]; br != nil {
		br.failed = true
	}
	foot := a.mover.Position
	b.Position = [3]float64{foot[0] + 4, foot[1], foot[2] - 4}
	b.Goal(&[3]float64{foot[0] + 4, foot[1], foot[2] + 40}, 0.5)
	b.Position = [3]float64{foot[0] + 4, foot[1], foot[2] - 4}
	last := b.Position
	free, slowest := 0.0, 99.0
	var frozenFrom float64
	for at := 0.0; at < 3; at += 0.05 {
		target := [3]float64{b.Position[0], b.Position[1] + 1.1, b.Position[2]}
		yaw, pitch, _ := toward(a, target)
		s.drive(0.05, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
		speed := math.Hypot(b.Position[0]-last[0], b.Position[2]-last[2]) / 0.05
		last = b.Position
		if at < 0.1 {
			free = max(free, speed)
		}
		slowest = min(slowest, speed)
		frozen := false
		if g := s.a.m.guns[b]; g != nil && g.script != nil {
			frozen = g.script.Comp.Running(freezeGraph) != nil
		}
		if frozen && frozenFrom == 0 {
			frozenFrom = at
		}
		if frozen && at > frozenFrom+0.2 && speed > 0.01 {
			t.Fatalf("frozen at %.2f s and walking %.2f m/s at %.2f s", frozenFrom, speed, at)
		}
	}
	if frozenFrom == 0 {
		t.Fatalf("the bot never froze (free %.2f m/s, slowest %.2f)", free, slowest)
	}
}
