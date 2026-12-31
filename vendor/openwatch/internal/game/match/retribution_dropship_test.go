// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Catches (live: the ship appears in place, the server's solid 73 m from it, the marker elsewhere): the client's records fly the
// ship along its landing clip's root to the marker, its shapes go with it, the clip reaches the client, 0x146E's #16228 (the world
// marker) is on the ship, not at the placement, and the lift-off moves it away.
func TestARetributionDropshipFliesInUnderItsMarkerAndLifts(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Placeable == 1802 {
			ship = r
		}
	}
	if ship == nil {
		t.Fatal("no dropship object (placeable 1802)")
	}
	// the bench has no install's shapes: a floor of the ship's own, 10 m across, 1 m above its origin
	soup := collision.SoupMesh([]collision.Triangle9{{-5, 1, -5, 5, 1, 5, 5, 1, -5}, {-5, 1, -5, -5, 1, 5, 5, 1, 5}},
		[]uint16{collision.Kept, collision.Kept}, []uint16{0, 0})
	floor := props.Shape{Kind: props.Mesh}
	for _, v := range soup.Vertices {
		floor.Vertices = append(floor.Vertices, props.Vec(v))
	}
	for _, r := range soup.Records() {
		floor.Records = append(floor.Records, props.Record{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface})
	}
	number := len(a.m.solids)
	s := solid{object: a.m.byID[ship.Entity()], shapes: []props.Shape{floor}, runner: ship, carries: true}
	s.build(s.object.Position, yawOf(s.object.Rotation), number)
	a.m.solids = append(a.m.solids, s)

	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	copyOf := dec.NewClientBody([]int{0x146E})
	read, clip := 0, 0
	var last [3]float64
	var record world.Movement
	var flight [][3]float64
	a.onTick = func() {
		box := a.boxes[p]
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if st, ok := u.Stream.(interface{ Arrived(int) }); ok {
				st.Arrived(u.ChunkLast)
			}
			if u.Entity != ship.Entity() || u.Chunk == nil {
				continue
			}
			raw, _ := u.Chunk.Bytes()
			frame, err := copyOf.Apply(raw, u.Chunk.Len())
			if err != nil {
				t.Fatalf("the client cannot read the dropship's chunk: %v", err)
			}
			for _, item := range frame.Instances {
				if st, ok := item.States[dropshipLandingState]; ok && st.Active && st.Payload["clip"] == true {
					clip++
				}
			}
		}
	}
	follow := func(seconds float64) {
		for end := a.now + seconds; a.now < end; {
			a.live(0.05, p)
			for _, u := range a.m.RemoteMovements(p) {
				if u.Entity == ship.Entity() && u.Movement != nil {
					last, record = u.Movement.Position, *u.Movement
					flight = append(flight, last)
				}
			}
		}
	}
	a.runToPlay()
	follow(3)
	placed := a.m.byID[ship.Entity()].Position
	if unitDist(last, placed) > 0.1 {
		t.Fatalf("before its landing the ship's record is at %v, want its placement %v", last, placed)
	}
	ship.Comp.SendMessage(guidname.MessageDropshipFlyIn, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	flight = nil
	follow(1)
	start := [3]float64{archives.DropshipOrigin[0] - 114.677, archives.DropshipOrigin[1] + 30.335, archives.DropshipOrigin[2] - 2.09}
	if len(flight) < 10 || unitDist(flight[0], start) > 8 {
		t.Fatalf("the flight's first record of %d is at %v, want about %v", len(flight), flight[0], start)
	}
	if yaw := math.Abs(float64(record.Yaw) - 16384); yaw > 100 { // DATA: the main motion's m_orientation, 90 degrees till 6.6 s
		t.Fatalf("in flight the ship's record is turned %d units, want 16384: its nose along its way", record.Yaw)
	}
	if len(a.m.solidsFor(ship.Position, 1, 0)) == 0 {
		t.Fatalf("in flight no shape of the ship is near it at %v", ship.Position)
	}
	if unitDist(last, ship.Position) > 3 {
		t.Fatalf("in flight the record %v is not the ship's place %v", last, ship.Position)
	}
	marker := func(want [3]float64) {
		t.Helper()
		got, ok := copyOf.Vars[[2]int{1, 16228}].(expr.Vec3)
		if !ok || unitDist([3]float64{got.X, got.Y, got.Z}, want) > 5 {
			t.Fatalf("the marker's #16228 on the client is %v, want it on the ship at %v", copyOf.Vars[[2]int{1, 16228}], want)
		}
	}
	marker(last)
	follow(16.5)
	if clip == 0 {
		t.Fatal("the landing clip never reached the client")
	}
	marker(archives.DropshipOrigin)
	if unitDist(last, archives.DropshipOrigin) > 0.1 {
		t.Fatalf("the landed ship's record is at %v, want %v", last, archives.DropshipOrigin)
	}
	cabin := [3]float64{archives.DropshipOrigin[0], archives.DropshipOrigin[1] + 1, archives.DropshipOrigin[2]}
	if len(a.m.solidsFor(cabin, 0.5, 0)) == 0 {
		t.Fatalf("no shape of the landed ship at its floor %v (the solid at %v)", cabin, a.m.solids[number].at)
	}
	if len(a.m.solidsFor(placed, 20, 0)) != 0 {
		t.Fatal("the ship's shapes are still at its placement")
	}
	ship.Comp.SendMessage(guidname.MessageDropshipLiftOff, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	follow(5)
	if unitDist(last, archives.DropshipOrigin) < 3 {
		t.Fatalf("five seconds into the lift-off the ship's record is at %v", last)
	}
	if record.Yaw > -2000 || record.Tilt == 0 || record.Roll == 0 {
		t.Fatalf("five seconds into the lift-off the ship's record is turned %d %d %d, want it turning and banked", record.Yaw, record.Tilt, record.Roll)
	}
	if want := uint32(guidname.AnimDropshipLiftOff & 0xFFFFFFFF); record.Pose.Alias != want {
		t.Fatalf("the lift-off's record names the clip %X in its first layer, want %X: 0x146E n14's is an additive one", record.Pose.Alias, want)
	}
}

// Catches (live: the end board's columns empty on main; the port dropped round 48's fields 0-4): at the end each client has, of
// every player, components 29, 44 (his body, which it has) and 64 with the mode's stats and his numbers, in the pairs (fields
// 0-4) and in the cells' slots, values and medals (fields 5.., 21.., 37..).
func TestARetributionEachClientEndsWithEveryPlayersRow(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(1, p, q)
	list := a.m.deps.Stats.PlayerStats(a.m.maps.ModeGUID)
	if len(list) != 3 {
		t.Fatalf("the mission's board lists %d stats", len(list))
	}
	players := []*Player{p, q}
	for n, o := range players {
		for i, e := range list {
			o.Stats().Add(e.Stat, float64(10*(n+1)+i))
		}
	}
	a.m.endByRules(a.now)
	a.live(2, p, q)
	for _, viewer := range players {
		for _, o := range players {
			comps, fields, current, body, rowTheme := map[int]bool{}, map[int]any{}, uint32(0), false, uint64(0)
			for _, e := range a.boxes[viewer].entities {
				if e.Op == world.OpCreate && e.Entity == o.body {
					body = true
				}
				if e.Entity != o.entity || e.Build == nil || (e.Op != world.OpCreate && e.Op != world.OpUpdate) {
					continue
				}
				rec, err := e.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				for index, values := range readRecord(t, rec, e.Op == world.OpCreate) {
					comps[index] = true
					if v, ok := values[0]; ok && index == 44 {
						current = uint32(v.(uint64))
					}
					if v, ok := values[4]; ok && index == 75 {
						rowTheme = v.(uint64)
					}
					if index == 64 {
						for k, v := range values {
							fields[k] = v
						}
					}
				}
			}
			if want := uint64(o.skin.Theme); want == 0 || rowTheme != want { // live: the client's snapshot keeps no row without component 75 +240
				t.Fatalf("%s's copy of %s: component 75 field 4 is %X, want the skin theme %X", viewer.name, o.name, rowTheme, want)
			}
			if !comps[29] || !comps[64] || current != o.body || !body {
				t.Fatalf("%s's copy of %s: components %v, 44 names %08X (body %08X, made %v)", viewer.name, o.name, comps, current, o.body, body)
			}
			for i, e := range list {
				number := float32(o.stats.Value(e.Stat))
				if want := (world.StatPair{Stat: e.Stat, Value: number}); fields[i] != want {
					t.Errorf("%s's copy of %s: pair %d is %v, want %v", viewer.name, o.name, i, fields[i], want)
				}
				if fields[5+i] != e.Stat {
					t.Errorf("%s's copy of %s: slot %d is %v, want %X", viewer.name, o.name, i, fields[5+i], e.Stat)
				}
				if fields[21+i] != uint64(math.Float32bits(number)) {
					t.Errorf("%s's copy of %s: value %d is %v, want %v", viewer.name, o.name, i, fields[21+i], number)
				}
				if _, has := fields[37+i]; !has {
					t.Errorf("%s's copy of %s: no medal %d", viewer.name, o.name, i)
				}
			}
		}
	}
}

// Catches (live: Biotic Grasp "doesn't lock onto enemies"): held at a Trooper and an Enforcer 8 m off, Moira's beam (0xF76's #375)
// holds the unit from the first ticks on and takes its pools down. The server's side only: what the client predicts is not here.
func TestARetributionMoirasGraspDrainsAMissionUnit(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.pick(p, heroNamed(t, "Moira"))
	a.runToPlay()
	for _, kind := range []uint64{guidname.HeroTrooper, guidname.HeroEnforcer} {
		f := p.mover.Position
		u := a.stormMake(kind, [3]float64{f[0] + 8, f[1], f[2]}, f)
		if u == nil {
			t.Fatalf("no unit of %X", kind)
		}
		a.live(0.5, p)
		v := a.m.combat.VitalsAt(u.ID)
		before := v.Now
		for range 60 {
			at := a.unitFeet(u)
			yaw, pitch, _ := toward(p, [3]float64{at[0], at[1] + 1, at[2]})
			here := p.mover.Position
			p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: btnSecondary, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
			p.mover.Position, p.mover.Velocity = here, [3]float64{}
			a.run(0.016)
		}
		if l := graspTargets(p); len(l) == 0 || expr.ToEntity(l[0]) != u.ID {
			t.Errorf("unit %X (body %08X): the beam holds %v", kind, u.ID, l)
		}
		if v.Now == before {
			t.Errorf("unit %X: its pools stayed at %v", kind, v.Now)
		}
	}
}
