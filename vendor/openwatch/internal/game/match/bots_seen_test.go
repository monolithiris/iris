// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
)

// seenBench is a match with the client's record numbers, a viewer of 16 ms ticks and one bot whose create went to the viewer
// at tick 100, standing at x = 0.
func seenBench() (*Match, *Player, *bots.Bot) {
	m := &Match{deps: &Deps{Records: ReadRecordNumbers(clientconst.Default())}, tick: 100}
	p := &Player{quanta: 16000}
	b := &bots.Bot{}
	m.sawCreate(p, b)
	return m, p, b
}

// sendAt queues a movement record of the bot at x for the viewer at the tick.
func sendAt(m *Match, p *Player, b *bots.Bot, tick int, x float64, dead bool) {
	m.tick = tick
	b.Position, b.Dead = [3]float64{x, 0, 0}, dead
	state := &world.Movement{Position: b.Position}
	if dead {
		state.Flags = bots.Dead
	}
	m.sawRecord(p, b, state)
}

// The client poses a bot for the command it steps from the records it was sent, at the command's frame less its view delay
// , between the two records around that time
// , never past the newest; where the server's move met the bot where it stood at the server's tick.
func TestABotIsSeenFromItsRecordsAtTheCommandsViewDelay(t *testing.T) {
	t.Parallel()
	m, p, b := seenBench()
	sendAt(m, p, b, 110, 0, false) // standing: one record
	sendAt(m, p, b, 173, 0, false) // then a record 63 ticks later, and walking from 200 on, a record a tick
	for tick := 200; tick <= 210; tick++ {
		sendAt(m, p, b, tick, float64(tick-200), false)
	}
	for _, c := range []struct {
		frame, extra, subframe int
		want                   float64
	}{
		{210, 0, commands.NoSubframe, 10},    // no delay: the newest record
		{212, 0, commands.NoSubframe, 10},    // past the newest: the newest, never extrapolated
		{210, 32, commands.NoSubframe, 8},    // 32 ms: two ticks back
		{210, 20, commands.NoSubframe, 8.75}, // 20 ms: 1.25 ticks back, between two records
		{210, 24, 0, 7.5},                    // a click at the frame's start: 24 + 16 ms
		{105, 0, commands.NoSubframe, 0},     // before the oldest: the oldest
	} {
		m.tick = 230
		seen, ok := m.botAsSeen(p, b, commands.Command{Frame: uint32(c.frame), Extra: c.extra, Subframe: c.subframe})
		if !ok || math.Abs(seen.at[0]-c.want) > 1e-9 {
			t.Errorf("frame %d, %d ms, subframe %d: the bot at %v (%v), want %v", c.frame, c.extra, c.subframe, seen.at[0], ok, c.want)
		}
	}
	// A record queued in the tick the command runs in goes out after the client predicted it.
	m.tick = 210
	if seen, _ := m.botAsSeen(p, b, commands.Command{Frame: 210, Subframe: commands.NoSubframe}); seen.at[0] != 9 {
		t.Errorf("the record of the tick itself was seen: the bot at %v, want 9", seen.at[0])
	}
}

// Catches: a walking unit posed 1-2 mm from the client for the player's step, so a contact with it replayed the owner's records.
// The step's sample rounds each record to the 1/256 m grid and blends in float32; the records and the client's pose are the
// seen probe's (LIVE 2026-11-07, Practice Range, the unit's records of ticks 2779 and 2780 sampled at 2779.625).
func TestTheStepsSampleTakesTheRecordsOnTheQuarterMillimetreGrid(t *testing.T) {
	t.Parallel()
	ring := []seenRecord{{tick: 2779, at: [3]float64{64454.0 / 1024, 5, 12959.0 / 1024}}, {tick: 2780, at: [3]float64{64507.0 / 1024, 5, 13010.0 / 1024}}}
	pose, _ := sampleRing(ring, 2779.625, ReadRecordNumbers(clientconst.Default()).Whole)
	if want := [3]float64{62.97705078125, 5, 12.68798828125}; pose.at != want {
		t.Errorf("the unit at %v, the client's step had it at %v", pose.at, want)
	}
}

// The sampler does not blend across a break and takes the dead flag from the earlier record but within 0.004 of the later.
func TestTheRecordSamplerBlendsAsTheClientsMovementRing(t *testing.T) {
	t.Parallel()
	whole := ReadRecordNumbers(clientconst.Default()).Whole
	at := func(x float64) [3]float64 { return [3]float64{x, 0, 0} }
	ring := []seenRecord{{tick: 10, at: at(0)}, {tick: 20, at: at(10)}, {tick: 30, at: at(20), breaks: 1}, {tick: 40, at: at(30), breaks: 1, dead: true}}
	for _, c := range []struct {
		t    float64
		want float64
		dead bool
	}{
		{15, 5, false}, {25, 10, false}, {35, 25, false}, {39.99, 30, true}, {45, 30, true},
	} {
		pose, _ := sampleRing(ring, c.t, whole)
		if math.Abs(pose.at[0]-c.want) > 1e-9 || pose.dead != c.dead {
			t.Errorf("at %v: %v dead %v, want %v dead %v", c.t, pose.at[0], pose.dead, c.want, c.dead)
		}
	}
}

