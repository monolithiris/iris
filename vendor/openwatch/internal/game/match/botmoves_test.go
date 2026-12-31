// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

// Catches: a filler's RIP-Tire driven straight at its enemy into the wall between them, and one set off a floor below its enemy.
func TestAFillersRipTireTakesTheWayRound(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Junkrat"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	bot, enemy, m := s.order[0], s.order[1], s.a.m
	s.acked = map[*Player]int{}
	s.placeFrom(enemy, bot, [3]float64{0, 0, 15})
	if _, err := m.FillUltimate(bot, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{enemy, steady(input{})}
	s.drive(0.3, actor{bot, steady(input{})}, idle)
	s.drive(0.05, actor{bot, steady(input{buttons: btnUltimate})}, idle)
	s.drive(2, actor{bot, steady(input{})}, idle)
	tire, _ := bot.steered()
	if bot.driven() == nil {
		t.Fatal("no RIP-Tire")
	}
	bot.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(bot)
	mi.steer, mi.steerRuns, mi.steerUntil = &steering{press: commands.Fire, within: 3, most: 1000}, -1, m.tick+1000
	mi.steerScript = bot.bodyScript

	at, foe := tire.Position, enemy.mover.Position
	corner := [3]float64{at[0] + 8, at[1], at[2]}
	mi.steerDrive = &botDrive{goal: foe, way: [][3]float64{corner, foe}, planned: m.tick, bestTick: m.tick, best: math.Inf(1)}
	var c commands.Command
	m.steer(bot, &c, m.tick)
	if off := math.Abs(float64(wrapYaw(c.Yaw - wayYaw(corner[0]-at[0], corner[2]-at[2])))); off > 1 || c.Forward != 127 {
		t.Fatalf("it leaves its way by %v, forward %d", off, c.Forward)
	}

	pressed := func(height float64) bool {
		enemy.mover.Relocate([3]float64{at[0] + 1, at[1] + height, at[2]})
		any := false
		for i := range tacticTap + pressGap {
			c = commands.Command{}
			m.steer(bot, &c, m.tick+i)
			any = any || c.Buttons == commands.Fire
		}
		return any
	}
	if pressed(6) {
		t.Error("it blows up a floor below its enemy")
	}
	if !pressed(0) {
		t.Error("beside its enemy it does not blow up")
	}
}

// Catches: Mercy leaving a team mate who died more than Resurrect's reach away, and one who walks into the enemies who stand over the body.
func TestAFillerWalksToADeadTeammateItCanRevive(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 3}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Mercy", heroNamed(t, "Mercy"), 0}, sceneHero{"Ally", heroNamed(t, "Soldier: 76"), 0},
		sceneHero{"Foe", heroNamed(t, "Soldier: 76"), 1}, sceneHero{"Foe two", heroNamed(t, "Soldier: 76"), 1})
	bot, ally, m := s.order[0], s.order[1], s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	s.placeFrom(ally, bot, [3]float64{0, 0, 11})
	for i, foe := range s.order[2:] {
		s.placeFrom(foe, bot, [3]float64{60, 0, float64(60 + 3*i)})
	}
	for range 2 * 62 {
		s.a.step()
	}
	if m.reviveGoal(bot, 1) != nil {
		t.Fatal("it goes to a living team mate")
	}
	if _, err := m.HurtBots(ally, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0); err != nil {
		t.Fatal(err)
	}
	s.a.step()
	if !m.combat.IsDead(ally) {
		t.Fatal("the team mate lives")
	}
	if m.reviveGoal(bot, 1) != ally {
		t.Fatal("it does not see the body to go to")
	}
	if m.reviveGoal(bot, reviveSafe-0.1) != nil {
		t.Error("hurt, it goes to the body")
	}
	kept := m.volumes
	m.volumes = append(slices.Clone(kept), mapobjs.Volume{Placeable: 1, Amount: 1000,
		Boxes: []mapobjs.Box{{Shape: graph.SphereShape, Centre: ally.mover.Position, Radius: 1}}})
	if m.reviveGoal(bot, 1) != nil {
		t.Error("it goes to a body over a pit that kills")
	}
	m.volumes[len(kept)].Boxes[0].Centre[1] -= 1.5 // half a metre under the floor
	if m.reviveGoal(bot, 1) != ally {
		t.Error("it leaves a body on a floor with a kill volume under it")
	}
	lies := ally.mover.Position
	ally.mover.Relocate([3]float64{lies[0], lies[1] + 1.5, lies[2]})
	s.a.step()
	if !ally.mover.Airborne() {
		t.Fatal("the body does not fall")
	}
	if m.reviveGoal(bot, 1) != nil {
		t.Error("it goes to a body that still falls to ground with a kill volume under it")
	}
	for i := 0; i < 2*62 && ally.mover.Airborne(); i++ {
		s.a.step()
	}
	m.volumes = kept
	away := [2][3]float64{s.order[2].mover.Position, s.order[3].mover.Position}
	for _, foe := range s.order[2:] {
		foe.mover.Relocate(ally.mover.Position)
	}
	if m.reviveGoal(bot, 1) != nil {
		t.Error("it goes to a body two enemies stand over")
	}
	for i, foe := range s.order[2:] {
		foe.mover.Relocate(away[i])
	}
	near := math.Inf(1)
	for range 5 * 62 {
		s.a.step()
		if ally.mover != nil && m.combat.IsDead(ally) {
			near = min(near, flat(bot.mover.Position, ally.mover.Position))
		} else {
			break
		}
	}
	if near > reviveNear {
		t.Errorf("it came no nearer than %.1f m", near)
	}
	if m.mindOf(bot).pressed["resurrect"] == 0 {
		t.Error("it did not press Resurrect")
	}
}

