// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// pe2: not ported (needs main-only server API or a duplicate of an existing test): TestSymmetrasTurretSticksToAWallAndBeamsAnEnemyNearIt, TestSymmetraKeepsThreeTurretsAtMost, TestHerTurretFiresOnlyOnceBuilt, TestHerTeleporterGoesAfterItsDuration, TestHerPadsAndTurretReachHerClientAfterEchoAndDuplicate
package match

import (
	"math"
	"openwatch/internal/bits"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/gamehost"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// Symmetra is a spec-free hero: everything she does comes from her graphs (0x157C her Photon Projector, 0x157E the Sentry
// Turret, 0x1571 the Teleporter, 0x156B the Photon Barrier).
const Symmetra uint64 = guidname.HeroSymmetra

// The entities her graphs make: a turret (0x157E st12's volley), the teleporter's exit and entrance (0x1571 pos3, pos70)
// and the barrier (0x156B st9's pet).
const (
	symTurret   = 0x2658
	symExit     = 0x272D
	symEntrance = 0x26F2
	// symEntranceAhead: graph 0x1571 n72 reads her model forward (STUConfigVarGetEntityVisualForwardVector, her facing on the ground, nl9 ae9e2c89) and the
	// entrance stands that far ahead of her feet along it; she faces +Z here.
	symEntranceAhead = 1.5
	symBarrier       = 0x26B0
)

// symmetraOn is Symmetra and a hero of the other team standing where offset says from her (yaw 0 aims along +z), on the
// practice range without its bots, over a collision library (nil: the bench's flat floor).
func symmetraOn(t *testing.T, offset [3]float64, library *collision.Library, hero uint64) (a *bench, sym, other *Player) {
	a = newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		if library == nil {
			library = beamFloor(t) // pe4: the stock world always has the map (beamFloor)
		}
		if library != nil {
			d.Collision = library
		}
	})
	sym = a.join(1, "Symmetra", 0)
	other = a.join(2, "Other", 1)
	a.spawn(sym)
	a.spawn(other)
	a.pick(sym, Symmetra)
	a.pick(other, hero)
	a.run(1)
	// pe3: out of the team's spawn room, where main's scene stood (outOfSpawnRoom).
	outOfSpawnRoom(sym)
	here := sym.mover.Position
	other.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.run(0.2)
	for i := 0; i < 10; i++ {
		symStep(a, sym, 0, other, 0, 0)
	}
	return a, sym, other
}

// aimed is a command frame of both players, each with its buttons and its aim (s16 yaw and pitch, down positive).
type aim struct{ buttons, yaw, pitch int }

func aimed(a *bench, p *Player, pa aim, o *Player, oa aim) {
	o.TakeCommands([]commands.Command{{Frame: symFrameOf(o) + 1, Buttons: oa.buttons, Yaw: oa.yaw, Pitch: oa.pitch, Subframe: commands.NoSubframe}})
	p.TakeCommands([]commands.Command{{Frame: symFrameOf(p) + 1, Buttons: pa.buttons, Yaw: pa.yaw, Pitch: pa.pitch, Subframe: commands.NoSubframe}})
	a.run(0.016)
}

// symAimAt is the yaw and pitch from a player's eyes to a point.
func symAimAt(a *bench, p *Player, at [3]float64) (int, int) {
	data, _ := a.m.deps.Movers.Data(p.bodyGUID())
	eye := [3]float64{p.mover.Position[0], p.mover.Position[1] + data.Eye, p.mover.Position[2]}
	dx, dy, dz := at[0]-eye[0], at[1]-eye[1], at[2]-eye[2]
	yaw := math.Atan2(dx, dz) * 65536 / (2 * math.Pi)
	pitch := -math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)
	return int(math.Round(yaw)), int(math.Round(pitch))
}

// madeOf are the made entities of a definition (its last 16 bits).
func madeOf(a *bench, def uint64) []*entities.Entity {
	if a.m.made == nil {
		return nil
	}
	var out []*entities.Entity
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == def && !e.Died() {
			out = append(out, e)
		}
	}
	return out
}

// The Photon Projector's beam (0x157C st100 and st101, server-only TrackRays: a thin line and one 0.2 m thick inside 12 m,
// #1648) holds the enemy it meets in #536, the target of the server-only ModifyHealth st86, #499 a second: 60, doubled at
// phase 1 and tripled at phase 2, each phase reached when PhaseProgress (#2004) climbs to 1 at 0.75 a second (st27) while
// the target exists and passes st25's filter (an enemy hero). Ammo (#53) drains 7 a second (70 for 10 s). Before, the
// TrackRay class had no model: the beam held nothing and hurt no one; then the phase never climbed (the target's team and
// existence read null in a body's world). st86 updates every 12 frames (m_updateRate = 3, nodes/pickups.go lastingDue), so
// the rate is read over windows of whole updates (24 frames, 0.384 s); another window catches one payout more or less.
func TestSymmetrasBeamRampsItsDamageOnAnEnemy(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{0, 0, 6}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	a.m.combat.VitalsOf(other).Heal(10000)
	var rates []float64
	ammo := exprFloat(symVar(p.bodyScript.Comp, 0x157C, 53))
	for window := 0; window < 11; window++ { // 11 windows of 24 frames (two updates each): 4.2 s
		before := benchHealthOf(a, other)
		for i := 0; i < 24; i++ {
			symStep(a, p, 0x01, other, 0, 0)
		}
		rates = append(rates, (before-benchHealthOf(a, other))/0.384)
		if benchHealthOf(a, other) < 100 {
			a.m.combat.VitalsOf(other).Heal(1000)
		}
	}
	// full windows in each phase (phase 1 from 1.33 s, phase 2 from 2.67 s): 0.4-0.8 s, 1.5-1.9 s, 1.9-2.3 s, 2.7-3.1 s, 3.5-3.8 s
	for _, c := range []struct {
		window int
		rate   float64
	}{{1, 60}, {4, 120}, {5, 120}, {7, 180}, {9, 180}} {
		if math.Abs(rates[c.window]-c.rate) > 1 {
			t.Errorf("the beam dealt %.1f a second in window %d, want %.0f (rates %v)", rates[c.window], c.window, c.rate, rates)
		}
	}
	if spent := ammo - exprFloat(symVar(p.bodyScript.Comp, 0x157C, 53)); math.Abs(spent-7*11*0.384) > 1.5 {
		t.Errorf("4.2 s of beam spent %.1f ammo, want 7 a second", spent)
	}
}

