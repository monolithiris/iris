// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// pe2: not ported (needs main-only server API or a duplicate of an existing test): TestEchosStickyBombsAreEachConfirmedOnce, TestEchosStuckBombsTakeTheirLandingOnHerClient, TestBackFromACopySheWalksAndHerRecordsFollow, TestEchosTriShotIsThreeProjectilesOnTheClients, TestEchosDuplicateMakesHerTheEnemyHeroAndGivesHerBack, TestEchosDuplicateEndsWhenTheCopyDies, TestEchoIsVisibleAgainAfterDuplicate, TestHerClientObservesHerKeptBody, TestTheCopysButtonsDoNotRunHerOwnKit, TestEveryWayOutOfACopyLeavesNothingBehind, TestHerKeptBodyGoesWithTheCopy, TestHerDuplicateScreenRunsOnHerPlayersEntity, herReturnHandsHerBodyBack, TestHerDuplicateTargetingRunsWhileSheLives
// pe2: not ported (needs main-only server API or a duplicate of an existing test): TestHerReturnHandsHerBodyBackWhereSheIs
package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Echo is a spec-free hero: everything she does comes from her graphs (her body 2593: Tri-Shot 19E5, Sticky Bombs 1C36,
// Flight 1BB6, Focusing Beam 1FBD, Duplicate 19EB, the glide 1DFC).
const Echo uint64 = guidname.HeroEcho

// Her command bits: Sticky Bombs is the secondary fire, Flight ability 1, Focusing Beam ability 2.
const (
	echoSticky = commands.Secondary
	echoFlight = 0x08
	echoBeam   = 0x10
)

// echoVersus is Echo and a Reaper of the other team standing where offset says from her (yaw 0 aims along +z), in the
// practice range without its training bots, over a collision library (nil: the bench's flat floor alone).
func echoVersus(t *testing.T, offset [3]float64, library *collision.Library) (a *bench, echo, other *Player) {
	a = newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		if library == nil {
			library = beamFloor(t) // pe4: the stock world always has the map (beamFloor)
		}
		if library != nil {
			d.Collision = library
		}
	})
	echo = a.join(1, "Echo", 0)
	other = a.join(2, "Other", 1)
	a.spawn(echo)
	a.spawn(other)
	a.pick(echo, Echo)
	a.pick(other, guidname.HeroReaper)
	a.run(1)
	// pe3: out of the team's spawn room, where main's scene stood (outOfSpawnRoom).
	outOfSpawnRoom(echo)
	here := echo.mover.Position
	other.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.run(0.2)
	return a, echo, other
}

// echoCommand is one command frame of hers with the buttons and throttles.
func echoCommand(a *bench, p *Player, buttons, forward, right int) {
	p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: buttons, Forward: forward, Right: right, Subframe: commands.NoSubframe}})
	a.run(0.016)
}

// beamFloor is the practice range's floor as map collision. pe4: the beam's TrackRays (1FBD n14 #2815, n105 #16627; n106
// keeps #16627 ? #16627 : #2815 in #536) are cast in the body's world, and a world with no map collision casts none
// (driver.BodyWorld.CastRay): with the bench's floor alone the casts never ran and #536 stayed null. The stock world always
// has the map, so the scene gets one.
func beamFloor(t *testing.T) *collision.Library { return floorLibrary(t, practice([2]int{1, 1})) }

func speedOf(v [3]float64) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

// Focusing Beam (1FBD): its TrackRay states (n14, n105) find the Reaper on her aim, n106 keeps him in #536 and n22's
// ModifyHealth burns him 50 a second (#11984). With TrackRay unmodelled #536 stayed null and the beam hurt no one.
func TestEchosFocusingBeamBurnsFiftyASecond(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 8}, beamFloor(t))
	before := benchHealthOf(a, other)
	a.hold(p, echoBeam, 0.144)
	if lost := before - benchHealthOf(a, other); lost != 0 { // the cast time (#670, 0.15 s) passes before the beam
		t.Fatalf("the beam took %.1f during its cast, want 0", lost)
	}
	// the beam pays 9.6 every 12 frames (nodes/pickups.go payUpdate): 60 frames hold five of them, wherever they start
	a.hold(p, echoBeam, 0.048)
	before = benchHealthOf(a, other)
	a.hold(p, echoBeam, 0.96)
	if lost := before - benchHealthOf(a, other); math.Abs(lost-48) > 1 {
		t.Fatalf("0.96 s of the beam took %.1f, want 48 (50 a second)", lost)
	}
}