// Catches: Mercy walking on where her AI graph sends her, past a team mate she can revive.
func TestAFillerLeavesItsGraphsWalkToRevive(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Mercy", heroNamed(t, "Mercy"), 0}, sceneHero{"Ally", heroNamed(t, "Soldier: 76"), 0}, sceneHero{"Foe", heroNamed(t, "Soldier: 76"), 1})
	bot, ally, m := s.order[0], s.order[1], s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	s.placeFrom(ally, bot, [3]float64{0, 0, 11})
	s.placeFrom(s.order[2], bot, [3]float64{60, 0, 60})
	for range 2 * 62 {
		s.a.step()
	}
	at, names, engine := bot.mover.Position, m.deps.Names.AI(), bot.bot.brain.engine
	engine.Request(nodes.AIState{Kind: names.Move, Key: [3]int{900, 1, 1}}, true)
	engine.Request(nodes.AIState{Kind: names.AtTarget, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{
		names.AtTargetPlace: expr.Vec3{X: at[0], Y: at[1], Z: at[2] - 30},
	}}, true)
	for range 10 {
		s.a.step()
	}
	if !bot.bot.graphWalk.ownsMove || bot.lastCommand.Forward == 0 {
		t.Fatal("her graph does not walk her")
	}
	if _, err := m.HurtBots(ally, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0); err != nil {
		t.Fatal(err)
	}
	near := math.Inf(1)
	for range 5 * 62 {
		if s.a.step(); ally.mover != nil {
			near = min(near, flat(bot.mover.Position, ally.mover.Position))
		}
	}
	if near > reviveNear || m.mindOf(bot).pressed["resurrect"] == 0 {
		t.Errorf("she came no nearer than %.1f m; pressed %v", near, m.mindOf(bot).pressed)
	}
}

// Catches: a filler on its way to a body (planRevive) that its graph's walk still moves.
func TestTheWalkToABodyIsNotTheGraphs(t *testing.T) {
	t.Parallel()
	b := &heroBot{drive: &botDrive{}, mind: &botMind{plan: planObjective}}
	b.graphWalk.ownsMove, b.graphWalk.drive = true, &botDrive{}
	if b.walk(0) != b.graphWalk.drive {
		t.Error("the graph's walk does not move it to the objective")
	}
	if b.mind.plan = planRevive; b.walk(0) != b.drive {
		t.Error("the graph's walk moves it while it goes to a body")
	}
}

// Catches: Sombra's AI told of no health pack (the search's outputs listed as inputs, so no answer was ever written), not knowing where the
// pack is, and never turning to it while it holds the hack; and the hacked pack naming her body where its graph keeps her controller (0x0B1F
// n137), which has the clients of her own team show it as an enemy's (#658).
func TestAFillerSombraHacksAHealthPack(t *testing.T) {
	t.Parallel()
	a, bot := hurtFiller(t, true)
	hero, ok := a.m.deps.Heroes.Get(heroNamed(t, "Sombra"))
	if !ok {
		t.Fatal("no Sombra")
	}
	a.m.switchHeroAt(bot, hero, &bot.spawn)
	if br := bot.bot.brain; br != nil {
		br.script.Retire()
	}
	bot.bot.brain = nil // its next step makes Sombra's
	for range 62 {
		a.step()
	}
	pads := padsOf(a)
	pad := pads[0]
	at := pad.Position
	at[2] -= 7
	bot.mover.Use(nil, collision.FlatWorld(at[1], 5000))
	for range 12 * 62 {
		for _, p := range a.m.players {
			if p != bot && p.hasBody && p.mover != nil {
				p.mover.Relocate([3]float64{at[0] + 400, at[1], at[2]})
			}
		}
		bot.mover.Relocate(at)
		a.step()
		if expr.ToEntity(pad.Var(packs.Hacker)) == bot.body {
			const hackersController = 21709
			if got := expr.ToEntity(pad.Instance(hackStatus).FindVar(expr.InstanceScope, hackersController, false).Value()); got != bot.entity {
				t.Errorf("the pack names %08X as its hacker's controller, want %08X (her body is %08X)", got, bot.entity, bot.body)
			}
			return
		}
	}
	t.Fatalf("it hacked no pack in 12 s (its search answers %v)", bot.bot.brain.script.Comp.EntityVar(8884, true).Value())
}

