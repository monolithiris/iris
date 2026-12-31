// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

func TestLucioballScoresFromAPlayersShot(t *testing.T) {
	lucioballGoal(t, false)
}

func TestLucioballLocksMovementOnTheKickoffAfterAGoal(t *testing.T) {
	a, _, _, _ := lucioballGoal(t, false)
	checkLucioballKickoffMovement(t, a, a.m.players[0], nil)
}

func TestLucioballBouncesOnAGlancingWallHit(t *testing.T) {
	wall := collision.NewWorld([]collision.Triangle9{
		{0, -12, -12, 0, 12, 12, 0, 12, -12},
		{0, -12, -12, 0, -12, 12, 0, 12, 12},
	}, nil, nil, "wall", nil)
	// Keep the normal speed above the resting-contact threshold after rounding.
	ball := physProp{
		position: [3]float64{1.04, 0, 1}, velocity: [3]float64{-1.5, 0, 10},
		radius: 1, restitution: 0.6, category: collision.Shots, sweepSphere: true,
	}
	for range 10 {
		stepPhysProp(&ball, wall, 0, world.TickSeconds)
	}
	if ball.position[0] < 0.999 || ball.velocity[0] <= 0 {
		t.Fatalf("want a rebound without crossing the wall: position %v velocity %v", ball.position, ball.velocity)
	}
}

func TestLucioballSydneyMakesAPlayableBall(t *testing.T) {
	const sydney = 0x0800000000000CEB
	game, ok := testDeps(t).Maps.Find(sydney, guidname.ModeLucioball, "Lúcioball", false, []int{3, 3})
	if !ok {
		t.Fatal("Lúcioball on Sydney Harbour Arena is unavailable")
	}
	a := newBenchCard(t, game, 0x35, func(d *Deps) { d.Settings.NoViewerFrames = true })
	player := a.join(1, "Solo", 0)
	a.spawn(player)
	a.pick(player, guidname.HeroLucio)
	a.run(30)
	const ballTag = 0x0D600000000002F7
	balls := a.m.modePlay.mode.Tagged(ballTag)
	if len(balls) != 1 || a.m.made == nil || a.m.made.Get(balls[0]) == nil {
		t.Fatalf("stage %d lists balls %08X, want one spawned ball", modeStage(a), balls)
	}
}

func TestLucioballLocksMovementDuringTheKickoffCountdown(t *testing.T) {
	game, library := lucioballStadium(t)
	for _, card := range []struct {
		name string
		id   uint64
	}{
		{"standard", 0x0630000000000035},
		{"remix", 0x0630000000000132},
		{"copa", guidname.CardCopaLucioball2021},
	} {
		t.Run(card.name, func(t *testing.T) {
			a := newBenchCard(t, game, card.id, func(d *Deps) {
				d.Collision = library
			})
			player := a.join(1, "Solo", 0)
			view := viewOf(t, a, player)
			wire := &scene{a: a, acked: a.acked}
			a.onTick = func() {
				a.m.RemoteMovements(player)
				wire.ack(player)
			}
			a.spawn(player)
			a.pick(player, guidname.HeroLucio)
			checkLucioballKickoffMovement(t, a, player, view)
		})
	}
}

func lucioballKickoffRemaining(a *bench) float64 {
	inst := a.m.modePlay.mode.Inst
	state := inst.MadeState(inst.Graph.Node(119).State)
	if state == nil || !state.Active {
		return 0
	}
	if clock := inst.FindVar(expr.InstanceScope, 384, false); clock != nil {
		return expr.Float(clock.Value())
	}
	return 0
}

func checkLucioballKickoffMovement(t *testing.T, a *bench, player *Player, view *clientview.Client) {
	t.Helper()
	const lockGraph = 0xC46
	lockState := a.m.deps.Graphs.Graph(lockGraph).Node(1).State
	atCountdown := func() bool {
		left := lucioballKickoffRemaining(a)
		return player.hasBody && left >= 2 && left <= 3
	}
	for end := a.now + 20; a.now < end && !atCountdown(); {
		a.step()
	}
	if !atCountdown() {
		t.Fatal("kickoff countdown did not reach three with a player ready")
	}
	if view != nil && !view.State(player.body, lockGraph, lockState) {
		t.Fatal("the client's body did not receive the kickoff movement lock")
	}
	walk := func() float64 {
		before := player.mover.Position
		for range 24 {
			player.TakeCommands([]commands.Command{{
				Frame: uint32(a.tick + 1), Forward: 127, Yaw: player.mover.Yaw, Subframe: commands.NoSubframe,
			}})
			a.step()
		}
		after := player.mover.Position
		return math.Hypot(after[0]-before[0], after[2]-before[2])
	}
	if travelled := walk(); lucioballKickoffRemaining(a) <= 0 || travelled > 0.03 {
		t.Fatalf("player walked %.3f m during the kickoff countdown", travelled)
	}
	for end := a.now + 12; a.now < end && lucioballKickoffRemaining(a) > 0; {
		a.step()
	}
	if lucioballKickoffRemaining(a) > 0 {
		t.Fatal("kickoff countdown did not end")
	}
	a.run(0.1)
	if view != nil && view.State(player.body, lockGraph, lockState) {
		t.Fatal("the client's body still has the kickoff movement lock after the countdown")
	}
	if travelled := walk(); travelled < 0.1 {
		t.Fatalf("player walked only %.3f m after kickoff", travelled)
	}
}

