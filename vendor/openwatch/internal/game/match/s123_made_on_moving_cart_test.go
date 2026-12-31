// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// s123 (gap found by s119): a made entity that lands or sticks on the moving payload rides it. The client's AttachAtHit takes
// the hit's entity and keeps the stuck point in that
// entity's frame when its id has bit 31 and it carries component 22 (every server-created entity:
// clientcomp.CreateAdds) or the id's two top bits; the cart is a server-created map object. Before, the server's world sweep
// (RayWorldHit) dropped the face's object, so a barrier, turret or trap that landed on the cart stayed at its world point and
// the cart drove out from under it. Gibraltar Escort, the attackers 4-6 m ahead of the moving cart (they push it from there) throw
// Orisa's Protective Barrier (E, landing 0x14A1), Torbjörn's turret kit (Shift, landing 0x28B7) and Junkrat's Steel Trap (E,
// landing 0x103A) back onto it; each made entity keeps its place in the cart's frame while the cart rolls on.
func TestS123MadeEntitiesLandingOnTheMovingCartRideIt(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	heroes := []uint64{heroNamed(t, "Orisa"), heroNamed(t, "Torbjörn"), heroNamed(t, "Junkrat")}
	run := newCartRunHeroes(t, 7, func(d *Deps) { d.Collision = library }, heroes)
	a, cart := run.a, run.cart
	type thrower struct {
		name       string
		p          *Player
		buttons    int
		definition uint64
		ahead      float64 // metres ahead of the cart along its route
		side       float64 // metres to its side
		pitch      int     // the aim down (the command's pitch word, down positive)
	}
	attackers := run.players[run.attack]
	throwers := []thrower{
		{"Orisa barrier", attackers[0], zBtnE, 0x14A1, 6, 0, 2700},
		{"Torbjorn turret", attackers[1], btnShift, 0x28B7, 4.5, 1.2, 0},
		{"Junkrat trap", attackers[2], zBtnE, 0x103A, 4.5, -1.2, 0},
	}
	route := func() (pos [3]float64, dx, dz float64) {
		p, tangent, _ := cart.Pose()
		n := math.Hypot(float64(tangent[0]), float64(tangent[2]))
		return [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}, float64(tangent[0]) / n, float64(tangent[2]) / n
	}
	keep := func() { // the attackers ahead of the cart (in its 7 m sphere: they push it), the defenders out of it
		pos, dx, dz := route()
		for _, th := range throwers {
			if th.p.hasBody {
				a.m.teleportOther(th.p.body, expr.Vec3{X: pos[0] + th.ahead*dx + th.side*dz, Y: pos[1] + 1.5, Z: pos[2] + th.ahead*dz - th.side*dx})
			}
		}
		for _, p := range run.players[run.def] {
			if p.hasBody {
				a.m.teleportOther(p.body, expr.Vec3{X: pos[0], Y: pos[1] + 31, Z: pos[2]})
			}
		}
	}
	for i := 0; i < 120; i++ {
		keep()
		a.step()
	}
	_, dx, dz := route()
	yaw := int(int16(int(math.Atan2(dx, dz)/math.Pi*32768) + 32768)) // facing back along the route, at the cart
	frames := map[*Player]uint32{}
	for _, th := range throwers {
		frames[th.p] = th.p.lastCommand.Frame
	}
	type landed struct {
		id     uint32
		offset [3]float64 // its place less the cart's route point when it was made
		at     [3]float64
		local  expr.Vec3 // its place in the cart's frame (objectFrame) when it was made
	}
	got := map[uint64]*landed{}
	for i := 0; i < 240; i++ {
		for _, th := range throwers {
			b := 0
			if i == 5 {
				b = th.buttons
			}
			frames[th.p]++
			th.p.TakeCommands([]commands.Command{{Frame: frames[th.p], Buttons: b, Yaw: yaw, Pitch: th.pitch, Subframe: commands.NoSubframe}})
		}
		keep()
		a.step()
		pos, _, _ := route()
		for _, e := range a.m.made.Entities() {
			if e.Gone() {
				continue
			}
			def := e.Definition & 0xFFFF
			if _, seen := got[def]; seen {
				continue
			}
			for _, th := range throwers {
				if def == th.definition {
					at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
					frame, _ := a.m.objectFrame(cart.Entity())
					got[def] = &landed{id: e.ID, at: at, offset: [3]float64{at[0] - pos[0], at[1] - pos[1], at[2] - pos[2]}, local: frame.ToLocal(e.Position)}
				}
			}
		}
		if len(got) == len(throwers) {
			break
		}
	}
	start, _, _ := route()
	for i := 0; i < 150; i++ { // 2.5 s more of the cart's roll
		keep()
		a.step()
	}
	end, _, _ := route()
	rolled := math.Hypot(end[0]-start[0], end[2]-start[2])
	t.Logf("the cart rolled %.2f m after the landings", rolled)
	if rolled < 1.5 {
		t.Fatalf("the cart rolled %.2f m; want it moving", rolled)
	}
	for _, th := range throwers {
		l := got[th.definition]
		if l == nil {
			t.Errorf("%s: no entity %X made", th.name, th.definition)
			continue
		}
		place, ok := a.m.made.Place(l.id)
		if !ok {
			t.Errorf("%s: entity %08X gone", th.name, l.id)
			continue
		}
		frame, _ := a.m.objectFrame(cart.Entity())
		now := frame.ToLocal(place)
		drift := math.Sqrt((now.X-l.local.X)*(now.X-l.local.X) + (now.Y-l.local.Y)*(now.Y-l.local.Y) + (now.Z-l.local.Z)*(now.Z-l.local.Z))
		parent, _, _, rides := a.m.made.ParentOf(l.id)
		t.Logf("%s: %08X made at %.2f,%.2f,%.2f (%.2f m over the cart's route point), off it by %.2f m after the roll; parent %08X (cart %08X)",
			th.name, l.id, l.at[0], l.at[1], l.at[2], l.offset[1], drift, parent, cart.Entity())
		if l.offset[1] < 1.0 {
			t.Errorf("%s: made %.2f m over the cart's route point: it did not land on the cart", th.name, l.offset[1])
			continue
		}
		// the clients see it ride: one with a movement component (component 28) gets a world record in every frame it moves (madeMovements)
		if e := a.m.made.Get(l.id); e == nil || !e.HasMover() || e.Unshown() {
			t.Errorf("%s: %08X gets no movement records: the clients would not see it ride", th.name, l.id)
		}
		if !rides || parent != cart.Entity() || drift > 0.02 {
			t.Errorf("%s: rides %v (parent %08X), %.2f m off its place on the cart after a %.2f m roll; want it on the cart", th.name, rides, parent, drift, rolled)
		}
	}
}