// Catches: another player's body an obstacle where the server has it now, the view delay ahead of where the moving player's client
// stops against it, so that every step beside a moving player was a misprediction. A body is where the client's ring of its records
// has it for the command stepped; across a teleport the ring takes the earlier record whole; and a body killed beside the player
// stays solid until the record that says it is dead. After Boi's retribution commit 85981347.
func TestAnotherPlayersBodyStopsThePlayerWhereItsClientPosesIt(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{2, 0}))
	p, q := a.join(1, "A", 0), a.join(2, "B", 0)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, guidname.HeroReaper)
	a.pick(q, guidname.HeroReaper)
	a.run(1)
	x, y, z := q.feet()[0], q.feet()[1], q.feet()[2]
	obstacleX := func(command commands.Command) (float64, bool) {
		for _, o := range a.m.obstaclesFor(p, command) {
			if o.Shape == nil && math.Abs(float64(o.A[2])-z) < 0.01 {
				return float64(o.A[0]), true
			}
		}
		return 0, false
	}
	back := func(frames int) commands.Command {
		return commands.Command{Frame: uint32(a.m.tick - frames), Subframe: commands.NoSubframe}
	}
	tick := func() {
		a.step()
		q.mover.Position, q.mover.Velocity = [3]float64{x, y, z}, [3]float64{}
		q.shownRing = nil // the test moves the body with no command, so its record is built as it stands (shownAt)
		a.m.RemoteMovements(p)
	}
	placed := map[int]float64{} // the record of each tick, on the client's grid
	for range 20 {
		x += 0.1
		tick()
		placed[a.m.tick] = onRecordGrid(q.feet())[0]
	}
	if got, ok := obstacleX(back(5)); !ok || math.Abs(got-placed[a.m.tick-5]) > 0.01 || math.Abs(got-x) < 0.2 {
		t.Errorf("five ticks of view back the body is an obstacle at x %v, its client draws it at %v (the server has it at %v)", got, placed[a.m.tick-5], x)
	}
	if got, ok := obstacleX(back(1)); !ok || math.Abs(got-placed[a.m.tick-1]) > 0.01 {
		t.Errorf("a tick of view back the body is an obstacle at x %v, its client draws it at %v", got, placed[a.m.tick-1])
	}
	// a teleport: the ring's two records have other break counters, so the earlier one stands whole until its time is over
	tick()
	tick()
	from, before := onRecordGrid(q.feet())[0], a.m.tick
	q.mover.Relocate([3]float64{x + 10, y, z})
	q.mover.Discontinue()
	x += 10
	tick()
	tick()
	between := commands.Command{Frame: uint32(before + 1), Extra: q.quanta / 2000, Subframe: commands.NoSubframe} // half a tick after before
	if got, ok := obstacleX(between); !ok || math.Abs(got-from) > 0.01 {
		t.Errorf("between the two sides of a teleport of 10 m the body is an obstacle at x %v (found %v), want the place before it (%v)", got, ok, from)
	}
	// dead: solid until a record says so
	tick()
	tick()
	a.m.combat.Kill(q, nil)
	if _, ok := obstacleX(back(0)); !ok {
		t.Error("the killed body went from the world before its client got the record that says it is dead")
	}
	tick()
	tick()
	if _, ok := obstacleX(back(0)); ok {
		t.Error("the killed body still stops the player after the record that says it is dead")
	}
}

// Catches: the pet another player drives, D.Va's mech among them, an obstacle where the server has it now while its driver's parked
// body has its own record ring: the body the viewer's client stops against is the pet, posed from the pet's records.
func TestADrivenPetStopsThePlayerWhereItsClientPosesIt(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "D.Va"), 0}, sceneHero{"Bravo", tankHero, 0})
	q, p := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && q.handingOver(); i++ {
		s.drive(0.1, actor{q, steady(input{})})
	}
	drive := q.driven()
	if drive == nil {
		t.Fatalf("D.Va's controls never reached the mech (pending %v)", q.pending != nil)
	}
	x, y, z := drive.mover.Position[0], drive.mover.Position[1], drive.mover.Position[2]
	placed := map[int]float64{}
	for range 20 {
		x += 0.1
		s.a.step()
		drive.mover.Position, drive.mover.Velocity = [3]float64{x, y, z}, [3]float64{}
		s.a.m.RemoteMovements(p)
		placed[s.a.m.tick] = onRecordGrid(drive.mover.Position)[0]
	}
	want := placed[s.a.m.tick-5]
	found := false
	for _, o := range s.a.m.obstaclesFor(p, commands.Command{Frame: uint32(s.a.m.tick - 5), Subframe: commands.NoSubframe}) {
		if o.Shape == nil && math.Abs(float64(o.A[2])-z) < 0.01 {
			found = true
			if math.Abs(float64(o.A[0])-want) > 0.01 {
				t.Errorf("five ticks of view back the mech is an obstacle at x %v, its client draws it at %v (the server has it at %v)", o.A[0], want, x)
			}
		}
	}
	if !found {
		t.Error("the mech is no obstacle")
	}
}