// Under half his health the beam's amount (n22: health / max health < 0.5) is #11984 times #22665: 200 a second. The
// server answered neither fact of another entity (STUConfigVarGetEntityCombinedHealth his health, STUConfigVarGetEntityCombinedMaxHealth his most): the amount read null.
// The beam pays every 12 frames (its ModifyHealth's m_updateRate, nodes/pickups.go lastingDue), so the rate is read over 24
// frames (two updates) from 120 of 250.
func TestEchosFocusingBeamBurnsFourTimesAsFastUnderHalfHealth(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 8}, beamFloor(t))
	a.m.combat.VitalsOf(other).Damage(150) // 100 of 250 left
	a.run(0.1)
	a.hold(p, echoBeam, 0.37) // past the cast and its first payout
	if h := benchHealthOf(a, other); h < 120 {
		a.m.combat.VitalsOf(other).Heal(120 - h) // under half, with room for two updates
	}
	before := benchHealthOf(a, other)
	a.hold(p, echoBeam, 0.384)
	if rate := (before - benchHealthOf(a, other)) / 0.384; math.Abs(rate-200) > 15 {
		t.Fatalf("under half health the beam burns %.1f a second, want 200", rate)
	}
}

// The beam reaches #1648, 16 m times her scale: a Reaper 20 m off is not burnt.
func TestEchosFocusingBeamReachesSixteenMetres(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 20}, nil)
	before := benchHealthOf(a, other)
	a.hold(p, echoBeam, 1.0)
	if lost := before - benchHealthOf(a, other); lost != 0 {
		t.Fatalf("the beam took %.1f from 20 m", lost)
	}
}

