// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// A match with objects the test makes itself, on a stage (a floor from a collision cache written for the test), so that the
// bodies meet them as they meet a map's: the ground probe and the rays through the match's layer, the capsule through the
// obstacles the mover asks for, a statescript's move through the mover's slide.

// boxShape is a shape of an object's model: a box in the model's space that stops what the mask says.
func boxShape(b block, mask int) props.Shape {
	triangles := blockTriangles(b)
	masks := make([]uint16, len(triangles))
	for i := range masks {
		masks[i] = uint16(mask)
	}
	soup := collision.SoupMesh(triangles, masks, make([]uint16, len(triangles)))
	shape := props.Shape{Kind: props.Mesh, Mask: mask}
	for _, v := range soup.Vertices {
		shape.Vertices = append(shape.Vertices, props.Vec(v))
	}
	for _, r := range soup.Records() {
		shape.Records = append(shape.Records, props.Record{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface})
	}
	return shape
}

// stand makes an object of the match from a shape, where the test says, and returns its place among the solids.
func (a *bench) stand(placeable int, shape props.Shape, at [3]float64, carries bool) int {
	s := solid{
		object: mapobjs.Object{Placeable: placeable, Position: at, Scale: [3]float64{1, 1, 1}, Rotation: [4]float64{0, 0, 0, 1}},
		shapes: []props.Shape{shape}, carries: carries,
	}
	s.buildAt(at, props.Quat{0, 0, 0, 1}, len(a.m.solids))
	a.m.solids = append(a.m.solids, s)
	return len(a.m.solids) - 1
}

// onStage is a match on the stage's floor with one player of team 0 who picked the hero, and no training bots.
func onStage(t *testing.T, hero uint64) (*bench, *Player) {
	t.Helper()
	game := practice([2]int{1, 1})
	library := stageLibrary(t, game)
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision = library
		d.Bots = &bots.Table{}
	})
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, hero)
	a.run(1)
	if a.m.collisionWorld() == nil {
		t.Fatal("the stage has no collision")
	}
	return a, p
}

