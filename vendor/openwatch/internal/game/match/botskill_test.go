// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// The conventions a filler's aim stands on: forward is (sin yaw, cos yaw) over (x, z), a command's pitch is positive looking down.
func TestWayAnglesAndCommandAnglesKeepTheCommandsConventions(t *testing.T) {
	t.Parallel()
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	cases := []struct {
		name       string
		to         [3]float64
		yaw, pitch float64
		cy, cp     int
	}{
		{"along +z", [3]float64{0, 0, 5}, 0, 0, 0, 0},
		{"along +x", [3]float64{5, 0, 0}, math.Pi / 2, 0, 16384, 0},
		{"along -x", [3]float64{-5, 0, 0}, -math.Pi / 2, 0, -16384, 0},
		{"up", [3]float64{0, 5, 5}, 0, math.Pi / 4, 0, -8192},
		{"down", [3]float64{0, -5, 5}, 0, -math.Pi / 4, 0, 8192},
	}
	for _, c := range cases {
		yaw, pitch := wayAngles([3]float64{}, c.to)
		if !near(yaw, c.yaw) || !near(pitch, c.pitch) {
			t.Errorf("%s: angles %v %v, want %v %v", c.name, yaw, pitch, c.yaw, c.pitch)
		}
		if cy, cp := commandAngles(yaw, pitch); cy != c.cy || cp != c.cp {
			t.Errorf("%s: command %d %d, want %d %d", c.name, cy, cp, c.cy, c.cp)
		}
	}
	if cy, _ := commandAngles(math.Pi, 0); cy != -32768 {
		t.Errorf("half a turn is %d, want the s16's -32768", cy)
	}
}

// Catches: an aim that turns the long way across the wrap, or faster than its AI lets it.
func TestSkilledTurnTakesTheShortWayWithinItsRates(t *testing.T) {
	t.Parallel()
	s := &botSkills[2]
	yaw, _ := skilledTurn(s, deg(179), 0, deg(-179), 0, 0, 0, world.TickSeconds)
	if off := math.Remainder(yaw-deg(179), 2*math.Pi); off <= 0 || off > deg(2) {
		t.Errorf("from 179 to -179 it turned %v degrees, want a little of the 2 the short way", off*180/math.Pi)
	}
	most := s.turnRate * world.TickSeconds
	yaw, pitch := skilledTurn(s, 0, 0, 3, 1.5, 0, 0, world.TickSeconds)
	if math.Abs(yaw) > most+1e-9 || math.Abs(pitch) > most+1e-9 {
		t.Errorf("turned %v %v in a tick, the rate lets %v", yaw, pitch, most)
	}
	limit := 0.5
	yaw, pitch = skilledTurn(s, 0, 0, 3, 1.5, limit, limit, world.TickSeconds)
	if most := limit * world.TickSeconds; math.Abs(yaw) > most+1e-9 || math.Abs(pitch) > most+1e-9 {
		t.Errorf("turned %v %v in a tick, its AI lets %v", yaw, pitch, most)
	}
	_, pitch = skilledTurn(s, 0, maxPitch, 0, 3, 0, 0, world.TickSeconds)
	if pitch > maxPitch {
		t.Errorf("pitch %v goes over %v", pitch, maxPitch)
	}
}