func TestLucioballStadiumsSelectTheirAnnouncer(t *testing.T) {
	const (
		flagObjective  = 0x0EE0000000000732
		countdownThree = 0x0EE0000000000059
	)
	for _, stadium := range []struct{ mapGUID, set uint64 }{
		{0x08000000000006B3, 0x07A0000000000138},
		{0x0800000000000793, 0x07A0000000000175},
		{0x0800000000000CDC, 0x07A00000000001BA},
	} {
		game, ok := testDeps(t).Maps.Find(stadium.mapGUID, guidname.ModeLucioball, "Lúcioball", false, []int{3, 3})
		if !ok {
			t.Fatalf("Lúcioball unavailable on map %X", stadium.mapGUID)
		}
		a := newBenchCard(t, game, 0x35, func(d *Deps) { d.Settings.NoViewerFrames = true })
		a.run(1)
		if got := activeVoiceSet(a.m.modePlay.mode.Comp, GameModeEntity); got != stadium.set {
			t.Errorf("%s activated voice set %X, want %X", game.Name, got, stadium.set)
		}
		if _, said := a.m.modeSpeak(nodes.Speech{Speaker: GameModeEntity, Stimulus: flagObjective}); said {
			t.Errorf("%s played the flag objective line", game.Name)
		}
		if _, said := a.m.modeSpeak(nodes.Speech{Speaker: GameModeEntity, Stimulus: countdownThree}); !said {
			t.Errorf("%s did not play the stadium countdown", game.Name)
		}
	}
}

func TestCopaLucioballSpawnsOneBallPerKickoff(t *testing.T) {
	game, library := lucioballStadium(t)
	a := newBenchCard(t, game, guidname.CardCopaLucioball2021, func(d *Deps) {
		d.Collision, d.Settings.NoViewerFrames = library, true
	})
	player := a.join(1, "Solo", 0)
	a.spawn(player)
	a.pick(player, guidname.HeroLucio)

	for round := range 2 {
		var ball uint32
		for end := a.now + 45; a.now < end; {
			a.run(0.1)
			if a.m.made == nil {
				continue
			}
			for _, e := range a.m.made.Entities() {
				if e.Gone() || !isLucioball(e.Definition) {
					continue
				}
				if ball != 0 && ball != e.ID {
					t.Fatalf("kickoff %d spawned ball 0x%X after 0x%X in stage %d", round+1, e.ID, ball, modeStage(a))
				}
				ball = e.ID
			}
		}
		if ball == 0 {
			t.Fatalf("kickoff %d spawned no ball in stage %d", round+1, modeStage(a))
		}
		if round == 0 {
			const resetBalls = 0x0240000000000D39 // 0xF9D n315 resets the ball set.
			a.m.modePlay.mode.Deliver(GameModeEntity, resetBalls, nil, GameModeEntity)
			a.run(0.1)
			if e := a.m.made.Get(ball); e != nil && !e.Gone() {
				t.Fatalf("reset left ball 0x%X in play", ball)
			}
		}
	}
}

func TestLucioballRemixLaunchesAGoldBallAlongsideTwoRegularBalls(t *testing.T) {
	const remixCard = 0x0630000000000132
	game, library := lucioballStadium(t)
	a := newBenchCard(t, game, remixCard, func(d *Deps) {
		d.Collision, d.Settings.NoViewerFrames = library, true
	})
	for team := range 2 {
		player := a.join(uint64(team+1), "Player", team)
		a.spawn(player)
		a.pick(player, guidname.HeroLucio)
	}
	var sawThree bool
	var peak float64
	for end := a.now + 55; a.now < end; {
		a.step()
		regular, gold := 0, 0
		for id, ball := range a.m.rigidBodies {
			e := a.m.made.Get(id)
			if e == nil || e.Gone() {
				continue
			}
			switch e.Definition {
			case lucioballDefinition:
				regular++
			case lucioballRemixDefinition:
				gold++
				peak = max(peak, math.Hypot(ball.velocity[0], ball.velocity[2]))
			}
		}
		sawThree = sawThree || regular == 2 && gold == 1
	}
	if !sawThree || peak < 1 || peak > 20 {
		t.Fatalf("Remix had two regular balls and a gold ball: %v, gold peak horizontal speed %.2f m/s", sawThree, peak)
	}
}

