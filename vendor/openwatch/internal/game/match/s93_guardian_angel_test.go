// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// s93 (community list: "Guardian Angel unreliable"). Mercy's client predicts Guardian Angel on its own copy of 0x6E: the cast
// (n41/n46 -> n121 -> n110, its subgraph n112 -> n15 TrackTargets -> #536, n116 lead #681, n118 #682 = (#536 + #681) - owner(),
// n119 #680 = |#682|) begins when 4 < #680 < 40 (#11903 = 4, #1648 + 10 = 40), n120 copies them and n3-n5 set the destination
// #431 once (n3: #536 + #681 + (0, 0.5, 0); n4: less the flat direction of #682 times max(0, 3.7 - |y(#682)| * 0.5); n5:
// + (0, -min(0, y(#682) * 0.1), 0)), and n1 MoveTo flies to #431. The client reads #536 where it draws the ally for the command
// (its frame less its view delay: bodyAsSeen), so the server's #682 and #431 must be of that place too; the flight is the
// client's own prediction (n1 is no server-only state), so no correction tells the client of a server destination elsewhere.
// Each case casts at an ally (still, strafing, walking away, sprinting, jumping, at the range's edge, behind Mercy) at a view
// delay and checks: the server flies iff the client would (n110 on the place it draws), its #431 is the client's destination,
// Mercy ends there, and no correction went to her during the flight.

// gaCase is one cast of the s93 matrix.
type gaCase struct {
	name     string
	ahead    [3]float64 // the ally from Mercy (she faces +z)
	ally     input      // the ally's commands (held)
	delay    int        // Mercy's view delay, ms
	lead     int        // ticks the ally moves before the cast
	jumpAt   int        // > 0: Mercy jumps this many ticks after the cast (n69 cancels the flight)
	kill     int        // > 0: the ally dies this many ticks after the cast
	mercyYaw int
	// searchEdge: the cast is at n15's reach (30 m), where the search (already on the client's view, searchTargets) decides,
	// not n110's 4 < #680 < 40: only the destination is checked
	searchEdge bool
}

// gaDestination is n3-n5's #431 for the ally at ally and Mercy at owner (lead 0: n116 min(|v| * 0.5, 0); scale 1).
func gaDestination(ally, owner [3]float64) [3]float64 {
	d := [3]float64{ally[0] - owner[0], ally[1] - owner[1], ally[2] - owner[2]}
	flat := math.Hypot(d[0], d[2])
	stand := math.Max(0, 3.7-math.Abs(d[1])*0.5)
	out := [3]float64{ally[0], ally[1] + 0.5, ally[2]}
	if flat > 0 {
		out[0] -= d[0] / flat * stand
		out[2] -= d[2] / flat * stand
	}
	out[1] += -math.Min(0, d[1]*0.1)
	return out
}

// gaState reads Mercy's 0x6E instance: #431, #61 (the cooldown) and whether n1 MoveTo is on.
func gaState(p *Player) (dest [3]float64, cooldown float64, flying bool) {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != 0x6E {
			continue
		}
		if v := inst.FindVar(expr.InstanceScope, 431, false); v != nil {
			if d, ok := v.Value().(expr.Vec3); ok {
				dest = [3]float64{d.X, d.Y, d.Z}
			}
		}
		if v := inst.FindVar(expr.InstanceScope, 61, false); v != nil {
			cooldown = expr.ToFloat(v.Value(), 0)
		}
		for _, st := range inst.States() {
			if st.Active && st.Node != nil && st.Node.Pos == 1 {
				flying = true
			}
		}
	}
	return dest, cooldown, flying
}

type gaResult struct {
	flew, clientFlies    bool
	destErr, destErrNow  float64
	endErr               float64
	corrections          int
	seenDist, nowDist    float64
	cooldown, upVelocity float64
	flightTicks          int
}