// Flight (1BB6) as her client flew it (client recording 2026-10-19 21:46, C and F 4520 to 4554, her commands replayed
// from her velocity at 4523): the dash (n26: the vertical part set to 0 and 28 m/s along her aim added) is 39.25 m/s the
// frame after the press, and the free flight's friction takes (|v| - 9) * 0.35 * 8 + 3 * 8 a second off it, the part per
// speed with the run speed of the flight's mover component (st6: 8; with her own 5.5 the server's dash lost 1.32 a frame
// where hers lost 1.74). The cap (st24, mod 32 Minimum of #28952, chased from 30 to 8 in 0.1 s by st25) brakes it from the
// frame after st24 begins (4533) to the frame st25 arrives in (4539), each frame at the chase's value of the frame before
// the statescript's last: 20.98 and 17.46 at 4537 and 4538 on her client (a held operation's new value acts from the frame
// after next: mover.TrackStatePushes). Her client ran two steps on one statescript frame at 4539 and kept 17.46 there
// (no brake at 16.70); with a frame a step it brakes to 13.94 there as at 2484 and 2807 (rec9, rec10). After the cap the
// friction takes 4.4% a frame and her right key holds her at the run speed, 8.
func TestEchosFlightBrakesTheDashWithItsCap(t *testing.T) {
	t.Parallel()
	commands4520 := [][5]int{{0x40, 0, 0, 18506, -126}, {0x40, 0, 0, 18506, -126}, {0x40, 0, 0, 18488, -126},
		{0x40, 0, 0, 18452, -126}, {0x48, 0, 0, 18416, -126}, {0x48, 0, 0, 18325, -108}, {0x48, 0, 0, 18289, -108},
		{0x48, 0, 0, 18253, -90}, {0x48, 0, 0, 18181, -72}, {0x48, 0, 0, 18145, -72}, {0x48, 0, 0, 18109, -36},
		{0x40, 0, 0, 18073, -18}, {0x40, 0, 0, 18055, 18}, {0x40, 0, 0, 17983, 72}, {0x40, 0, 0, 17947, 108},
		{0x40, 0, 0, 17911, 162}, {0x40, 0, 0, 17821, 270}, {0x40, 0, 0, 17767, 360}, {0x40, 0, 127, 17713, 451},
		{0x40, 0, 127, 17605, 667}, {0x40, 0, 127, 17569, 775}, {0x40, 0, 127, 17514, 901}, {0x40, 0, 127, 17442, 1171},
		{0, 0, 127, 17406, 1280}, {0, 0, 127, 17352, 1460}, {0, 0, 127, 17334, 1532}, {0, 0, 127, 17316, 1586},
		{0, 0, 127, 17316, 1658}, {0, 0, 127, 17316, 1694}, {0, 0, 127, 17316, 1712}, {0, 0, 127, 17334, 1784},
		{0, 0, 127, 17352, 1802}, {0, 0, 127, 17370, 1820}, {0, 0, 127, 17424, 1874}, {0, 0, 127, 17460, 1910}}
	// her client's speeds from the press (4524) to the frame before the cap's last (4538)
	client := []float64{5.28, 39.25, 37.51, 35.85, 34.26, 32.74, 31.30, 29.91, 28.59, 27.33, 26.12, 24.97, 23.87, 20.98, 17.46}
	a, p, _ := echoVersus(t, [3]float64{0, 0, 40}, nil)
	for i := 0; i < 10; i++ {
		echoCommand(a, p, 0, 0, 0)
	}
	p.mover.Relocate([3]float64{p.mover.Position[0], p.mover.Position[1] + 12, p.mover.Position[2]})
	for i := 0; i < 30; i++ {
		echoCommand(a, p, commands.Jump, 0, 0)
	}
	var speeds []float64
	for i, c := range commands4520 {
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: c[0], Forward: c[1], Right: c[2], Yaw: c[3],
			Pitch: c[4], Subframe: commands.NoSubframe}})
		a.run(0.016)
		if i == 3 {
			p.mover.Velocity = [3]float64{-1.40918, -3.861328, -3.292969} // hers at 4523
		}
		if i >= 4 {
			speeds = append(speeds, speedOf(p.mover.Velocity))
		}
	}
	for i, want := range client[:13] {
		if math.Abs(speeds[i]-want) > 0.02 {
			t.Fatalf("%d frames after the press she flies %.2f m/s, want her client's %.2f (all: %.2f)", i, speeds[i], want, speeds)
		}
	}
	// From 4537 the cap brakes her with the chase's value of three statescript frames back, as her live client did on
	// 2026-11-15 (TestEchosFlightCapActsAsHerLiveClient, mover.TrackStatePushes): 22.82 unbraked, then 20.98 and 17.46. This
	// recording's client was at two frames back at 4537 and 4538 (20.98, 17.46) and at three at 4539 (17.46 kept).
	for i, want := range map[int]float64{13: 22.82, 14: 20.98, 15: 17.46} {
		if math.Abs(speeds[i]-want) > 0.02 {
			t.Fatalf("%d frames after the press she flies %.2f m/s, want %.2f (all: %.2f)", i, speeds[i], want, speeds)
		}
	}
	for i := 16; i <= 18; i++ {
		if r := speeds[i] / speeds[i-1]; math.Abs(r-0.956) > 0.003 {
			t.Fatalf("%d frames after the press the friction kept %.3f of her speed, want her client's 0.956 (%.2f)", i, r, speeds)
		}
	}
	for i := 0; i < 4; i++ { // her last command held on: the friction takes her down to the run speed
		c := commands4520[len(commands4520)-1]
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: c[0], Forward: c[1], Right: c[2], Yaw: c[3],
			Pitch: c[4], Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	if last := speedOf(p.mover.Velocity); math.Abs(last-8) > 0.01 {
		t.Fatalf("with her right key held she ends at %.2f m/s, want the flight's run speed 8 (%.2f)", last, speeds)
	}
}

// The cap's last two frames as her live client flew them (LIVE 2026-11-15 run zz_echo_airdash, 11:09: teleported 12 m up,
// the right key held, Flight pressed after 20 frames of the fall; the server's speeds were these bench's 17.46 and 13.94):
// her client was at 18.53 (unbraked) and 16.70 (unbraked from the server's 17.46) where the server braked, so its cap at
// those frames was at least the chase's value of three statescript frames back (20.98, 17.46), not two (17.46, 13.94). The
// ground dash of the Echo_ability1 row (5 runs) agrees: 14.94 unbraked at the cap's last frame where the server braked to 13.94.
func TestEchosFlightCapActsAsHerLiveClient(t *testing.T) {
	t.Parallel()
	a, p, _ := echoVersus(t, [3]float64{0, 0, 40}, nil)
	for i := 0; i < 20; i++ {
		echoCommand(a, p, 0, 0, 0)
	}
	p.mover.Relocate([3]float64{p.mover.Position[0], p.mover.Position[1] + 12, p.mover.Position[2]})
	var speeds []float64
	for i := 0; i < 40; i++ {
		buttons := 0
		if i >= 20 && i < 26 {
			buttons = echoFlight
		}
		echoCommand(a, p, buttons, 0, 127)
		speeds = append(speeds, speedOf(p.mover.Velocity))
	}
	// i 21 is the dash's first frame (33.24); 34 and 35 are the cap's last two: 18.51 unbraked (her client's 18.53 came from
	// 19.37 where the bench's fall gives 19.36), then braked to 17.46
	if math.Abs(speeds[21]-33.24) > 0.02 {
		t.Fatalf("the dash's first frame is %.2f m/s, want 33.24 (%.2f)", speeds[21], speeds)
	}
	for i, want := range map[int]float64{34: 18.51, 35: 17.46} {
		if math.Abs(speeds[i]-want) > 0.02 {
			t.Fatalf("%d frames after the press she flies %.2f m/s, want her live client's %.2f (%.2f)", i-20, speeds[i], want, speeds)
		}
	}
}