// moverBench is a filler of a hero on a stage with an enemy far off, and step, which plays its move (travel) on a walk that asks for nothing
// but forward along the way, as drive leaves it.
type moverBench struct {
	a        *bench
	bot, foe *Player
	last     commands.Command
	pressed  int // every button it pressed
}

func newMoverBench(t *testing.T, hero string, blocks ...block) *moverBench {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, stageLibrary(t, game, blocks...) })
	b := &moverBench{a: a, bot: a.join(1, "Bot", 0), foe: a.join(2, "Foe", 1)}
	a.spawn(b.bot)
	a.spawn(b.foe)
	a.pick(b.bot, heroNamed(t, hero))
	a.pick(b.foe, heroNamed(t, "Reaper"))
	a.run(1)
	outOfSpawnRoom(b.bot)
	at := b.bot.mover.Position
	b.foe.mover.Relocate([3]float64{at[0] + 45, at[1], at[2]})
	a.run(6) // its abilities' first cooldowns
	b.bot.bot = &heroBot{fill: true, level: 3}
	a.m.mindOf(b.bot)
	b.bot.bot.mind.travel.next = 0
	return b
}

// walk gives it a way over these places.
func (b *moverBench) walk(way ...[3]float64) {
	b.bot.bot.drive = &botDrive{goal: way[len(way)-1], way: way, planned: b.a.m.tick, bestTick: b.a.m.tick, best: math.Inf(1)}
}

func (b *moverBench) step(forward int) {
	p, m := b.bot, b.a.m
	c := commands.Command{Yaw: b.last.Yaw, Pitch: b.last.Pitch, Forward: forward, Frame: symFrameOf(p) + 1, Subframe: commands.NoSubframe}
	m.travel(p, &c, m.tick)
	b.last, b.pressed = c, b.pressed|c.Buttons
	mind := p.bot
	p.bot = nil // a bot's own commands would go in after these
	p.TakeCommands([]commands.Command{c})
	b.a.run(0.016)
	p.bot = mind
}

// Catches: Widowmaker walking all the way round to a ledge she sees over her, and her hook thrown over its edge.
func TestAFillerHooksUpToALedgeOnItsWay(t *testing.T) {
	t.Parallel()
	ledge := block{-20, 90, 0, 6, 84, 110}
	b := newMoverBench(t, "Widowmaker", ledge)
	at := b.bot.mover.Position
	top := [3]float64{at[0], 6, 88}
	round := [][3]float64{{at[0] - 40, at[1], at[2]}, {at[0] - 40, 6, 100}, top}
	b.walk(top)
	if _, _, ok := b.a.m.shortcut(b.bot, heroMoves["Widowmaker"], b.bot.bot.drive); ok {
		t.Error("it hooks where the walk is as short")
	}
	b.walk(round...)
	high := at[1]
	for range 3 * 62 {
		b.step(0)
		high = max(high, b.bot.mover.Position[1])
	}
	// the stage has no navigation, which the hook's ledge assist needs to put her over the edge: caught, it still pulls her up the wall
	if high < at[1]+3 || b.pressed&abilityOne == 0 {
		t.Fatalf("it got %.1f m up the wall in 3 s (pressed %x)", high-at[1], b.pressed)
	}
}

