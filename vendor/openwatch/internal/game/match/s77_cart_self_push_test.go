// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// s77 (public server report "payload pushing itself without someone on it"): the cart moves forward only while graph 0x1225's
// rules let it (payload.md 15): n4 while its pushers 0x23D (attackers of 0x1A9F that FilterEntities n69 keeps) are listed and the
// contest lock 0xBD9 is off; n17 drives it with no pusher only while the checkpoint counter 0x3B9 is below 0xDF5 (a waypoint whose
// 0xDF4 asks for it). With no attacker it holds (Wait n10) and rolls back (n8). The cart's object (its pose, what the records
// send) moves only with its route distance (the progress the mode reads).

const (
	cartPushers  = 0x23D
	cartCounter  = 0x3B9
	cartDriveTo  = 0xDF5
	cartContestL = 0xBD9
)

// cartScalar is a scalar variable of the cart's graphs (the first instance that holds it).
func cartScalar(r *mapobjs.Runner, id int) (expr.Value, bool) {
	for _, inst := range r.Roots {
		for _, v := range inst.Vars() {
			if v.ID == id && v.Instance != 0 {
				return v.Value(), true
			}
		}
	}
	return nil, false
}

// cartWatch steps the run n ticks and counts the ticks the cart went forward with no pusher listed outside n17's self-drive, and
// the ticks its pose moved while its route distance stood.
type cartWatch struct {
	c              *cartRun
	forward, posed int
	selfDrive      int
	first          string
	//lint:ignore U1000 kept for work in progress on this branch; not called yet
	maxSelfDriveTick int
}

func (w *cartWatch) step(n int, what string) {
	t := w.c.a.t
	t.Helper()
	cart := w.c.cart
	for i := 0; i < n; i++ {
		d0 := cart.Distance()
		p0, _, _ := cart.Pose()
		pushers := cartList(cart, cartPushers)
		counter, okC := cartScalar(cart, cartCounter)
		driveTo, okD := cartScalar(cart, cartDriveTo)
		drive := okC && okD && expr.Float(counter) < expr.Float(driveTo)
		w.c.tick(1)
		d1 := cart.Distance()
		p1, _, _ := cart.Pose()
		if d1 > d0+1e-5 && pushers <= 0 {
			if drive {
				w.selfDrive++
			} else {
				w.forward++
				if w.first == "" {
					w.first = what
					t.Logf("%s: the cart went %.4f -> %.4f with no pusher listed (0x1A9F %d, 0x1AA0 %d, 0x3B9 %v, 0xDF5 %v)",
						what, d0, d1, cartList(cart, cartAttackers), cartList(cart, cartDefenders), counter, driveTo)
				}
			}
		}
		if d1 == d0 {
			dx, dy, dz := p1[0]-p0[0], p1[1]-p0[1], p1[2]-p0[2]
			if dx*dx+dy*dy+dz*dz > 1e-6 {
				w.posed++
				if w.posed == 1 {
					t.Logf("%s: the cart's pose moved %v -> %v at a standing distance %.4f", what, p0, p1, d1)
				}
			}
		}
	}
}

func (w *cartWatch) check(what string) {
	t := w.c.a.t
	t.Helper()
	if w.forward > 0 {
		t.Errorf("%s: the cart went forward on %d ticks with no pusher and no self-drive (first: %s)", what, w.forward, w.first)
	}
	if w.posed > 0 {
		t.Errorf("%s: the cart's pose moved on %d ticks while its distance stood", what, w.posed)
	}
	w.forward, w.posed, w.first = 0, 0, ""
}