// commandTicks sends the player a command a tick (aimed along +z, the buttons on the first only), with before run ahead of each.
func (a *bench) commandTicks(p *Player, n, buttons int, before func(i int)) {
	frame := uint32(a.tick)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < n; i++ {
		if before != nil {
			before(i)
		}
		pressed := 0
		if i == 0 {
			pressed = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: pressed, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// dashFrom is how far along z Genji's Swift Strike takes the server's body from where he stands.
func dashFrom(a *bench, p *Player, before func(i int)) float64 {
	start := p.mover.Position
	a.commandTicks(p, 70, btnShift, before)
	return p.mover.Position[2] - start[2]
}

// Genji's Swift Strike from a carrier that moves (a deck 6 m square, 2 m over the floor, going 1.5 m/s) takes the server's body
// as far as from the floor, his parent ends when he has left the deck, and at every frame on the way the state the owner is
// sent says where the body is: the parent with the place in its frame, or the place in the world.
func TestGenjisDashFromAMovingCarrierGoesItsWholeWay(t *testing.T) {
	floor, p := onStage(t, guidname.HeroGenji)
	fromFloor := dashFrom(floor, p, nil)
	if fromFloor < 13 {
		t.Fatalf("Swift Strike from the floor took the body %.2f m", fromFloor)
	}

	a, p := onStage(t, guidname.HeroGenji)
	here := p.mover.Position
	at := [3]float64{here[0], here[1] + 2, here[2] + 8}
	deck := a.stand(60001, boxShape(block{-3, 3, -0.4, 0, -3, 3}, collision.Kept), at, true)
	entity := a.m.solids[deck].object.Entity()
	roll := func(int) { // the cart's step, before the tick's commands
		at[0] += 1.5 * 0.016
		a.m.solids[deck].buildAt(at, props.Quat{0, 0, 0, 1}, deck)
	}
	p.mover.Relocate([3]float64{at[0], at[1], at[2] - 2})
	a.commandTicks(p, 40, 0, roll)
	if p.mover.Parent() != entity || math.Abs(p.mover.Position[0]-at[0]) > 0.05 || math.Abs(p.mover.Position[1]-at[1]) > 0.01 {
		t.Fatalf("standing on the deck: parent %#x at %v, want %#x riding at x = %.3f, y = %.3f", p.mover.Parent(), p.mover.Position, entity, at[0], at[1])
	}
	// The parent and the world-frame flag are the owner's alone: the other players' record of the body has the world place and
	// neither.
	if state := p.movement(); state.Parent != nil || state.Position != p.mover.Position || state.Flags&correction.WorldFrameFlag != 0 {
		t.Errorf("the others' record of a body on a carrier: parent %v, place %v, flags %#x; want none, the world place %v and no world-frame flag", state.Parent, state.Position, state.Flags, p.mover.Position)
	}
	leftAt, wrong := -1, 0
	fromDeck := dashFrom(a, p, func(i int) {
		if i > 0 { // the state of the frame before, as it goes to the owner: the deck stands where that frame had it
			s := p.mover.History()[len(p.mover.History())-1]
			state, place := correction.Movement(s), s.Position
			if state.Parent != nil {
				place = [3]float64{at[0] + state.Position[0], at[1] + state.Position[1], at[2] + state.Position[2]}
				if state.Parent.Entity != entity {
					t.Fatalf("frame %d of the dash: the state's parent is %#x", i-1, state.Parent.Entity)
				}
			} else if leftAt < 0 {
				leftAt = i - 1
			}
			// within the grid's step: a body that rides keeps the place it took, and its world place is put on the grid each tick
			if d := math.Sqrt(math.Pow(place[0]-s.Position[0], 2) + math.Pow(place[1]-s.Position[1], 2) + math.Pow(place[2]-s.Position[2], 2)); d > 1.0/1024 {
				if wrong++; wrong == 1 {
					t.Errorf("frame %d of the dash: the state sent to the owner puts the body at %v (parent %v, place %v), the body is at %v", i-1, place, state.Parent, state.Position, s.Position)
				}
			}
		}
		roll(i)
	})
	t.Logf("Swift Strike took the body %.2f m from the floor and %.2f m from the deck; the state named no parent from frame %d of the dash on", fromFloor, fromDeck, leftAt)
	if wrong > 0 {
		t.Errorf("%d frames of the dash sent the owner a state that puts the body elsewhere", wrong)
	}
	if math.Abs(fromDeck-fromFloor) > 1 {
		t.Errorf("Swift Strike from the deck took the body %.2f m, from the floor %.2f m", fromDeck, fromFloor)
	}
	if p.mover.Parent() != 0 || leftAt < 0 {
		t.Errorf("after the dash off the deck: parent %#x, the state first without a parent at frame %d", p.mover.Parent(), leftAt)
	}
}

// Tracer's Blink is swept in one tick: a wall of the match's objects that stops her team (a spawn gate's mask) stops it
// wherever it stands on the way, also further off than the 6 m round a body that a tick asks the objects for.
func TestABlinkIsStoppedByAnObjectAnywhereOnItsWay(t *testing.T) {
	wall := boxShape(block{-10, 10, -1, 10, 0, 0.3}, 0x88)
	for _, gap := range []float64{0, 3, 5, 6.5, 7} {
		a, p := onStage(t, guidname.HeroTracer)
		here := p.mover.Position
		if gap > 0 {
			a.stand(60000, wall, [3]float64{here[0], here[1], here[2] + gap}, false)
		}
		a.commandTicks(p, 25, btnShift, nil)
		went := p.mover.Position[2] - here[2]
		switch {
		case gap == 0 && went < 7:
			t.Errorf("no wall: the blink took the body %.2f m", went)
		case gap > 0 && went > gap:
			t.Errorf("a wall %.1f m ahead: the blink took the body %.2f m, through it", gap, went)
		case gap > 0 && went < gap-1.2:
			t.Errorf("a wall %.1f m ahead: the blink took the body only %.2f m", gap, went)
		}
	}
}

// With the game installed: Doomfist's air slam at Dorado's shut door 986, check 21's (tools/autotest/doomfist/
// slam-object.txt: put at (160.5, 16.85, 34.22), 20 frames of fall, the slam at yaw -18650 and pitch 4998). The dive
// aims at #431, 1.08 m in front of the door's origin, and his body (radius 0.7) stops where the door's hull meets it:
// its face on his side is 0.64 m in front of the origin a metre up, so he stops 1.34 m out. MEASURED (game run
// 2026-11-02 20:29, DIVEREC): the client's own prediction of that frame had him at x 153.498, z 32.715 and the server's
// record at 153.497, 32.716; the 0.26 m between #431 and the landing is his radius, not a door the client draws
// thinner. Skipped where the game is not.
func TestHisAirSlamAtDoradosDoorStopsWhereTheClientsDoes(t *testing.T) {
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
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, 0, 0)
	origin, normal := [3]float64{152.310, 11.0, 31.960}, [3]float64{0.9639, 0, 0.2664} // door 986, its slam side
	ahead := func(q [3]float64) float64 {
		return (q[0]-origin[0])*normal[0] + (q[2]-origin[2])*normal[2]
	}
	p.mover.Relocate([3]float64{160.5, 16.85, 34.22})
	var aim [3]float64
	landed := false
	for i := 0; i < 90 && !landed; i++ {
		buttons := 0
		if i >= 20 && i < 26 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -18650, 4998)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 {
				continue
			}
			if s := inst.State(9); s != nil && s.Active && aim == [3]float64{} {
				v := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 431, "m_global": 0}, nil)
				w, _ := v.(expr.Vec3)
				aim = [3]float64{w.X, w.Y, w.Z}
			}
			if s := inst.State(58); s != nil && s.Active {
				landed = true
			}
		}
	}
	if !landed || aim == [3]float64{} {
		t.Fatalf("no dive and landing at the door (#431 %v, body at %v)", aim, p.mover.Position)
	}
	// the client's search at the press (FINDORIG, run 23:17, S 5931; TestHisAirSlamAtDoradosDoorsFaceFindsTheClientsPoint):
	// 431940F7 412F2CD9 42029693 one frame later was the server's own point arriving, not a second search
	if b := [3]uint32{math.Float32bits(float32(aim[0])), math.Float32bits(float32(aim[1])), math.Float32bits(float32(aim[2]))}; b != [3]uint32{0x431943E3, 0x412F267D, 0x42029366} {
		t.Errorf("#431 %08X, the client's 431943E3 412F267D 42029366", b)
	}
	if got := ahead(aim); math.Abs(got-1.08) > 0.03 {
		t.Errorf("#431 %v is %.3f m in front of the door, the client's 1.08", aim, got)
	}
	at := p.mover.Position
	if math.Abs(at[0]-153.497) > 0.02 || math.Abs(at[2]-32.716) > 0.02 {
		t.Errorf("he landed at %v (%.3f m in front of the door), the client's and the server's record at (153.497, "+
			"32.716) (1.34 m)", at, ahead(at))
	}
}

// slamTo2118Point holds the air slam 6 frames of 24 straight down (yaw -32768, pitch 16202) with the dive's #431 the point the
// server of run 2026-11-02 21:18 sent (0x3E177F58 0x403914FD 0x3B331887 in the cart's frame, pinDivePoint): that server hung the
// cart's bodies on the bind pose, 0.3016 m under the client's rest pose, and the client's dive of that run, which these tests
// replay, flew to that point.
func slamTo2118Point(a *bench, p *Player) {
	defer pinDivePoint(p, [3]uint32{0x3E177F58, 0x403914FD, 0x3B331887})()
	for i := 0; i < 24; i++ {
		buttons := 0
		if i < 6 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -32768, 16202)
	}
}

// pinDivePoint writes the point's bits to #431 of the body's B27 as its dive (st9) begins, before the state's enter configures
// the held flight from it, until the returned func: a run's server's point, which the client's dive took from the server's frame
// its st9 began in (a networked state begins only from the server's frames). runtime.BeginHook is global: the caller is not
// parallel.
func pinDivePoint(p *Player, point [3]uint32) func() {
	runtime.BeginHook = func(inst *runtime.Instance, node *graph.Node) {
		if p.bodyScript == nil || inst.Comp != p.bodyScript.Comp || inst.Graph.Index != 0xB27 {
			return
		}
		if s := inst.State(9); s == nil || s.Node != node {
			return
		}
		target, _ := expr.Lvalue(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 431, "m_global": 0})
		inst.Write(target, true, expr.Vec3{X: float64(math.Float32frombits(point[0])), Y: float64(math.Float32frombits(point[1])),
			Z: float64(math.Float32frombits(point[2]))})
	}
	return func() { runtime.BeginHook = nil }
}