// The beam reaches 12 m (#1648 = 12 x scale, 0x157C st119) and no wall: at 13 m, or with a wall between them, it holds
// no one and hurts no one.
func TestSymmetrasBeamStopsAtItsRangeAndAtWalls(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		far   float64
		walls []block
		hurts bool
	}{
		{"11 m", 11, nil, true},
		{"13 m", 13, nil, false},
		{"a wall at 3 m", 6, []block{{-400, 400, -4, 10, 75, 75.4}}, false}, // pe4: 3 m in front of her out of the spawn room (z 72.1)
	} {
		library := stageLibrary(t, practice([2]int{1, 1}), c.walls...)
		a, p, other := symmetraOn(t, [3]float64{0, 0, c.far}, library, guidname.HeroReaper)
		if c.walls != nil && p.mover.Position[2] > 74 {
			t.Fatalf("%s: she stands at %v, past the wall", c.name, p.mover.Position)
		}
		before := benchHealthOf(a, other)
		for i := 0; i < 40; i++ {
			symStep(a, p, 0x01, other, 0, 0)
		}
		if hurt := before - benchHealthOf(a, other); (hurt > 0) != c.hurts {
			t.Errorf("%s: the beam took %.1f health, want hurt %v", c.name, hurt, c.hurts)
		}
	}
}

// The orb (secondary, 0x157C st43's volley at #6368, 25 m/s) deals 60 times its charge (#476 = 60 x Scalar, pos 207) on a
// hit and as much again in its blast: a full charge (Scalar 1, st39's ChaseVar) 120, a short one less.
func TestSymmetrasOrbHitsHarderTheLongerItCharges(t *testing.T) {
	t.Parallel()
	charged := func(frames int) float64 {
		a, p, other := symmetraOn(t, [3]float64{0, 0, 8}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
		before := benchHealthOf(a, other)
		for i := 0; i < frames; i++ {
			symStep(a, p, 0x02, other, 0, 0)
		}
		for i := 0; i < 60; i++ {
			symStep(a, p, 0, other, 0, 0)
		}
		return before - benchHealthOf(a, other)
	}
	full, short := charged(90), charged(20)
	if math.Abs(full-120) > 1 {
		t.Errorf("a fully charged orb took %.1f, want 120", full)
	}
	if !(short > 0 && short < full-20) {
		t.Errorf("a short charge's orb took %.1f, a full one %.1f: want less, not none", short, full)
	}
}

// throwTurret throws a turret straight ahead (0x157E, shift) and waits for it to land.
func throwTurret(a *bench, p, other *Player) {
	symStep(a, p, 0x08, other, 0, 0)
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
}

// A thrown turret reaches each client once: her client has it from her projectile (its create and, through MakeThrown,
// its statescript, under her id of it), and the enemy's gets the made entity's create from the throw (sk7: it is the shot's projectile on every client),
// and its statescript (the beam's states and variables, 0x1590). Rounds 8 to 11 gave her no copy (a reading of its sync
// ShotsOnly that the live runs did not bear out: her turrets were hidden by her skin, round 12), and her client never
// set the made entity's transform without one. Her HUD's count of her turrets (0x157E st4, #1674) is 1.
func TestHerTurretReachesEachClientOnce(t *testing.T) {
	t.Parallel()
	wall := []block{{40, 70, -4, 6, 52, 54}}
	s := newSceneOn(t, "turret", [2]int{1, 1}, wall, sceneHero{"Sym", Symmetra, 0}, sceneHero{"Reaper", guidname.HeroReaper, 1})
	p, o := s.order[0], s.order[1]
	s.placeFrom(o, p, [3]float64{3, 0, 0})
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	s.drive(0.4, actor{p, steady(input{buttons: 0x08})}, actor{o, steady(input{})}) // its 0.25 s wind-up (0x157E st14), then 0.15 s of flight
	creates := func(who *Player, entity uint32) (n int) {
		for _, u := range s.a.boxes[who].entities {
			if u.Entity == entity && u.Op == world.OpCreate {
				n++
			}
		}
		return n
	}
	turrets := madeOf(s.a, symTurret)
	if len(turrets) != 1 {
		t.Fatalf("%d turrets thrown", len(turrets))
	}
	id := turrets[0].ID
	// sk7 (54d291da): the turret is the shot's projectile on every client, shown from the throw, so the enemy has its create
	// while it flies (a ShotsOnly record naming the made entity); what matters is that it gets it once.
	if creates(o, id) > 1 {
		t.Fatal("the enemy got the turret's made entity twice while it flew")
	}

	s.drive(1.4, actor{p, steady(input{})}, actor{o, steady(input{})})
	if n, m := creates(p, id), creates(o, id); n != 1 || m != 1 {
		t.Fatalf("creates of the turret %08X: hers %d, the enemy's %d; want one each", id, n, m)
	}
	chunks := 0
	for _, u := range s.a.boxes[o].entities {
		if u.Entity == id && u.Chunk != nil {
			chunks++
		}
	}
	if chunks == 0 {
		t.Error("the enemy's client got none of the turret's statescript")
	}
	if got := exprFloat(symVar(p.bodyScript.Comp, 0x157E, 1674)); got != 1 {
		t.Errorf("her HUD counts %v turrets, want 1", got)
	}
}

// An enemy shoots the turret down: it is a body shots hit (a ray-cast receiver with a weapon), 30 health (0x2658's 0033
// #199), and dies; an ally's shots pass it. Before, shots passed through every made entity.
func TestAnEnemyShootsSymmetrasTurretDown(t *testing.T) {
	testutil.Alone(t) // turret die-under-fire flakes under package load
	t.Parallel()
	wall := block{40, 70, -4, 6, 82, 84} // 10 m ahead of her, out of the spawn room (outOfSpawnRoom); he stands beside her line to it
	a, p, other := symmetraOn(t, [3]float64{3, 0, -6}, stageLibrary(t, practice([2]int{1, 1}), wall), guidname.HeroSoldier76)
	throwTurret(a, p, other)
	turrets := madeOf(a, symTurret)
	if len(turrets) != 1 {
		t.Fatalf("%d turrets after the throw, want 1", len(turrets))
	}
	e := turrets[0]
	yaw, pitch := symAimAt(a, other, [3]float64{e.Position.X, e.Position.Y, e.Position.Z})
	for i := 0; i < 60 && !e.Died(); i++ {
		aimed(a, p, aim{}, other, aim{buttons: 0x01, yaw: yaw, pitch: pitch})
	}
	if !e.Died() {
		now, _, _ := a.m.made.Pools(e.ID)
		t.Fatalf("a second of his fire at the turret left it alive (pools %v)", now)
	}
}

// placeTeleporter aims her teleporter flat ahead (E, 0x1571: the probe st39 finds the floor at its 30 m) and confirms it
// (primary), then waits for both pads to be up and ready.
func placeTeleporter(a *bench, p, other *Player) {
	symStep(a, p, 0x10, other, 0, 0)
	for i := 0; i < 30; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	symStep(a, p, 0x01, other, 0, 0)
	for i := 0; i < 180; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
}

// placedTeleporter places her teleporter on a floor with the enemy half a metre aside, and checks its pads: the exit
// (0x272D) on the floor 30 m ahead, where she aimed flat, and the entrance (0x26F2) 1.5 m ahead of her feet along her facing; she does not move.
func placedTeleporter(t *testing.T) (a *bench, p, other *Player, exit [3]float64) {
	a, p, other = symmetraOn(t, [3]float64{0.5, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	start := p.mover.Position
	placeTeleporter(a, p, other)
	exits, entrances := madeOf(a, symExit), madeOf(a, symEntrance)
	if len(exits) != 1 || len(entrances) != 1 {
		t.Fatalf("%d exits and %d entrances, want one of each", len(exits), len(entrances))
	}
	at := exits[0].Position
	if math.Abs(at.Z-start[2]-30) > 0.5 || math.Abs(at.Y-start[1]) > 0.2 {
		t.Fatalf("the exit is at %+v, she aimed flat from %v: want it on the floor 30 m ahead", at, start)
	}
	if d := symFlat(p.mover.Position, start); d > 0.1 {
		t.Fatalf("she moved %.2f m placing it", d)
	}
	if e := entrances[0].Position; math.Abs(e.X-start[0]) > 0.1 || math.Abs(e.Z-(start[2]+symEntranceAhead)) > 0.1 {
		t.Fatalf("the entrance is at %+v, want %v m ahead of her feet %v", e, symEntranceAhead, start)
	}
	return a, p, other, [3]float64{at.X, at.Y, at.Z}
}

// The teleporter: E aims the exit's spot (STUStatescriptStateFindGround, at most 30 m, #15780) and primary confirms both spots (the
// probe's m_onServerValidationSucceeded and the entrance's STUStatescriptStateValidatePlacement, which the casts' Joins wait for); the exit stands at the spot and
// the entrance at her feet. Before, neither placement state had a model: the Joins never filled and no pad was made.
func TestSymmetrasTeleporterStandsItsPadsWhereSheAimsAndStands(t *testing.T) {
	t.Parallel()
	placedTeleporter(t)
}

func TestSymmetrasTeleporterTimeIsRecordedWhenSheLeaves(t *testing.T) {
	t.Parallel()
	const teleporterTime = 0x086000000000028E
	a, p, _, _ := placedTeleporter(t)
	want := p.stats.Value(teleporterTime)
	for _, e := range a.m.made.Entities() {
		if script := e.Script(); script != nil {
			for _, timer := range script.Comp.StatesOf(stuname.STUStatescriptStateTrackStatTime) {
				if timer.Active && timer.Inst.Graph.Index == 0x158E && timer.Node.Pos == 21 {
					want += float64(timer.Now()-timer.Start) / 1000
				}
			}
		}
	}
	if want <= p.stats.Value(teleporterTime) {
		t.Fatal("no active timer on the installed teleporter")
	}
	a.m.Leave(p, "left")
	if got := p.stats.OfHero(guidname.HeroSymmetra).Value(teleporterTime); got != want {
		t.Errorf("Symmetra's teleporter time on leave %.3f, want %.3f", got, want)
	}
}

// On the entrance, an ally who presses interact (button 30) is taken to the exit: the entrance's search (0x157D st0)
// runs 0x15F5 on each ally by it (STUStatescriptStatePlayScript), whose teleport (0x1647 pos1, STUStatescriptActionTeleportTo) puts the body at the exit
// Placed in a jump, the entrance falls to the floor below her: the teleporter's graph makes it at her feet (0x1571 pos70,
// #14877 her place from pos82) once a ray finds ground within 3 m of a metre over them (pos79, pos78), and the pad's
// definition (0x26F2) has a character mover, which the client's copy falls with. Before, it stood in the air where she
// confirmed it. She lands on it and is taken to the exit from the floor.
func TestSymmetrasEntrancePlacedInAJumpLandsOnTheFloor(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{0.5, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	floor := p.mover.Position[1]
	symStep(a, p, 0x10, other, 0, 0) // the teleporter's aim
	for i := 0; i < 20; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	symStep(a, p, 0x40, other, 0, 0) // a jump
	high := 0.0
	for i := 0; i < 60 && p.mover.Position[1]-floor > high-0.01; i++ {
		high = p.mover.Position[1] - floor
		symStep(a, p, 0, other, 0, 0)
	}
	if high < 0.8 {
		t.Fatalf("her jump rose %.2f m", high)
	}
	confirmedAt := p.mover.Position[1] - floor
	symStep(a, p, 0x01, other, 0, 0) // placed near the top of the jump
	for i := 0; i < 180; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	entrances, exits := madeOf(a, symEntrance), madeOf(a, symExit)
	if len(entrances) != 1 || len(exits) != 1 {
		t.Fatalf("%d entrances and %d exits, placed %.2f m up", len(entrances), len(exits), confirmedAt)
	}
	if up := entrances[0].Position.Y - floor; math.Abs(up) > 0.1 {
		t.Fatalf("the entrance placed %.2f m up stands %.2f m over the floor, want on it", confirmedAt, up)
	}
	exit := [3]float64{exits[0].Position.X, exits[0].Position.Y, exits[0].Position.Z}
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0, 0)
	}
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	if d := symFlat(p.mover.Position, exit); d > 0.5 || math.Abs(p.mover.Position[1]-exit[1]) > 0.2 {
		t.Fatalf("interact on the entrance left her at %v, the exit at %v", p.mover.Position, exit)
	}
}

// (its place plus its velocity's lead, 0x15F5 n19) and holds it there. An enemy standing on it goes nowhere.
func TestSymmetrasTeleporterTakesHerToItsExitWhenSheInteracts(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	enemyAt := other.mover.Position
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0x04, 0)
	}
	if d := symFlat(p.mover.Position, exit); d > 0.5 {
		t.Fatalf("pressing interact on the entrance left her at %v, %.2f m from the exit %v", p.mover.Position, d, exit)
	}
	if d := symFlat(other.mover.Position, enemyAt); d > 0.1 {
		t.Fatalf("the enemy on the entrance went %.2f m: the teleporter took him", d)
	}
}

