// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// The ball form's Fireball (0x1203 n58, the TrackTargets of SpeedPhase 3: at 15 m/s or more while #15250 is on) aims its
// 70 degree cone along the ball's travel, not its aim: its yaw is x(STUConfigVarGetYawPitchFromFacingVec of the velocity) minus the aim's yaw in the
// owner's frame, its elevation -y. An enemy Training Bot 1.5 m ahead on the line of travel, with the aim 90 degrees off it,
// enters Targets #375 and takes the ModifyHealth n63: 50 damage (on the ball's client too), pushed 22 m/s along the travel
// and 5 m/s up (times the ruleset's 0x3FD9, 1 here). With STUConfigVarGetYawPitchFromFacingVec unanswered the cone looked one fixed way and the Fireball caught nothing
// (S64: Targets empty all session, bots 1.2-1.6 m away).
func TestTheFireballCatchesABotAlongItsTravelNotItsAim(t *testing.T) {
	t.Parallel()
	const (
		ballHero        = guidname.HeroWreckingBall
		ballGraph       = 0x1203
		phase3Available = 15250 // #15250, on while the claw holds and 1.5 s after (0x14E4 n68)
		targetsVar      = 375   // #375, n58's targets
		speed           = 18.0
	)
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Bots = testDeps(t).Bots },
		sceneHero{"Ball", ballHero, 0})
	p := s.order[0]
	var bot *bots.Bot
	for _, b := range s.a.m.bots {
		if b.Team != 0 && !b.Dead && b.Health > 0 && !b.Shooter() && !b.Walking() {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("no standing enemy Training Bot")
	}
	// the travel is +x, the aim +z (yaw 0): 90 degrees apart
	// the bench has no map: the ball gets a flat floor at the bot's height (scene.place)
	start := [3]float64{bot.Position[0] - 8, bot.Position[1], bot.Position[2]}
	p.mover = p.MoverFor(p.bodyGUID(), start, p.mover.Yaw)
	p.mover.Relocate(start)
	s.drive(1, actor{p, steady(input{})})
	s.drive(1.5, actor{p, steady(input{buttons: btnShift})})
	inst := instanceOf(p, ballGraph)
	if inst == nil {
		t.Fatalf("the ball's body has no graph %X", ballGraph)
	}
	p.mover.Relocate([3]float64{bot.Position[0] - 1.5, p.mover.Position[1], bot.Position[2]})
	p.mover.Velocity = [3]float64{speed, 0, 0}
	p.bodyScript.Comp.Set(phase3Available, true)
	subject, ok := s.a.m.combat.Resolve(bot.Entity)
	if !ok {
		t.Fatalf("combat knows no bot %08X", bot.Entity)
	}
	before := subject.Vitals.Total()
	v := viewOf(t, s.a, p)
	caught, hitAt := false, -1
	var push [3]float64
	for i := 0; i < 20 && hitAt < 0; i++ {
		s.drive(0.016, actor{p, steady(input{})})
		if v := inst.FindVar(0, targetsVar, false); v != nil {
			for _, e := range expr.Entities(v.Value()) {
				caught = caught || e == bot.Entity
			}
		}
		if subject.Vitals.Total() < before {
			hitAt = i
		}
	}
	if !caught {
		t.Errorf("the bot 1.5 m ahead on the ball's travel never entered Targets #%d", targetsVar)
	}
	if hitAt < 0 {
		t.Fatalf("the bot took nothing (health %.1f)", subject.Vitals.Total())
	}
	if took := before - subject.Vitals.Total(); math.Abs(took-50) > 0.5 {
		t.Errorf("the bot took %.1f, want 50 (#476)", took)
	}
	if now, most, known := v.Health(bot.Entity); !known || math.Abs(most-now-50) > 0.5 {
		t.Errorf("the ball's client has the bot at %.1f of %.1f (%v), want 50 taken", now, most, known)
	}
	// the push: the bot's flight over the next tick, its velocity as its mover has it
	from := bot.Position
	s.drive(0.016, actor{p, steady(input{})})
	for k := range push {
		push[k] = (bot.Position[k] - from[k]) / 0.016
	}
	if math.Abs(push[0]-22) > 1 || math.Abs(push[2]) > 0.5 || push[1] < 3.5 || push[1] > 5.01 {
		t.Errorf("the bot flew %v m/s after the hit, want 22 along the travel (+x) and 5 up (less a tick's gravity)", push)
	}
}