// doradoSlamPoint is the #431 of Doomfist's air slam on Dorado in Escort as check 21 makes it
// (tools/autotest/doomfist/slam-object.txt): put at at, fall frames of fall, then the slam held at yaw and pitch; the
// point's bits when B27's dive (st9) begins. Skipped where the game is not.
func doradoSlamPoint(t *testing.T, at [3]float64, fall, yaw, pitch int) [3]uint32 {
	t.Helper()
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
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, yaw, pitch)
	p.mover.Relocate(at)
	for i := 0; i < fall+6; i++ {
		buttons := 0
		if i >= fall {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, yaw, pitch)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if s := inst.State(9); inst.Graph.Index == 0xB27 && s != nil && s.Active {
				v, _ := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 431, "m_global": 0}, nil).(expr.Vec3)
				return [3]uint32{math.Float32bits(float32(v.X)), math.Float32bits(float32(v.Y)), math.Float32bits(float32(v.Z))}
			}
		}
	}
	t.Fatalf("no dive after the slam (body at %v)", p.mover.Position)
	return [3]uint32{}
}

// With the game installed: the air slam at Dorado's door 986's face, check 21's (put at (160.5, 16.85, 34.22), the slam
// at yaw -18650 and pitch 4998) after 19, 20 and 21 frames of fall, and from 15.85 m. The view's ray meets the face,
// and the client's point is the sphere's contact with the door where the client poses it for its predicted step: its
// record's place on the 1/256 grid (world.Posed) and its record's turn (world.Movement.Turn), not the map's place and
// turn (2.4 mm farther along the face's normal, yaw 0.0016 degrees off) or the ray's hit (12 mm off). MEASURED
// (FINDORIG at the press, before the server's frame of the press arrived): 2026-11-03 01:39 frames 6052 (19 frames),
// 6699 and 7347 (21); 2026-11-02 23:16 frames 5283 (21), 5931 (20) and 4000 (15.85 m, 20). DOORWATCH logged the door's
// matrix at both places (43184F80 41FFAE00 and, in the client's steps, 43185000 41FFB000) and the record's turn
// (BE886A40 3F76BF0D). All four to the bit; glorp-doom's finder gave y one ulp over after 20 frames (412F267E, 412F0DCC).
func TestHisAirSlamAtDoradosDoorsFaceFindsTheClientsPoint(t *testing.T) {
	for _, c := range []struct {
		height float64
		fall   int
		want   [3]uint32
	}{
		{16.85, 19, [3]uint32{0x431942F8, 0x412F28C8, 0x42029297}},
		{16.85, 20, [3]uint32{0x431943E3, 0x412F267D, 0x42029366}},
		{16.85, 21, [3]uint32{0x431944DA, 0x412F2415, 0x42029441}},
		{15.85, 20, [3]uint32{0x43194DC8, 0x412F0DCB, 0x42029C23}},
	} {
		got := doradoSlamPoint(t, [3]float64{160.5, c.height, 34.22}, c.fall, -18650, 4998)
		if got != c.want {
			t.Errorf("from %.2f m after %d frames: #431 %08X, the client's %08X", c.height, c.fall, got, c.want)
		}
	}
}

// With the game installed: the air slams onto Dorado's cart of check 21 (from (6.018, 10.676, 6.165) straight down, yaw
// -32768 and pitch 16202, the press after 20 or 21 frames of fall; from (6.018, 8.676, 12.5) 45 degrees down, pitch 8194).
// #431 is in the cart's frame. The client's search meets the cart where its command update poses it (its record's place on
// the 1/256 grid with the record's turn, match.solid.buildStepped), its point there is the sphere's contact as on the map
// (a carrier is no ray-rule object, driverCollision.SphereSweep), and it makes the point local by the inverse of that
// matrix (expr.Frame.ToLocal). MEASURED: FINDORIG at the press, run 2026-11-03 02:54, frames 4128 and 5407 (21 frames),
// 4765 (20; also 01:39's 4067) and 8092 (45 degrees). Before: the bind pose (2.892 in y), then the map's place with the
// ray's hit (1 to 3 mm off in x and z: the server's 3E105D70 404C622A 3B28BE5B and 3E121C13 404C6240 3B2B469D), and the
// ray's end at 45 degrees (BE924766 404C4C93 BBE8B596, 9 cm short).
func TestHisAirSlamOntoDoradosCartFindsTheClientsPoint(t *testing.T) {
	for _, c := range []struct {
		at          [3]float64
		fall, pitch int
		client      [3]uint32
		ulps        [3]int64 // how far the bits may be off, per axis (y 2 ulps after 20 frames, as the door's; 45 degrees under 1 um)
	}{
		{[3]float64{6.018, 10.676, 6.165}, 21, 16202, [3]uint32{0x3E0D8A40, 0x404C623B, 0x3AAED000}, [3]int64{}},
		{[3]float64{6.018, 10.676, 6.165}, 20, 16202, [3]uint32{0x3E0F48E0, 0x404C624F, 0x3AB3E000}, [3]int64{0, 2, 0}},
		{[3]float64{6.018, 8.676, 12.5}, 21, 8194, [3]uint32{0xBEC28910, 0x404C4804, 0xBC2B1800}, [3]int64{0x20, 0, 0x200}},
	} {
		got := doradoSlamPoint(t, c.at, c.fall, -32768, c.pitch)
		for k := range got {
			if d := int64(got[k]) - int64(c.client[k]); d < -c.ulps[k] || d > c.ulps[k] {
				t.Errorf("from %v after %d frames at pitch %d: #431 %08X, the client's %08X", c.at, c.fall, c.pitch, got, c.client)
				break
			}
		}
	}
}

