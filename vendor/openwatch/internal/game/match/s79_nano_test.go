// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// s79 (community report from the public server: "Ana ult not applying reliably, despite depleting ult charge"). Graph 0x0B9E
// (kb graph B9E): the ultimate press runs TrackTargets state#6 (radius #1648 = 40, teammates, not #8193/#11264) into
// #8070 UltTarget = Targets[0]; the stack state#17 (n98, the confirm or the press itself) sets Power #342 = 0 on its begin
// (n255), then after Wait 0.13 s state#11 (only while the AbilityLock test n275 holds: a stunned Ana's falls through to n398,
// nothing) the volley and n325, which applies aura 0x053:269 (status graph 0x0B9F) to UltTarget unless it is dead (#478).
// So per data the charge is spent at the begin of state#17 and the buff lands 0.13 s later unless Ana is locked out or the
// target died in those 0.13 s. Each case: the charge spent iff the buff landed (or the data's exception), and every client
// (clientview) shows 0x0B9F on the teammate whenever the server runs it.
func s79New(t *testing.T, ally, foe string) *s73Scene {
	t.Helper()
	sizes := [2]int{2, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = modelFloorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, "Ana"), 0}, {"Charlie", heroNamed(t, ally), 0}, {"Bravo", heroNamed(t, foe), 1}}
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

type s79Case struct {
	name, ally, foe string
	at              [3]float64 // the teammate's place from Ana
	aimOff          int        // Ana aims this many yaw units off the teammate (the edge of the cone, behind her)
	move            input      // the teammate's own input (strafing, jumping)
	delay           int        // Ana's view delay, ms
	confirm         bool       // a second press (the primary fire) confirms
	during          func(x *s73Scene)
	flash           bool // the foe, 3 m beside Ana, throws his Flashbang at her a tick before the press
	// want: "buff" the charge is spent and the buff lands; "none" neither; "spent" the data's own loss (spent, no buff)
	want string
}

var s79Cases = []s79Case{
	{name: "Still", ally: "Reinhardt", at: [3]float64{0, 0, 6}, want: "buff"},
	{name: "StillConfirm", ally: "Reinhardt", at: [3]float64{0, 0, 6}, confirm: true, want: "buff"},
	{name: "StillSmall", ally: "Tracer", at: [3]float64{0, 0, 12}, want: "buff"},
	{name: "StrafeHalf", ally: "Reinhardt", at: [3]float64{0, 0, 10}, move: input{side: 64, yaw: 32768}, delay: 60, want: "buff"},
	{name: "StrafeNoDelay", ally: "Reinhardt", at: [3]float64{0, 0, 10}, move: input{side: 64, yaw: 32768}, want: "buff"},
	{name: "StillDelay", ally: "Reinhardt", at: [3]float64{0, 0, 10}, delay: 60, want: "buff"},
	{name: "StrafeFull", ally: "Reinhardt", at: [3]float64{0, 0, 10}, move: input{side: 127, yaw: 32768}, delay: 60, want: "buff"},
	{name: "StrafeFullTracer", ally: "Tracer", at: [3]float64{0, 0, 10}, move: input{side: 127, yaw: 32768}, delay: 100, want: "buff"},
	{name: "StrafeJump", ally: "Tracer", at: [3]float64{0, 0, 8}, move: input{side: -127, buttons: btnJump, held: true, yaw: 32768}, delay: 60, want: "buff"},
	{name: "RunAway", ally: "Tracer", at: [3]float64{0, 0, 8}, move: input{forward: 127}, delay: 60, want: "buff"},
	{name: "EdgeOfRange", ally: "Reinhardt", at: [3]float64{0, 0, 38}, want: "buff"},
	{name: "OutOfRange", ally: "Reinhardt", at: [3]float64{0, 0, 45}, want: "none"},
	// the search's cone is m_coneWidthInDegrees = 10 x #9602 degrees about the aim (01B:B9E state#6; the HUD's client-only search
	// state#3 is the same): 4 degrees off finds the teammate, 15 does not, and nothing is spent then
	{name: "Off4", ally: "Reinhardt", at: [3]float64{0, 0, 10}, aimOff: 65536 * 4 / 360, want: "buff"},
	{name: "Off15", ally: "Reinhardt", at: [3]float64{0, 0, 10}, aimOff: 65536 * 15 / 360, want: "none"},
	{name: "Off60", ally: "Reinhardt", at: [3]float64{0, 0, 10}, aimOff: 65536 * 60 / 360, want: "none"},
	{name: "Behind", ally: "Reinhardt", at: [3]float64{0, 0, 6}, aimOff: 32768, want: "none"},
	// the teammate dies right after the press: Power went to 0 at the stack's begin (n255); when the 0.13 s wait (gdump n31)
	// finishes it begins the dead test n18 (#8070.#478, onTrue aborts n35) before the aura's wait n35, so per data the aura
	// may still begin on the dead body: either outcome is the data's
	{name: "AllyDies", ally: "Reinhardt", at: [3]float64{0, 0, 6}, during: func(x *s73Scene) {
		hurtBody(x.a, x.ally, 5000)
	}, want: "any"},
	// Ana dies in the 0.13 s: the stack and its switch end with her graphs
	{name: "AnaDies", ally: "Reinhardt", at: [3]float64{0, 0, 6}, during: func(x *s73Scene) {
		hurtBody(x.a, x.me, 5000)
	}, want: "any"},
	// Cassidy's Flashbang (Ability 2) at Ana from 3 m as she presses: n275's AbilityLock test turns false, n398 (nothing)
	{name: "AnaStunned", ally: "Reinhardt", foe: "Cassidy", at: [3]float64{0, 0, 6}, flash: true, want: "spent"},
}