// A search the driven pet's script runs in its driver's command is run on the driver's view, the pet itself left where it stands.
func TestADrivenPetsSearchIsRunOnItsDriversView(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "D.Va"), 0}, sceneHero{"Bravo", tankHero, 0})
	q := s.order[0]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && q.handingOver(); i++ {
		s.drive(0.1, actor{q, steady(input{})})
	}
	drive := q.driven()
	if drive == nil {
		t.Fatalf("D.Va's controls never reached the mech (pending %v)", q.pending != nil)
	}
	state := &runtime.State{Inst: &runtime.Instance{Comp: &runtime.Component{Entity: drive.pet.ID}}}
	command := commands.Command{Frame: 500, Subframe: commands.NoSubframe}
	q.lastCommand, q.inCommand = &command, true
	found, _, ok := s.a.m.searchView(state)
	if !ok || found != q {
		t.Fatalf("the mech's search has view %v of %v, want its driver's", ok, found)
	}
	q.EvaluateAsSeen(1, func() {
		if self := s.a.m.seenAt.self; self != drive.pet.ID {
			t.Errorf("the view leaves %08X where it stands, want the mech %08X", self, drive.pet.ID)
		}
	})
	q.inCommand = false
	if _, _, ok := s.a.m.searchView(state); ok {
		t.Error("a view outside a command")
	}
}

// The frames queued in the round trip before a command are still on their way to its client: it predicted the command with the frames
// its acknowledgement shows, and past the newest of them it holds that record. Its view runs only its interpolation (20 ms
// at least) behind the newest frame it got, so a frame that much late leaves it there; the server blended toward a record it never had.
// Catches: live 2026-12-04 (12 players, round trips 50-160 ms), misses within 0.15 m as rewound that a view 1 to 3 ticks older met
// 1057 times and a view as much newer 436 times.
func TestAShotAndAMoveMeetABodyWhereItsClientHeldTheNewestFrameItHad(t *testing.T) {
	deps := &Deps{Records: RecordNumbers{Ring: 64}}
	p := &Player{quanta: 16000}
	m := &Match{deps: deps, players: []*Player{p, {body: 9}}}
	for tick := 100; tick <= 106; tick++ { // walking 1 m a tick, a frame each tick
		m.tick = tick
		m.sawBodyRecord(p, 9, &world.Movement{Position: [3]float64{float64(tick - 100), 0, 0}})
	}
	m.tick = 107 // its datagram comes in now, and its acknowledgement shows the frames up to 102 only
	told, ok := any(m).(interface{ FrameArrived(server.Player, uint32) })
	if !ok {
		t.Fatal("the match is never told which frames reached the client: it blends toward records sent after the client's view")
	}
	told.FrameArrived(p, 102)
	m.recordDatagram(p, []commands.Command{{Frame: 103}}) // it counts from the datagram's commands, whose line records it
	a := arena{m}
	if feet, ok := a.SeenFeet(p, 9, 102.5); !ok || feet[0] != 2 {
		t.Errorf("the shot met the body at %v (%v), want 2: the newest record its client had, held", feet, ok)
	}
	if feet, ok := a.SeenFeet(p, 9, 101.5); !ok || feet[0] != 1.5 {
		t.Errorf("the shot met the body at %v (%v) between two records it had, want 1.5", feet, ok)
	}
	// its turn and stance come from the same records (combat.SeenRecorder)
	if from, to, share, ok := a.SeenRecords(p, 9, 102.5); !ok || from != 102 || to != 102 || share != 0 {
		t.Errorf("held records %d..%d by %v (%v), want 102 whole", from, to, share, ok)
	}
	if from, to, share, ok := a.SeenRecords(p, 9, 101.5); !ok || from != 101 || to != 102 || share != 0.5 {
		t.Errorf("blended records %d..%d by %v (%v), want 101..102 by 0.5", from, to, share, ok)
	}
	// the move's rewind (bodyAsSeen) reads the same ring: frame 103 less 8 ms is tick 102.5
	if seen, ok := m.bodyAsSeen(p, 9, commands.Command{Frame: 103, Extra: 8, Subframe: commands.NoSubframe}); !ok || seen.at[0] != 2 {
		t.Errorf("the move met the body at %v (%v), want 2", seen.at, ok)
	}
	told.FrameArrived(p, 101) // an older acknowledgement takes nothing back
	m.recordDatagram(p, []commands.Command{{Frame: 104}})
	if feet, _ := a.SeenFeet(p, 9, 102.5); feet[0] != 2 {
		t.Errorf("after an older acknowledgement the body is at %v, want 2", feet)
	}
	// Catches: a datagram with no commands (the client's ping probe) leaves no "dg" line, so its acknowledgement counting at once had a
	// rewind between datagrams (a projectile's step) see a newer frame live than in the replay. It counts from the next commands' line.
	told.FrameArrived(p, 104)
	if feet, _ := a.SeenFeet(p, 9, 103.5); feet[0] != 2 {
		t.Errorf("an acknowledgement with no commands moved the body to %v before any line recorded it, want 2", feet)
	}
	m.recordDatagram(p, []commands.Command{{Frame: 105}})
	if feet, _ := a.SeenFeet(p, 9, 103.5); feet[0] != 3.5 {
		t.Errorf("after the next commands the body is at %v, want 3.5", feet)
	}
}