// With the game installed (its files give the cart's model and Dorado's collision): Genji's Swift Strike from the top of the
// payload cart, in the match stage with the cart on its route, takes the server's body as far as from the ground beside it, and
// his parent ends with the dash. Skipped where the game is not.
func TestGenjisDashFromDoradosCartGoesItsWholeWay(t *testing.T) {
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
	p := a.join(1, "A", 1) // an attacker
	a.spawn(p)
	a.pick(p, guidname.HeroGenji)
	a.run(a.m.assembleEnds.Get() - a.now + 2)
	a.run(48)
	if modeStage(a) != 3 { // the match's stage (glorp-doom's modescript.StageMatch)
		t.Fatalf("stage %d after the setup", modeStage(a))
	}
	flat := func(from, to [3]float64) float64 { return math.Hypot(to[0]-from[0], to[2]-from[2]) }
	dash := func() float64 {
		start := p.mover.Position
		a.commandTicks(p, 60, btnShift, nil)
		return flat(start, p.mover.Position)
	}
	at, _, _ := cart.Pose()
	p.mover.Relocate([3]float64{at[0], at[1] + 1, at[2] + 12}) // the ground, 12 m to the side of the cart
	a.commandTicks(p, 90, 0, nil)
	fromGround := dash()
	// the dash ends over a drop whose fall passes Dorado's kill height (-9): back to the ground for the cooldown
	p.mover.Relocate([3]float64{at[0], at[1] + 1, at[2] + 12})
	a.commandTicks(p, 600, 0, nil) // the cooldown
	at, _, _ = cart.Pose()
	p.mover.Relocate([3]float64{at[0], at[1] + 4, at[2]})
	a.commandTicks(p, 120, 0, nil)
	if p.mover.Parent() != cart.Entity() {
		t.Fatalf("dropped onto the cart at %v the body stands at %v with parent %#x, want the cart %#x", at, p.mover.Position, p.mover.Parent(), cart.Entity())
	}
	fromCart := dash()
	t.Logf("Swift Strike took the server's body %.2f m from the ground and %.2f m from the top of the cart", fromGround, fromCart)
	if fromGround < 13 || math.Abs(fromCart-fromGround) > 1 || p.mover.Parent() != 0 {
		t.Errorf("Swift Strike took the body %.2f m from the ground and %.2f m from the cart, parent %#x at the end; want the same way and none", fromGround, fromCart, p.mover.Parent())
	}
}

// With the game installed: the air slam at Dorado's door 986 from 18.85 m (the 23:16 run of 2026-11-02, the door
// heights: 20 frames of fall, yaw -18650, pitch 4998). The sphere meets the face 3 m up the door (its top is 6.4 m up),
// but the view's ray to the sphere's stop + its radius + the skin falls short of the face (the view meets it at 32
// degrees), and the client's point is that ray's end with the door where the map puts it (nodes.targetFinder.viewHit on
// a map object), not the sphere's contact (5 mm off), nor the contact or the ray's end with the door posed as the
// client's step poses it (6 and 2.8 mm off). MEASURED: FINDORIG at the press of frame 7232, before the server's frame
// of the press arrived (and 6581, 21 frames, CHUNKWATCH: the server's frame 6581 applied at 6582).
// The first seven searches find nothing; the eighth, the view turned down to 34 degrees under the level (27.5 at the press),
// finds the floor at the door's foot (placement.FindAim's turns), with the door at the map's place (not the 1/1024 grid) and
// the fit test's sphere meeting it there (not where the client's step poses it, 2.4 mm nearer: no fit).
func TestHisAirSlamOverDoradosDoorsEdgeFindsTheClientsPoint(t *testing.T) {
	want := [3]uint32{0x43193A76, 0x412F3D15, 0x420290D4}
	if got := doradoSlamPoint(t, [3]float64{160.5, 18.85, 34.22}, 20, -18650, 4998); got != want {
		t.Errorf("#431 %08X, the client's %08X", got, want)
	}
}

// With the game installed: Doomfist's air slam straight down onto Dorado's payload cart, check 21's first cart slam
// (tools/autotest/doomfist/slam-object.txt; the 21:18 run of 2026-11-02, logs/dll-game1-20261102-211745 and
// commands-20261102-211755): put at (6.018, 10.676, 6.165) over the cart, 20 frames of fall, the slam held 6 frames at
// yaw -32768 and pitch 16202, the frames numbered as the run's. The bench's records are the game server's (the dive's
// first, frame 3940, below). The dive's ground phase is the MoveTo's: no probe and no change of parent while
// the flight flies or has snapped onto its point, so the records of the landing frame 3957 and of 3958 name no parent,
// as the client's own predictions of those frames did (DIVEREC h: +360 and +364 zero, the place in the world), and the
// cart becomes the parent at the first step after (mover.Carry). Skipped where the game is not.
func TestHisAirSlamOntoDoradosCartTakesNoParentWhileItFlies(t *testing.T) {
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
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, -32768, 16202)
	p.mover.Relocate([3]float64{6.018, 10.676, 6.165})
	off := int(p.lastCommand.Frame) - 3918 // the run's teleport came before its command of frame 3919
	a.press(p, 0, 0, 20, -32768, 16202)
	slamTo2118Point(a, p)
	state := map[int]*world.Movement{}
	for _, s := range p.mover.History() {
		state[s.Frame-off] = correction.Movement(s)
	}
	grid := func(v [3]float64) [3]float32 { // the record's 1/1024 m grid
		var g [3]float32
		for k := range v {
			g[k] = float32(math.RoundToEven(v[k]*1024) / 1024)
		}
		return g
	}
	// the game server's record of frame 3940 (DIVEREC r), the bench playing the run, but for its velocity: since w18 the dive
	// flies to #431 in the client's frame of the cart (carrierRows), which the run's server had as (0, -24.994141, -0.530273)
	if s := state[3940]; s == nil || s.Flags != 0x1200018 || grid(s.Position) != [3]float32{6.017578125, 9.2470703125, 6.15625} ||
		grid(s.Velocity) != [3]float32{0.0009765625, -24.994140625, -0.5341796875} {
		t.Fatalf("the dive's first record is %+v, want flags 0x1200018, the place (6.017578, 9.24707, 6.15625) and "+
			"velocity (0.000977, -24.994141, -0.534180)", state[3940])
	}
	for f := 3941; f <= 3958; f++ {
		if s := state[f]; s == nil {
			t.Errorf("no record of frame %d", f)
		} else if s.Parent != nil || s.Flags&world.PulledFlag == 0 {
			t.Errorf("frame %d of the dive: the record names parent %#x (flags %#x); the client's own prediction names none",
				f, s.Parent.Entity, s.Flags)
		}
	}
	if s := state[3959]; s == nil || s.Parent == nil || s.Parent.Entity != 0x8000036B {
		t.Errorf("frame 3959, the first step after the flight: parent %+v, want the cart 0x8000036B", state[3959])
	}
}