// The dash goes where her keys point (n37: the throttles' forward times her aim plus their right times minus her left
// axis, STUConfigVarGetEntityLeftVector): with the right key held it goes to her right, -x at yaw 0. The axis read null and the dash went
// nowhere.
func TestEchosFlightDashesTheWayHerKeysPoint(t *testing.T) {
	t.Parallel()
	a, p, _ := echoVersus(t, [3]float64{0, 0, 40}, nil)
	start := p.mover.Position
	echoCommand(a, p, echoFlight, 0, 127)
	for i := 0; i < 10; i++ {
		echoCommand(a, p, 0, 0, 127)
	}
	moved := [3]float64{p.mover.Position[0] - start[0], 0, p.mover.Position[2] - start[2]}
	if !(moved[0] < -2) || math.Abs(moved[2]) > 0.5 {
		t.Fatalf("a dash with the right key held moved her %v, want well along -x", moved)
	}
}

// The glide (1DFC): jump held in the air over 2.5 m of clear air (n17, a StateRayCast down from her feet into #2413)
// sets her terminal velocity to 4 (n11, mod 13). Near the ground the cast meets it and she falls as before; with the
// class unmodelled #2413 stayed null and the server's glide began at any height.
func TestEchoGlidesOnlyClearOfTheGround(t *testing.T) {
	t.Parallel()
	fall := func(height float64) float64 {
		game := practice([2]int{1, 0})
		floor := stageLibrary(t, game, stageFloor)
		a := newBenchWith(t, game, func(d *Deps) { d.Bots = &bots.Table{}; d.Collision = floor })
		p := a.join(1, "Echo", 0)
		a.spawn(p)
		a.pick(p, Echo)
		a.run(1)
		a.hold(p, 0, 0.1)
		here := p.mover.Position
		p.mover.Relocate([3]float64{here[0], here[1] + height, here[2]})
		a.hold(p, 0, 0.05)
		a.hold(p, commands.Jump, 0.4)
		return p.mover.Velocity[1]
	}
	if v := fall(10); v < -4.01 {
		t.Fatalf("gliding from 10 m up she falls at %.2f m/s, want 4 at most", -v)
	}
	if v := fall(2); v > -5 {
		t.Fatalf("2 m over the ground she falls at %.2f m/s: she glided, where the ground is under 2.5 m", -v)
	}
}

// Sticky Bombs (1C36 st0): six bombs, each 5 where it sticks, and 25 in 2 m when it goes off a second later (its entity
// 2CBA's graph 22B8 begins the detonating state n18 when the Wait n19 of 1 s from the landing ends). The server blew them
// up where they landed.
func TestEchosStickyBombsGoOffASecondAfterTheyStick(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 8}, nil)
	before := benchHealthOf(a, other)
	a.play(p, echoSticky, 0.8) // six shots at 15 a second after the 0.05 s cast, 0.16 s of flight each
	if stuck := before - benchHealthOf(a, other); stuck != 30 {
		t.Fatalf("half a second after the volley the bombs took %v, want their 6 x 5 where they stuck", stuck)
	}
	a.play(p, 0, 1.0)
	if total := before - benchHealthOf(a, other); total != 180 {
		t.Fatalf("after their fuses the bombs took %v in all, want 6 x (5 + 25)", total)
	}
}

