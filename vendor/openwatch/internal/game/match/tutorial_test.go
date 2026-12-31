// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server/servertest"
)

// The tutorial's mode graph 0x13A3 and its step graphs, as the bench runs them.
const (
	tutorialPhaseVar = 0x1721 // TutorialCurrentPhase, the mode entity's: 1 to 5, one step graph each (0xB55 to 0xB59)
	tutorialLookVar  = 0x1790 // the player's body holds it while the guide is in view (0xB40 n249); 0xB55 n272 waits for it
)

// tutorialBench is a tutorial match with one player who has spawned and the mode script on; its voice lines last as the voice
// data says (Athena's first three 3.542, 3.584 and 2.124 s, each with its state's half second after it).
func tutorialBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{1, 0})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBenchWith(t, game, func(d *Deps) {
	})
	p := a.join(1, "A", 0)
	a.spawn(p)
	return a, p
}

// phase is the tutorial's step, 0 before it started.
func (a *bench) phase() int {
	if v := a.m.mode.Comp.EntityVar(tutorialPhaseVar, false); v != nil {
		return expr.Int(v.Value())
	}
	return 0
}

// made is the first made entity of the definition, nil for none.
func (a *bench) made(definition uint64) *expr.Vec3 {
	if a.m.made == nil {
		return nil
	}
	for _, e := range a.m.made.Entities() {
		if e.Definition == definition && !e.Gone() {
			return &e.Position
		}
	}
	return nil
}

// The tutorial plays its own flow: the player is on the mode's one hero with no hero select, no assemble stage and no setup, and
// the mode graph 0x13A3 runs. Its player's body tells it the tutorial began (0x91B n26, 0x1DB), it plays the player's graph 0xB40
// on the body (0xB41 n1), which answers 0x1DC (0xB40 n5), and the tutorial's master 0xB41 sets step 1 and starts the five step
// graphs at once (n40, n68 to n84).
func TestTheTutorialStartsItsStepsFromItsPlayersBody(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	if !p.hasBody || p.hero.GUID != guidname.HeroSoldier76 || p.selectOpen {
		t.Fatalf("the player has a body %v, hero %X, the hero select open %v", p.hasBody, p.hero.GUID, p.selectOpen)
	}
	if a.m.phase != combat.PhasePlaying || !a.m.assembled || assembleCountdown(a.m) {
		t.Fatalf("phase %v, assembled %v, an assemble countdown %v", a.m.phase, a.m.assembled, assembleCountdown(a.m))
	}
	if a.m.mode == nil || a.m.mode.Graph != 0x13A3 {
		t.Fatal("the mode graph 13A3 does not run")
	}
	if p.bodyScript.Comp.Running(0x0B40) == nil {
		t.Fatal("the player's body does not run the tutorial's player graph 0B40")
	}
	for _, step := range []int{0x0B41, 0x0B55, 0x0B56, 0x0B57, 0x0B58, 0x0B59} {
		if a.m.mode.Comp.Running(step) == nil {
			t.Errorf("the mode entity does not run graph %04X", step)
		}
	}
	if got := a.phase(); got != 1 {
		t.Fatalf("the tutorial is at step %d, want 1", got)
	}
}

// Step 1 (0xB55) has Athena speak, then makes the guide 0x350B at the map's placeable tagged 0x16D (n53, n57: placeable 157 at
// (0, 0, -5.3), data/map_markers_174.json), and goes on to step 2 (n525) once the player has looked at the guide (n272).
func TestTheTutorialsFirstStepMakesItsGuideAndEndsWhenThePlayerLooksAtHer(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 25)
	guide := a.made(guidname.EntityTutorialGuide)
	if guide == nil {
		t.Fatal("step 1 made no guide")
	}
	if math.Abs(guide.X) > 0.01 || math.Abs(guide.Z+5.3) > 0.01 {
		t.Fatalf("the guide is at %+v, want the marker tagged 16D at (0, 0, -5.3)", *guide)
	}
	if got := a.phase(); got != 1 {
		t.Fatalf("step %d before the player looked at the guide", got)
	}
	for waited := 0.0; a.phase() == 1; waited += 0.5 {
		if waited > 30 {
			t.Fatal("step 1 did not end 30 s after the player looked at the guide")
		}
		p.bodyScript.Comp.Set(tutorialLookVar, true)
		a.play(p, 0, 0.5)
	}
	if got := a.phase(); got != 2 {
		t.Fatalf("step %d after step 1, want 2", got)
	}
}