func TestLucioballAGoalSpoolsItsOwnReplay(t *testing.T) {
	a, clients, scorer, ball := lucioballGoal(t, true)
	for end := a.now + 6; a.now < end; {
		a.run(0.1)
		if len(clients[0].pieces) != 0 && len(clients[1].pieces) != 0 {
			break
		}
	}
	instance := a.m.modePlay.mode.Comp.Running(0xF9D)
	spool := instance.MadeState(instance.Graph.Node(154).State)
	if spool == nil || !spool.Active {
		t.Fatal("the goal did not start the mode's reel spool state")
	}
	wantID := instance.FindVar(expr.InstanceScope, 1374, false)
	for i, client := range clients {
		var announcement jamcodec.Message
		for _, m := range client.sent {
			if m.id == reel.AnnouncementID && jamcodec.IntAt(m.value, "+0x94") == reel.KindGoal {
				announcement = m.value
			}
		}
		if announcement == nil || wantID == nil || jamcodec.IntAt(announcement, "+0x98") != int64(expr.Int(wantID.Value())) {
			t.Fatalf("client %d received no type 4 transfer for the reel the goal spools", i)
		}
		if !client.view.State(GameModeEntity, 0xF9D, spool.Index) ||
			expr.Int(client.view.Var(GameModeEntity, 0xF9D, 1374)) != expr.Int(wantID.Value()) {
			t.Fatalf("client %d did not decode the goal spool state with its replay ID %v", i, wantID.Value())
		}
		if _, err := a.m.deps.Messages.Encode(reel.AnnouncementID, announcement); err != nil {
			t.Fatalf("client %d goal replay announcement does not encode: %v", i, err)
		}
		if graph := jamcodec.UintAt(announcement, "+0xA0"); graph != 0x0580000000000C70 {
			t.Fatalf("client %d goal camera graph = %#x, want 0xC70", i, graph)
		}
		bag, _ := announcement["+0xA8"].([]byte)
		if !bytes.HasPrefix(bag, []byte{0, 0, 0xC3, 0x73, 0x06, 0x40, 0x02}) {
			t.Fatalf("client %d replay message header = %x, want message 0x0673", i, bag)
		}
		params, err := driver.ReadBag(bag)
		if err != nil {
			t.Fatal(err)
		}
		if p := params.ByID; expr.ToEntity(p[0x5C]) != scorer || expr.ToEntity(p[0x394]) != ball ||
			expr.ToEntity(p[0x398]) != ball || p[0x39B] != 0 || p[0x408] != (expr.Asset{GUID: 0x0DC0000000000004}) {
			t.Fatalf("client %d goal replay parameters = %v", i, p)
		}
		data, err := reel.Assemble(int(jamcodec.UintAt(announcement, "+0x90")), int(jamcodec.IntAt(announcement, "+0x8C")), client.pieces)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := servertest.ReadReelWith(data, a.m.deps.Messages)
		if err != nil {
			t.Fatalf("client %d received an invalid reel: %v", i, err)
		}
		if replay.LengthMS < 9900 || replay.LengthMS > 10100 {
			t.Fatalf("client %d received a %d ms reel, want 10 s", i, replay.LengthMS)
		}
		var movedBall bool
		for _, frame := range replay.Frames {
			for _, entity := range frame.Records {
				movedBall = movedBall || entity.Entity == ball && entity.Movement != nil
			}
		}
		if !movedBall {
			t.Fatalf("client %d reel omitted the scoring ball's motion", i)
		}
	}
}

type goalReplayBox struct {
	*testBox
	view   *clientview.Client
	pieces [][]byte
}

func (c *goalReplayBox) QueuePiece(piece []byte, _ bool) {
	c.pieces = append(c.pieces, piece)
}