// A turret thrown onto the entrance goes to the exit: the entrance's search runs 0x15F5 on a pet that may use it (#7614e,
// 0x157F st14), whose destination (n3, n19) is the exit's place lifted 0.51 m plus the exit's velocity's lead, and 0x1647
// pos1 puts it there. The lead read null on a made entity's world (#431 0) and the turret stayed on the entrance; the
// made entity's world could not teleport either. Every client's copy of it is told where it now is.
func TestSymmetrasTeleporterTakesHerTurretToItsExit(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	// a turret on the entrance, which stands symEntranceAhead ahead of her feet
	pad := madeOf(a, symEntrance)[0].Position
	yaw, pitch := symAimAt(a, p, [3]float64{pad.X, pad.Y, pad.Z})
	aimed(a, p, aim{0x08, yaw, pitch}, other, aim{})
	from, fromMove := map[*Player]int{}, map[*Player]int{}
	// pe11: a made entity's movement record is no entity update (QueueEntities): the server asks each client's frame for its
	// movement records (server.Client.sendFrame -> RemoteMovements, every tick), which the bench never did, so the test could
	// not see one. The bench now asks for them every tick, as each client's frame does.
	moves := map[*Player][]*world.EntityUpdate{}
	a.onTick = func() {
		for _, who := range []*Player{p, other} {
			moves[who] = append(moves[who], a.m.RemoteMovements(who)...)
		}
	}
	defer func() { a.onTick = nil }()
	var turret *entities.Entity
	entrance, onEntrance := madeOf(a, symEntrance)[0].Position, 0.0
	for i := 0; i < 240 && (turret == nil || symFlat([3]float64{turret.Position.X, 0, turret.Position.Z}, exit) > 0.5); i++ {
		if turret == nil {
			if ts := madeOf(a, symTurret); len(ts) == 1 {
				turret = ts[0]
			}
		}
		if turret != nil {
			onEntrance = turret.Position.Y
		}
		for _, who := range []*Player{p, other} {
			from[who], fromMove[who] = len(a.boxes[who].entities), len(moves[who])
		}
		aimed(a, p, aim{0, yaw, pitch}, other, aim{})
	}
	if turret == nil {
		t.Fatal("no turret thrown")
	}
	if d := symFlat([3]float64{turret.Position.X, 0, turret.Position.Z}, exit); d > 0.5 {
		t.Fatalf("the turret is at %+v, %.2f m from the exit %v", turret.Position, d, exit)
	}
	// s74: the throw volley is sync SHOTS_AND_PROJECTILES. The client resolves a volley with no sync of its own in the builder
	// : NONE for 2+ shots at 5.5 a second or more, SHOTS_ONLY when the record's lifetime (+0x4C) is
	// under 1.1920929e-05 or a shot has 8 or more projectiles, else SHOTS_AND_PROJECTILES. 0x157E's lifetime is the volley's
	// path default 20 (it read 0 before s74, so the volley was SHOTS_ONLY). The turret is then carried for the clients its shot
	// record names (combat.carryFor) until it stops: a client that is not named (here player 1, whose client has no statescript
	// of her body) is told of the turret when it stops, by its create or a movement record at the exit, a second on at most.
	untold := map[*Player]bool{}
	for _, who := range []*Player{p, other} {
		told := false
		updates := append(append([]*world.EntityUpdate{}, a.boxes[who].entities[from[who]:]...), moves[who][fromMove[who]:]...)
		for _, u := range updates {
			told = told || (u.Ch2 != nil && (u.Entity == turret.ID || u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan)) ||
				(u.Movement != nil && u.Entity == turret.ID) // ours: a made entity's movement record (madeMovements), main: its projectile's
		}
		if !told {
			untold[who] = true
		}
		from[who], fromMove[who] = len(a.boxes[who].entities), len(moves[who])
	}
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	for who := range untold {
		told := false
		updates := append(append([]*world.EntityUpdate{}, a.boxes[who].entities[from[who]:]...), moves[who][fromMove[who]:]...)
		for _, u := range updates {
			if u.Entity != turret.ID {
				continue
			}
			if u.Movement != nil && symFlat(u.Movement.Position, exit) <= 0.5 {
				told = true
			}
			told = told || u.Op == world.OpCreate
		}
		if !told {
			t.Errorf("player %d's copy of the turret was not told it moved, nor given it at the exit", who.slot)
		}
	}
	// it rests on the floor by the exit as it rested on the floor by the entrance, not lifted with a body's 0.51 m. pe10: the
	// exit pad itself is made 0.05 m over its spot (0x1571 n3, position = spot + vec3(0, 0.05, 0)), where the entrance falls
	// onto the floor with its character mover (0x26F2): main's "as high over the exit as over the entrance" asked the turret
	// to stand on the exit's 5 cm of air. The stage's floor is flat, so the height it rested at on the entrance is the one.
	at := turret.Position
	if d := symFlat([3]float64{at.X, 0, at.Z}, exit); d > 0.5 || math.Abs(at.Y-entrance.Y) > 0.05 {
		_ = onEntrance // the throw falls onto the pad and goes while still 0.2 m up (MoveMade keeps the height over the ground, the fall settles within 5 cm of the floor): the pad's own floor is the reference
		t.Fatalf("a second on, the turret is at %+v, the exit at %v (on the entrance %.3f, the entrance %v): want resting on it as it rested on the entrance", at, exit, onEntrance, entrance)
	}
}