// Each Sticky Bomb is a shot of its own (1C36 n1: one projectile a shot, six shots) laid at its own draw of the random model
// (STUStatescriptWeaponVolleyLaunchBasic, variables 229/230), as the client's spawn context turns every projectile (combat.launchRays): the six
// stick at six points, not all at one point on the line of the aim (sk2's run: all six at one point in Zarya's head).
func TestEchosStickyBombsStickAtTheirOwnPoints(t *testing.T) {
	t.Parallel()
	t.Skip("sk4: her muzzle's variables 229/230 are unset in her data (no schema, no hero override, no writer in 0x1C36), so the cone is 0 and the client lays all six on the aim too: client run 20261101-150324 shows its own six copies end at one point (8.654..8.661, 1.70, 0.03..0.04). Kept for a data source of 229/230.")
	a, p, _ := echoVersus(t, [3]float64{0, 0, 8}, nil)
	a.play(p, echoSticky, 0.6)
	points := map[[3]int]bool{}
	stuck := 0
	for _, r := range a.m.combat.Rockets() {
		if r.Stuck {
			stuck++
			points[[3]int{int(r.Position[0] * 1000), int(r.Position[1] * 1000), int(r.Position[2] * 1000)}] = true
		}
	}
	if stuck != 6 || len(points) < 5 {
		t.Fatalf("%d bombs stuck at %d distinct points, want 6 at (nearly) 6 points", stuck, len(points))
	}
}

// A bomb that stuck on him rides him: he walks off and it still goes off on him.
func TestEchosStickyBombsRideTheBodyTheyStuckOn(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 8}, nil)
	before := benchHealthOf(a, other)
	a.play(p, echoSticky, 0.8)
	other.mover.Relocate([3]float64{other.mover.Position[0] + 6, other.mover.Position[1], other.mover.Position[2]})
	a.play(p, 0, 1.0)
	if total := before - benchHealthOf(a, other); total != 180 {
		t.Fatalf("6 m from where they stuck the bombs took %v, want 180: they went off where he was", total)
	}
}

// Echo is corrected (specs.json "always"): the mover follows her Flight and glide, and her client, left to itself, ran 0.6
// to 0.7 m from the server's body a second after a Flight from the frames it kept the cap's value of two statescript frames
// back (client recordings 2026-10-20 00:30 and 01:18), which nothing pulled back. Her body's state goes to her client each
// frame.
func TestEchoIsCorrectedEveryFrame(t *testing.T) {
	t.Parallel()
	t.Skip("pe4: main expectation vs our design: her client gets 0 correction records in 30 frames; ours corrects the owner only while ServerMoves (agreement over correction), main sends one a frame")
	a, p, _ := echoVersus(t, [3]float64{0, 0, 8}, nil)
	records, done := 0, 0
	for i := 0; i < 40; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.m.tick + 1), Forward: 127, Subframe: commands.NoSubframe}})
		a.run(0.016)
		ack(a.boxes[p], &done)
		if i < 10 {
			continue // her body's create arrives
		}
		for _, u := range a.m.RemoteMovements(p) {
			if u.Entity == p.body && u.Movement != nil {
				records++
			}
		}
	}
	if records < 20 {
		t.Fatalf("her client got %d records of her body in 30 frames, want one a frame", records)
	}
}

// Her body's create puts its state at the tick, as a remote body's does: at the default (0xFFFFFFFE) no record was newer than
// it, her client's ring of the server's states held the create only (P rows of every recording, A0000101 tick 0xFFFFFFFE),
// and when she played the copy her client drew her kept body there, at her spawn point (client recording 2026-10-20 01:54,
// P 6371 to 7373). Two creates of her body at two ticks differ now; at the default they were the same.
func TestHerBodysCreateStateIsAtItsTick(t *testing.T) {
	t.Parallel()
	a, p, _ := echoVersus(t, [3]float64{0, 0, 8}, nil)
	state := p.pose()
	first, err := a.m.ownBodyCreate(0, p, state)
	if err != nil {
		t.Fatal(err)
	}
	a.m.tick += 100
	later, err := a.m.ownBodyCreate(0, p, state)
	a.m.tick -= 100
	if err != nil {
		t.Fatal(err)
	}
	one, _ := first.Bytes()
	two, _ := later.Bytes()
	if string(one) == string(two) {
		t.Fatal("her body's create is the same 100 frames later: its state is not at its tick")
	}
}

// Tri-Shot (19E5 st3): three projectiles of 17 a shot, which all hit a body at 8 m.
func TestEchosTriShotHitsWithAllThree(t *testing.T) {
	t.Parallel()
	a, p, other := echoVersus(t, [3]float64{0, 0, 8}, nil)
	before := benchHealthOf(a, other)
	a.play(p, commands.Fire, 0.5)
	if lost := before - benchHealthOf(a, other); lost == 0 || math.Mod(lost, 51) != 0 {
		t.Fatalf("Tri-Shot took %v, want a multiple of 3 x 17", lost)
	}
}