func TestS79NanoBoostSpentIffItLands(t *testing.T) {
	t.Parallel()
	for _, c := range s79Cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			foe := c.foe
			if foe == "" {
				foe = "Soldier: 76"
			}
			x := s79New(t, c.ally, foe)
			x.placeFrom(x.ally, x.me, c.at)
			if c.flash {
				x.placeFrom(x.foe, x.me, [3]float64{3, 0, 0})
			}
			x.idle(0.5)
			if _, err := x.scene.a.m.FillUltimate(x.me, 1); err != nil {
				t.Fatal(err)
			}
			// the bench ran ticks with no commands (the spawn, the placing): the command frames are put back level with the
			// ticks, as a client's are, so the view the searches rewind to (seenTime) is the delay's and no more
			for _, p := range x.order {
				if f := uint32(x.a.tick); x.frames[p] < f {
					x.frames[p] = f
				}
			}
			res := s79Cast(t, x, c)
			t.Logf("S79 %s | spent at %d buff at %d (dist %.1f m at the press) | clients saw %v | ult left %.0f", c.name, res.spent, res.buff, res.dist, res.seen, ultOf(x.me))
			spent, buff := res.spent >= 0, res.buff >= 0
			for vi, seen := range res.seen {
				if buff && !seen {
					t.Errorf("%s: client %d never shows 0x0B9F on the teammate the server buffed", c.name, vi)
				}
			}
			switch c.want {
			case "buff":
				if !spent || !buff {
					t.Errorf("%s: spent %v buff %v, want both", c.name, spent, buff)
				}
			case "none":
				if spent || buff {
					t.Errorf("%s: spent %v buff %v, want neither", c.name, spent, buff)
				}
			case "spent":
				if !spent || buff {
					t.Errorf("%s: spent %v buff %v, want spent with no buff (data)", c.name, spent, buff)
				}
			default:
				if spent != buff && !(c.during != nil) {
					t.Errorf("%s: spent %v but buff %v", c.name, spent, buff)
				}
			}
		})
	}
}

type s79Result struct {
	spent, buff int
	dist        float64
	seen        []bool
}

// s79Cast presses the ultimate (and the confirm) with Ana aimed at the teammate each tick, plays 1.5 s and reports the
// tick the charge went to 0, the tick the teammate began 0x0B9F on the server, and whether each client showed it.
func s79Cast(t *testing.T, x *s73Scene, c s79Case) s79Result {
	res := s79Result{spent: -1, buff: -1, seen: make([]bool, len(x.views))}
	full := ultOf(x.me)
	if full <= 0 {
		t.Fatal("no ultimate charge after FillUltimate")
	}
	res.dist = math.Hypot(x.ally.mover.Position[0]-x.me.mover.Position[0], x.ally.mover.Position[2]-x.me.mover.Position[2])
	for i := 0; i < 100; i++ {
		yaw, pitch := x.aim(x.ally)
		in := input{yaw: wrapYaw(yaw + c.aimOff), pitch: pitch, delay: c.delay}
		switch {
		case i < 20: // aimed before the press, as a player is
		case i == 20:
			in.buttons = btnUltimate
		case c.confirm && i == 30:
			in.buttons = btnPrimary
		}
		if c.during != nil && i == 21+boolInt(c.confirm)*10 {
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
			if i == 18 {
				foe.buttons = btnAbility2
			}
		}
		x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(mv)}, actor{x.foe, steady(foe)})
		x.s73Ack()
		if res.spent < 0 && ultOf(x.me) < full*0.5 {
			res.spent = i
		}
		if res.buff < 0 && runsGraph(x.ally, 0xB9F) {
			res.buff = i
		}
		for vi, v := range x.views {
			if v.Instance(x.ally.body, 0xB9F) != 0 {
				res.seen[vi] = true
			}
		}
	}
	return res
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