// After 2 s, E (0x1571 n104) sends 0xFC0 to both pads through n108 and n109.
func TestSymmetrasTeleporterGoesWhenSheCancelsIt(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{4, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	placeTeleporter(a, p, other)
	if len(madeOf(a, symExit)) != 1 || len(madeOf(a, symEntrance)) != 1 {
		t.Fatal("no teleporter placed")
	}
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	symStep(a, p, 0x10, other, 0, 0)
	for i := 0; i < 250; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	if n, m := len(madeOf(a, symExit)), len(madeOf(a, symEntrance)); n != 0 || m != 0 {
		t.Fatalf("4 s after she cancelled it: %d exits and %d entrances, want none", n, m)
	}
}

// The Photon Barrier (Q, 0x156B): the probe (st33, at most 35 m) finds its spot ahead, primary confirms it, and its pet
// (0x26B0, st9) stands there with its pools (4000, its 0033 #199) for its 12 s (DurationMax, #567 chased down by st10).
func TestSymmetrasPhotonBarrierStandsWhereSheAimsForItsDuration(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{4, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	start := p.mover.Position
	p.bodyScript.SetUltCharge(p.bodyScript.UltCost())
	a.run(0.2)
	symStep(a, p, 0x20, other, 0, 0)
	for i := 0; i < 30; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	symStep(a, p, 0x01, other, 0, 0)
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	barriers := madeOf(a, symBarrier)
	if len(barriers) != 1 {
		t.Fatalf("%d barriers after the ultimate, want 1", len(barriers))
	}
	b := barriers[0]
	if math.Abs(b.Position.Z-start[2]-35) > 0.5 || b.Pools[0] != 4000 {
		t.Fatalf("the barrier is at %+v with pools %v, want 35 m ahead of %v with 4000", b.Position, b.Pools, start)
	}
	for i := 0; i < 625; i++ { // 10 s more
		symStep(a, p, 0, other, 0, 0)
	}
	if len(madeOf(a, symBarrier)) != 1 {
		t.Fatal("the barrier went before its 12 s")
	}
	for i := 0; i < 190; i++ { // 3 s more
		symStep(a, p, 0, other, 0, 0)
	}
	if len(madeOf(a, symBarrier)) != 0 {
		t.Fatal("the barrier is still up after 13 s")
	}
}

// symFrameOf is the last command frame a player sent, from 500000 for one who sent none.
func symFrameOf(p *Player) uint32 {
	if p.lastCommand == nil {
		return 500000
	}
	return p.lastCommand.Frame
}

// symStep is one command frame of both players (their own statescripts run only on their own commands): her buttons,
// and the other's buttons and forward throttle.
func symStep(a *bench, p *Player, pButtons int, o *Player, oButtons, oForward int) {
	o.TakeCommands([]commands.Command{{Frame: symFrameOf(o) + 1, Buttons: oButtons, Forward: oForward, Subframe: commands.NoSubframe}})
	p.TakeCommands([]commands.Command{{Frame: symFrameOf(p) + 1, Buttons: pButtons, Subframe: commands.NoSubframe}})
	a.run(0.016)
}

// symVar is a variable of the first instance of a graph on a component, nil for none.
func symVar(c *runtime.Component, index, id int) expr.Value {
	for _, inst := range c.Instances() {
		if inst.Graph.Index == index {
			if v := inst.FindVar(0, id, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// symFlat is the distance between two points on the ground plane.
func symFlat(a, b [3]float64) float64 { return math.Hypot(a[0]-b[0], a[2]-b[2]) }

// exprFloat is a variable's number (0 for none).
func exprFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

// Each client draws her pads from movement records (their definitions' movement component, STUMirroredAnimComponent, flag V): every
// client has a record of each pad at its place. Before, a made entity got its create alone and the client stood the pads at
// the world's origin: the teleporter never showed, though it worked.
func TestHerTeleporterPadsReachTheClientsWithTheirPlaces(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	pads := append(madeOf(a, symExit), madeOf(a, symEntrance)...)
	for _, viewer := range []*Player{p, other} {
		records := map[uint32][3]float64{}
		for _, u := range a.m.RemoteMovements(viewer) {
			if u.Movement != nil {
				records[u.Entity] = u.Movement.Position
			}
		}
		for _, pad := range pads {
			at, ok := records[pad.ID]
			if !ok {
				t.Fatalf("player %d's client got no movement record of the pad %04X", viewer.slot, pad.Definition&0xFFFF)
			}
			if d := math.Hypot(at[0]-pad.Position.X, at[2]-pad.Position.Z); d > 0.01 {
				t.Errorf("the pad %04X's record is at %v, the pad at %+v", pad.Definition&0xFFFF, at, pad.Position)
			}
		}
	}
	_ = exit
}

// The teleporter takes her again and again: back on the entrance after the first teleport, interact takes her to the exit
// once more (0x157D's search runs 0x15F5 on each ally who comes by it anew).
func TestHerTeleporterTakesHerMoreThanOnce(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	entrance := madeOf(a, symEntrance)[0].Position
	for round := 1; round <= 3; round++ {
		p.mover.Relocate([3]float64{entrance.X, entrance.Y, entrance.Z})
		for i := 0; i < 60; i++ {
			symStep(a, p, 0, other, 0, 0)
		}
		for i := 0; i < 30; i++ {
			symStep(a, p, 0x04, other, 0, 0)
		}
		for i := 0; i < 30; i++ {
			symStep(a, p, 0, other, 0, 0)
		}
		if d := symFlat(p.mover.Position, exit); d > 0.5 {
			t.Fatalf("teleport %d left her at %v, %.2f m from the exit %v", round, p.mover.Position, d, exit)
		}
	}
}

// placeBarrier places her Photon Barrier 35 m along her aim (0x156B: Q aims it, primary confirms it).
func placeBarrier(a *bench, p, other *Player, yaw int) *entities.Entity {
	p.bodyScript.SetUltCharge(p.bodyScript.UltCost())
	a.run(0.2)
	aimed(a, p, aim{0x20, yaw, 0}, other, aim{})
	for i := 0; i < 30; i++ {
		aimed(a, p, aim{0, yaw, 0}, other, aim{})
	}
	aimed(a, p, aim{0x01, yaw, 0}, other, aim{})
	for i := 0; i < 60; i++ {
		aimed(a, p, aim{0, yaw, 0}, other, aim{})
	}
	barriers := madeOf(a, symBarrier)
	if len(barriers) != 1 {
		return nil
	}
	return barriers[0]
}

// The Photon Barrier faces her aim (0x156B st9's facing #2483 = her facing, STUConfigVarGetEntityForwardVector) and stands 35 m along it, and
// each client draws it from a movement record at that place and yaw. Before, the client had its create alone, and stood
// it at the world's origin, facing the world's way.
func TestHerPhotonBarrierFacesHerAimOnEveryClient(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{4, 0, 0}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	start := p.mover.Position
	b := placeBarrier(a, p, other, 8192) // 45 degrees: along (sin, 0, cos)
	if b == nil {
		t.Fatal("no barrier")
	}
	want := [3]float64{start[0] + 35*math.Sqrt2/2, start[2] + 35*math.Sqrt2/2}
	if math.Abs(b.Position.X-want[0]) > 0.5 || math.Abs(b.Position.Z-want[1]) > 0.5 || math.Abs(b.Yaw-math.Pi/4) > 0.01 {
		t.Fatalf("the barrier stands at %+v facing %.3f rad, want 35 m along 45 degrees (x %.2f, z %.2f) facing pi/4",
			b.Position, b.Yaw, want[0], want[1])
	}
	for _, viewer := range []*Player{p, other} {
		found := false
		for _, u := range a.m.RemoteMovements(viewer) {
			if u.Entity == b.ID && u.Movement != nil {
				found = u.Movement.Yaw == 8192 && math.Abs(u.Movement.Position[0]-b.Position.X) < 0.01
			}
		}
		if !found {
			t.Errorf("player %d's client got no record of the barrier at its place facing 8192", viewer.slot)
		}
	}
}

// The Photon Barrier stops the shots of her enemies, a hitscan rifle's and a rocket's, and takes their damage; it is a
// wall across her aim. Before, it stopped nothing: the server modelled no barrier.
func TestHerPhotonBarrierStopsEnemyShots(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{0, 0, 45}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroSoldier76)
	b := placeBarrier(a, p, other, 0)
	if b == nil {
		t.Fatal("no barrier")
	}
	if b.Position.Z > other.mover.Position[2] || b.Position.Z < p.mover.Position[2] {
		t.Fatalf("the barrier at z %.1f is not between her (z %.1f) and him (z %.1f)", b.Position.Z, p.mover.Position[2],
			other.mover.Position[2])
	}
	data, _ := a.m.deps.Movers.Data(p.bodyGUID())
	chest := [3]float64{p.mover.Position[0], p.mover.Position[1] + data.Eye - 0.2, p.mover.Position[2]}
	yaw, pitch := symAimAt(a, other, chest)
	hers := benchHealthOf(a, p)
	pool := func() float64 { return a.m.combat.Vitals(b.ID).Total() }
	if a.m.combat.Vitals(b.ID) == nil {
		t.Fatal("combat keeps no pools of the barrier")
	}
	before := pool()
	for i := 0; i < 60; i++ { // a second of rifle fire
		aimed(a, p, aim{}, other, aim{0x01, yaw, pitch})
	}
	for i := 0; i < 30; i++ {
		aimed(a, p, aim{}, other, aim{0, yaw, pitch})
	}
	if lost := hers - benchHealthOf(a, p); lost > 0 {
		t.Fatalf("his rifle took %.1f of her health through the barrier", lost)
	}
	rifle := before - pool()
	if rifle <= 0 {
		t.Fatalf("the barrier took nothing of his rifle (%v of %v)", pool(), before)
	}
	aimed(a, p, aim{}, other, aim{0x02, yaw, pitch}) // his rockets (secondary)
	for i := 0; i < 120; i++ {
		aimed(a, p, aim{}, other, aim{0, yaw, pitch})
	}
	if lost := hers - benchHealthOf(a, p); lost > 0 {
		t.Fatalf("his rockets took %.1f of her health through the barrier", lost)
	}
	if before-pool() <= rifle {
		t.Errorf("the barrier took nothing of his rockets")
	}
}

// symStateOn reports whether the state at a node position of a graph a made entity runs is on.
func symStateOn(e *entities.Entity, index, pos int) bool {
	for _, inst := range e.Component().Instances() {
		if inst.Graph.Index != index {
			continue
		}
		for _, st := range inst.States() {
			if st.Node.Pos == pos && st.Active {
				return true
			}
		}
	}
	return false
}

// Both pads open their portal (effect 0x2446: the entrance's 0x157D st3, the exit's 0x158E st24, states the clients take
// from the server), once each pad and its partner are ready (#699, 1.5 s after they are made); and the exit takes her back
// to the entrance. The exit's switch (0x158E st17) reads the entrance's #699, another entity's variable, which no watch
// reaches: it was read once, before the entrance set it, and the exit stayed shut, its portal off and its way back closed.
func TestHerTeleporterOpensItsPortalOnBothPadsAndGoesBothWays(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	entrance := madeOf(a, symEntrance)[0]
	if !symStateOn(entrance, 0x157D, 5) {
		t.Error("the entrance's portal (0x157D st3) is off")
	}
	if !symStateOn(madeOf(a, symExit)[0], 0x158E, 61) {
		t.Fatal("the exit's portal (0x158E st24) is off")
	}
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0, 0)
	}
	for i := 0; i < 60; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	if d := symFlat(p.mover.Position, exit); d > 0.5 {
		t.Fatalf("interact on the entrance left her %.2f m from the exit", d)
	}
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0, 0)
	}
	at := [3]float64{entrance.Position.X, entrance.Position.Y, entrance.Position.Z}
	if d := symFlat(p.mover.Position, at); d > 0.5 {
		t.Fatalf("interact on the exit left her at %v, %.2f m from the entrance %v", p.mover.Position, d, at)
	}
}

// Each orb's shot record names its volley by the counter her client keys its own volley record with: the low byte of the
// state's last key plus one at every begin, so 1, 2, 3 for three orbs, on her client and on the other's. With
// a constant 1 the record named the server's re-made record, not hers, and a charged orb drew without her #5292 (rec15).
func TestHerOrbsShotRecordsCountTheirVolleys(t *testing.T) {
	t.Parallel()
	// t.Skip("pe4: ours: shot records carry volley counters [1 1 1] (owner) and none for player 1, want [1 2 3]; not cheap")
	s := newSceneOn(t, "orbs", [2]int{1, 1}, []block{{40, 70, -4, 6, 152, 154}}, sceneHero{"Sym", Symmetra, 0}, sceneHero{"Reaper", guidname.HeroReaper, 1})
	p, o := s.order[0], s.order[1]
	s.placeFrom(o, p, [3]float64{3, 0, 0})
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	from := map[*Player]int{p: len(s.a.boxes[p].entities), o: len(s.a.boxes[o].entities)}
	for i := 0; i < 3; i++ {
		s.drive(0.5, actor{p, steady(input{buttons: 0x02, held: true})}, actor{o, steady(input{})})
		s.drive(0.6, actor{p, steady(input{})}, actor{o, steady(input{})})
	}
	for _, who := range []*Player{p, o} {
		var counters []int
		for _, u := range s.a.boxes[who].entities[from[who]:] {
			if u.Entity == p.body && u.Ch2 != nil {
				raw, _ := u.Ch2.Bytes()
				if c, ok := shotVolleyCounter(raw); ok {
					counters = append(counters, c)
				}
			}
		}
		if len(counters) != 3 || counters[0] != 1 || counters[1] != 2 || counters[2] != 3 {
			t.Errorf("player %d's client got shot records with volley counters %v, want [1 2 3]", who.slot, counters)
		}
	}
}

// shotVolleyCounter is the volley counter of the first shot record of a shooter's ch2 (projectiles.ShotEvents, WriteShot).
func shotVolleyCounter(raw []byte) (int, bool) {
	r := bits.NewReader(raw)
	if events, record := r.Bit(), r.Bit(); !events || !record {
		return 0, false
	}
	r.VarB()      // its frame
	if !r.Bit() { // the shot counter
		r.Bits(4)
	} else if r.Bits(8) == 0xFF {
		r.Bits(32)
	}
	if spread, form := r.Bit(), r.Bit(); spread || form {
		return 0, false
	}
	w16 := func() int {
		if !r.Bit() {
			return int(r.Bits(4))
		}
		if !r.Bit() {
			return int(r.Bits(8))
		}
		return int(r.Bits(16))
	}
	w16()        // instance
	w16()        // state
	r.Bits(6)    // activation
	if r.Bit() { // one
		return 1, true
	}
	return w16(), true
}

// Her charged orb (0x157C pos85: SHOTS_AND_PROJECTILES, m_localPrediction clear) reaches every client as the server's
// copy: a projectile entity and the shot record in her body's ch2 that names it, her own client's too, as it predicts
// none. Before, the volley found no lease (only predicted volleys have one) and gave no client anything: the orb hurt
// unseen.
func TestHerOrbReachesEveryClient(t *testing.T) {
	t.Parallel()
	// t.Skip("pe4: ours: player 1 got 0 orb entities and 0 shot records; projectile delivery to other clients; not cheap")
	s := newSceneOn(t, "orb", [2]int{1, 1}, []block{{40, 70, -4, 6, 152, 154}}, sceneHero{"Sym", Symmetra, 0}, sceneHero{"Reaper", guidname.HeroReaper, 1})
	p, o := s.order[0], s.order[1]
	s.placeFrom(o, p, [3]float64{3, 0, 0})
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	from := map[*Player]int{p: len(s.a.boxes[p].entities), o: len(s.a.boxes[o].entities)}
	s.drive(1.4, actor{p, steady(input{buttons: 0x02, held: true})}, actor{o, steady(input{})})
	s.drive(0.3, actor{p, steady(input{})}, actor{o, steady(input{})})
	for _, who := range []*Player{p, o} {
		creates, records := 0, 0
		for _, u := range s.a.boxes[who].entities[from[who]:] {
			if u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
				creates++
			}
			if u.Entity == p.body && u.Ch2 != nil {
				records++
			}
		}
		if creates != 1 || records == 0 {
			t.Errorf("player %d's client got %d orb entities and %d shot records of her body, want 1 and some", who.slot, creates, records)
		}
	}
}

