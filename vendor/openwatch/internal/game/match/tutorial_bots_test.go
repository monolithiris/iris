// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/breakables"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// tutorialBotsBench is a tutorial match with its player on the second team, as the matchmaker seats him (the map's AI spawners'
// bots are the first's), at the weapon step (3).
func tutorialBotsBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBench(t, game)
	p := a.join(1, "A", 1)
	a.spawn(p)
	a.play(p, 0, 2)
	a.m.mode.Comp.Set(tutorialPhaseVar, 3)
	return a, p
}

// botNamed is the training bot the step graph's variable names, nil while it names none that the match has.
func (a *bench) botNamed(graph, id int) *bots.Bot {
	e, ok := a.stepVar(graph, id).(expr.Entity)
	if !ok {
		return nil
	}
	for _, b := range a.m.bots {
		if b.Entity == e.ID {
			return b
		}
	}
	return nil
}

// waitFor plays (no buttons) until done, failing after limit seconds.
func (a *bench) waitFor(p *Player, limit float64, what string, done func() bool) {
	a.t.Helper()
	for waited := 0.0; !done(); waited += 0.5 {
		if waited > limit {
			a.t.Fatalf("%s: not in %v s", what, limit)
		}
		a.play(p, 0, 0.5)
	}
}

// keepAt does the step until done, failing after limit seconds of steps.
func (a *bench) keepAt(limit float64, what string, step func(), done func() bool) {
	a.t.Helper()
	for start := a.now; !done(); step() {
		if a.now-start > limit {
			a.t.Fatalf("%s: not in %v s", what, limit)
		}
	}
}