// Catches: Symmetra never placing a teleporter, or standing before it, and a team mate who walks past the entrance of one that saves the walk.
func TestAFillerTakesItsTeleporterAndATeammateDoes(t *testing.T) {
	t.Parallel()
	b := newMoverBench(t, "Symmetra")
	at, m := b.bot.mover.Position, b.a.m
	far := [3]float64{at[0], at[1], at[2] + 20}
	round := [][3]float64{{at[0] - 30, at[1], at[2]}, {at[0] - 30, at[1], far[2]}, far}
	b.walk(round...)
	through := false
	for range 5 * 62 {
		b.step(0)
		if through = b.bot.mover.Position[2] > at[2]+15; through && b.bot.bot.mind.travel.phase == moveNone {
			break
		}
	}
	if !through {
		t.Fatalf("it is at %.1f after 5 s, its exit was for %.1f", b.bot.mover.Position, far)
	}
	b.bot.mover.Relocate([3]float64{at[0], at[1], at[2] - 2}) // as a team mate who comes by the entrance
	b.walk(round...)
	if g := m.gateAhead(b.bot, b.bot.bot.drive); g == nil {
		t.Fatal("no one else may take it")
	}
	b.walk([3]float64{at[0] - 30, at[1], at[2]})
	if g := m.gateAhead(b.bot, b.bot.bot.drive); g != nil {
		t.Error("it is taken by one who goes elsewhere")
	}
}

// Catches: Symmetra standing still for 7 s where the placement made no teleporter.
func TestAFillerWaitsNoLongForATeleporterThatIsNotMade(t *testing.T) {
	t.Parallel()
	b := newMoverBench(t, "Symmetra")
	at := b.bot.mover.Position
	st := &b.bot.bot.mind.travel
	*st = moveState{body: b.bot.body, phase: moveEnters, to: [3]float64{at[0], at[1], at[2] + 20}, last: at, since: b.a.m.tick - tacticTap}
	for range gateMade + 10 {
		b.step(127)
	}
	if st.phase != moveNone {
		t.Errorf("after %d ticks she still waits", gateMade+10)
	}
}

// Catches: Wrecking Ball walking a long way on its legs, rolling for a few metres, and a slam pressed with no enemy under it, or none pressed
// over one.
func TestAFillerRollsALongWayAndSlamsOntoAnEnemy(t *testing.T) {
	t.Parallel()
	b := newMoverBench(t, "Wrecking Ball")
	at := b.bot.mover.Position
	rolls := func() bool {
		v := b.bot.bodyScript.Comp.EntityVar(heroMoves["Wrecking Ball"].form, false)
		return v != nil && expr.Truthy(v.Value())
	}
	b.walk([3]float64{at[0], at[1], at[2] + 5})
	for range 62 {
		b.step(1)
	}
	if rolls() {
		t.Fatal("it rolls for 5 m")
	}
	b.walk([3]float64{at[0], at[1], at[2] + 60})
	for range 62 {
		b.step(1)
	}
	if !rolls() {
		t.Fatal("it does not roll for 60 m")
	}
	drop := func(foe [3]float64) bool {
		b.bot.mover.Relocate([3]float64{at[0], at[1] + 7, at[2]})
		b.foe.mover.Relocate(foe)
		b.pressed = 0
		for range 40 {
			b.step(1)
		}
		return b.pressed&commands.Crouch != 0
	}
	if drop([3]float64{at[0] + 45, at[1], at[2]}) {
		t.Error("it slams with no enemy under it")
	}
	if !drop([3]float64{at[0] + 3, at[1], at[2]}) {
		t.Error("it does not slam onto the enemy under it")
	}
}

// Catches: Sombra's AI throwing her translocator away again at full health, for it took none to be out, and never going back to it hurt: nothing
// told it of the damage she took.
func TestAFillerSombraGoesBackToHerTranslocatorHurt(t *testing.T) {
	t.Parallel()
	a, bot := hurtFiller(t, true)
	hero, ok := a.m.deps.Heroes.Get(heroNamed(t, "Sombra"))
	if !ok {
		t.Fatal("no Sombra")
	}
	a.m.switchHeroAt(bot, hero, &bot.spawn)
	if br := bot.bot.brain; br != nil {
		br.script.Retire()
	}
	bot.bot.brain = nil
	for range 62 {
		a.step()
	}
	br := bot.bot.brain
	stands := a.m.graphVarStands(bot, br, nil)
	if got := stands(bot.body, 215); got != 0 {
		t.Fatalf("with none out her AI is told %v", got)
	}
	bot.bodyScript.Comp.EntityVar(8925, true).SetBase(expr.Vec3{X: 1})
	if got := stands(bot.body, 215); got != 1 {
		t.Errorf("with one out her AI is told %v", got)
	}
	br.hurt = recentDamage{}
	br.hurt.take(bot.body, 200)
	br.hurt.take(bot.body, 140)
	if got := stands(bot.body, recentDamageVar); got != 60.0 {
		t.Errorf("60 damage: her AI is told %v", got)
	}
	for range 62 * 3 {
		br.hurt.take(bot.body, 140)
	}
	if got := stands(bot.body, recentDamageVar); got != 0.0 {
		t.Errorf("3 s later her AI is told %v", got)
	}
}