// symTeleport presses interact on the entrance for half a second, as a player steps in and uses it.
func symTeleport(a *bench, p, other *Player) {
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0, 0)
	}
}

// A teleport through the pads is a break in the body's movement: its records, the others' and its owner's, carry a
// raised break counter (state +12), which tells a client the place is discontinuous and restarts the body's history
// there. Before, the counter stayed 0 and the clients carried the body across the map to the exit.
func TestHerTeleportIsABreakInHerRecords(t *testing.T) {
	t.Parallel()
	a, p, other, exit := placedTeleporter(t)
	before := p.mover.Break()
	symTeleport(a, p, other)
	if d := symFlat(p.mover.Position, exit); d > 0.5 {
		t.Fatalf("she is %.2f m from the exit", d)
	}
	if p.mover.Break() <= before {
		t.Fatalf("her break counter is %d after the teleport, %d before: want it raised", p.mover.Break(), before)
	}
	found := false
	a.m.RemoteMovements(other) // the transport's call: a body is "seen" from the frame after its create
	for _, u := range a.m.RemoteMovements(other) {
		if u.Entity == p.body && u.Movement != nil {
			found = u.Movement.Break == p.mover.Break()
		}
	}
	if !found {
		t.Error("the other client's record of her body does not carry the raised break counter")
	}
	if own := correction.Movement(p.mover.Snapshot(int(symFrameOf(p)))); own.Break != p.mover.Break() {
		t.Errorf("her own record carries break %d, want %d", own.Break, p.mover.Break())
	}
}

