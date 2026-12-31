// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/testutil"
)

func apart(a, b [3]float64) float64 { return math.Hypot(math.Hypot(a[0]-b[0], a[1]-b[1]), a[2]-b[2]) }

// Catches: a hook or claw caught on an entity the server makes (Mei's Ice Wall piece, Torbjörn's turret) whose point went to the
// client in the world's frame with the entity's id: the client reads it in the entity's frame (its own grapple end writes it so)
// and hung its rope tens of metres away. And the other way round, the entity gone while the claw holds it (the wall expires, the
// piece breaks, the turret is destroyed): the kept point is the entity's, and a server that then read it as a world point threw
// the body at the map's origin. The client keeps the anchor where it last was until the graph ends the rope.
func TestAGrappleOnAMadeEntityHangsFromItUntilItIsGone(t *testing.T) {
	t.Parallel()
	const turret = 0x28B7
	heroes := []struct {
		name          string
		hero          uint64
		graph, button int
		rope          bool // the catch hangs a rope (the claw); the hook pulls by a MoveTo to the place met
	}{{"Wrecking Ball", guidname.HeroWreckingBall, 0x14E4, 0x02, true}, {"Widowmaker", guidname.HeroWidowmaker, 0x5A, btnShift, false}}
	for _, c := range []struct {
		name, maker string
		ends        string // how the entity goes: "" stays, "expires", "broken"
	}{{"an Ice Wall that stands", "Mei", ""}, {"an Ice Wall that expires", "Mei", "expires"}, {"an Ice Wall piece that breaks", "Mei", "broken"},
		{"a turret that stands", "Torbjörn", ""}, {"a turret that is destroyed", "Torbjörn", "broken"}} {
		for _, h := range heroes {
			t.Run(h.name+" on "+c.name, func(t *testing.T) {
				t.Parallel()
				size := [2]int{1, 1}
				s := newSceneTuned(t, size, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(size)) },
					sceneHero{"Alpha", heroNamed(t, c.maker), 0}, sceneHero{"Bravo", h.hero, 1})
				a, p := s.order[0], s.order[1]
				view := viewOf(t, s.a, p)
				s.placeFrom(a, a, [3]float64{0, 0, 30})
				s.placeFrom(p, a, [3]float64{0, 0, 60})
				s.drive(6, actor{a, steady(input{pitch: 2500})}, actor{p, steady(input{})}) // the start cooldowns are over
				s.acked = map[*Player]int{}
				target, yaw, pitch := uint32(0), -32768, 0
				if c.maker == "Mei" {
					s.placeFrom(p, a, [3]float64{0, 0, 16}) // 10.7 m beyond the wall to come, facing it
					press := func(buttons int, seconds float64) {
						s.drive(seconds, actor{a, steady(input{buttons: buttons, held: true, pitch: 2500})}, actor{p, steady(input{yaw: yaw})})
					}
					press(0x10, 0.05)
					press(0, 0.3)
					press(btnPrimary, 0.05)
					press(0, 0.5)
					if c.ends == "expires" {
						press(0, 3.7) // thrown about half a second before the wall's 5.1 s are over
					}
				} else {
					made := s.deploy(a, p, btnShift, false, turret)
					if made == nil {
						t.Fatal("no turret stands")
					}
					here := a.mover.Position
					s.placeFrom(p, a, [3]float64{made.Position.X - here[0], 0, made.Position.Z - here[2] + 10})
					yaw, pitch, _ = toward(p, [3]float64{made.Position.X, made.Position.Y + 0.7, made.Position.Z})
					s.drive(0.1, actor{a, steady(input{})}, actor{p, steady(input{yaw: yaw, pitch: pitch})})
				}

				start, last := p.mover.Position, p.mover.Position
				var caught [3]float64 // where the catch is in the world
				held, after, ticks := 0, 0, 0
				s.a.onTick = func() {
					ticks++
					at := p.mover.Position
					if d := apart(at, last); d > 1 {
						t.Fatalf("tick %d: the body went %.1f m in a tick, %v to %v (caught at %v)", ticks, d, last, at, caught)
					}
					last = at
					if d := apart(at, start); d > 25 {
						t.Fatalf("tick %d: the body is %.1f m from where it threw, at %v", ticks, d, at)
					}
					id := expr.ToEntity(graphVar(p, h.graph, 38, false))
					made := s.a.m.made.Get(id)
					stands := made != nil && !made.Gone()
					if stands {
						if target == 0 {
							if def := made.Definition; def != iceWallPillar && def&0xFFFF != turret {
								t.Fatalf("the cast met a made %#x", def)
							}
							target = id
						}
						if to := expr.ToEntity(view.Var(p.body, h.graph, 38)); to != id {
							t.Fatalf("the client has the entity %#x, want %#x", to, id)
						}
						sent, _ := view.Var(p.body, h.graph, 431).(expr.Vec3)
						w := expr.YawFrame(made.Position, made.Yaw).ToWorld(sent) // the client's anchor: the entity's matrix times the point
						caught = [3]float64{w.X, w.Y, w.Z}
						if off := math.Hypot(w.X-made.Position.X, w.Z-made.Position.Z); off > 1.5 || w.Y < made.Position.Y-0.1 || w.Y > made.Position.Y+3 {
							t.Fatalf("the client's anchor is %v, want it on the entity at %v (sent %v)", caught, made.Position, sent)
						}
						held++
						if _, named := p.bodyScript.World.CarrierFrame(id); named {
							t.Fatal("a floor found on the entity would go out in its frame, want a world point as before")
						}
						if c.ends == "broken" && held == 8 {
							s.a.m.combat.Vitals(id).Damage(10000)
							s.a.m.made.Died(id)
						}
					} else if target != 0 {
						after++
					}
					if anchor, on := p.mover.RopeAnchor(); on && target != 0 && apart(anchor, caught) > 0.02 {
						t.Fatalf("tick %d: the rope hangs from %v, the catch is at %v (the entity stands: %v)", ticks, anchor, caught, stands)
					}
				}
				seconds := 2.5
				if c.maker != "Mei" && c.ends != "" {
					seconds = 12 // its wreck stands for a while
				}
				s.drive(seconds, actor{a, steady(input{})}, actor{p, steady(input{buttons: h.button, held: true, yaw: yaw, pitch: pitch})})
				t.Logf("held %d ticks, %d after it went, %v to %v", held, after, start, last)
				if target == 0 {
					t.Fatal("nothing was caught on the made entity")
				}
				_, roped := p.mover.Rope()
				if c.ends == "" {
					if h.rope && !roped {
						t.Fatal("the claw's rope is gone while its button is held and the entity stands")
					}
					if !h.rope && apart(last, start) < 5 {
						t.Fatalf("the hook's pull left her at %v from %v", last, start)
					}
					return
				}
				if e := s.a.m.made.Get(target); e != nil && !e.Gone() {
					t.Fatal("the entity still stands")
				}
				if h.rope && roped {
					t.Fatal("the rope still hangs long after its entity went (0x14E4 n112)")
				}
			})
		}
	}
}

