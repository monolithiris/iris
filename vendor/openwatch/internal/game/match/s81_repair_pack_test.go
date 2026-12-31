// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// s81 (community report from the public server: "Repair packs not consistently applying" = Brigitte's Repair Pack, ability 2).
// Graph 0x0EDD (kb graph EDD): TrackTargets state#16 (always on while #11 Count > 0) keeps #375 Targets: radius #1648 Range = 30,
// cone m_coneWidthInDegrees = 10 x #16597 about the aim, teammates not #11264, no health test (its weights only sort: angle 1, distance
// 0.01, a health weight -0.05). The ability state#6 starts on the button while #9570 AbilityEnabled (n379: not AbilityLock'd, a
// charge, no #11708 CooldownExtra) && Targets; it sets #536 Target = Targets[0], and the for-each n162 flies the pack (ChaseVar
// n207, 60 m/s from Brigitte's hard point 03C:2 to the target's 03C:14) and plays 0x0EE1 on the target with #420 Heal = 110 (or,
// on a target already running 0x0EE1 (#22726), sends it 0x0F6F, which adds one DurationHeal to its time), then Count - 1. 0x0EE1
// heals #420 over #22716 DurationHeal = 2 s (n79). So per data: a press with a teammate in range and cone spends one charge and
// heals that teammate 110 over 2 s, whatever his health; a press with nobody in the cone, or a stunned Brigitte's, does nothing.
// Each case also checks that every client (clientview) shows 0x0EE1 on the teammate whenever the server runs it.
type s81Case struct {
	name, ally, foe string
	at              [3]float64 // the teammate's place from Brigitte
	aimOff          int        // Brigitte aims this many yaw units off the teammate
	move            input      // the teammate's own input
	delay           int        // Brigitte's view delay, ms
	hurt            float64    // what the teammate lost before the press
	during          func(x *s73Scene)
	again           []int   // more presses at these ticks (the first is at 20)
	early           int     // of them, pressed in the recovery (no charge)
	heal            float64 // the heal wanted when not the one pack's 110
	flash           bool    // the foe, 3 m beside Brigitte, throws his Flashbang at her before the press
	// want: "heal" a charge spent and the teammate healed the pack's 110; "spent" a charge and 0x0EE1, any heal; "none"
	// no charge spent, no 0x0EE1; "dead" the dead teammate gains nothing
	want string
}

var s81Cases = []s81Case{
	{name: "Still", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 200, want: "heal"},
	{name: "StillFar", ally: "Tracer", at: [3]float64{0, 0, 20}, hurt: 120, want: "heal"},
	{name: "StillDelay", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, delay: 100, want: "heal"},
	{name: "StrafeHalf", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, move: input{side: 64, yaw: 32768}, delay: 60, want: "heal"},
	{name: "StrafeNoDelay", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, move: input{side: 127, yaw: 32768}, want: "heal"},
	{name: "StrafeFull", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, move: input{side: 127, yaw: 32768}, delay: 60, want: "heal"},
	{name: "StrafeTracer", ally: "Tracer", at: [3]float64{0, 0, 10}, hurt: 120, move: input{side: 127, yaw: 32768}, delay: 100, want: "heal"},
	{name: "StrafeJump", ally: "Tracer", at: [3]float64{0, 0, 8}, hurt: 120, move: input{side: -127, buttons: btnJump, held: true, yaw: 32768}, delay: 60, want: "heal"},
	{name: "RunAway", ally: "Tracer", at: [3]float64{0, 0, 12}, hurt: 120, move: input{forward: 127}, delay: 60, want: "heal"},
	{name: "EdgeOfRange", ally: "Reinhardt", at: [3]float64{0, 0, 28}, hurt: 200, want: "heal"},
	{name: "OutOfRange", ally: "Reinhardt", at: [3]float64{0, 0, 34}, hurt: 200, want: "none"},
	{name: "Off4", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, aimOff: 65536 * 4 / 360, want: "heal"},
	{name: "Off15", ally: "Reinhardt", at: [3]float64{0, 0, 10}, hurt: 200, aimOff: 65536 * 15 / 360, want: "none"},
	{name: "Behind", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 200, aimOff: 32768, want: "none"},
	// a second pack on a teammate still running 0x0EE1 (#22726): 0x0F6F adds one DurationHeal (2 s) to #22729, so the rate
	// #12280 = 110 / 2 runs 2 s longer: 220 in all; a third, 330. The next throw waits for the recovery n167 (#173 = 0.25 s)
	// and then #11708 CooldownExtra (n171, 0.25 s): a press in that 0.5 s (tick 45 here) throws nothing.
	{name: "TooSoon", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 400, again: []int{45}, early: 1, want: "heal"},
	{name: "Twice", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 400, again: []int{60}, heal: 220, want: "heal"},
	{name: "Thrice", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 450, again: []int{60, 100}, heal: 330, want: "heal"},
	{name: "TwiceStrafe", ally: "Tracer", at: [3]float64{0, 0, 10}, hurt: 140, again: []int{60}, heal: 140, move: input{side: 127, yaw: 32768}, delay: 60, want: "heal"},
	// no health test in state#16's filter: a full teammate is a target, the charge goes, 0x0EE1 runs on him (no health to add;
	// 0x0EE1 has no overheal: its ModifyHealth n79 heals only, and #58C0 BrigitteHealArmor is only read, by n236's effect)
	{name: "FullHealth", ally: "Reinhardt", at: [3]float64{0, 0, 6}, want: "spent"},
	// the teammate is killed while the pack flies (6 m at 60 m/s = 0.1 s): n211 has no dead test, so the charge goes and 0x0EE1
	// may begin (logged); a dead body is not healed (checked while he is dead)
	{name: "AllyDies", ally: "Reinhardt", at: [3]float64{0, 0, 6}, hurt: 200, during: func(x *s73Scene) {
		if !x.a.m.combat.Kill(x.ally, x.foe) {
			x.t.Fatal("the kill was refused")
		}
	}, want: "dead"},
	// Cassidy's Flashbang at Brigitte from 3 m before the press: n379's AbilityLock test is false, AbilityEnabled off, no throw
	{name: "Stunned", ally: "Reinhardt", foe: "Cassidy", at: [3]float64{0, 0, 6}, hurt: 200, flash: true, want: "none"},
}