// Catches: a bot flipping between walking back and fighting on the line, and a level that should never go back.
func TestDecidePlanHoldsARetreatUntilItHasRecovered(t *testing.T) {
	t.Parallel()
	s := &botSkills[1]
	steps := []struct {
		name         string
		was          botPlan
		health       float64
		pack, target bool
		want         botPlan
	}{
		{"healthy with a target", planObjective, 1, true, true, planFight},
		{"nothing to do", planFight, 1, true, false, planObjective},
		{"hurt", planFight, s.retreat - 0.01, true, true, planRetreat},
		{"hurt with no pack fights", planFight, s.retreat - 0.01, false, true, planFight},
		{"over the line stays back", planRetreat, s.retreat + 0.01, true, true, planRetreat},
		{"recovered", planRetreat, s.recovered, true, true, planFight},
		{"the pack went", planRetreat, s.retreat - 0.01, false, false, planObjective},
		{"same health, not back yet", planFight, s.retreat + 0.01, true, true, planFight},
	}
	for _, c := range steps {
		if got := decidePlan(s, c.was, c.health, c.pack, c.target); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if got := decidePlan(&botSkills[0], planFight, 0.01, true, true); got != planFight {
		t.Errorf("the lowest level went back: %d", got)
	}
}

func TestTheLevelsGetBetterInEveryNumber(t *testing.T) {
	t.Parallel()
	for i := 1; i < len(botSkills); i++ {
		a, b := botSkills[i-1], botSkills[i]
		if b.reaction >= a.reaction || b.perception >= a.perception || b.turnRate <= a.turnRate || b.track <= a.track ||
			b.wander >= a.wander || b.fireCone >= a.fireCone || b.lead <= a.lead || b.grace <= a.grace {
			t.Errorf("level %d is not better than level %d: %+v, %+v", i+1, i, b, a)
		}
	}
	if longest := botSkills[0].perception / world.TickSeconds; int(longest)+speedTicks >= pictureTicks {
		t.Errorf("the picture of %d ticks does not hold %v ticks and a speed", pictureTicks, longest)
	}
}

// The picture runs behind, and takes no speed from a teleport.
func TestAPictureRunsBehindItsTarget(t *testing.T) {
	t.Parallel()
	mi := &botMind{visible: true}
	if _, ok := mi.pictured(3); ok {
		t.Fatal("a picture from nothing")
	}
	for i := 0; i < pictureTicks*2; i++ {
		mi.see(i, [3]float64{float64(i) * 5 * world.TickSeconds, 0, 0})
	}
	last := float64(pictureTicks*2-1) * 5 * world.TickSeconds
	at, _ := mi.pictured(10)
	if want := last - 10*5*world.TickSeconds; math.Abs(at[0]-want) > 1e-9 {
		t.Errorf("10 ticks back it is at %v, want %v", at[0], want)
	}
	if v := mi.pictureSpeed(2); math.Abs(v[0]-5) > 1e-9 {
		t.Errorf("speed %v, want 5", v)
	}
	mi.see(pictureTicks*2, [3]float64{1000, 0, 0})
	if v := mi.pictureSpeed(0); v != ([3]float64{}) {
		t.Errorf("a teleport's speed %v", v)
	}
	mi.visible = false
	if v := mi.pictureSpeed(2); v != ([3]float64{}) {
		t.Errorf("a hidden target's speed %v", v)
	}
}

// The levels' aim, with no game: a mover at the bot's own place, a target strafing 15 m off at a hero's 5.5 m/s. How often it is on
// the target falls with the level; the best level must be on it nearly always and the worst must miss a good part of the time.
func TestTheLevelsHitAMovingTargetInOrder(t *testing.T) {
	t.Parallel()
	share := make([]float64, len(botSkills))
	for i := range botSkills {
		s := &botSkills[i]
		mi := &botMind{rng: rand.New(rand.NewSource(1)), visible: true}
		yaw, pitch := 0.0, 0.0
		on, n := 0, 0
		x, way := 0.0, 5.5
		for tick := 0; tick < 3000; tick++ {
			if tick%60 == 0 {
				way = -way
			}
			x += way * world.TickSeconds
			mi.see(tick, [3]float64{x, 0, 15})
			at, _, _ := mi.believed(s)
			wantYaw, wantPitch := wayAngles([3]float64{}, at)
			dy, dp := mi.wandered(s, world.TickSeconds)
			yaw, pitch = skilledTurn(s, yaw, pitch, wantYaw+dy, wantPitch+dp, 0, 0, world.TickSeconds)
			if tick < 100 {
				continue
			}
			n++
			true0, _ := wayAngles([3]float64{}, [3]float64{x, 0, 15})
			if math.Abs(math.Remainder(true0-yaw, 2*math.Pi))*15 < targetWidth {
				on++
			}
		}
		share[i] = float64(on) / float64(n)
		t.Logf("level %d: on the target %.0f%% of the time", i+1, share[i]*100)
	}
	if !(share[0] < share[1] && share[1] < share[2]) || share[2] < 0.6 || share[0] > 0.3 || share[1] < share[0]*1.5 {
		t.Errorf("shares %v", share)
	}
}

// vsAILevel starts Gibraltar with the AI's team at a level.
func vsAILevel(t *testing.T, level int) (*bench, *Player) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: level}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, serverOnly(nil))
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	return a, p
}