// His air slam onto the cart of Dorado flies to #431 in the client's own frame of the cart (carrierRows): the turn of the
// cart's record (yaw 16621, tilt -4) as CARTWATCH logged it in check 21 run 23:00, at the record's place on the 1/256 grid
// of the command update's rewind scope. The dive's records from frame 3941 to 3947 are then the client's own predictions
// of run 21:18 (logs/dll-game1-20261102-211745.log, DIVEREC h) to the bit, and so are the even frames to the arrival at
// 3958; with the server's unrounded, yaw-only frame its velocity was 1/1024 m/s off in x and 4/1024 in z in each.
func TestHisAirSlamOntoDoradosCartFlysAtTheClientsFrame(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort, cart = guidname.MapDorado, guidname.ModeEscort, 0x8000036B
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, -32768, 16202)
	p.mover.Relocate([3]float64{6.018, 10.676, 6.165})
	off := int(p.lastCommand.Frame) - 3918
	a.press(p, 0, 0, 20, -32768, 16202)

	frame, ok := p.bodyScript.World.EntityFrame(cart)
	if !ok || frame.Rows == nil {
		t.Fatalf("the cart's frame %+v (known %v) has no rows", frame, ok)
	}
	want := [16]uint32{ // CARTWATCH's rows 0..2; row 3 the record's place 6163 -222 6313 /1024 on the 1/256 grid
		0xBCBA1F40, 0, 0xBF7FEF13, 0x39C90FDA,
		0xB9C90290, 0x3F7FFFFF, 0x37122E70, 0xB9490CA8,
		0x3F7FEF11, 0x39C90FDA, 0xBCBA1F40, 0xBF82E87D,
		0x40C0A000, 0xBE5C0000, 0x40C54000, 0,
	}
	for i, w := range want {
		if got := math.Float32bits(frame.Rows[i/4][i%4]); got != w {
			t.Errorf("the cart's frame, row %d lane %d: %08X, the client's %08X", i/4, i%4, got, w)
		}
	}

	slamTo2118Point(a, p)
	// DIVEREC h, velocity then place: the client's first prediction of each frame. It predicts a frame again in the next
	// update, from the server's record when that differed (the run's server's did from 3947 on), so the second ones of
	// 3948 on, and the first ones of the odd frames after them, are the server's chain, not the client's. 3958 is the
	// arrival (st 1 4): no parent yet, the world place (the parent in its second prediction came from the run's server).
	client := map[int][6]uint32{
		3941: {0x3A800000, 0xC1C7F400, 0xBF088000, 0x40C09000, 0x410D8C00, 0x40C4B800},
		3942: {0x3A800000, 0xC1C7F400, 0xBF084000, 0x40C09000, 0x41072400, 0x40C47000},
		3943: {0x3A800000, 0xC1C7F400, 0xBF080000, 0x40C09000, 0x4100BC00, 0x40C42800},
		3944: {0x3A800000, 0xC1C7F400, 0xBF078000, 0x40C09000, 0x40F4A800, 0x40C3E000},
		3945: {0x3A800000, 0xC1C7F400, 0xBF074000, 0x40C09000, 0x40E7D800, 0x40C39800},
		3946: {0x3A800000, 0xC1C7F400, 0xBF06C000, 0x40C09000, 0x40DB0800, 0x40C35000},
		3947: {0x3A800000, 0xC1C7F400, 0xBF064000, 0x40C09000, 0x40CE3800, 0x40C30800},
		3948: {0x3A800000, 0xC1C7F400, 0xBF058000, 0x40C09000, 0x40C16800, 0x40C2C000},
		3950: {0x3B000000, 0xC1C7F400, 0xBF05C000, 0x40C09000, 0x40A7C800, 0x40C23800},
		3952: {0x3B400000, 0xC1C7F400, 0xBF064000, 0x40C09000, 0x408E2800, 0x40C1B000},
		3954: {0x3B800000, 0xC1C7F400, 0xBF070000, 0x40C09000, 0x40691000, 0x40C12800},
		3956: {0x3C200000, 0xC1C7F400, 0xBF0A8000, 0x40C09000, 0x4035D000, 0x40C0A000},
		3958: {0, 0, 0, 0x40C09000, 0x402B5000, 0x40C08800},
	}
	grid := func(v float64) uint32 { return math.Float32bits(float32(math.RoundToEven(v*1024) / 1024)) }
	seen := 0
	for _, s := range p.mover.History() {
		w, ok := client[s.Frame-off]
		if !ok {
			continue
		}
		seen++
		m := correction.Movement(s)
		got := [6]uint32{grid(m.Velocity[0]), grid(m.Velocity[1]), grid(m.Velocity[2]), grid(m.Position[0]), grid(m.Position[1]), grid(m.Position[2])}
		if got != w || m.Flags&world.PulledFlag == 0 || m.Parent != nil {
			t.Errorf("frame %d: velocity and place %08X (flags %#x), the client's %08X", s.Frame-off, got, m.Flags, w)
		}
	}
	if seen != len(client) {
		t.Errorf("%d of the dive's %d records", seen, len(client))
	}
}

// With the game installed: the landing of the first cart slam of check 21's run of 2026-11-03 02:54 (frame 4128), the
// dive flying to the server's #431 of that run (3E105D70 404C622A 3B28BE5B) from its first update on, as the client's
// did after the server's point arrived. Its records of the landing frame and the two after (4147-4149) are the client's
// own predictions of them (DIVEREC h, from the server's record of 4146, which the bench gives): the place in the cart's
// node-2 frame (3E170000 40088000 3B400000), the spring (3F493C00, 3F450800, 3F41E400: 25758, 25220 and 24818 steps of
// 1/32768) and its speed (C07B3000, C07AE000, C03C2000). The body lands on the cart where the client poses it
// (match.solid.buildStepped) and its place goes on the grid in that frame (mover.onParentGrid). Before: the server's
// 3E180000, 25767 steps and C07CA000 at the landing, 1/1024 m lower from the next frame on (40087000).
func TestHisAirSlamOntoDoradosCartLandsAsTheClientDoes(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort, cart = guidname.MapDorado, guidname.ModeEscort, 0x8000036B
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, -32768, 16202)
	p.mover.Relocate([3]float64{6.018, 10.676, 6.165})
	unpin := pinDivePoint(p, [3]uint32{0x3E105D70, 0x404C622A, 0x3B28BE5B})
	for i := 0; i < 21+30; i++ {
		buttons := 0
		if i >= 21 && i < 27 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -32768, 16202)
	}
	unpin()
	grid := func(v float64) uint32 { return math.Float32bits(float32(math.RoundToEven(v*1024) / 1024)) }
	var landing []*world.Movement
	for _, s := range p.mover.History() {
		if m := correction.Movement(s); m.Parent != nil && m.Parent.Entity == cart {
			landing = append(landing, m)
		}
	}
	client := []struct {
		place  [3]uint32
		spring int
		speed  uint32
	}{
		{[3]uint32{0x3E170000, 0x40088000, 0x3B400000}, 25758, 0xC07B3000},
		{[3]uint32{0x3E170000, 0x40088000, 0x3B400000}, 25220, 0xC07AE000},
		{[3]uint32{0x3E170000, 0x40088000, 0x3B400000}, 24818, 0xC03C2000},
	}
	if len(landing) < len(client) {
		t.Fatalf("%d records on the cart after the dive, want %d or more", len(landing), len(client))
	}
	for k, c := range client {
		m := landing[k]
		place := [3]uint32{grid(m.Position[0]), grid(m.Position[1]), grid(m.Position[2])}
		if place != c.place || m.Spring != [2]int{c.spring, c.spring} || grid(m.SpringSpeed) != c.speed {
			t.Errorf("record %d on the cart: place %08X, spring %v, its speed %08X; the client's %08X, %d, %08X", k, place,
				m.Spring, grid(m.SpringSpeed), c.place, c.spring, c.speed)
		}
	}
}