func TestS81RepairPackSpentIffItHeals(t *testing.T) {
	t.Parallel()
	for _, c := range s81Cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			foe := c.foe
			if foe == "" {
				foe = "Soldier: 76"
			}
			x := s81New(t, c.ally, foe)
			x.placeFrom(x.ally, x.me, c.at)
			if c.flash {
				x.placeFrom(x.foe, x.me, [3]float64{3, 0, 0})
			}
			x.idle(0.5)
			for _, p := range x.order {
				if f := uint32(x.a.tick); x.frames[p] < f {
					x.frames[p] = f
				}
			}
			if c.hurt > 0 {
				hurtBody(x.a, x.ally, c.hurt)
			}
			res := s81Throw(t, x, c)
			t.Logf("S81 %s | charges %v -> %v (%d spent, first at %d) | 0x0EE1 at %d | healed %.1f (lost %.0f) | dist %.1f m | clients saw %v, bars checked %v",
				c.name, res.before, res.after, res.drops, res.spent, res.status, res.gain, c.hurt, res.dist, res.seen, res.shown)
			spent, status := res.spent >= 0, res.status >= 0
			for vi, seen := range res.seen {
				if status && !seen {
					t.Errorf("%s: client %d never shows 0x0EE1 on the teammate the server runs it on", c.name, vi)
				}
			}
			switch c.want {
			case "heal":
				want := c.heal
				if want == 0 {
					want = 110
				}
				if !spent || !status || math.Abs(res.gain-want) > 1 || res.drops != 1+len(c.again)-c.early {
					t.Errorf("%s: spent %d 0x0EE1 %v healed %.1f, want %d charges spent and %.0f healed", c.name, res.drops, status, res.gain, 1+len(c.again), want)
				}
			case "spent":
				if !spent || !status {
					t.Errorf("%s: spent %v 0x0EE1 %v, want both", c.name, spent, status)
				}
			case "dead":
				if res.deadHealth > 0 {
					t.Errorf("%s: the dead teammate has %.1f health", c.name, res.deadHealth)
				}
			case "none":
				if spent || status {
					t.Errorf("%s: spent %v 0x0EE1 %v, want neither", c.name, spent, status)
				}
			}
		})
	}
}