// Catches: no volume for Sombra's translocator, or one no team mate is by, or one the enemy holds.
func TestAHeldVolumeHasATeammateAndNoEnemies(t *testing.T) {
	t.Parallel()
	soldier := heroNamed(t, "Soldier: 76")
	s := s115MapScene(t, guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", sceneHero{"Mate", soldier, 0},
		sceneHero{"Bot", soldier, 0}, sceneHero{"Foe", soldier, 1})
	m, mate, bot, foe := s.a.m, s.order[0], s.order[1], s.order[2] // the bot asks; the map seats one a side
	grid := m.navigation()
	for i := 0; i < 3000 && grid == nil; i++ {
		time.Sleep(10 * time.Millisecond)
		grid = m.navigation()
	}
	if grid == nil || !grid.HasTactical() {
		t.Skip("no tactical volumes for Gibraltar")
	}
	var centre [3]float64
	for id := 0; ; id++ {
		v, ok := grid.TacticalVolume(id)
		if !ok {
			t.Fatal("no volume on the main island outside the spawns")
		}
		centre = [3]float64{float64(v.Centroid[0]), float64(v.Centroid[1]), float64(v.Centroid[2])}
		if grid.MainIsland(v.Island) && !m.inServedRoom(bot.team, centre) && !m.inHostileRoom(bot.team, centre) {
			break
		}
	}
	foe.mover.Relocate([3]float64{4000, 0, 0})
	q := driver.VolumeQuery{At: expr.Vec3{X: centre[0], Y: centre[1], Z: centre[2]}, MostEnemies: 2, Advantage: 1, MainIsland: true, NoSpawns: true}
	mate.mover.Relocate(centre)
	if m.heldVolume(bot, q) < 0 {
		t.Error("none by a team mate")
	}
	foe.mover.Relocate(centre)
	if got := m.heldVolume(bot, q); got >= 0 {
		t.Errorf("volume %d, held by one of each side", got)
	}
	foe.mover.Relocate([3]float64{4000, 0, 0})
	mate.mover.Relocate([3]float64{4000, 0, 4000})
	if got := m.heldVolume(bot, q); got >= 0 {
		t.Errorf("volume %d, with no team mate near", got)
	}
}

// Catches: a move taken along the filler's own last way while its AI's graph walks it elsewhere.
func TestAFillersMoveFollowsTheWayItWalks(t *testing.T) {
	t.Parallel()
	b := newMoverBench(t, "Wrecking Ball")
	at := b.bot.mover.Position
	b.walk([3]float64{at[0], at[1], at[2] + 60}) // the way it had before its graph took over
	b.bot.bot.graphWalk = heroGraphWalk{body: b.bot.body, active: true, ownsMove: true}
	for range 62 {
		b.step(1)
	}
	if b.pressed&abilityOne != 0 {
		t.Error("it rolls for a way it does not walk")
	}
}

// Catches: a filler that dropped under the point taking the floor below it for a place on the point, and staying there (Oasis' University at
// (-193.9, 9.0, -6.5), 6 m under it: 91 s, MEASURED).
func TestAFillerUnderThePointGoesUpToIt(t *testing.T) {
	t.Parallel()
	s := s115MapScene(t, guidname.MapOasis, guidname.ModeControl, "Control", sceneHero{"Bot", heroNamed(t, "Soldier: 76"), 0})
	m := s.a.m
	grid := m.navigation()
	for i := 0; i < 3000 && grid == nil; i++ {
		time.Sleep(10 * time.Millisecond)
		grid = m.navigation()
	}
	if grid == nil {
		t.Skip("no navigation for Oasis")
	}
	under, point := [3]float64{-193.9, 9.0, -6.5}, expr.Vec3{X: -188.4, Y: 19.8}
	near := actorGoals{envelopes: []driver.PathEnvelope{{Center: point, Max: 9.5, MaxPref: 1, MinPref: 1, Reject: true}}}
	solve := func() *madeGoal {
		return m.solveActorGoal(s.order[0].body, under, driver.AIIntent{Move: true}, near, nil)
	}
	if g := solve(); !g.ok || g.point[1] > 12 {
		t.Skipf("the floor under the point is no place here: %+v", g)
	}
	near.objective = &[3]float64{point.X, 15.3, point.Z} // as objectivePoint has it in its round
	if g := solve(); !g.ok || g.point[1] < 12 {
		t.Errorf("it goes to %.1f (%v), the point is at %.1f", g.point, g.ok, point.Y)
	}
}