// With the game installed: the spring of the first cart slam of check 21's run of 2026-11-03 04:06 (frame 4068: put at
// (6.018, 10.676, 6.165), the press after 21 frames of fall) runs on through the change of parent at the landing. The
// client's own predictions of the landing frame and the four after (DIVEREC h, frames 4087-4091, the dive's frames +19 to
// +23) have the spring 3F493C00 3F450800 3F41E400 3F3FCC00 3F3E7E00 (25758 25220 24818 24550 24383 steps of 1/32768) and
// its speed C07B3000 C07AE000 C03C1000 BFFB2000 BF9DA000; the client's change of parent writes no spring.
// Before: the server cleared it three ticks after the change (mover.SpringZeroAfter), its record of +22 at rest (24145,
// speed 0), a comp59 reset in every cart slam.
func TestHisAirSlamOntoDoradosCartKeepsItsSpringAsTheClientDoes(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort, cart = guidname.MapDorado, guidname.ModeEscort, 0x8000036B
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, -32768, 16202)
	p.mover.Relocate([3]float64{6.018, 10.676, 6.165})
	dive := -1
	for i := 0; i < 21+30; i++ {
		buttons := 0
		if i >= 21 && i < 27 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -32768, 16202)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if s := inst.State(9); dive < 0 && inst.Graph.Index == 0xB27 && s != nil && s.Active {
				dive = int(p.lastCommand.Frame)
			}
		}
	}
	client := map[int]struct {
		spring int
		speed  uint32
	}{19: {25758, 0xC07B3000}, 20: {25220, 0xC07AE000}, 21: {24818, 0xC03C1000}, 22: {24550, 0xBFFB2000}, 23: {24383, 0xBF9DA000}}
	grid := func(v float64) uint32 { return math.Float32bits(float32(math.RoundToEven(v*1024) / 1024)) }
	seen := 0
	for _, s := range p.mover.History() {
		c, ok := client[s.Frame-dive]
		if !ok {
			continue
		}
		seen++
		m := correction.Movement(s)
		if m.Parent == nil || m.Parent.Entity != cart || m.Spring != [2]int{c.spring, c.spring} || grid(m.SpringSpeed) != c.speed {
			t.Errorf("the dive's frame +%d: parent %+v, spring %v, its speed %08X; the client's the cart, %d, %08X", s.Frame-dive,
				m.Parent, m.Spring, grid(m.SpringSpeed), c.spring, c.speed)
		}
	}
	if dive < 0 || seen != len(client) {
		t.Fatalf("dive at %d, %d of the %d records", dive, seen, len(client))
	}
}

// With the game installed: Doomfist's air slam at Dorado's shut door 986 lands as the client's own step lands it, against
// the door where the client draws it from its record: the record's place on the 1/1024 grid and the record's turn
// (solid.moveObstacles), not the map's place and turn. MEASURED (check 21 run 2026-11-03 02:54,
// logs/dll-game1-20261103-025411.log, DIVEREC h: the client's first prediction of each frame; the chain before +21 is the
// server's record bit for bit): the dives of frames 6114 and 7408 (20 frames of fall) and 6760 (21), numbered from the
// dive's first record. With the map's place and turn the server's records were the run's r lines: velocity z 3FA1C000 at
// +21, the touching flag off at +23 and place z 4202D700 at +27, a comp59 reset each. Skipped where the game is
// not.
// The run did not log its #431: each dive flies to a pinned point (pinDivePoint). The 21 frame one is the face runs' client point
// (FINDORIG, TestHisAirSlamAtDoradosDoorsFaceFindsTheClientsPoint), which the bench's finder gives. The 20 frame one is y 412F267E,
// the run's server's point: that server was glorp-doom, whose finder gave y one ulp over the client's search after 20 frames of fall
// (412F267E against FINDORIG's 412F267D, glorp's KNOWN-GAPS w18 fit), and the client's dive flies to the server's #431. Its records
// match it to the bit; with 412F267D, this bench's finder's and the client's search's, the fall at +22 is C0168234 against C016813A.
func TestHisAirSlamAtDoradosDoorLandsAsTheClientsStepDoes(t *testing.T) {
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
	type record struct {
		touching bool
		vel      [3]uint32
		fall     uint32 // the fall's up part, unrounded
		pos      [3]uint32
	}
	land := func(vel, pos [3]uint32, fall uint32) record { return record{true, vel, fall, pos} }
	rest := func(x, y, z uint32) record { return record{true, [3]uint32{}, 0x80000000, [3]uint32{x, y, z}} } // vel 0, fall -0
	for _, c := range []struct {
		fall  int
		point [3]uint32      // the dive's #431
		want  map[int]record // by the frame after the dive's first record
	}{
		{20, [3]uint32{0x431943E3, 0x412F267E, 0x42029366}, map[int]record{ // 6136..6142, the same in 7430..7436
			21: land([3]uint32{0x3E440000, 0xC14E8800, 0x3FA1E000}, [3]uint32{0x43197E80, 0x412FE800, 0x4202D100}, 0xC0B9F783),
			22: land([3]uint32{0x3D280000, 0xC0168000, 0x3E540000}, [3]uint32{0x43197EC0, 0x412F4C00, 0x4202D400}, 0xC016813A),
			23: rest(0x43197EC0, 0x412F4C00, 0x4202D400),
			24: rest(0x43197F40, 0x41302800, 0x4202D500),
			25: rest(0x43198000, 0x412E9000, 0x4202D600),
			26: rest(0x43198080, 0x412E9000, 0x4202D700),
			27: rest(0x43198100, 0x412E8C00, 0x4202D800),
		}},
		{21, [3]uint32{0x431944DA, 0x412F2415, 0x42029441}, map[int]record{ // 6782..6788
			21: land([3]uint32{0x3E3A0000, 0xC14ADC00, 0x3FA1E000}, [3]uint32{0x43197EC0, 0x412F6800, 0x4202D400}, 0xC0C297AD),
			22: land([3]uint32{0x3C500000, 0xBEE30000, 0x3CA80000}, [3]uint32{0x43197EC0, 0x412F4C00, 0x4202D400}, 0xBEE33744),
			23: rest(0x43197EC0, 0x412F4C00, 0x4202D400),
			24: rest(0x43197F40, 0x41302800, 0x4202D500),
			25: rest(0x43198000, 0x412E9000, 0x4202D600),
			26: rest(0x43198080, 0x412E9000, 0x4202D700),
			27: rest(0x43198100, 0x412E8C00, 0x4202D800),
		}},
	} {
		a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
		p := a.join(1, "Doom", 0)
		a.spawn(p)
		a.pickBody(p, guidname.HeroDoomfist)
		a.press(p, 0, 0, 70, -18650, 4998)
		p.mover.Relocate([3]float64{160.5, 16.85, 34.22})
		unpin := pinDivePoint(p, c.point)
		got := map[int]record{}
		first := -1
		for i := 0; i < c.fall+36; i++ {
			buttons := 0
			if i >= c.fall && i < c.fall+6 {
				buttons = doomSlam
			}
			a.press(p, buttons, 1, 1, -18650, 4998)
			for _, s := range p.mover.History() {
				m := correction.Movement(s)
				if first < 0 && m.Pull != nil { // a held MoveTo: the record's 0x10 flag (world.PulledFlag) is written from its block
					first = s.Frame
				}
				if first >= 0 {
					grid := func(v [3]float64) (out [3]uint32) {
						for k := range v {
							out[k] = math.Float32bits(float32(math.RoundToEven(v[k]*1024) / 1024))
						}
						return out
					}
					got[s.Frame-first] = record{s.Flags&mover.Touching != 0, grid(m.Velocity), math.Float32bits(float32(m.Fall)), grid(m.Position)}
				}
			}
		}
		unpin()
		for k := 21; k <= 27; k++ {
			if got[k] != c.want[k] {
				g, w := got[k], c.want[k]
				t.Errorf("%d frames of fall, the dive's record +%d: touching %v velocity %08X fall %08X place %08X, the client's %v %08X %08X %08X",
					c.fall, k, g.touching, g.vel, g.fall, g.pos, w.touching, w.vel, w.fall, w.pos)
			}
		}
	}
}