// strike stands the player a distance in front of the bot (it faces +z, the player's way), holding the buttons for n ticks.
func (a *bench) strike(p *Player, b *bots.Bot, distance float64, buttons, n int) {
	frame := p.lastCommand.Frame
	for range n {
		p.mover.Relocate([3]float64{b.Position[0], b.Position[1], b.Position[2] - distance})
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// The weapon step (0xB57) has the AI spawner 0x1CA9 make its Training Bot (n85, hero 0x16F, body 0x14A9) and finds it by the tag
// its spawner's graph 0x0BE5 gives it (0x2D1, n94 into 0x1CB9): the client gets its create. A rifle hit sets the bot's
// TutorialPrimaryHit (0x0B4E n69, by the hit's tag WeaponAttack), which ends "Shoot the Training Bot" (n855, 0x19AC); a melee its
// TutorialMeleeHit (n81, tag 0x302), which ends the melee prompt (n703, 0x19AD). The step then sends it 0x574 (n184), on which
// its 0x0B4E deals it 500 (n94): it dies and is taken away 2 s later (n110), on the client too.
func TestTheTutorialsFirstTrainingBotTakesTheRifleAndTheMeleeAndGoes(t *testing.T) {
	t.Parallel()
	a, p := tutorialBotsBench(t)
	var b *bots.Bot
	a.waitFor(p, 80, "the weapon step finds its training bot", func() bool { b = a.botNamed(0x0B57, 0x1CB9); return b != nil })
	if b.Hero != guidname.HeroTrainingBot16F {
		t.Fatalf("the bot is %X, want the hero 16F of the spawner 1CA9", b.Hero)
	}
	// its spawner graph 0xBE6 walks it out of its alcove, which the map's walls hide from the step's spot, to the first two of
	// the hint points its spawner lists (AIMovementPoints: 0x1C9C, 0x1C9D), in the player's sight
	a.waitFor(p, 15, "the bot walks to the hint point 1C9D", func() bool { return nearOnGround(b.Position, [3]float64{-44.8451, 5, 16.9677}) })
	if !a.boxes[p].shows(b.Entity) {
		t.Fatal("the client was not sent the bot's create")
	}
	if a.stepVar(0x0B57, 0x19AC) == true {
		t.Fatal("the rifle step ended before a shot")
	}
	// the rifle fires once Athena has asked for it (0x50F, n873)
	a.keepAt(30, "a rifle hit ends the rifle step (19AC)", func() { a.strike(p, b, 4, btnPrimary, 30) },
		func() bool { return a.stepVar(0x0B57, 0x19AC) == true })
	if a.stepVar(0x0B57, 0x19AD) == true {
		t.Fatal("the melee step ended before a melee")
	}
	// it outlasts the rifle until the melee step: its 0xB4E keeps it alive from 0x5A1 (its spawner graph's, 0xBE6 n103) to the
	// step's 0x5A2 after the melee (0xB57 n177), as the retail footage shows. The rifle fires on until the step takes it away
	// (0x57A, n157) while Athena speaks, more than the bot's 200.
	lowest := 200.0
	for range 4 {
		a.strike(p, b, 4, btnPrimary, 60)
		lowest = min(lowest, a.m.combat.Vitals(b.Entity).Total())
		a.strike(p, b, 4, btnReload, 1)
		a.strike(p, b, 4, 0, 90)
	}
	if !a.has(b) || b.Dead || lowest != 1 {
		t.Fatalf("the first bot is dead %v, its lowest health %v: want it held at 1", b.Dead || !a.has(b), lowest)
	}
	// its plate stands however far the player is: its 0xB4E runs the bar graph 0D24 with its plate forced (n35)
	p.mover.Relocate([3]float64{0, 0, -7})
	if !a.m.plated(b, false) {
		t.Fatal("the first bot's plate is down while the player is away")
	}
	a.run(0.1)
	if len(a.m.gunOf(b).plate) == 0 {
		t.Fatal("the bar graph's message state was not told PlateForced")
	}
	// the step's 0x60A (n196) sends it on to its third point 0x1CB8, in front of the player (0xBE6 n107 to n137)
	a.waitFor(p, 15, "the bot walks to the hint point 1CB8", func() bool { return nearOnGround(b.Position, [3]float64{-44.8451, 5, 12.0991}) })
	// quick melee is held off until the melee prompt (0x59C, n162)
	a.keepAt(60, "a melee ends the melee step (19AD)", func() { a.strike(p, b, 1.5, btnMelee, 1); a.strike(p, b, 1.5, 0, 30) },
		func() bool { return a.stepVar(0x0B57, 0x19AD) == true })
	a.waitFor(p, 10, "the bot goes after the melee step", func() bool { return a.boxes[p].destroys(b.Entity) })
	if a.has(b) {
		t.Fatal("the match keeps the bot it destroyed")
	}
}

// nearOnGround reports whether a place is within the move's arrival radius of a point on the ground: the client's 0.5 m by
// default, at which the bot lets go of its keys and stands.
func nearOnGround(at, point [3]float64) bool {
	return math.Hypot(at[0]-point[0], at[2]-point[2]) < 0.55
}

// has reports whether the match has the bot.
func (a *bench) has(b *bots.Bot) bool {
	for _, other := range a.m.bots {
		if other == b {
			return true
		}
	}
	return false
}

// pastTheMelee plays the weapon step up to its training bots: its first bot shot and struck.
func pastTheMelee(t *testing.T) (*bench, *Player) {
	a, p := tutorialBotsBench(t)
	var b *bots.Bot
	a.waitFor(p, 80, "the weapon step finds its training bot", func() bool { b = a.botNamed(0x0B57, 0x1CB9); return b != nil })
	a.keepAt(30, "the rifle step", func() { a.strike(p, b, 4, btnPrimary, 30) }, func() bool { return a.stepVar(0x0B57, 0x19AC) == true })
	a.keepAt(60, "the melee step", func() { a.strike(p, b, 1.5, btnMelee, 1); a.strike(p, b, 1.5, 0, 30) },
		func() bool { return a.stepVar(0x0B57, 0x19AD) == true })
	return a, p
}

// shootDown fires at the bot until its graphs took it away, reloading when the clip runs dry.
func (a *bench) shootDown(p *Player, b *bots.Bot) {
	a.t.Helper()
	a.keepAt(30, "shooting a training bot down", func() {
		a.strike(p, b, 4, btnPrimary, 20)
		if ammo(p) == 0 {
			a.strike(p, b, 4, btnReload, 1)
			a.strike(p, b, 4, 0, 100)
		}
	}, func() bool { return !a.has(b) })
}

// "Destroy the training bots": after the melee the step has the spawners 0x1CC8 to 0x1CCA make three bots (n237, n259, n281; hero
// 0x170, body 0x14D2) and finds each by its spawner graph's tag (0x2D3, 0x2D4, 0x2D6). Each one's 0x0A5B tells the mode it died
// (0x523, n30), and the step counts the deaths (n992, 0x188E) and has 0x1CCB to 0x1CCD make one more for each of the three
// (n1003 to n1093). At six it ends: the ability step (4) begins (n368).
func TestTheTutorialsTrainingBotsEndTheWeaponStepWhenSixAreDestroyed(t *testing.T) {
	t.Parallel()
	a, p := pastTheMelee(t)
	for round, vars := range [][3]int{{0x1CBC, 0x1CBE, 0x1CBF}, {0x1CC2, 0x1CC4, 0x1CC5}} {
		for _, v := range vars {
			var b *bots.Bot
			a.waitFor(p, 60, fmt.Sprintf("round %d: the step's training bot %X", round, v), func() bool { b = a.botNamed(0x0B57, v); return b != nil })
			if b.Body != guidname.EntityTrainingBot170 || !a.boxes[p].shows(b.Entity) {
				t.Fatalf("round %d: the bot %X (body %X) was not sent to the client", round, v, b.Body)
			}
			if a.phase() != 3 {
				t.Fatalf("round %d: step %d before the bots were destroyed", round, a.phase())
			}
			// its spawner graph 0xBF1 walks it out of its alcove to patrol between its spawner's hint points
			from := b.Position
			a.waitFor(p, 10, fmt.Sprintf("round %d: the bot %X walks out", round, v), func() bool {
				return math.Hypot(b.Position[0]-from[0], b.Position[2]-from[2]) > 3
			})
			a.shootDown(p, b)
		}
	}
	a.waitFor(p, 60, "the ability step begins", func() bool { return a.phase() == 4 })
}

// The ability step's bots (0xB58 n259 to n316 and n550 to n607) are made the same way: the spawners 0x1CF2 to 0x1CF7 (heroes 0x171
// and 0x172, body 0x14D2) give theirs the tags 0x2E0 to 0x2EA (0x0BFA to 0x0BFF), which the mode finds them by. When the step ends
// it broadcasts 0x574 (n689, n698), which ends every one of them (their 0x0A5B) on the clients too.
func TestTheTutorialsAbilityStepBotsAreFoundByTheirTagsAndEndOnItsBroadcast(t *testing.T) {
	t.Parallel()
	a, p := tutorialBotsBench(t)
	host := modeHost{a.m}
	tags := map[uint64]uint64{0x1CF2: 0x2E0, 0x1CF3: 0x2E2, 0x1CF4: 0x2E4, 0x1CF5: 0x2E6, 0x1CF6: 0x2E8, 0x1CF7: 0x2EA}
	made := map[uint64]*bots.Bot{}
	for spawner := range tags {
		before := len(a.m.bots)
		host.SpawnAI(guidname.TypeIdentifier | spawner)
		if len(a.m.bots) != before+1 {
			t.Fatalf("the spawner %X made no bot", spawner)
		}
		made[spawner] = a.m.bots[before]
	}
	a.play(p, 0, 0.5)
	for spawner, b := range made {
		if b.Body != guidname.EntityTrainingBot170 || !a.boxes[p].shows(b.Entity) {
			t.Fatalf("the spawner %X's bot (body %X) was not sent to the client", spawner, b.Body)
		}
		if found := host.Tagged(0x0D60000000000000 | tags[spawner]); len(found) != 1 || found[0] != b.Entity {
			t.Fatalf("the tag %X finds %v, want the spawner %X's bot %08X", tags[spawner], found, spawner, b.Entity)
		}
		if !a.m.plated(b, false) { // 0xA5B n50 forces its bar, as the first bot's
			t.Fatalf("the spawner %X's bot's plate is down", spawner)
		}
	}
	host.Broadcast(guidname.MessageTutorialBotDone, nil, GameModeEntity)
	a.play(p, 0, 3)
	for spawner, b := range made {
		if a.has(b) || !a.boxes[p].destroys(b.Entity) {
			t.Fatalf("the spawner %X's bot stays after the step's 0x574", spawner)
		}
	}
}

// setStepVar sets a variable of a step graph's instance on the mode entity, as its own SetVar does (the states that watch it see it).
func (a *bench) setStepVar(graph, id int, value expr.Value) {
	inst := a.m.mode.Comp.Running(graph)
	v := inst.FindVar(expr.InstanceScope, id, true)
	before := v.Value()
	v.SetBase(value)
	inst.Comp.Changed(v, before)
}

// The ability step's "Hit the targets with Helix Rockets" (0xB58): its n66 opens the way and sets 7499 (n253); the step waits in
// n27 for 6409, which only its entry of 0x5A3 (n44 -> n278 -> n156 -> n6) sets, 1.5 s on, and then goes on (6804, n155 -> n158 ->
// n70, the next line). 0x5A3 is a target block's: each block (0x1314, 0x1613) runs 0xB5C on the server, which sends it to the game
// mode once its own filter word has the dead bit 0x10. A blast that breaks a block makes it so; nothing else does.
func TestTheTutorialsTargetBlocksTellTheAbilityStepTheyWereHit(t *testing.T) {
	t.Parallel()
	a, p := tutorialBotsBench(t)
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	runs := 0
	for _, e := range a.m.objects.All() {
		if _, ok := a.m.objects.Runner(e).Runs(0xB5C); ok {
			runs++
		}
	}
	if runs != 30 {
		t.Fatalf("%d objects run 0xB5C, want the 30 target blocks", runs)
	}
	// the parts before it done as their own states mark them: the player in the highlighted area (7403 of the player, n202), then
	// 6335, 6803, Sprint's 6339 and the Tactical Visor's 6800 and 6801 (n37, n157, n33, n132; set by n154, n38, n34, n133, n140)
	a.keepAt(120, "the step asks to hit the targets", func() {
		p.bodyScript.Comp.Set(7403, true)
		for _, id := range []int{6335, 6803, 6339, 6800, 6801} {
			a.setStepVar(0x0B58, id, true)
		}
		a.play(p, 0, 0.5)
	}, func() bool { return expr.Truthy(a.stepVar(0x0B58, 7499)) })
	a.play(p, 0, 3)
	if expr.Truthy(a.stepVar(0x0B58, 6409)) {
		t.Fatal("the targets count as hit before any block broke")
	}
	block := mapobjs.Object{}
	for _, o := range a.m.deps.Objects.Objects(a.m.maps.MapGUID, a.m.maps.ModeGUID) {
		if o.Placeable == 101 {
			block = o
		}
	}
	var prop *solid
	for i := range a.m.solids {
		if a.m.solids[i].prop && a.m.solids[i].object.Placeable == block.Placeable {
			prop = &a.m.solids[i]
		}
	}
	if prop == nil { // its shapes are the install's, which the bench has not: stand it up without them
		a.m.solids = append(a.m.solids, solid{object: block, prop: true})
		prop = &a.m.solids[len(a.m.solids)-1]
	}
	if !a.boxes[p].shows(block.Entity()) {
		t.Fatal("the block's client has no create of it")
	}
	a.m.damageProp(prop, 120, breakables.AnyLevel) // a Helix Rocket's blast on it
	if !objectDead(a.m, block.Entity()) {
		t.Fatal("the broken block is not dead")
	}
	a.play(p, 0, 3)
	if !expr.Truthy(a.stepVar(0x0B58, 6409)) || !expr.Truthy(a.stepVar(0x0B58, 6804)) {
		t.Fatalf("the step did not take the hit: 6409 %v, 6804 %v", a.stepVar(0x0B58, 6409), a.stepVar(0x0B58, 6804))
	}
	// The block breaks alone: the map gives every block the field's bit 0, which is the client-made prop 57's, so they broke as one and
	// broke prop 57 on the client (live 2026-10-21: the wall stood whole). Now its client is told its broken zones (component 118, which
	// the client breaks the model by into its pieces) and keeps the entity; its neighbours and bit 0 stay.
	if got, ok := brokenZonesSent(a.boxes[p], block.Entity()); !ok || got != 1 {
		t.Errorf("the broken block's client was told the zones %#x (%v), want 1: its one zone broken", got, ok)
	}
	if a.boxes[p].destroys(block.Entity()) {
		t.Error("the broken block was taken from its client: it vanishes instead of breaking into its pieces")
	}
	neighbour := mapobjs.Object{Placeable: 102}.Entity()
	if _, told := brokenZonesSent(a.boxes[p], neighbour); objectDead(a.m, neighbour) || told || !a.m.props.Field.Intact(0) {
		t.Errorf("block 102 dead %v, told broken %v; bit 0 intact %v: want only the hit block broken",
			objectDead(a.m, neighbour), told, a.m.props.Field.Intact(0))
	}
}

// The ability step makes a spawner's next bot as soon as the last one tells it it died, and looks the new one up by the spawner's
// tag two frames later (0xB58 n1720, n259 to n272), while the dead one still stands its 2 s (0x0A5B n21): only the living one
// answers, or the step keeps the dead one and never makes another (the Tactical Visor then never charges).
func TestTheTutorialsDeadBotAnswersNoTagWhileItsNextIsMade(t *testing.T) {
	t.Parallel()
	a, p := tutorialBotsBench(t)
	host := modeHost{a.m}
	host.SpawnAI(guidname.IdentifierSpawnerTutorialBot171)
	a.play(p, 0, 0.5)
	first := a.m.bots[len(a.m.bots)-1]
	host.Broadcast(guidname.MessageTutorialBotDone, nil, GameModeEntity)
	a.play(p, 0, 0.1)
	if !first.Dead || !a.has(first) {
		t.Fatalf("the first bot is dead %v, still in the match %v: want it dead and standing", first.Dead, a.has(first))
	}
	host.SpawnAI(guidname.IdentifierSpawnerTutorialBot171)
	a.play(p, 0, 0.05)
	second := a.m.bots[len(a.m.bots)-1]
	if found := host.Tagged(guidname.TagTutorialBotFirst); len(found) != 1 || found[0] != second.Entity {
		t.Fatalf("the tag 2E0 finds %v, want only the new bot %08X", found, second.Entity)
	}
}

// brokenZonesSent is the zones mask of component 118 in the last update the client was sent for the entity; false for none.
func brokenZonesSent(box *testBox, entity uint32) (uint16, bool) {
	var mask uint16
	found := false
	for _, u := range box.entities {
		if u.Entity != entity || u.Op != world.OpUpdate || u.Build == nil {
			continue
		}
		record, err := u.Build(0)
		if err != nil {
			continue
		}
		raw, _ := record.Bytes()
		for i, count := 1, int(raw[0]); count > 0 && i+2 < len(raw); count-- { // index, mask length, mask, the values (whole bytes)
			index, length := raw[i], int(raw[i+1])
			values := i + 2 + length
			if index == 118 && raw[i+2]&1 != 0 && values+2 <= len(raw) {
				mask, found = uint16(raw[values])|uint16(raw[values+1])<<8, true
				break
			}
			if index != 118 {
				break // the 118 one goes first
			}
			i = values + 2
		}
	}
	return mask, found
}