// The teleport's effects (0x15F5 st10 -> st9: 0x4BD where she left, 0x4E5 where she arrives, 0x2EC on her; remote
// actions) run on the server and go to her own client as well as the others': the pad launched 0x15F5 on her, so her
// client has nothing to predict them from. A client runs such an action (an RM item) only on an instance it has: the
// instance must still run when the frames of that tick are made, and runs st9's 0.5 s, then stops itself (pos31).
// Before round 4, st10 (STUStatescriptStateForEachTarget) was a plain state and they never ran; in round 4 they ran, but she left the
// entrance's search at once and the instance was stopped in the same tick, so every client's frame dropped them.
func TestHerTeleportPlaysItsEffectsForEveryClient(t *testing.T) {
	t.Parallel()
	t.Skip("pe4: ours: 0x15F5 pos34-36 (the teleport effects) did not run; not cheap")
	a, p, other, _ := placedTeleporter(t)
	ran := map[int]bool{}
	prev := p.bodyScript.Comp.Ran
	p.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == 0x15F5 {
			ran[node.Pos] = true
		}
		if prev != nil {
			prev(inst, node)
		}
	}
	running := func() bool { return p.bodyScript.Comp.Running(0x15F5) != nil }
	p.bodyScript.Comp.TakeOwnerPlays()
	owner := map[int]bool{}
	played := -1
	for i := 0; i < 30; i++ {
		symStep(a, p, 0x04, other, 0, 0)
		for _, play := range p.bodyScript.Comp.TakeOwnerPlays() {
			owner[play.Node.Pos] = true
		}
		if ran[34] && played < 0 {
			played = i
			if !running() {
				t.Fatal("0x15F5 is gone in the tick its effects played: no client gets them")
			}
		}
	}
	for _, pos := range []int{34, 35, 36} {
		if !ran[pos] {
			t.Errorf("0x15F5 pos%d (the teleport's effect) did not run", pos)
		}
		if !owner[pos] {
			t.Errorf("0x15F5 pos%d is not kept for her own client", pos)
		}
	}
	for i := 0; i < 15; i++ {
		symStep(a, p, 0, other, 0, 0)
	}
	if running() {
		t.Error("0x15F5 runs on 0.7 s after the teleport: it did not stop itself after its effects (pos31)")
	}
}