// With the game installed: Doomfist standing still on Dorado's cart (run 2026-11-03 12:39, the second ride of check 22,
// logs dll-game1-20261103-123951.log and commands-20261103-124001.jsonl). Each case is one of his client's own
// predictions of a frame (DIVEREC h) from the server's record of the frame before, which it had been reset to: the place
// in the cart's node-2 frame, the spring's steps of 1/32768 and its speed. The cart is posed from the server's records
// of it as the client had them (1/1024 places, three angles; the record of tick T went out with frame T and the frame
// running T + 4 is carried on it), and the record before the reset is stepped first, as the client's step before it
// was, for its lead (mover.carrierLead). Four steps on the climbs, one on the flat and one on the descent.
// Before: the server's probe started at the carried feet and its step put the feet on the deck where the client's
// probe, a step's carry on, met it higher on a climb (the server's springs 24145 at rest against the client's 24123,
// 24106, 24100, 24107, 24124 and 24126).
// On main the rider's state goes in by mover.Impose, the cart's frame now and a tick before is the test's records (carrier), and
// its ring is those records, which carrierAtFunc samples for the lead.
func TestARiderOnACartClimbingProbesWhereTheCartTakesHim(t *testing.T) {
	game := installedGamePathFile(t)
	lib, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), game, testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dorado, escort, cart = guidname.MapDorado, guidname.ModeEscort, 0x8000036B
	found, ok := testDeps(t).Maps.Find(dorado, escort, "", false, []int{6, 6})
	mode := uint64(escort)
	if !ok || lib.WorldFor(dorado, found.Name, true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	a := newBenchWith(t, found, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 60, -32768, 16202) // main: long enough to stand at rest (his springs are the rest state imposed below)
	ci := -1
	for i := range a.m.solids {
		if a.m.solids[i].carries && a.m.solids[i].runner != nil && a.m.solids[i].object.Entity() == cart {
			ci = i
		}
	}
	if ci < 0 {
		t.Fatal("no cart")
	}
	s := &a.m.solids[ci]
	type record struct{ x, y, z, yaw, tilt int } // the place in 1/1024 m, the angles in 1/65536 turn
	cases := []struct {
		frame      int
		extra, yaw int
		local      [3]int // 1/1024 m in the node-2 frame
		after      [3]int
		spring     int
		speed      int       // 1/1024 m/s
		ring       [4]record // the records of ticks frame-7 .. frame-4
	}{
		{9204, 54, -32764, [3]int{137, 2201, -1802}, [3]int{137, 2204, -1802}, 24123, 55, [4]record{
			{10332, -220, 6219, 16702, -944}, {10358, -218, 6218, 16703, -952}, {10384, -216, 6217, 16705, -961}, {10409, -213, 6216, 16706, -970}}},
		{9382, 55, -32764, [3]int{137, 2201, -1802}, [3]int{137, 2207, -1801}, 24106, 96, [4]record{
			{14791, 457, 6044, 16838, -1744}, {14816, 461, 6043, 16837, -1739}, {14841, 466, 6042, 16837, -1733}, {14866, 470, 6041, 16836, -1727}}},
		{10280, 52, -32707, [3]int{250, 2201, -1650}, [3]int{250, 2208, -1648}, 24100, 112, [4]record{
			{28712, 2156, -4507, -32707, -3071}, {28712, 2163, -4531, -32706, -3071}, {28712, 2171, -4556, -32705, -3070}, {28712, 2178, -4580, -32704, -3070}}},
		{10414, 52, -32707, [3]int{250, 2201, -1650}, [3]int{250, 2207, -1649}, 24107, 95, [4]record{
			{28686, 3083, -7806, -32715, -2535}, {28686, 3089, -7831, -32716, -2530}, {28686, 3096, -7857, -32717, -2525}, {28685, 3102, -7882, -32718, -2521}}},
		{9492, 54, -32764, [3]int{137, 2201, -1802}, [3]int{137, 2204, -1802}, 24124, 53, [4]record{
			{17615, 803, 5933, 16730, -739}, {17640, 805, 5932, 16709, -731}, {17666, 807, 5931, 16689, -723}, {17691, 809, 5930, 16670, -715}}},
		{10104, 52, -32707, [3]int{250, 2201, -1650}, [3]int{250, 2204, -1649}, 24126, 47, [4]record{
			{28678, 853, -215, 32629, -1903}, {28679, 858, -239, 32626, -1933}, {28679, 863, -265, 32624, -1964}, {28679, 868, -290, 32622, -1994}}},
	}
	grid := func(v [3]int) [3]float64 {
		return [3]float64{float64(v[0]) / 1024, float64(v[1]) / 1024, float64(v[2]) / 1024}
	}
	seconds := float64(p.quanta) / 1e6
	rest := p.mover.Snapshot(0)
	if rest.Spring != [2]int{24145, 24145} {
		t.Fatalf("standing, his springs are %v, want 24145 at rest", rest.Spring)
	}
	spring, spring2, _ := p.mover.Springs()
	for _, c := range cases {
		var records [4]world.Movement
		s.ring = s.ring[:0]
		for k, r := range c.ring {
			records[k] = world.Movement{Position: grid([3]int{r.x, r.y, r.z}), Yaw: r.yaw, Tilt: r.tilt}
			s.ring = append(s.ring, ringEntry{c.frame - 7 + k, records[k]})
		}
		now := 0 // the record the frame stepped is carried on
		// main: the cart as his client has it from those records (steppedPose), a tick before from the record before
		carrier := func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			if entity != cart {
				return a.m.carrierPose(entity, node, before)
			}
			k := now
			if before {
				k--
			}
			at, rotation := s.steppedPose(records[k])
			frames := s.nodeFrames()
			return nodeFramePose(at, rotation, s.object.Scale, frames[node], node != 0 && frames != nil && frames[node] != (props.Frame{}))
		}
		p.mover.SetCarrier(carrier)
		p.mover.SetCarrierAt(a.m.carrierAtFunc(p.quanta))
		for _, frame := range []int{c.frame - 1, c.frame} {
			now = len(records) - 1 - (c.frame - frame)
			s.buildStepped(records[now], ci)
			s.stamp, s.stamped = a.m.clock(), true
			p.mover.Impose(mover.ClientState{Flags: rest.Flags, Parent: cart, Sub: 2, Place: grid(c.local), Spring: spring, Spring2: spring2})
			p.mover.Step(commands.Command{Frame: uint32(frame), Yaw: c.yaw, Pitch: 16202, Extra: c.extra,
				Subframe: commands.NoSubframe}, seconds, a.m.tick)
		}
		got := p.mover.Snapshot(c.frame)
		if got.Parent != cart || got.Local != grid(c.after) || got.Spring[0] != c.spring || got.SpringSpeed != float64(c.speed)/1024 {
			t.Errorf("frame %d: parent %#x, place %v, spring %d, its speed %v; the client's %v, %d, %v", c.frame, got.Parent,
				got.Local, got.Spring[0], got.SpringSpeed, grid(c.after), c.spring, float64(c.speed)/1024)
		}
	}
}