// The claw on the moving payload and on a wall of the map: the server's rope hangs from the place its client reads, on the payload
// wherever the payload has gone, and the body takes no jump.
func TestTheClawOnThePayloadAndOnAWallHangsWhereItsClientHasIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		cart    bool // throw at the payload from beside it; else ride it and throw at a house
		offset  [3]float64
		settles int
	}{{"the payload", true, [3]float64{-3, 2, -1}, 420}, {"a wall, from the payload", false, [3]float64{0, 4, 0}, 150}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p, q, cart := ballRide(t)
			ps := []*Player{p, q}
			view := viewOf(t, a, p)
			acked := 0
			tick := func(buttons, forward, yaw, pitch int) {
				rideTick(a, ps, buttons, forward, yaw, pitch)
				for box := a.boxes[p]; acked < len(box.entities); acked++ { // his client has each chunk at once
					if u := box.entities[acked]; u.Stream != nil {
						if stream, ok := u.Stream.(interface{ Arrived(int) }); ok {
							stream.Arrived(u.ChunkLast)
						}
					}
				}
			}
			for range 320 {
				tick(0, 0, 0, 0)
			}
			ropes, moved := 0, 0.0
			for try := 0; try < 8 && ropes == 0; try++ {
				at, _, _ := cart.Pose()
				p.mover.Relocate([3]float64{at[0] + c.offset[0], at[1] + c.offset[1], at[2] + c.offset[2]})
				q.mover.Relocate([3]float64{at[0] - 1.5, at[1] + 4, at[2]})
				for range c.settles {
					tick(0, 0, 0, 0)
				}
				yaw, pitch := try*4096, -1500
				if c.cart {
					at, _, _ = cart.Pose()
					yaw, pitch, _ = toward(p, [3]float64{at[0], at[1] + 1.2, at[2]})
				}
				last := p.mover.Position
				var first [3]float64
				for i := range 110 {
					buttons := 0x02
					if i >= 90 {
						buttons = 0
					}
					tick(buttons, 127, yaw, pitch)
					if d := apart(p.mover.Position, last); d > 1.5 {
						t.Fatalf("tick %d: the body went %.1f m in a tick, %v to %v", i, d, last, p.mover.Position)
					}
					last = p.mover.Position
					anchor, on := p.mover.RopeAnchor()
					if !on || i >= 90 {
						continue
					}
					on38 := expr.ToEntity(view.Var(p.body, 0x14E4, 38))
					if (on38 == cart.Entity()) != c.cart {
						break // it met something else
					}
					sent, _ := view.Var(p.body, 0x14E4, 431).(expr.Vec3)
					if f, ok := a.m.objectFrame(on38); ok {
						sent = f.ToWorld(sent)
					}
					if ropes++; ropes == 1 {
						first = anchor
					}
					moved = apart(first, anchor)
					if want := [3]float64{sent.X, sent.Y, sent.Z}; apart(anchor, want) > 0.05 {
						t.Fatalf("tick %d: the rope hangs from %v, its client's from %v", i, anchor, want)
					}
				}
			}
			t.Logf("roped %d ticks, the anchor moved %.2f m", ropes, moved)
			if ropes < 20 {
				t.Fatalf("the claw held for %d ticks, want 20 or more", ropes)
			}
			if c.cart && moved < 0.3 || !c.cart && moved != 0 {
				t.Fatalf("the anchor moved %.2f m while it held", moved)
			}
		})
	}
}