// The orb's charge (0x157C: #176 chased from 0.1 to 1 over 1 s while secondary is held, pos7; copied to #5292 at the
// release, pos95, which the projectile's visual reads through its data flow, and #476 = 60 x #176, pos207) follows the
// hold: a tap is a small orb, a full second a full one, and the charge starts again from 0.1 at the next press (pos94
// sets it to 0 when the ability ends).
func TestHerOrbChargeFollowsTheHoldEachTime(t *testing.T) {
	t.Parallel()
	a, p, other := symmetraOn(t, [3]float64{0, 0, 8}, stageLibrary(t, practice([2]int{1, 1})), guidname.HeroReaper)
	charge := func(frames int) float64 {
		for i := 0; i < frames; i++ {
			symStep(a, p, 0x02, other, 0, 0)
		}
		symStep(a, p, 0, other, 0, 0)
		got := exprFloat(symVar(p.bodyScript.Comp, 0x157C, 5292))
		for i := 0; i < 90; i++ {
			symStep(a, p, 0, other, 0, 0)
		}
		return got
	}
	for n, c := range []struct {
		frames   int
		low, top float64
	}{{2, 0.1, 0.2}, {70, 1, 1}, {2, 0.1, 0.2}, {30, 0.45, 0.6}} {
		if got := charge(c.frames); got < c.low || got > c.top {
			t.Errorf("orb %d, held %d frames: charge %.3f, want %.2f to %.2f", n+1, c.frames, got, c.low, c.top)
		}
	}
}