// Every level's fillers fight in the running match: they hold targets and take health off each other, and the ones that go back do.
func TestFillersOfEveryLevelFight(t *testing.T) {
	testutil.Alone(t) // long filler fight; under package load it outlives the match binary's TEST_TIMEOUT
	t.Parallel()
	for level := 1; level <= 3; level++ {
		a, p := vsAILevel(t, level)
		untilControl(t, a, p)
		engaged, hurt, strafed, back := 0, 0, 0, 0
		was := map[*Player]float64{}
		for i := 0; i < 62*60; i++ {
			a.step()
			for team := 0; team < 2; team++ {
				for _, b := range botsOf(a.m, team) {
					if !b.hasBody || b.bot.brain == nil {
						continue
					}
					if b.bot.brain.target != 0 {
						engaged++
					}
					if b.bot.mind != nil && b.bot.mind.plan == planRetreat {
						back++
					}
					if b.bot.mind != nil && b.bot.mind.strafeUntil != 0 {
						strafed++
					}
					if v := a.m.combat.Vitals(b.body); v != nil {
						if hp := v.Total(); hp < was[b] {
							hurt++
						}
						was[b] = v.Total()
					}
				}
			}
		}
		t.Logf("level %d: %d engaged bot-ticks, %d hurt ticks, %d retreating, %d after a strafe began", level, engaged, hurt, back, strafed)
		if engaged == 0 || hurt == 0 {
			t.Errorf("level %d: engaged %d, hurt %d", level, engaged, hurt)
		}
		if level == 1 && (back != 0 || strafed != 0) { // both teams play at the card's level
			t.Errorf("the lowest level went back %d or strafed %d", back, strafed)
		}
	}
}