// ballRide is Dorado past its setup with Wrecking Ball and a second attacker on the cart, so that it moves.
func ballRide(t *testing.T) (*bench, *Player, *Player, *mapobjs.Runner) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort = guidname.MapDorado, guidname.ModeEscort
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	var cart *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if _, runs := r.Runs(0x1225); runs {
			cart = r
		}
	}
	if cart == nil {
		t.Fatal("Dorado has no cart")
	}
	p := a.join(1, "Ball", 1) // an attacker
	a.spawn(p)
	a.pickBody(p, guidname.HeroWreckingBall)
	q := a.join(2, "Pusher", 1)
	a.spawn(q)
	a.pickBody(q, guidname.HeroReinhardt)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(48)
	if modeStage(a) != 3 {
		t.Fatalf("stage %d after the setup", modeStage(a))
	}
	at, _, _ := cart.Pose()
	p.mover.Relocate([3]float64{at[0], at[1] + 4, at[2]})
	q.mover.Relocate([3]float64{at[0] - 1.5, at[1] + 4, at[2]})
	for range 120 {
		rideTick(a, []*Player{p, q}, 0, 0, 0, 0)
	}
	if p.mover.Parent() != cart.Entity() {
		t.Fatalf("dropped onto the cart at %v the body stands at %v with parent %#x, want the cart %#x", at, p.mover.Position, p.mover.Parent(), cart.Entity())
	}
	return a, p, q, cart
}

// Catches: a frame for a made entity the clients are never told of. scriptFrame feeds every reader of an entity's frame
// (localToWorld, worldToLocal, entityDirection, MoveTo's destinationFrame); the client answers nothing for an entity it does
// not have, so an unshown one (nodes.Making.Unshown) has no frame until it is revealed.
func TestAnUnshownMadeEntityHasNoFrameUntilItIsShown(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 0}))
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.run(0.5)
	id, ok := a.m.made.MakeEntity(nodes.Making{Maker: p.body, Definition: guidname.EntityTorbjornTurret, Position: expr.Vec3{Z: -5.3}, Unshown: true})
	if !ok {
		t.Fatal("turret 28B7 not made")
	}
	if _, ok := a.m.scriptFrame(id); ok {
		t.Error("the unshown turret has a frame")
	}
	a.m.made.Reveal(id)
	if f, ok := a.m.scriptFrame(id); !ok || f.Origin.Z != -5.3 {
		t.Errorf("the shown turret's frame is %+v (%v), want it at z -5.3", f, ok)
	}
}