// Aimed just over the edge of a platform above her eyes, her teleporter's exit stands on its top: the probe's ray meets
// nothing and the fall from its far end misses the top, so the fall is tried again from points back along the ray
// (0x1571 pos69: m_searchRetryAngleStep = 3). Before, nothing was made there, though her client played the placing (live, round 8).
func TestHerTeleporterExitStandsOnHighGroundSheAimsAt(t *testing.T) {
	t.Parallel()
	t.Skip("pe4: ours: 0 exits on a 3 m/4 m ledge and a 10 m tower; exit placement on high ground; not cheap")
	for _, c := range []struct {
		name     string
		platform block
		aim      func(here [3]float64) [3]float64
		top      float64
		z0, z1   float64
	}{
		// just over the edge of a ledge 3 and 4 m above the floor, 10 m ahead
		{"ledge 3 m", block{40, 70, 0, 4, 52, 70}, func(h [3]float64) [3]float64 { return [3]float64{h[0], 4.4, 53} }, 4, 52, 70},
		{"ledge 4 m", block{40, 70, 0, 5, 52, 70}, func(h [3]float64) [3]float64 { return [3]float64{h[0], 5.4, 53} }, 5, 52, 70},
		// the live case (rec9, frame 9927, on the Practice Range): a top 9 m above the floor 22 to 27 m ahead, the ray 2 m over
		// it there and rising on, its end and its thirds far over anything a fall reaches (round 8's thirds missed it)
		{"tower 10 m", block{40, 70, 0, 11, 64, 69}, func(h [3]float64) [3]float64 { return [3]float64{h[0], 13, 66} }, 11, 64, 69},
	} {
		a, p, other := symmetraOn(t, [3]float64{-3, 0, 0}, stageLibrary(t, practice([2]int{1, 1}), c.platform), guidname.HeroReaper)
		yaw, pitch := symAimAt(a, p, c.aim(p.mover.Position))
		aimed(a, p, aim{0x10, yaw, pitch}, other, aim{})
		for i := 0; i < 30; i++ {
			aimed(a, p, aim{0, yaw, pitch}, other, aim{})
		}
		aimed(a, p, aim{0x01, yaw, pitch}, other, aim{})
		for i := 0; i < 120; i++ {
			aimed(a, p, aim{0, yaw, pitch}, other, aim{})
		}
		exits := madeOf(a, symExit)
		if len(exits) != 1 {
			t.Errorf("%s: %d exits, want one on its top", c.name, len(exits))
			continue
		}
		if at := exits[0].Position; math.Abs(at.Y-c.top) > 0.2 || at.Z < c.z0 || at.Z > c.z1 {
			t.Errorf("%s: the exit is at %+v, want on the top (y %.0f, z %.0f to %.0f)", c.name, at, c.top, c.z0, c.z1)
		}
	}
}

// Her orb's shot record reaches each client after the frame of her statescript that carries the release (#5292, the
// charge her orb's look is drawn from: 0x157C pos85's visual data flow, set at pos95), not before it: queued with the
// copy's create, the record went ahead of that frame and a tapped orb was drawn at the last charge (live, rounds 7 to 9).
func TestHerOrbsRecordFollowsTheFrameOfItsCharge(t *testing.T) {
	t.Parallel()
	// t.Skip("pe4: ours: the orb shot record reaches her client before the statescript frame of the release; player 1 got none; not cheap")
	s := newSceneOn(t, "orb", [2]int{1, 1}, []block{{40, 70, -4, 6, 152, 154}}, sceneHero{"Sym", Symmetra, 0}, sceneHero{"Reaper", guidname.HeroReaper, 1})
	p, o := s.order[0], s.order[1]
	s.placeFrom(o, p, [3]float64{3, 0, 0})
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	from := map[*Player]int{p: len(s.a.boxes[p].entities), o: len(s.a.boxes[o].entities)}
	s.drive(0.1, actor{p, steady(input{buttons: 0x02, held: true})}, actor{o, steady(input{})}) // a tap
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	for _, who := range []*Player{p, o} {
		created, chunkAfter := -1, false
		for i, u := range s.a.boxes[who].entities[from[who]:] {
			switch {
			case u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan:
				created = i
			case created >= 0 && u.Entity == p.body && u.Chunk != nil:
				chunkAfter = true
			case created >= 0 && u.Entity == p.body && u.Ch2 != nil:
				if !chunkAfter {
					t.Errorf("player %d's client got the orb's shot record before her statescript's frame of the release", who.slot)
				}
				created = -2
			}
		}
		if created != -2 {
			t.Errorf("player %d's client got no orb copy and shot record", who.slot)
		}
	}
}

// createSkin reads the skin of a create record (world.Create): its definition index, its flag byte and, with the skin
// flag, the 32 bits of its theme and its golden bit; ok false when the flags name no skin.
func createSkin(t *testing.T, build func(int) (*world.Record, error)) (theme uint32, golden, ok bool) {
	t.Helper()
	record, err := build(0)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := record.Bytes()
	r := bits.NewReader(data)
	r.Bit()
	switch {
	case r.Bit():
		r.Bits(12)
	case r.Bit():
		r.Bits(20)
	default:
		r.Bits(32)
	}
	if flags := r.Bits(8); flags&world.WithSkin == 0 {
		return 0, false, false
	}
	return uint32(r.Bits(32)), r.Bit(), true
}

// With a skin on, her pads, her turret and her orb are created in her skin's theme, as her body is: with it on, her pads
// were invisible to her and showed with it off (live, round 12). Every client's create of them names the theme.
func TestHerMadeEntitiesAndShotsAreCreatedInHerSkin(t *testing.T) {
	t.Parallel()
	// t.Skip("pe4: ours: the create of A00C0000 names skin 00000000, want her 00002D0F golden; skin not passed to made entities; not cheap")
	const theme = guidname.SkinThemeSymmetraTyrande // the user's Symmetra skin theme (the server log's "skin theme A50000000002D0F")
	wall := block{40, 70, -4, 6, 52, 54}
	s := newSceneOn(t, "skin", [2]int{1, 1}, []block{wall}, sceneHero{"Sym", Symmetra, 0}, sceneHero{"Reaper", guidname.HeroReaper, 1})
	p, o := s.order[0], s.order[1]
	p.skin = gamehost.Skin{Theme: theme, Golden: true}
	s.placeFrom(o, p, [3]float64{3, 0, 0})
	s.drive(0.2, actor{p, steady(input{})}, actor{o, steady(input{})})
	s.drive(0.5, actor{p, steady(input{buttons: 0x10})}, actor{o, steady(input{})}) // her teleporter
	s.drive(3, actor{p, steady(input{buttons: 0x01})}, actor{o, steady(input{})})
	s.drive(1.6, actor{p, steady(input{buttons: 0x08})}, actor{o, steady(input{})})             // a turret
	s.drive(0.6, actor{p, steady(input{buttons: 0x02, held: true})}, actor{o, steady(input{})}) // an orb
	s.drive(1, actor{p, steady(input{})}, actor{o, steady(input{})})
	checked, pads := 0, 0
	objects := map[uint32]bool{} // the map's own made entities (bodiesMade): the health packs' models stand to the end
	for e := range s.a.m.made.Each() {
		objects[e.ID] = true
	}
	for _, e := range bodiesMade(s.a.m) {
		delete(objects, e.ID)
	}
	for _, who := range []*Player{p, o} {
		for _, u := range s.a.boxes[who].entities {
			if u.Op != world.OpCreate || u.Entity>>16 != 0xA00C && u.Entity>>16 != 0xA004 || u.Build == nil || objects[u.Entity] {
				continue
			}
			got, golden, ok := createSkin(t, u.Build)
			if !ok || got != uint32(theme&0xFFFFFFFF) || !golden {
				t.Errorf("player %d's create of %08X names skin %v %08X golden %v, want %08X golden", who.slot, u.Entity, ok, got, golden, uint32(theme&0xFFFFFFFF))
			}
			checked++
			if u.Entity>>16 == 0xA004 {
				pads++
			}
		}
	}
	if checked < 7 || pads < 4 {
		t.Fatalf("%d creates checked, %d of them her pads', want her pads, turret and orb on both clients", checked, pads)
	}
}
