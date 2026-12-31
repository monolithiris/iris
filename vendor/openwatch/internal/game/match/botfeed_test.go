// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// A killed training bot posts its kill feed line: its graph 0C18 (a child of the bot's root 0BE2) begins, on the engine's
// "died", the remote pulser state n23 (STUStatescriptStateClientOnlyPulser, state 8) whose client side sends 0765.025 (the killer, the bot) to the
// mode's feed 0DEA, gated by #27AB (n22), which the range's bots leave 0. The server used to set it true to keep the
// lines out, as their victim side drew blank: that was the controller's component 75 (aiCharacter).
func TestAKilledTrainingBotPostsItsKillFeedLine(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	p := a.join(1, "Player", 1)
	a.run(1)
	var victim *bots.Bot
	for _, b := range m.bots {
		at := b.Position
		at[1] += 1
		if m.combat.Explode(p, at, func(d float64) float64 {
			if d < 0.5 {
				return 1e6
			}
			return 0
		}, 0.5) > 0 && b.Dead {
			victim = b
			break
		}
	}
	if victim == nil {
		t.Skip("no enemy training bot could be killed")
	}
	var feed *runtime.Instance
	for _, inst := range m.gunOf(victim).script.Comp.Instances() {
		if inst.Graph.Index == 0x0C18 {
			feed = inst
		}
	}
	if feed == nil {
		t.Fatalf("the bot %08X runs no 0C18", victim.Entity)
	}
	pulser := feed.Graph.Node(23)
	if pulser == nil || pulser.Class != "STUStatescriptStateClientOnlyPulser" {
		t.Fatalf("0C18 n23 is %v, want the pulser STUStatescriptStateClientOnlyPulser", pulser)
	}
	for i := 0; i < 60; i++ {
		if runtime.NodeStateIsOn(feed, pulser) {
			return
		}
		a.run(1.0 / 60)
	}
	t.Errorf("the bot %08X's 0C18 pulser n23 (the kill feed line) did not begin within 1 s of its death", victim.Entity)
}

func TestTrainingBotKillFeedGetsTheRiflesLoadoutAndCritical(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Collision = beamFloor(t) })
	var victim *bots.Bot
	for _, b := range a.m.bots {
		if b.Body == 0x0400000000001403 && len(b.Graphs()) == 0 {
			victim = b
			break
		}
	}
	if victim == nil {
		t.Fatal("no stationary training bot")
	}
	p := a.join(1, "Player", 1-victim.Team)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	a.run(1)
	outOfSpawnRoom(p)
	at := p.Feet()
	at[2] += 5
	victim.PlaceAtSpawn(at, 0)
	a.play(p, 0, 0.1)
	vitals := a.m.combat.Vitals(victim.Entity)
	if vitals == nil {
		t.Fatal("training bot has no health record")
	}
	vitals.Damage(vitals.Total() - 1)
	before := p.Stats().Value(guidname.StatCriticalHits)
	var head [3]float64
	for _, v := range (arena{a.m}).BotVolumes(victim) {
		if v.Head {
			for i := range head {
				head[i] = victim.Position[i] + (v.A[i]+v.B[i])/2
			}
			break
		}
	}
	if head == ([3]float64{}) {
		t.Fatal("the training bot has no authored critical volume")
	}
	yaw, pitch, _ := toward(p, head)
	a.press(p, btnPrimary, 1, 8, yaw, pitch)
	if !victim.Dead || p.Stats().Value(guidname.StatCriticalHits)-before != 1 {
		t.Fatalf("rifle did not kill the training bot with a headshot, dead %v, health %v", victim.Dead, vitals.Total())
	}
	feed := a.m.gunOf(victim).script.Comp.Running(0x0C18)
	if feed == nil || !runtime.NodeStateIsOn(feed, feed.Graph.Node(23)) {
		t.Fatal("the death did not begin the stock killfeed pulser")
	}
	check := func(id int, want expr.Value) {
		t.Helper()
		v := feed.FindVar(expr.InstanceScope, id, false)
		if v == nil || v.Value() != want {
			t.Errorf("the training bot's killfeed input #%d = %v, want %v", id, v, want)
		}
	}
	check(1821, true)
	check(9300, expr.Asset{GUID: 0x0B9000000000008D})
}

// A training bot's body reaches the client before its AI controller, whose component 44 names it: the client's 44 "after a
// field" listener links the controlled body to its controller (the body's component 43, which the kill feed's CD7F3617 and
// F7262B36 read) only when it already holds the body (match.botCreates). Both the join frame and a bot made later
// (showBot) send them so.
func TestABotsBodyGoesBeforeItsController(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	p := a.join(1, "Player", 1)
	a.run(1)
	var withController int
	for _, b := range m.bots {
		if _, ok := m.botControllerDefinition(b); !ok || b.NoticeEntity == 0 {
			continue
		}
		withController++
		for name, updates := range map[string][]*world.EntityUpdate{"join": m.spawnUpdates(p), "showBot": m.botCreates(p, b)} {
			body, controller := -1, -1
			for i, u := range updates {
				switch {
				case u.Op == world.OpCreate && u.Entity == b.Entity:
					body = i
				case u.Op == world.OpCreate && u.Entity == b.NoticeEntity:
					controller = i
				}
			}
			if body < 0 || controller < 0 || body > controller {
				t.Errorf("%s: bot %08X's body create at %d, its controller %08X's at %d: want the body first", name, b.Entity,
					body, b.NoticeEntity, controller)
			}
		}
	}
	if withController == 0 {
		t.Skip("no training bot with an AI controller definition in the data")
	}
}