// Each step graph waits for its own number (0xB56 n1501 for 2, 0xB57 n1106 for 3, 0xB58 n1663 for 4, 0xB59 n4 for 5). At step 3
// the weapon step makes its target (0x1330 at the placeable tagged 0x2B1) and has the map's AI spawners make the training bots it
// names (STUStatescriptActionStrobeAISpawners, 0xB57 n85 0x1CA9).
func TestTheTutorialsWeaponStepMakesItsTargetAndItsTrainingBots(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 2)
	if len(a.m.bots) != 0 {
		t.Fatalf("%d training bots before the weapon step: the tutorial's spawners wait for its graphs", len(a.m.bots))
	}
	a.m.mode.Comp.Set(tutorialPhaseVar, 3)
	a.play(p, 0, 15)
	target := a.made(guidname.EntityTutorialTarget)
	if target == nil || target.X != expr.F32(-29.3823) {
		t.Fatalf("the weapon step's target is at %v, want the marker tagged 2B1 at x -29.38", target)
	}
	// Athena's lines come first, each for its length (voice data), so the bots come some seconds later.
	for waited := 15.0; len(a.m.bots) == 0; waited++ {
		if waited > 60 {
			t.Fatal("the weapon step had no training bot made in 60 s")
		}
		a.play(p, 0, 1)
	}
}

// The tutorial's swinging doors (graph 0x42; definitions 0x477 and 0x131D have the heroes' movement component) are each sent a
// movement record at the place and turn the map gives them. They had none once they ran as objects (round 2 of the tutorial),
// and the client drew all four at the origin: the intro door's leaf in the middle of the room, the cave doorways empty.
func TestTheTutorialsDoorsAreSentARecordAtTheirPlace(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.run(2)
	want := map[int]bool{114: true, 207: true, 208: true, 226: true}
	for _, u := range a.m.RemoteMovements(p) {
		o, ok := a.m.byID[u.Entity]
		if !ok || u.Movement == nil || !want[o.Placeable] {
			continue
		}
		delete(want, o.Placeable)
		placed := placedMovement(o)
		got := u.Movement
		if movementScale(got) != o.Scale[0] { // 0.625 for the spawn door, 1 for the others (world.Movement.Scale)
			t.Errorf("door %d: the record's scale is %v, want the map's %v", o.Placeable, movementScale(got), o.Scale[0])
		}
		if got.Position != o.Position || got.Yaw != placed.Yaw || got.Tilt != placed.Tilt || got.Roll != placed.Roll {
			t.Errorf("door %d: record at %v turned %d/%d/%d, want %v turned %d/%d/%d", o.Placeable, got.Position, got.Yaw,
				got.Tilt, got.Roll, o.Position, placed.Yaw, placed.Tilt, placed.Roll)
		}
	}
	for placeable := range want {
		t.Errorf("door %d was sent no movement record", placeable)
	}
}

// clientTurn is the rotation the client builds from a movement record's three angles (world.Movement.Tilt: client,
// m[2][1] = -sin(tilt), m[0][1] = sin(roll) cos(tilt), m[2][0] = cos(tilt) sin(yaw)): Ry(yaw) Rx(tilt) Rz(roll), as columns.
func clientTurn(yaw, tilt, roll int) [3][3]float64 {
	rad := func(units int) float64 { return float64(units) * 2 * math.Pi / 65536 }
	sa, ca := math.Sincos(rad(yaw))
	sb, cb := math.Sincos(rad(tilt))
	sc, cc := math.Sincos(rad(roll))
	return [3][3]float64{
		{ca*cc + sa*sb*sc, -ca*sc + sa*sb*cc, sa * cb},
		{cb * sc, cb * cc, -sb},
		{-sa*cc + ca*sb*sc, sa*sc + ca*sb*cc, ca * cb},
	}
}