func TestS77CartMovesOnlyWithItsPushers(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	a, cart := c.a, c.cart
	if _, err := a.m.SetRemainingTime(c.players[0][0], 600); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	w := &cartWatch{c: c}
	moved := func(f func()) float32 {
		from := cart.Distance()
		f()
		return cart.Distance() - from
	}

	// on and off: one attacker steps on and off every 2 s
	for k := 0; k < 3; k++ {
		c.set(1, 0)
		if d := moved(func() { w.step(125, "on") }); d < 2 {
			t.Errorf("on %d: one attacker for 2 s moved the cart %.2f, want ~3.3", k, d)
		}
		c.set(0, 0)
		if d := moved(func() { w.step(125, "off") }); d > 0.05 {
			t.Errorf("off %d: nobody near for 2 s moved the cart %.2f", k, d)
		}
	}
	w.check("on/off")

	// leaves the radius: 10 m to the side (beyond the 7 m sphere), still close
	c.set(1, 0)
	w.step(62, "on")
	c.set(0, 0)
	for i := 0; i < 4*62; i++ {
		pos, _, _ := cart.Pose()
		for _, ps := range c.players { // the others held 30 m above it, as tick's place does (a step alone lets them fall onto it)
			for _, p := range ps {
				if p.hasBody {
					a.m.teleportOther(p.body, expr.Vec3{X: pos[0], Y: pos[1] + 31, Z: pos[2]})
				}
			}
		}
		p := c.players[c.attack][0]
		a.m.teleportOther(p.body, expr.Vec3{X: pos[0] + 10, Y: pos[1] + 1, Z: pos[2]})
		a.step()
	}
	t.Logf("attacker 10 m off the cart 4 s: 0x1A9F %d, 0x23D %d", cartList(cart, cartAttackers), cartList(cart, cartPushers))
	if cartList(cart, cartAttackers) > 0 {
		t.Errorf("an attacker 10 m from the cart is listed in 0x1A9F")
	}

	// a defender alone near it: no forward move
	c.set(0, 1)
	if d := moved(func() { w.step(4*62, "defender alone") }); d > 0.05 {
		t.Errorf("a defender alone for 4 s moved the cart %.2f forward", d)
	}
	w.check("defender alone")

	// contested
	c.set(2, 1)
	w.step(31, "contested lead-in")
	if d := moved(func() { w.step(3*62, "contested") }); d > 0.05 {
		t.Errorf("contested for 3 s: the cart moved %.2f", d)
	}
	w.check("contested")

	// the attacker dies on the cart: his body lies there (place() keeps it on the cart), dead
	c.set(1, 0)
	w.step(2*62, "pusher")
	dead := c.players[c.attack][0]
	if err := a.m.KillSelf(dead); err != nil {
		t.Fatalf("kill the pusher: %v", err)
	}
	w.step(31, "after the death")
	t.Logf("the dead pusher's body on the cart: 0x1A9F %d, 0x23D %d, dead %v", cartList(cart, cartAttackers), cartList(cart, cartPushers), a.m.combat.IsDead(dead))
	if d := moved(func() { w.step(5*62, "dead pusher") }); d > 0.05 && a.m.combat.IsDead(dead) {
		t.Errorf("a dead attacker's body on the cart for 5 s moved it %.2f", d)
	}
	if cartList(cart, cartAttackers) > 0 && a.m.combat.IsDead(dead) {
		t.Errorf("a dead attacker's body is listed in 0x1A9F")
	}
	w.check("dead pusher")
	for i := 0; i < 30*62 && a.m.combat.IsDead(dead); i++ {
		c.set(0, 0)
		w.step(1, "respawn wait")
	}
	w.check("respawn wait")

	// past a checkpoint: nobody near; only n17 may drive it
	c.set(0, 0)
	w.step(2, "hop")
	c.nearCheckpoint()
	counter, _ := cartScalar(cart, cartCounter)
	before := expr.Float(counter)
	c.set(3, 0)
	for i := 0; i < 62*20; i++ {
		w.step(1, "to the checkpoint")
		if v, ok := cartScalar(cart, cartCounter); ok && expr.Float(v) > before {
			break
		}
	}
	counter, _ = cartScalar(cart, cartCounter)
	t.Logf("checkpoint: distance %.2f, 0x3B9 %v (was %v)", cart.Distance(), counter, before)
	if expr.Float(counter) <= before {
		t.Errorf("the cart never counted the checkpoint (0x3B9 %v)", counter)
	}
	c.set(0, 0)
	d := moved(func() { w.step(25*62, "after the checkpoint") })
	t.Logf("25 s after the checkpoint with nobody near: moved %.2f (self-drive ticks %d)", d, w.selfDrive)
	w.check("after the checkpoint")

	// overtime: the clock runs out with an attacker on, he leaves
	c.set(1, 0)
	w.step(62, "pusher")
	if _, err := a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	w.step(2*62, "overtime")
	if expr.Float(modeVar(a.m.modePlay.mode, modeOvertime)) == 0 {
		t.Logf("no overtime (stage %d)", modeStage(a))
	}
	c.set(0, 0)
	for i := 0; i < 62*3 && modeStage(a) == 3; i++ {
		w.step(1, "overtime, nobody near")
	}
	w.check("overtime")
}