// A training bot's AI controller names its body in component 44 by an update after the controller's create, never in the
// create: the client files the possessor table (body -> controller, DB742151, the kill feed's victim portrait through 0DEA
// #11866) only from 44's "after a field" listener, which the update walker runs after each field it writes
// and which files nothing when the slot equals what the "before a field" listener
// copied just before; a create runs neither. The update carries the operation, without which the frame writes no record. Both the
// join frame and a bot made later (showBot) send it so; a respawn sends the same update after the new body (respawnBot).
func TestABotsControllerNamesItsBodyByAnUpdate(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	p := a.join(1, "Player", 1)
	a.run(1)
	var withController int
	for _, b := range m.bots {
		if _, ok := m.botControllerDefinition(b); !ok || b.NoticeEntity == 0 {
			continue
		}
		withController++
		for name, updates := range map[string][]*world.EntityUpdate{"join": m.spawnUpdates(p), "showBot": m.botCreates(p, b)} {
			create, update := -1, -1
			for i, u := range updates {
				if u.Entity != b.NoticeEntity {
					continue
				}
				r, err := u.Build(0)
				if err != nil {
					t.Fatalf("%s: controller %08X: %v", name, b.NoticeEntity, err)
				}
				switch u.Op {
				case world.OpCreate:
					create = i
					if slices.Contains(r.Declared, 44) {
						t.Errorf("%s: controller %08X's create names 44 (%v): the client links nothing from it", name, b.NoticeEntity, r.Declared)
					}
				case world.OpUpdate:
					if slices.Equal(r.Declared, []int{44}) {
						update = i
					}
				}
			}
			if create < 0 || update < create {
				t.Errorf("%s: bot %08X's controller %08X create at %d, its 44 update at %d: want the update after the create", name,
					b.Entity, b.NoticeEntity, create, update)
			}
		}
		if u := (arena{m}).BotControllerUpdate(b); u == nil || u.Op != world.OpUpdate {
			t.Errorf("bot %08X: respawn update %+v, want an OpUpdate of the controller", b.Entity, u)
		}
	}
	if withController == 0 {
		t.Skip("no training bot with an AI controller definition in the data")
	}
}

// A training bot with an AI controller has its body made without PlayerPath and is not named on it (botCreate,
// showBotNames): PlayerPath's builder adds 29 to the body, 29's mask brings 44, and the client's possessor lookup
// takes a body's own 44 before the world's table, so the body was its own possessor and the kill feed (0DEA
// #11866) drew no portrait (feedprobe in the user's Practice Range runs, 2026-11-21: C0001002 -> C0001002).
func TestATrainingBotsBodyIsNotItsOwnPossessor(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	p := a.join(1, "Player", 1)
	a.spawn(p)
	a.run(6) // past botRecordDelay, when showBotNames names the bodies it names
	controlled := map[uint32]bool{}
	for _, b := range m.bots {
		if _, ok := m.botControllerDefinition(b); !ok || b.NoticeEntity == 0 {
			continue
		}
		controlled[b.Entity] = true
		got, err := m.botCreate(p, b)(0)
		if err != nil {
			t.Fatal(err)
		}
		want, err := m.placedCreateAs(0, bodyFlags, b.Body, &world.Movement{
			Position: b.Position, Yaw: int(math.RoundToEven(b.Yaw)), Gravity: m.deps.gravityOf(b.Body),
			Spring: [2]int{m.deps.restOf(b.Body), m.deps.restOf(b.Body)}, InputFrame: world.FramePtr(world.NoInput),
		}, gamehost.Skin{}, m.botComponents(p, b))
		if err != nil {
			t.Fatal(err)
		}
		gb, err1 := got.Bytes()
		wb, err2 := want.Bytes()
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if !bytes.Equal(gb, wb) {
			t.Errorf("the training bot %08X's body create is not the one without PlayerPath", b.Entity)
		}
	}
	if len(controlled) == 0 {
		t.Skip("no training bot with an AI controller in the data")
	}
	seen := 0
	for _, u := range a.boxes[p].entities {
		if !controlled[u.Entity] || u.Op != world.OpUpdate || u.Build == nil {
			continue
		}
		seen++
		r, err := u.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(r.Declared, 29) {
			t.Fatalf("the training bot body %08X got component 29, which its create does not make", u.Entity)
		}
	}
	if seen == 0 {
		t.Fatal("the player was sent no update of the training bots")
	}
}