// quatTurn is the rotation of a quaternion (x y z w).
func quatTurn(q [4]float64) [3][3]float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return [3][3]float64{
		{1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w)},
		{2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w)},
		{2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y)},
	}
}

// The tutorial's doors are turned on the client as the map turns them: the angles of each door's record, put together the way the
// client builds an object's orientation from them, give the rotation of the placeable's quaternion. The intro door 207 (0, 1, 0, ~0)
// and 114 (-1, ~0, ~0, ~0) are half turns, whose angles have no sign to get wrong; 208 and 226 are a quarter turn the other way.
// (A half turn more, tried in round 4 of the doors, was seen live to face them the wrong way.)
func TestTheTutorialsDoorsAreTurnedAsTheMapTurnsThem(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.run(2)
	seen := map[int]bool{}
	for _, u := range a.m.RemoteMovements(p) {
		o, ok := a.m.byID[u.Entity]
		if !ok || u.Movement == nil {
			continue
		}
		seen[o.Placeable] = true
		got, want := clientTurn(u.Movement.Yaw, u.Movement.Tilt, u.Movement.Roll), quatTurn(o.Rotation)
		for i := range got {
			for j := range got[i] {
				if math.Abs(got[i][j]-want[i][j]) > 1e-3 {
					t.Fatalf("object %d: the client's turn %v, the map's %v", o.Placeable, got, want)
				}
			}
		}
	}
	for _, placeable := range []int{114, 207, 208, 226} {
		if !seen[placeable] {
			t.Errorf("door %d was sent no record", placeable)
		}
	}
}

// Every object the server creates on the tutorial map is a placeable create (the client reads the index and an override bit, client
// ) that the client places, turns and scales from the map's own data; one with the movement component (flag V: the intro door
// 207) has the override bit set and its movement state in the create at the map's place and scale (world.CreatePlaceableMoving, s168c:
// without it the client's component, and the body built at the create, start from the base state's scale 1.0), the others none.
func TestTheTutorialsObjectsKeepTheMapsTransform(t *testing.T) {
	t.Parallel()
	a, _ := tutorialBench(t)
	objects := a.m.statics.list
	for _, o := range a.m.byID {
		objects = append(objects, o)
	}
	scaled := false
	for _, o := range objects {
		record, err := a.m.objectCreate(0, uint32(o.Placeable), o)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := record.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		r := bits.NewReader(raw)
		moving := a.m.hasMovement(o)
		if fromMap, index, override := r.Bit(), r.Bits(32), r.Bit(); !fromMap || index != uint64(o.Placeable) || override != moving {
			t.Errorf("object %d: from the map %v, index %d, movement block %v (movement component %v)", o.Placeable, fromMap, index, override, moving)
		}
		if c, err := servertest.ReadCreate(raw); err != nil {
			t.Errorf("object %d: %v", o.Placeable, err)
		} else if moving && (c.Movement == nil || math.Abs(c.Movement.Scale-o.Scale[1]) > 1.0/1024 && o.Scale[1] != 1) {
			t.Errorf("object %d: create state %+v, want the map's scale %v", o.Placeable, c.Movement, o.Scale)
		}
		scaled = scaled || o.Placeable == 207 && o.Scale == [3]float64{0.625, 0.625, 0.625}
	}
	if !scaled {
		t.Error("the intro door 207 is not among the objects at its scale of 0.625")
	}
}