func lucioballStadium(t *testing.T) (catalog.GameMap, *collision.Library) {
	t.Helper()
	const stadium, mode = guidname.MapEstadioDasRas, guidname.ModeLucioball
	game, ok := testDeps(t).Maps.Find(stadium, mode, "Lúcioball", false, []int{3, 3})
	if !ok {
		t.Fatal("Lúcioball on Estádio das Rãs is unavailable")
	}
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	if _, err := os.Stat(filepath.Join(dir, "06B3.col")); err != nil {
		t.Skipf("Estádio das Rãs collision: %v", err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, installedGamePathFile(t), testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	modeGUID := game.ModeGUID
	library.WorldWhenReady(stadium, game.Name, &modeGUID)
	library.Wait()
	return game, library
}

func lucioballGoal(t *testing.T, wire bool) (*bench, [2]*goalReplayBox, uint32, uint32) {
	t.Helper()
	game, library := lucioballStadium(t)
	a := newBenchCard(t, game, 0x35, func(d *Deps) {
		d.Collision, d.Settings.NoViewerFrames = library, !wire
		if wire {
			var err error
			d.Messages, err = messages.Load(testutil.DataDir(t))
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	shooter := a.join(1, "Shooter", 0)
	keeper := a.join(2, "Keeper", 1)
	var clients [2]*goalReplayBox
	players := [2]*Player{shooter, keeper}
	wireState := &scene{a: a, acked: a.acked}
	for i, p := range players {
		if wire {
			clients[i] = &goalReplayBox{testBox: a.boxes[p], view: viewOf(t, a, p)}
			p.Attach(clients[i])
		}
	}
	record := func() {
		if wire {
			for _, p := range players {
				a.m.RemoteMovements(p)
				wireState.ack(p)
			}
		}
	}
	a.onTick = record
	for _, p := range players {
		a.spawn(p)
		a.pick(p, guidname.HeroLucio)
	}
	var ball *entities.Entity
	for end := a.now + 100; a.now < end; {
		a.run(0.5)
		if a.m.made == nil || !a.m.controlReleased() || lucioballKickoffRemaining(a) > 0 {
			continue
		}
		for _, e := range a.m.made.Entities() {
			if e.Definition == lucioballDefinition && !e.Gone() {
				ball = e
				break
			}
		}
		if ball != nil {
			break
		}
	}
	if ball == nil || !shooter.hasBody || !keeper.hasBody || a.m.baseWorld() == nil {
		t.Fatalf("no body or ball when the kickoff started (stage %d)", modeStage(a))
	}
	var target [3]float64
	for _, o := range a.m.byID {
		if _, goal := o.Runs(0xC2C); goal && len(o.Area) > 0 && o.Area[0].Centre[0] > 0 {
			target = o.Area[0].Centre
			break
		}
	}
	if target == [3]float64{} {
		t.Fatal("no goal volume on the map")
	}
	a.run(1)
	if wire {
		a.run(4) // Leave a full ten seconds available when the goal graph cuts its reel.
	}
	// Set up the shot just outside the mouth of the goal. The real team's goal
	// volume and the collision still decide when the ball crosses the line.
	floorRay := [3]float64{target[0] - 12, target[1], target[2]}
	floor, _, ok := a.m.baseWorld().RayHit(floorRay, [3]float64{0, -1, 0}, 10, collision.Kept, nil)
	if !ok {
		t.Fatalf("no pitch below %v", floorRay)
	}
	pitch := floorRay[1] - floor
	ball.Position = expr.Vec3{X: floorRay[0], Y: pitch + 1, Z: floorRay[2]}
	keeper.mover.Relocate([3]float64{floorRay[0], pitch, floorRay[2] - 0.5})
	a.run(0.05)
	if who := expr.ToEntity(compVar(ball.Component(), 8118)); who != keeper.body {
		t.Fatalf("a player's physical contact credited %08X, want keeper %08X", who, keeper.body)
	}
	keeper.mover.Relocate([3]float64{0, 1, 15})
	ball.Position = expr.Vec3{X: floorRay[0], Y: pitch + 1, Z: floorRay[2]}
	a.run(0.1)
	start := ball.Position
	dx, dz := target[0]-start.X, target[2]-start.Z
	length := math.Hypot(dx, dz)
	behind := [3]float64{start.X - 2*dx/length, start.Y, start.Z - 2*dz/length}
	if floor, _, ok := a.m.baseWorld().RayHit(behind, [3]float64{0, -1, 0}, 10, collision.Kept, nil); ok {
		behind[1] -= floor
	}
	shooter.mover.Relocate(behind)
	yaw := int(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))
	progress := 0.0
	a.onTick = func() {
		record()
		position := ball.Position
		progress = max(progress, ((position.X-start.X)*dx+(position.Z-start.Z)*dz)/length)
	}
	a.press(shooter, btnSecondary, 2, 6, yaw, 0)
	a.run(0.25)
	score := func() int {
		return expr.Int(compVar(a.m.modePlay.mode.Comp, 4912))
	}
	for end := a.now + 6; a.now < end && score() == 0; {
		a.run(0.1)
	}
	if progress <= 0.25 {
		t.Fatalf("shot moved the ball %.2f m toward the goal, want a visible advance", progress)
	}
	if got := score(); got != 1 {
		t.Fatalf("score after shooting into the goal = %d, want 1 (progress %.2f m, ball %+v)", got, progress, ball.Position)
	}
	if who := expr.ToEntity(compVar(ball.Component(), 8118)); who != shooter.body {
		t.Errorf("the ball credited %08X, want the player who shot it %08X", who, shooter.body)
	}
	a.onTick = record
	return a, clients, shooter.entity, ball.ID
}
