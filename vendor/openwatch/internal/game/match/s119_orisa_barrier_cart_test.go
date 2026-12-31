// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// s119 (user report: "Orisa's barrier doesn't collide with the payload"). Orisa's Protective Barrier is the volley 0x0BD7 n1, whose
// projectile 0x...1846 (filter 0x0690000000000002, sweep category 0x40) leaves the barrier 0x...14A1 where its flight ends (landing).
// The flight's world sweep is cast against the map with the objects' layer over it (raysWorld: the cart's posed solid, refreshed
// to where the client has it), so a throw at the moving cart meets the cart: thrown level from behind it stops at the cart's back
// and the barrier stands at the cart, not past it; thrown from in front it lands on the cart's top. Gibraltar Escort, one attacker
// pushing the cart, Orisa 7 m behind / 6 m ahead of it on its route, aiming along the route. Integration 16c86298: both hold.
func TestS119OrisasBarrierThrowMeetsTheMovingCart(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	for _, c := range []struct {
		name   string
		offset float64 // along the cart's route from it, metres (behind < 0)
		onTop  bool
	}{{"behind", -7, false}, {"ahead", 6, true}} {
		run := newCartRunHeroes(t, 7, func(d *Deps) { d.Collision = library }, []uint64{chargeHero, strikeHero, heroNamed(t, "Orisa")})
		a, cart := run.a, run.cart
		orisa, pusher := run.players[run.attack][2], run.players[run.attack][0]
		keep := func() { // the pusher on the cart, the others out of its sphere; Orisa stays where she stands
			pos, _, _ := cart.Pose()
			a.m.teleportOther(pusher.body, expr.Vec3{X: pos[0], Y: pos[1] + 1, Z: pos[2]})
			for _, ps := range run.players {
				for _, p := range ps {
					if p != pusher && p != orisa && p.hasBody {
						a.m.teleportOther(p.body, expr.Vec3{X: pos[0], Y: pos[1] + 31, Z: pos[2]})
					}
				}
			}
		}
		for i := 0; i < 600; i++ { // the cart rolls 10 s from its start
			keep()
			a.step()
		}
		pos, tangent, _ := cart.Pose()
		n := math.Hypot(float64(tangent[0]), float64(tangent[2]))
		dx, dz := float64(tangent[0])/n, float64(tangent[2])/n
		a.m.teleportOther(orisa.body, expr.Vec3{X: pos[0] + c.offset*dx, Y: pos[1] + 1.5, Z: pos[2] + c.offset*dz})
		for i := 0; i < 60; i++ {
			keep()
			a.step()
		}
		yaw := int(math.Atan2(dx, dz) / math.Pi * 32768) // yaw 0 faces +z, 16384 +x
		if c.offset > 0 {
			yaw += 32768
		}
		frame := orisa.lastCommand.Frame
		var at expr.Vec3
		var cartAt [3]float64
		made := false
		for i := 0; i < 150 && !made; i++ {
			b := 0
			if i == 5 {
				b = btnAbility2
			}
			frame++
			orisa.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Yaw: int(int16(yaw)), Subframe: commands.NoSubframe}})
			keep()
			a.step()
			for _, e := range a.m.made.Entities() {
				if e.Definition == guidname.EntityOrisaBarrier {
					at, made = e.Position, true
					cartAt, _, _ = cart.Pose()
				}
			}
		}
		if !made {
			t.Fatalf("%s: Orisa's barrier was not made in 2.4 s", c.name)
		}
		along := (at.X-cartAt[0])*dx + (at.Z-cartAt[2])*dz
		t.Logf("%s: barrier at %.2f,%.2f,%.2f, %.2f m along the route from the cart at %.2f,%.2f,%.2f", c.name, at.X, at.Y, at.Z, along, cartAt[0], cartAt[1], cartAt[2])
		if c.onTop {
			if at.Y < cartAt[1]+1.2 || math.Abs(along) > 4 {
				t.Errorf("%s: the barrier stands at %.2f m over the cart's route point, %.2f m along it; want on the cart's top", c.name, at.Y-cartAt[1], along)
			}
		} else if along < -6 || along > 0 { // -3.2 m alone, -4.55 under srvcheck's parallel load; through the cart would be > 0
			t.Errorf("%s: the barrier stands %.2f m along the route from the cart; want at the cart's back (the throw stops at the cart)", c.name, along)
		}
	}
}