// The swinging door graph 0x42's animations (the clips of definition 0x477 last 15 s; the states play them over the placeable's
// durations): n2 plays the opening (alias 0x11) over OpeningDuration (0x7F0), n3 the closing (alias 0x15) over ClosingDuration
// (0x7F3), or over 0.05 s from its end while SnapClosed (0x838) is set. The client evaluates both from the instance's synced
// variables when the state begins (a remote frame carries no animation time).
const (
	doorOpenAnim, doorCloseAnim  = 2, 3
	doorSnapClosed, doorCloseFor = 0x838, 0x7F3
)

// clientDoor is a door's statescript as its client has it, from the chunks the server sent (decode.ClientBody).
type clientDoor struct {
	body  *decode.ClientBody
	graph *graph.Graph
}

// on reports whether the client has the state at that node position on.
func (d *clientDoor) on(pos int) bool {
	for key := range d.body.On() {
		if d.graph.States[key[1]].Pos == pos {
			return true
		}
	}
	return false
}

// variable is a variable of the door's 0x42 instance on the client.
func (d *clientDoor) variable(id int) expr.Value {
	for key, v := range d.body.Vars {
		if key[0] != 0 && key[1] == id {
			return v
		}
	}
	return nil
}

// Every door of the tutorial reaches its shut pose on its client: at the start the closing animation is on with SnapClosed set (its
// end, the shut pose, at once); after the intro the spawn door 207 is shut by the closing animation over its 5 s, the opening
// animation off; the doors not opened yet stay as they began. (Seen live 2026-10-20: the spawn door's leaf after the intro looked
// part-raised; this pins what the server tells the client, which the client plays.)
func TestTheTutorialsDoorsReachTheirShutPoseOnTheirClient(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	box := a.boxes[p]
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	doors := map[uint32]*clientDoor{}
	for _, placeable := range []int{114, 207, 208, 226} {
		doors[0x80000000|uint32(placeable)] = &clientDoor{dec.NewClientBody([]int{swingDoor}), a.m.deps.Graphs.Graph(swingDoor)}
	}
	read := 0
	apply := func() {
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if stream, ok := u.Stream.(interface{ Arrived(int) }); ok {
				stream.Arrived(u.ChunkLast)
			}
			d := doors[u.Entity]
			if d == nil || u.Chunk == nil {
				continue
			}
			raw, _ := u.Chunk.Bytes()
			if _, err := d.body.Apply(raw, u.Chunk.Len()); err != nil {
				t.Fatalf("the client cannot read door %d's chunk: %v", u.Entity&0xFFFF, err)
			}
		}
	}
	for a.now-1000 < 2 {
		a.play(p, 0, 0.016)
		apply()
	}
	for entity, d := range doors {
		if !d.on(doorCloseAnim) || d.on(doorOpenAnim) || !expr.Truthy(d.variable(doorSnapClosed)) {
			t.Errorf("door %d at the start: closing %v, opening %v, SnapClosed %v; want the snapped close alone", entity&0xFFFF,
				d.on(doorCloseAnim), d.on(doorOpenAnim), d.variable(doorSnapClosed))
		}
	}
	opened := false
	for a.now-1000 < 25 {
		a.play(p, 0, 0.016)
		apply()
		opened = opened || doors[0x80000000|207].on(doorOpenAnim)
	}
	spawn := doors[0x80000000|207]
	if !opened {
		t.Fatal("the spawn door never opened on its client for the intro")
	}
	if !spawn.on(doorCloseAnim) || spawn.on(doorOpenAnim) || expr.Truthy(spawn.variable(doorSnapClosed)) || expr.Int(spawn.variable(doorCloseFor)) != 5 {
		t.Errorf("the spawn door after the intro: closing %v, opening %v, SnapClosed %v, ClosingDuration %v; want the 5 s close alone",
			spawn.on(doorCloseAnim), spawn.on(doorOpenAnim), spawn.variable(doorSnapClosed), spawn.variable(doorCloseFor))
	}
	for _, placeable := range []int{114, 208, 226} {
		if d := doors[0x80000000|uint32(placeable)]; !d.on(doorCloseAnim) || d.on(doorOpenAnim) {
			t.Errorf("door %d left its shut pose before its step", placeable)
		}
	}
}