// A frame lost on its way leaves its record out of that client's ring: the client draws a straight line over the gap, and a shot is
// tested on that line. Another viewer's ring keeps the record.
func TestALostFrameLeavesItsRecordOutOfThatClientsRing(t *testing.T) {
	deps := &Deps{Records: RecordNumbers{Ring: 64}}
	p, other := &Player{}, &Player{}
	m := &Match{deps: deps, players: []*Player{p, other, {body: 9}}}
	for _, v := range []*Player{p, other} { // out to x = 1 and back: the middle record is the turn
		for i, x := range []float64{0, 1, 0} {
			m.tick = 100 + i
			m.sawBodyRecord(v, 9, &world.Movement{Position: [3]float64{x, 0, 0}})
		}
	}
	m.tick = 200
	a := arena{m}
	m.frameLost(p, 101)
	if feet, ok := a.SeenFeet(p, 9, 101); !ok || feet[0] != 0 {
		t.Errorf("the client that lost the turn drew %v (%v), want the line over the gap at 0", feet, ok)
	}
	if feet, ok := a.SeenFeet(other, 9, 101); !ok || feet[0] != 1 {
		t.Errorf("the client that got the turn drew %v (%v), want 1", feet, ok)
	}
	if _, ok := a.SeenFeet(p, 8, 101); ok {
		t.Error("a body it has no record of has a place")
	}
}

func TestMovingNPCsKeepTheirClientRecordsUntilUntracked(t *testing.T) {
	viewer, teammate := &Player{}, &Player{}
	m := &Match{deps: &Deps{Records: RecordNumbers{Ring: 8, Whole: 0.01}}, players: []*Player{viewer, teammate}}
	first := uint32(0xA0040000)
	for tick := 100; tick <= 102; tick += 2 {
		m.tick = tick
		for id := first; id < first+6; id++ {
			viewer.Track(id, true)
			m.sawBodyRecord(viewer, id, &world.Movement{Position: [3]float64{float64(tick - 100), 0, 0}})
		}
	}
	m.tick = 103
	a := arena{m}
	for id := first; id < first+6; id++ {
		if at, known := a.SeenFeet(viewer, id, 101); !known || at[0] != 1 {
			t.Errorf("NPC %08X seen at %v (%v), want its interpolated position at x=1", id, at, known)
		}
	}
	viewer.Untrack(first)
	if _, known := a.SeenFeet(viewer, first, 101); known {
		t.Error("untracked NPC still has a client record")
	}
}

// Catches: a melee, a sweep, a ray or a search drawing the others back by the whole view delay a client claims (cappedCommandView).
func TestACommandsViewIsHeldToTheRewindCap(t *testing.T) {
	t.Parallel()
	m, p, _ := seenBench()
	p.hasBody, p.body, p.inCommand = true, 7, true
	m.players = append(m.players, p)
	m.capRead.ok, m.capRead.tick, m.capRead.seconds = true, m.tick, 0.2
	for extra, back := range map[int]float64{80: 6, 200: 12.5, 900: 12.5} { // ms claimed (one tick more is drawn back), ticks of 16 ms
		p.lastCommand = &commands.Command{Frame: 100, Extra: extra}
		if _, seen, ok := m.cappedCommandView(p.body); !ok || math.Abs(100-back-seen) > 0.51 {
			t.Errorf("a claim of %d ms sees frame %.2f, want %.1f", extra, seen, 100-back)
		}
	}
}