// hurtFiller finds a live filler near a pack after the players have control.
func hurtFiller(t *testing.T, outsideSpawn bool) (*bench, *Player) {
	t.Helper()
	a, p := vsAILevel(t, 3)
	// the map's collision load (with no data it ends at once, but later under load): a hero bot does not step meanwhile (mapLoading)
	for i := 0; i < 3000 && a.m.mapLoading(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	untilControl(t, a, p)
	for i := 0; i < 62*20; i++ {
		a.step()
		for _, b := range botsOf(a.m, 1) {
			if b.hasBody && b.bot.brain != nil && a.m.combat.Vitals(b.body) != nil && (!outsideSpawn || !a.m.inServedRoom(b.team, b.feet())) {
				if _, ok := a.m.nearestPack(b); ok {
					return a, b
				}
			}
		}
	}
	t.Fatal("no filler near a pack in 20 s")
	return nil, nil
}

// A hurt filler walks to a live pack and takes it. Put the test floor at the pad's height.
func TestAHurtFillerWalksToAPackAndIsHealed(t *testing.T) {
	t.Parallel()
	a, bot := hurtFiller(t, true)
	pack, _ := a.m.nearestPack(bot)
	pads := padsOf(a)
	i := slices.IndexFunc(pads, func(r *mapobjs.Runner) bool { return r.Position == pack && packs.Here(r) })
	if i < 0 {
		t.Fatalf("no live pad at %v", pack)
	}
	pad := pads[i]
	at := bot.feet()
	at[1] = pack[1]
	bot.mover.Use(nil, collision.FlatWorld(pack[1], 5000))
	bot.mover.Relocate(at)
	start := flat(bot.feet(), pack)
	if start <= 1 || a.m.inServedRoom(bot.team, bot.feet()) {
		t.Fatalf("invalid starting point %v for the pad at %v (%.1f m away)", bot.feet(), pack, start)
	}
	// Keep allied healing out of the pickup test.
	for _, ally := range botsOf(a.m, bot.team) {
		if ally != bot && ally.hasBody && ally.mover != nil {
			away := ally.feet()
			away[0] -= 300
			ally.mover.Relocate(away)
		}
	}
	v := a.m.combat.Vitals(bot.body)
	hurtBody(a, bot, v.Total()*0.8)
	var beforeHeal, afterHeal float64
	walked, healed, available := false, false, true
	for i := 0; i < 62*12 && !(walked && healed); i++ {
		before := v.Total()
		a.step()
		walked = walked || flat(bot.feet(), pack) < 2.5 // the pad's area gives it from there
		here := packs.Here(pad)
		if available && !here && v.Total() > before {
			healed, beforeHeal, afterHeal = true, before, v.Total()
		}
		available = here
	}
	t.Logf("%.1f m to the pack, walked %v, pickup healed %.0f -> %.0f of %.0f", start, walked, beforeHeal, afterHeal, v.MostTotal())
	if !walked {
		t.Fatalf("it never reached the pack, %.1f m away", flat(bot.mover.Position, pack))
	}
	if !healed {
		t.Fatalf("the pack gave it nothing")
	}
}

// Catches: a filler held for good by a pack that gives it nothing (standing hurt under fire): here it stays hurt and the flat floor
// keeps it off the pad.
func TestARetreatThatGivesNoHealthEnds(t *testing.T) {
	inlineOffTick = true // the fillers' way searches answer on the tick that asked: the same match every run, whatever the load
	t.Cleanup(func() { inlineOffTick = false })
	a, bot := hurtFiller(t, false)
	v := a.m.combat.Vitals(bot.body)
	began, ended := -1, -1
	for i := 0; i < int((retreatMost+2)/world.TickSeconds) && ended < 0; i++ {
		v.Now = [3]float64{v.Most[0] * 0.1, 0, 0}
		a.step()
		plan := bot.bot.mind.plan
		if began < 0 && plan == planRetreat {
			began = i
		}
		if began >= 0 && plan != planRetreat {
			ended = i
		}
	}
	if began < 0 || ended < 0 {
		t.Fatalf("began %d, ended %d", began, ended)
	}
	if took := float64(ended-began) * world.TickSeconds; took < retreatMost-1 {
		t.Errorf("gave up after %.1f s, want about %v", took, retreatMost)
	}
	for i := 0; i < 560; i++ { // 9 s of the pause
		v.Now = [3]float64{v.Most[0] * 0.1, 0, 0}
		a.step()
		if bot.bot.mind.plan == planRetreat {
			t.Fatalf("went back again %.1f s after it gave up", float64(i)*world.TickSeconds)
		}
	}
}

// Catches: a walk taken for stuck because the bot stopped to fight: it then went for the way's second corner, into a wall.
func TestAWalkResumedAfterAFightIsNotTakenForStuck(t *testing.T) {
	t.Parallel()
	a, _ := vsAILevel(t, 3)
	way := [][3]float64{{1, 0, 0}, {2, 0, 0}, {3, 0, 0}, {4, 0, 0}}
	tick := a.m.tick + 1000
	for _, c := range []struct {
		name   string
		paused bool
		stuck  bool
	}{{"walked and made no progress", false, true}, {"stopped to fight", true, false}} {
		d := &botDrive{way: way, goal: way[3], planned: tick - 10, bestTick: tick - driveStuck - 1, best: 5, paused: c.paused}
		d.toward(a.m, [3]float64{}, way[3], tick)
		if d.skip != c.stuck {
			t.Errorf("%s: taken for stuck: %v", c.name, d.skip)
		}
	}
}

// untilControl runs the match's idle stages down until the mode hands the players control.
func untilControl(t *testing.T, a *bench, p *Player) {
	t.Helper()
	for i := 0; i < 62*200 && !a.m.controlReleased(); i++ {
		a.skipIdle(p, 1, stageSetup)
		a.step()
	}
	if !a.m.controlReleased() {
		t.Fatalf("the mode gave no control in 200 s (stage %d)", modeStage(a))
	}
}

// Catches: fillers fighting through the assembly and the setup (user: "bots fight before game has begun"): they take no target and
// press nothing until the players have control, and they do after.
func TestFillersHoldFireUntilThePlayersHaveControl(t *testing.T) {
	t.Parallel()
	a, p := vsAILevel(t, 3)
	checked := 0
	for i := 0; i < 62*200 && !a.m.controlReleased(); i++ {
		a.skipIdle(p, 1, stageSetup)
		a.step()
		if a.m.controlReleased() {
			break // this tick's targets are fair
		}
		for team := 0; team < 2; team++ {
			for _, b := range botsOf(a.m, team) {
				if br := b.bot.brain; br != nil {
					checked++
					if br.target != 0 {
						t.Fatalf("%s holds a target in stage %d", b.name, modeStage(a))
					}
				}
				if v := a.m.combat.Vitals(b.body); b.hasBody && v != nil && v.Total() < v.MostTotal() {
					t.Fatalf("%s was hurt in stage %d: %.0f of %.0f", b.name, modeStage(a), v.Total(), v.MostTotal())
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no filler had a brain before control")
	}
	engaged := false
	for i := 0; i < 62*60 && !engaged; i++ {
		a.step()
		for _, b := range append(botsOf(a.m, 0), botsOf(a.m, 1)...) {
			engaged = engaged || b.bot.brain != nil && b.bot.brain.target != 0
		}
	}
	if !engaged {
		t.Fatal("no filler took a target in 60 s of control")
	}
}

// Catches: fillers that stop fighting when the server falls behind (user: "they just stop attacking, some bots just stand afk"). A server
// that takes about 30 ms a tick updates every other tick, and a look for targets on tick numbers (tick+entity)%4 never came for a bot of
// the other parity, and every filler's entity ends in 00. Whatever the phase, they take targets at a steady two ticks an update.
func TestFillersTakeTargetsWhenTheServerSkipsTicks(t *testing.T) {
	t.Parallel()
	for phase := range 2 {
		a, p := vsAILevel(t, 3)
		untilControl(t, a, p)
		a.tick += phase
		a.now += float64(phase) * world.TickSeconds
		engaged := 0
		for i := 0; i < 62*40 && engaged == 0; i++ {
			a.tick++
			a.now += world.TickSeconds
			a.step()
			for _, b := range append(botsOf(a.m, 0), botsOf(a.m, 1)...) {
				if b.bot.brain != nil && b.bot.brain.target != 0 {
					engaged++
				}
			}
		}
		if engaged == 0 {
			t.Errorf("phase %d: no filler took a target in 80 s at two ticks an update", phase)
		}
	}
}

// The picture's speed is in time, not in updates: at two ticks an update it is the target's own speed.
func TestAPicturesSpeedHoldsAtTwoTicksAnUpdate(t *testing.T) {
	t.Parallel()
	mi := &botMind{visible: true}
	for tick := 0; tick < pictureTicks; tick += 2 {
		mi.see(tick, [3]float64{float64(tick) * 5 * world.TickSeconds, 0, 0})
	}
	if v := mi.pictureSpeed(4); math.Abs(v[0]-5) > 1e-9 {
		t.Errorf("speed %v, want 5", v[0])
	}
	newest := float64(pictureTicks-2) * 5 * world.TickSeconds
	if at, _ := mi.pictured(10); math.Abs(at[0]-(newest-10*5*world.TickSeconds)) > 1e-9 {
		t.Errorf("10 ticks back it is at %v", at[0])
	}
}

// Catches: a filler held for good by what the walkable set does not know of. Once it has walked no metre for driveUnstick ticks, it jumps
// and tries every way in turn; a walk that moves does neither.
func TestAHeldWalkJumpsAndTriesEveryWay(t *testing.T) {
	t.Parallel()
	a, _ := vsAILevel(t, 3)
	var bot *Player
	for bot == nil {
		a.step()
		for _, b := range botsOf(a.m, 1) {
			if b.hasBody && b.mover != nil {
				bot = b
				break
			}
		}
	}
	d := &botDrive{anchor: bot.mover.Position, anchorTick: 1000}
	press := func(tick int) (bool, [2]int) {
		c := commands.Command{Forward: 127}
		a.m.unstick(bot, d, &c, tick)
		return c.Buttons&commands.Jump != 0, [2]int{c.Forward, c.Right}
	}
	if jump, ways := press(1000 + driveUnstick - 1); jump || ways != [2]int{127, 0} {
		t.Errorf("before its time: jump %v, ways %v", jump, ways)
	}
	seen := map[[2]int]bool{}
	jumps := 0
	for i := range 4 {
		jump, ways := press(1000 + driveUnstick + i*unstickPhase)
		seen[ways] = true
		if jump {
			jumps++
		}
	}
	if len(seen) != 4 || jumps != 4 {
		t.Errorf("in four phases: %v, %d jumps", seen, jumps)
	}
	bot.mover.Position[0] += 2
	if jump, ways := press(1000 + driveUnstick*2); jump || ways != [2]int{127, 0} {
		t.Errorf("after it walked: jump %v, ways %v", jump, ways)
	}
}

// Catches: a filler that holds its ultimate for good, or spends it out of a fight. Filled in the running match, some spend theirs (the
// charge falls through the body's own script, as a player's press does), none before the team has a fight, and no two within ultSpacing.
func TestFillersSpendTheirUltimatesInAFight(t *testing.T) {
	t.Parallel()
	a, p := vsAILevel(t, 3)
	untilControl(t, a, p)
	spent := 0
	for i := 0; i < 62*90 && spent == 0; i++ {
		a.step()
		for _, b := range append(botsOf(a.m, 0), botsOf(a.m, 1)...) {
			if b.bodyScript == nil || b.bodyScript.UltCost() <= 0 || a.m.combat.IsDead(b) {
				continue
			}
			if b.bot.mind != nil && b.bot.mind.pressed != nil && i%62 != 0 {
				continue
			}
			if i%62 == 0 {
				if ultCharge(b.bodyScript) >= b.bodyScript.UltCost() && b.bot.mind != nil && len(b.bot.mind.pressed) > 0 {
					continue
				}
				if _, err := a.m.fillUltimateOf(b, 1); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, b := range append(botsOf(a.m, 0), botsOf(a.m, 1)...) {
			if b.bot.mind != nil && a.m.senses[b.team].ultSpent && b.bodyScript != nil && ultCharge(b.bodyScript) < b.bodyScript.UltCost()*0.5 {
				for name := range b.bot.mind.pressed {
					for _, tt := range heroTactics[b.hero.Name] {
						if tt.name == name && tt.ult {
							spent++
							t.Logf("%s spent its ultimate (%s)", b.name, name)
						}
					}
				}
			}
		}
	}
	if spent == 0 {
		t.Fatal("no filler spent its ultimate in 90 s")
	}
}

// The plan rules: a fight outranks the objective, a hurt bot with a pack outranks a fight, and a level that fights on its feet falls back
// when its team is two down and it holds no target, and only then.
func TestPlanRulesScoreSituations(t *testing.T) {
	t.Parallel()
	s := &botSkills[2]
	team := &teamSense{alive: 3, foes: 6}
	if got := choosePlan(&botCtx{skill: s, team: team, health: 1, mayRegroup: true}); got != planRegroup {
		t.Errorf("three down, no target: %d", got)
	}
	if got := choosePlan(&botCtx{skill: s, team: team, health: 1, mayRegroup: true, hasTarget: true}); got != planFight {
		t.Errorf("three down, a target: %d", got)
	}
	even := &teamSense{alive: 6, foes: 6}
	if got := choosePlan(&botCtx{skill: s, team: even, health: 1, mayRegroup: true}); got != planObjective {
		t.Errorf("even: %d", got)
	}
	if got := choosePlan(&botCtx{skill: &botSkills[0], team: team, health: 1, mayRegroup: true}); got != planObjective {
		t.Errorf("the lowest level fell back: %d", got)
	}
}

// Every hero of the table is one the install has, with a play that can come up and a name of its own.
func TestHeroTacticsNameRealHeroes(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	names := map[string]bool{}
	for _, h := range deps.Heroes.All() {
		names[h.Name] = true
	}
	for hero, list := range heroTactics {
		if !names[hero] {
			t.Errorf("no hero %q in the install", hero)
		}
		seen := map[string]bool{}
		for _, tt := range list {
			if tt.when == nil || tt.button == 0 || seen[tt.name] {
				t.Errorf("%s: tactic %q", hero, tt.name)
			}
			seen[tt.name] = true
		}
	}
	for name := range names {
		if _, ok := heroTactics[name]; !ok {
			for _, h := range deps.Heroes.All() {
				if h.Name == name && !h.NPC {
					t.Errorf("%s has no tactics", name)
				}
			}
		}
	}
}

// Catches: heroes who held the secondary button all the fight and hurt nobody (Ashe, Winston, D.Va, Reinhardt, MEASURED). Every hero's attack
// has a press that can hurt at the distance it is for.
func TestEveryHeroAttacksWithAButtonThatHurts(t *testing.T) {
	t.Parallel()
	firesOver := func(hero string, distance float64) bool {
		for tick := range 120 {
			if attackButtons(hero, distance, tick)&commands.Fire != 0 {
				return true
			}
		}
		return false
	}
	for _, hero := range []string{"Ashe", "Widowmaker", "Winston", "D.Va", "Hanzo", "Soldier: 76", "Genji", "Tracer"} {
		if !firesOver(hero, 15) {
			t.Errorf("%s never fires at 15 m", hero)
		}
	}
	if attackButtons("Moira", 15, 0) != commands.Secondary {
		t.Error("Moira's damage is her secondary")
	}
	if !firesOver("Reinhardt", 3) || firesOver("Reinhardt", 15) {
		t.Error("Reinhardt swings within his reach and only there")
	}
	if attackButtons("Reinhardt", 15, 0) != commands.Secondary {
		t.Error("Reinhardt holds his shield until then")
	}
	if attackButtons("Hanzo", 15, drawEvery-1) != 0 {
		t.Error("Hanzo lets go of his bow")
	}
}

// Catches: a way from a deck the walkable set leaves out, which started on the floor under it, behind a wall: the bots pressed against that
// wall (Gibraltar's deck at (20.4, -1.0, -110.4), MEASURED, D.Va and Torbjorn among them). Its first point is one a walker on the deck can get to.
func TestAWayFromADeckStartsWhereTheWalkerCanGetTo(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	const gibraltar = guidname.MapWatchpointGibraltar
	mode := uint64(guidname.ModeEscort)
	var w *collision.World
	for i := 0; w == nil && i < 3000; i++ {
		if w = library.WorldWhenReady(gibraltar, "Watchpoint: Gibraltar", &mode); w == nil {
			time.Sleep(100 * time.Millisecond)
		}
	}
	grid := library.NavigationNow(gibraltar)
	if w == nil || grid == nil {
		t.Skip("no collision or navigation for Gibraltar")
	}
	f := floor{w: w, nav: grid, radius: 0.5}
	from := [3]float64{20.4, -1.0, -110.4}
	way, ok := f.Way(from, [3]float64{43.4, -5.0, -114.0})
	if !ok || len(way) == 0 {
		t.Fatal("no way from the deck")
	}
	if first := way[0]; !f.reach(f32x3(from), f32x3(first)) {
		t.Fatalf("the way begins at %v, which a walker at %v cannot get to", first, from)
	}
}

// A training bot's search with its rays frozen (Match.freezeRays) asks the world as it stands: each way it finds, and each answer the
// objects' and made entities' rays give while it is frozen, is the one they give unfrozen. The first leg is the Practice Range's that
// looked at 1006 voxels with 25573 wall rays (MEASURED 2026-11-28, replays of matches D3DD and 615E: 25-30 ms ticks on the bench).
func TestATrainingBotsWayIsTheSameWithItsRaysFrozen(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the Practice Range's collision")
	}
	t.Parallel()
	s := s115MapScene(t, guidname.MapPracticeRange, guidname.ModePracticeRange, "", sceneHero{"Alpha", guidname.HeroSoldier76, 0})
	s.a.run(2)
	m := s.a.m
	if len(m.bots) == 0 || !m.raysOnlyAnswer() {
		t.Fatalf("%d training bots, rays only answer %v", len(m.bots), m.raysOnlyAnswer())
	}
	plain := floor{w: m.collisionWorld(), nav: m.navigation(), radius: m.botRadius(), made: m.madeWallRay, madeNear: m.madeNearBox,
		answersOnly: m.raysOnlyAnswer, limit: nav.ClearLimit}
	frozen := plain
	frozen.freeze = m.freezeRays
	frozen.pinned, frozen.kept = m.wayView() // as stepBots asks them
	legs := [][2][3]float64{{{40.3167, 11, 4.4919}, {50.0853, 11, 11.3341}}}
	for i, b := range m.bots {
		legs = append(legs, [2][3]float64{b.Position, m.bots[(i+1)%len(m.bots)].Position})
	}
	for _, leg := range legs {
		want, wantOK := plain.Way(leg[0], leg[1])
		got, gotOK := frozen.Way(leg[0], leg[1])
		if gotOK != wantOK || !slices.Equal(got, want) {
			t.Errorf("from %v to %v: frozen %v %v, unfrozen %v %v", leg[0], leg[1], got, gotOK, want, wantOK)
		}
		if m.frozen != nil {
			t.Fatal("the search left the rays frozen")
		}
	}
	// The rays: level ones at each standing solid and made entity, at heights round its box's bottom and top (a frozen level ray
	// asks only the solids whose box holds its height), one down onto each, and the bots' own wall rays and ground rays at the legs' ends.
	type ray struct {
		o, dir [3]float64
		reach  float64
	}
	var level, down []ray
	var boxes [][2][3]float64
	aim := func(low, high [3]float64) {
		c := [3]float64{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2, (low[2] + high[2]) / 2}
		for _, y := range []float64{low[1] - 0.15, low[1] - 0.1, low[1] - 0.05, low[1] + 0.05, c[1], high[1] - 0.05, high[1] + 0.05, high[1] + 0.1, high[1] + 0.15} {
			for k := range 8 {
				a := float64(k) * math.Pi / 4
				dir := [3]float64{math.Sin(a), 0, math.Cos(a)}
				level = append(level, ray{[3]float64{c[0] - dir[0]*8, y, c[2] - dir[2]*8}, dir, 16})
			}
		}
		down = append(down, ray{[3]float64{c[0], high[1] + 1, c[2]}, [3]float64{0, -1, 0}, high[1] - low[1] + 2})
		boxes = append(boxes, [2][3]float64{{c[0] - 0.5, c[1], c[2] - 0.5}, {c[0] + 0.5, c[1] + 0.7, c[2] + 0.5}})
	}
	for i := range m.solids {
		if s := &m.solids[i]; s.standing() {
			aim(s.low, s.high)
		}
	}
	made := 0
	if m.made != nil {
		made = m.made.Len()
		for e := range m.made.Each() {
			at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
			aim(at, [3]float64{at[0], at[1] + 2, at[2]})
		}
	}
	for _, leg := range legs {
		for _, at := range leg {
			for _, up := range []float64{0.5, 1.2} {
				for k := range 16 {
					a := float64(k) * math.Pi / 8
					level = append(level, ray{[3]float64{at[0], at[1] + up, at[2]}, [3]float64{math.Sin(a), 0, math.Cos(a)}, 6})
				}
			}
			down = append(down, ray{[3]float64{at[0], at[1] + 1, at[2]}, [3]float64{0, -1, 0}, 4})
		}
	}
	type answer struct {
		d   float64
		tri collision.TriInfo
		ok  bool
	}
	asks := func() []answer {
		var out []answer
		layer := objectLayer{m: m}
		for _, r := range level {
			d, tri, ok := layer.Ray(r.o, r.dir, r.reach, collision.Mover)
			d2, hit := m.madeWallRay(r.o, r.dir, r.reach)
			out = append(out, answer{d, tri, ok}, answer{d: d2, ok: hit})
		}
		for _, r := range down {
			d, tri, ok := layer.GroundRay(r.o, r.dir, r.reach, collision.Mover)
			out = append(out, answer{d, tri, ok})
		}
		for _, b := range boxes {
			out = append(out, answer{ok: layer.NearBox(b[0], b[1], collision.Mover)}, answer{ok: m.madeNearBox(b[0], b[1])})
		}
		return out
	}
	want := asks()
	solidHits, madeHits := 0, 0
	for k := 0; k < 2*len(level); k += 2 {
		if want[k].ok {
			solidHits++
		}
		if want[k+1].ok {
			madeHits++
		}
	}
	if solidHits == 0 {
		t.Fatal("no level ray meets a solid: the test asks nothing of them")
	}
	thaw := m.freezeRays()
	got := asks()
	thaw()
	wrong := 0
	for k := range want {
		if k < len(got) && got[k] != want[k] {
			if wrong++; wrong <= 5 {
				t.Errorf("answer %d: frozen %+v, unfrozen %+v", k, got[k], want[k])
			}
		}
	}
	if wrong > 0 || len(got) != len(want) {
		t.Errorf("%d of %d frozen answers differ (%d answers)", wrong, len(want), len(got))
	}
	t.Logf("%d legs, %d asks (%d level rays: %d meet a solid, %d a made entity), %d solids, %d made entities", len(legs), len(want),
		len(level), solidHits, madeHits, len(m.solids), made)
}

// Catches: ways that never go up a ledge a jump clears, so a bot walked round it, or stood under it. On Hanamura: some ledge's foot and top, where a way
// that may jump is much shorter than one that may not, has a waypoint at the foot and at the top, and the rise is one a jump clears.
func TestAWayJumpsUpALedge(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	pair := simMaps["hanamura"]
	mode := pair[1]
	var w *collision.World
	for i := 0; w == nil && i < 3000; i++ {
		if w = library.WorldWhenReady(pair[0], "Hanamura", &mode); w == nil {
			time.Sleep(100 * time.Millisecond)
		}
	}
	grid := library.NavigationNow(pair[0])
	if w == nil || grid == nil {
		t.Skip("no collision or navigation for Hanamura")
	}
	plain := floor{w: w, nav: grid, radius: 0.5, mapOnly: true}
	jumping := plain
	jumping.jumps = true
	length := func(way [][3]float64, from [3]float64) float64 {
		total, at := 0.0, from
		for _, p := range way {
			total += flat(at, p)
			at = p
		}
		return total
	}
	links, shorter := 0, 0
	best := 0.0
	for _, c := range grid.Cells() {
		base := nav.VoxelOf([3]float32{c.Min[0] + 0.1, c.Min[1] + 0.1, c.Min[2] + 0.1})
		for x := 0; x < 64 && links < 400; x += 3 {
			for z := 0; z < 64 && links < 400; z += 3 {
				for y := range 64 {
					v := nav.Voxel{X: base.X&^63 + x, Y: base.Y&^63 + y, Z: base.Z&^63 + z}
					if !grid.Walkable(v) || grid.Walkable(nav.Voxel{X: v.X + 1, Y: v.Y, Z: v.Z}) || grid.Walkable(nav.Voxel{X: v.X + 1, Y: v.Y + 1, Z: v.Z}) || grid.Walkable(nav.Voxel{X: v.X + 1, Y: v.Y - 1, Z: v.Z}) {
						continue
					}
					for i := 1; i <= nav.JumpColumns; i++ {
						for dy := nav.JumpRiseLow; dy <= nav.JumpRiseTop; dy++ {
							top := nav.Voxel{X: v.X + i, Y: v.Y + dy, Z: v.Z}
							if !grid.Walkable(top) || !jumping.jumpUp(v.Point(), top.Point()) {
								continue
							}
							links++
							if links%20 != 0 {
								continue
							}
							a, b := v.Point(), top.Point()
							from, to := [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}, [3]float64{float64(b[0]), float64(b[1]), float64(b[2])}
							up, ok := jumping.Way(from, to)
							if !ok || flat(up[len(up)-1], to) > 0.3 {
								t.Fatalf("no jumping way from %v up to %v: %v", from, to, up)
							}
							if length(up, from) > 3 {
								continue // another way was still cheaper than this jump's cost
							}
							round, ok := plain.Way(from, to)
							gain := math.Inf(1)
							if ok && flat(round[len(round)-1], to) <= 0.3 {
								gain = length(round, from) - length(up, from)
							}
							if gain > 3 {
								shorter++
								if !math.IsInf(gain, 1) {
									best = math.Max(best, gain)
								}
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d ledges a jump clears looked at; %d of those tried saved over 3 m (the most %.0f m, or no way at all without)", links, shorter, best)
	if links == 0 || shorter == 0 {
		t.Fatalf("%d ledges, %d shorter: a jump gained nothing", links, shorter)
	}
}