func s81New(t *testing.T, ally, foe string) *s73Scene {
	t.Helper()
	t.Helper()
	sizes := [2]int{2, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = modelFloorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, "Brigitte"), 0}, {"Charlie", heroNamed(t, ally), 0}, {"Bravo", heroNamed(t, foe), 1}}
	x := &s73Scene{scene: s, lost: map[*Player]map[int]bool{}, acks: map[*Player]int{}, drops: map[*Player]int{}}
	for i, h := range who {
		p := s.a.join(uint64(i+1), h.name, h.team)
		s.order = append(s.order, p)
		x.lost[p] = map[int]bool{}
		x.views = append(x.views, x.s73View(t, p))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	// the transport's call, once a frame: another client has a body from the frame after its create (Player.Seen), and only then
	// is it sent the body's health updates (combat.has); the clients' bars read the create's pools (clientview.readCreate)
	s.a.onTick = func() {
		for _, p := range s.order {
			s.a.m.RemoteMovements(p)
		}
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	x.me, x.ally, x.foe = s.order[0], s.order[1], s.order[2]
	x.idle(1)
	s.placeFrom(x.me, x.me, [3]float64{0, 0, 30})
	s.placeFrom(x.foe, x.me, [3]float64{8, 0, -10})
	return x
}

type s81Result struct {
	spent, status int
	drops         int // charges spent (a charge coming back over its cooldown is not counted)
	before, after float64
	gain, dist    float64
	seen          []bool
	shown         []bool  // the client has the teammate's health parts (checked)
	deadHealth    float64 // the most health the teammate had while dead
	died          bool
}

func s81Charges(p *Player) float64 {
	v := p.bodyScript.Comp.EntityVar(8073, false)
	if v == nil {
		return -1
	}
	return expr.ToFloat(v.Value(), -1)
}

// s81Throw presses ability 2 with Brigitte aimed at the teammate each tick, plays 7.4 s (the flight and the 2 s heal) and
// reports the tick a charge went, the tick 0x0EE1 began on the teammate, his health gained and what each client showed.
func s81Throw(t *testing.T, x *s73Scene, c s81Case) s81Result {
	res := s81Result{spent: -1, status: -1, seen: make([]bool, len(x.views))}
	res.before = s81Charges(x.me)
	if res.before <= 0 {
		t.Fatalf("Brigitte has %v Repair Pack charges", res.before)
	}
	res.dist = math.Hypot(x.ally.mover.Position[0]-x.me.mover.Position[0], x.ally.mover.Position[2]-x.me.mover.Position[2])
	start := healthOf(x.scene, x.ally)
	type bar struct {
		now   float64
		known bool
	}
	viewStart := make([]bar, len(x.views))
	last := res.before
	for i := 0; i < 460; i++ {
		yaw, pitch := x.aim(x.ally)
		in := input{yaw: wrapYaw(yaw + c.aimOff), pitch: pitch, delay: c.delay}
		if i == 20 {
			in.buttons = btnAbility2
		}
		for _, at := range c.again {
			if i == at {
				in.buttons = btnAbility2
			}
		}
		if i == 19 { // the hurt has reached the clients; the pack is not thrown yet
			start = healthOf(x.scene, x.ally)
			for vi, v := range x.views {
				now, _, known := v.Health(x.ally.body)
				viewStart[vi] = bar{now, known}
			}
		}
		if c.during != nil && i == 22 {
			c.during(x)
		}
		mv := c.move
		if i > 0 && !mv.held {
			mv.buttons = 0
		}
		foe := input{}
		if c.flash {
			fy, fp := aimFromEye(x.foe, [3]float64{x.me.mover.Position[0], x.me.mover.Position[1] + bodyMiddle(x.scene, x.me), x.me.mover.Position[2]})
			foe = input{yaw: fy, pitch: fp}
			if i == 8 {
				foe.buttons = btnAbility2
			}
		}
		x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(mv)}, actor{x.foe, steady(foe)})
		x.s73Ack()
		if now := s81Charges(x.me); now < last {
			res.drops += int(last - now)
			if res.spent < 0 {
				res.spent = i
			}
			last = now
		} else {
			last = now
		}
		if x.a.m.combat.IsDead(x.ally) {
			res.died = true
			res.deadHealth = math.Max(res.deadHealth, healthOf(x.scene, x.ally))
		}
		if res.status < 0 && runsGraph(x.ally, 0xEE1) {
			res.status = i
		}
		for vi, v := range x.views {
			if v.Instance(x.ally.body, 0xEE1) != 0 {
				res.seen[vi] = true
			}
		}
	}
	res.after = s81Charges(x.me)
	res.gain = healthOf(x.scene, x.ally) - start
	// every client that has the teammate's health parts (clientview.Health known) shows the server's gain once the heal is over
	for vi, v := range x.views {
		now, _, known := v.Health(x.ally.body)
		if known && viewStart[vi].known && !res.died && math.Abs((now-viewStart[vi].now)-res.gain) > 0.5 {
			t.Errorf("%s: client %d shows the teammate gain %.1f, the server %.1f", c.name, vi, now-viewStart[vi].now, res.gain)
		}
		res.shown = append(res.shown, known && viewStart[vi].known)
	}
	return res
}