// With the game installed: the door slam of TestHisAirSlamAtDoradosDoorStopsWhereTheClientsDoes after a slam onto the cart, as
// check 21 plays them (tools/autotest/doomfist/slam-object.txt). The cart's slam leaves #1883 its entity; the door's point is on
// the map's floor, so the aim gives #1883 the invalid entity
// and the dive flies to the point in the world. Before (game run 2026-11-11 16:36, replayed headless): #1883 still named the cart, the dive took
// the door's point (153.28, 10.95, 32.64) in the cart's frame and flew 1.5 s to (146.57, 20.99), client and server alike.
// Skipped where the game is not.
func TestHisAirSlamAtDoradosDoorAfterACartSlamStopsAtTheDoor(t *testing.T) {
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
	p := a.join(1, "Doom", 0)
	a.spawn(p)
	a.pickBody(p, guidname.HeroDoomfist)
	a.press(p, 0, 0, 70, 0, 0)
	carrier := func() expr.Value {
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xB27 {
				return inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 1883, "m_global": 0}, nil)
			}
		}
		return nil
	}
	// the cart: 8 m over its top, 20 frames of fall, the slam straight down
	p.mover.Relocate([3]float64{6.018, 10.676, 6.165})
	for i := 0; i < 600; i++ {
		buttons := 0
		if i >= 20 && i < 26 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -32768, 16202)
	}
	if c, ok := carrier().(expr.Entity); !ok || !expr.ValidEntity(c.ID) {
		t.Fatalf("after the cart's slam #1883 is %v, want the cart", carrier())
	}
	p.mover.Relocate([3]float64{160.5, 16.85, 34.22})
	for i := 0; i < 150; i++ {
		buttons := 0
		if i >= 20 && i < 26 {
			buttons = doomSlam
		}
		a.press(p, buttons, 1, 1, -18650, 4998)
	}
	if c := carrier(); c != (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("after the door's slam #1883 is %#v, want the invalid entity", c)
	}
	if at := p.mover.Position; math.Abs(at[0]-153.497) > 0.05 || math.Abs(at[2]-32.716) > 0.05 {
		t.Errorf("he landed at %v, want the door's stop (153.497, 32.716)", at)
	}
}

// The graph data says how much of a carrier's speed a body on it takes over: 0.15 on Volskaya's conveyor (0x3CD8), all on its other platforms.
func TestVolskayasConveyorGivesABodyAShareOfItsSpeed(t *testing.T) {
	t.Parallel()
	const conveyor, platform = 0x0400000000003CD8, 0x0400000000000516
	game, ok := testDeps(t).Maps.Find(guidname.MapVolskayaIndustries, guidname.ModeAssault, "Assault", false, []int{6, 6})
	if !ok {
		t.Skip("no Volskaya in the map list")
	}
	library := gameModels(t)
	a := newBenchWith(t, game, serverOnly(func(d *Deps) { d.Collision = library }))
	a.join(1, "a", 0)
	a.run(0.2)
	found := map[uint64]float64{}
	for i := range a.m.solids {
		o := a.m.solids[i].object
		found[o.Definition] = a.m.inheritedShare(o.Entity())
	}
	if len(found) == 0 {
		t.Fatal("no object of the map has shapes")
	}
	if found[conveyor] != 0.15 || found[platform] != 1 {
		t.Errorf("the conveyor gives %v and a platform %v of its speed, want 0.15 and 1", found[conveyor], found[platform])
	}
}