func runGACase(t *testing.T, c gaCase) gaResult {
	deps := testDeps(t)
	game := practice([2]int{2, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	p, q := s.a.join(1, "Mercy", 0), s.a.join(2, "Ally", 0)
	s.order = append(s.order, p, q)
	s.a.spawn(p)
	s.a.spawn(q)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	s.a.pick(q, heroGUID(t, deps, "Soldier: 76"))
	m := s.a.m
	s.a.onTick = func() {
		m.RemoteMovements(p) // the records Mercy's client poses the ally from (bodyAsSeen), and her own correction records
		m.RemoteMovements(q)
	}
	idle := actor{q, steady(input{})}
	s.drive(1, actor{p, steady(input{delay: c.delay, yaw: c.mercyYaw})}, idle)
	mv := p.mover
	q.mover.Relocate([3]float64{mv.Position[0] + c.ahead[0], mv.Position[1] + c.ahead[1], mv.Position[2] + c.ahead[2]})
	s.drive(0.3, actor{p, steady(input{delay: c.delay, yaw: c.mercyYaw})}, idle)
	allyIn := c.ally
	allyIn.held = allyIn.buttons != 0
	s.drive(float64(c.lead)*0.016, actor{p, steady(input{delay: c.delay, yaw: c.mercyYaw})}, actor{q, steady(allyIn)})
	var r gaResult
	before := m.agreement.Corrections
	cast := -1
	var predicted [3]float64
	for i := range 120 {
		in := input{delay: c.delay, yaw: c.mercyYaw}
		if i < 2 {
			in.buttons, in.held = btnShift, true
		}
		if c.jumpAt > 0 && cast >= 0 && i == cast+c.jumpAt {
			in.buttons, in.held = btnJump, true
		}
		if c.kill > 0 && cast >= 0 && i == cast+c.kill {
			m.combat.Kill(q, nil)
		}
		owner := mv.Position
		// where the client draws the ally for the command it is about to send (the records that arrived before its tick)
		next := commands.Command{Frame: s.frames[p] + 1, Extra: c.delay, Subframe: commands.NoSubframe}
		seen, seenOK := m.bodyAsSeen(p, q.body, next)
		s.drive(0.016, actor{p, steady(in)}, actor{q, steady(allyIn)})
		dest, cooldown, flying := gaState(p)
		if cast < 0 && seenOK {
			{
				if i < 3 {
					r.seenDist = gap(seen.at, owner)
					r.nowDist = gap(q.mover.Position, owner)
					r.clientFlies = r.clientFlies || (r.seenDist > 4 && r.seenDist < 40)
				}
				if flying && cast < 0 {
					predicted = gaDestination(seen.at, owner)
					r.destErr = gap(dest, predicted)
					r.destErrNow = gap(dest, gaDestination(q.mover.Position, owner))
				}
			}
		}
		if flying {
			r.flightTicks++
			if cast < 0 {
				cast = i
				r.flew = true
			}
		}
		if cast >= 0 && r.cooldown == 0 {
			r.cooldown = cooldown
		}
		if c.jumpAt > 0 && cast >= 0 && i == cast+c.jumpAt+1 {
			r.upVelocity = mv.Velocity[1]
		}
		if cast >= 0 && !flying && r.endErr == 0 && c.jumpAt == 0 {
			r.endErr = math.Hypot(mv.Position[0]-predicted[0], mv.Position[2]-predicted[2])
		}
	}
	r.corrections = m.agreement.Corrections - before
	return r
}

// The s93 matrix: every cast must agree with Mercy's client.
func TestS93GuardianAngelAgreesWithMercysClient(t *testing.T) {
	t.Parallel()
	const walk = 127
	cases := []gaCase{
		{name: "still", ahead: [3]float64{0, 0, 10}},
		{name: "still 100ms", ahead: [3]float64{0, 0, 10}, delay: 100},
		{name: "strafe 0ms", ahead: [3]float64{0, 0, 10}, ally: input{side: walk}, lead: 20},
		{name: "strafe 50ms", ahead: [3]float64{0, 0, 10}, ally: input{side: walk}, lead: 20, delay: 50},
		{name: "strafe 100ms", ahead: [3]float64{0, 0, 10}, ally: input{side: walk}, lead: 20, delay: 100},
		{name: "half strafe 100ms", ahead: [3]float64{0, 0, 10}, ally: input{side: 64}, lead: 20, delay: 100},
		{name: "walk away 100ms", ahead: [3]float64{0, 0, 12}, ally: input{forward: walk}, lead: 20, delay: 100},
		{name: "sprint away 100ms", ahead: [3]float64{0, 0, 12}, ally: input{forward: walk, buttons: btnShift}, lead: 30, delay: 100},
		// over the rewind cap (200 ms): the place reads keep the whole claim (review of #415: capped, #431 was 0.35 to 0.83 m off)
		{name: "strafe 300ms", ahead: [3]float64{0, 0, 10}, ally: input{side: walk}, lead: 20, delay: 300},
		{name: "sprint away 300ms", ahead: [3]float64{0, 0, 12}, ally: input{forward: walk, buttons: btnShift}, lead: 30, delay: 300},
		{name: "jumping 100ms", ahead: [3]float64{0, 0, 10}, ally: input{side: walk, buttons: btnJump}, lead: 10, delay: 100},
		{name: "near edge 100ms", ahead: [3]float64{0, 0, 3.4}, ally: input{forward: walk}, lead: 10, delay: 100},
		{name: "far edge 100ms", ahead: [3]float64{0, 0, 28}, ally: input{forward: walk}, lead: 26, delay: 100, searchEdge: true},
		{name: "jump cancel mid", ahead: [3]float64{0, 0, 20}, jumpAt: 12},
		{name: "jump cancel end", ahead: [3]float64{0, 0, 10}, jumpAt: 28},
		{name: "target dies", ahead: [3]float64{0, 0, 15}, ally: input{side: walk}, lead: 20, kill: 10, delay: 50},
		{name: "ally behind", ahead: [3]float64{0, 0, -10}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := runGACase(t, c)
			t.Logf("%s: flew %v (client %v) seen %.2f m now %.2f m, #431 off the client's %.3f m (off the present's %.3f), end off %.3f, %d flight ticks, corrections %d, cooldown %.2f, up %.2f",
				c.name, r.flew, r.clientFlies, r.seenDist, r.nowDist, r.destErr, r.destErrNow, r.endErr, r.flightTicks, r.corrections, r.cooldown, r.upVelocity)
			if c.name == "ally behind" {
				if r.flew {
					t.Errorf("Guardian Angel flew to an ally behind Mercy (out of n15's cone)")
				}
				return
			}
			if !c.searchEdge && r.flew != r.clientFlies {
				t.Errorf("the server flew %v, Mercy's client (the ally %.2f m away where it draws him) %v", r.flew, r.seenDist, r.clientFlies)
			}
			if !r.flew {
				return
			}
			if r.destErr > 0.03 {
				t.Errorf("the server's destination #431 is %.3f m from the client's (the ally where it draws him)", r.destErr)
			}
			// MoveTo ends 0.2 m short of #431 (a still ally: 0.196 m), the client's flight as the server's
			if c.jumpAt == 0 && c.kill == 0 && r.endErr > 0.25 {
				t.Errorf("Mercy ended %.3f m from the client's destination", r.endErr)
			}
			if r.corrections > 0 {
				t.Errorf("%d corrections went to Mercy during her own predicted flight", r.corrections)
			}
			if r.cooldown <= 0 {
				t.Errorf("no cooldown #61 after the cast")
			}
			if c.jumpAt > 0 && r.upVelocity < 3 {
				t.Errorf("the jump cancel launched Mercy at %.2f m/s up, want n73's +5", r.upVelocity)
			}
		})
	}
}
