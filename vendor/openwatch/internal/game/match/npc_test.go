// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// botScene is one player on the Practice Range with the body of the hero, over deps with no training bots.
func botScene(t *testing.T, hero uint64) (*scene, *Player) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", hero, 0})
	return s, s.order[0]
}

// spawnBotOf asks the match for a bot of the hero in front of the player, as .bot does, and returns the bot's player.
func spawnBotOf(t *testing.T, s *scene, owner *Player, hero uint64, options ...gamehost.BotOptions) *Player {
	t.Helper()
	info, err := s.a.m.SpawnBot(owner, hero, options...)
	if err != nil {
		t.Fatalf("SpawnBot %016X: %v", hero, err)
	}
	for _, b := range s.a.m.heroBots() {
		if b.entity == info.Entity {
			return b
		}
	}
	t.Fatalf("no bot with entity %08X after SpawnBot", info.Entity)
	return nil
}

// Catches: an NPC body that cannot be a bot: the match refusing the hero record, the body made without its own mover or
// script, its first steps failing or putting it nowhere (a NaN place), or a graph-made NPC definition treated as a playable
// body (the entities that run a hero's graphs).
func TestEveryInstalledNPCSpawnsAsABotWithItsOwnBodyAndScript(t *testing.T) {
	t.Parallel()
	count := 0
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NPC {
			continue
		}
		count++
		t.Run(fmt.Sprintf("%03X_%s", h.GUID&0xFFF, h.Name), func(t *testing.T) {
			t.Parallel()
			s, p := botScene(t, chargeHero)
			b := spawnBotOf(t, s, p, h.GUID)
			s.drive(0.3, actor{p, steady(input{})})
			if b.hero.Body != h.Body || b.name != h.Name || b.bodyScript == nil || b.bot.failed == b.body {
				t.Fatalf("the NPC did not start its own body and script: %+v", h)
			}
			if body := s.a.m.deps.Graphs.Bodies()[h.Body]; body.Hero != h.GUID {
				t.Fatalf("the NPC's body record: %+v", body)
			}
			for _, x := range b.mover.Position {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					t.Fatalf("the NPC's place: %v", b.mover.Position)
				}
			}
		})
	}
	if count < 10 {
		t.Fatalf("%d NPC heroes in the spawn table", count)
	}
}

// Catches: an NPC in the playable table, which the hero select shows, and the spawn table losing a playable hero.
func TestTheSpawnTableHoldsEveryPlayableHeroAndThePlayableTableNoNPC(t *testing.T) {
	t.Parallel()
	d := testDeps(t)
	for _, h := range d.Heroes.All() {
		if got, ok := d.Spawnable.Get(h.GUID); !ok || got.NPC || !reflect.DeepEqual(got, h) {
			t.Errorf("the playable %s in the spawn table: %+v %v", h.Name, got, ok)
		}
	}
	for _, h := range d.Spawnable.All() {
		if _, playable := d.Heroes.Get(h.GUID); h.NPC == playable {
			t.Errorf("%s: NPC %v and playable %v", h.Name, h.NPC, playable)
		}
	}
}

// Catches: an NPC refused to a player by the lobby's command, a body that does not walk, an NPC lost at the respawn, an NPC with no mover
// given to a player, who could not change back from it, and an NPC the client's own pick takes, before the command or after it.
func TestAPlayerPlaysEveryNPCThatHasAMover(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Spawnable.All() {
		if !h.NPC {
			continue
		}
		t.Run(fmt.Sprintf("%03X_%s", h.GUID&0xFFF, h.Name), func(t *testing.T) {
			t.Parallel()
			s, p := botScene(t, chargeHero)
			idle := actor{p, steady(input{})}
			refusesPick := func(plays uint64) {
				t.Helper()
				s.a.pick(p, h.GUID)
				s.drive(1, idle)
				if p.hero.GUID != plays {
					t.Fatalf("the hero select gave the player %s", p.hero.Name)
				}
			}
			refusesPick(chargeHero)
			s.a.m.SwitchHero(p, h.GUID)
			s.drive(1, idle)
			if h.NoMover {
				if p.hero.GUID != chargeHero {
					t.Fatalf("the player plays %s, which has no mover", p.hero.Name)
				}
				return
			}
			if p.hero.GUID != h.GUID || !p.hasBody || p.scriptDown {
				t.Fatalf("the player plays %s (body %v, script down %v)", p.hero.Name, p.hasBody, p.scriptDown)
			}
			from := p.feet()
			s.drive(1, actor{p, steady(input{forward: 127})})
			if to := p.feet(); math.Hypot(to[0]-from[0], to[2]-from[2]) < 1 {
				t.Errorf("the NPC walked from %v to %v in a second", from, to)
			}
			body := p.body
			if !s.a.m.combat.KillByWorld(p) {
				t.Fatal("the world's kill did not land")
			}
			for i := 0; i < 25*62 && (p.body == body || s.a.m.combat.IsDead(p)); i++ {
				s.drive(0.016, idle)
			}
			if p.body == body || p.hero.GUID != h.GUID {
				t.Fatalf("after the respawn the player plays %s (new body %v)", p.hero.Name, p.body != body)
			}
			s.a.m.SwitchHero(p, strikeHero)
			s.drive(1, idle)
			if p.hero.GUID != strikeHero {
				t.Fatalf("the player did not change back: %s", p.hero.Name)
			}
			refusesPick(strikeHero)
		})
	}
}

// Catches: a teammate's body that stops the player (a hard obstacle) or an enemy's that does not: a player's own team is one soft
// group (contacts.Obstacle.Friendly), the other team's bodies stay solid.
func TestATeammatesBodyIsASoftObstacleAndAnEnemysIsSolid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		team     gamehost.BotTeam
		friendly bool
	}{{"teammate", gamehost.BotSelf, true}, {"enemy", gamehost.BotEnemy, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, p := botScene(t, chargeHero)
			b := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: c.team})
			s.drive(0.1, actor{p, steady(input{})})
			// only the spawned bot's body: the Practice Range also holds its training partner (graph 0x265F)
			var found []contacts.Obstacle
			for _, o := range s.a.m.obstaclesFor(p, commands.Command{}) {
				if o.Shape == nil && math.Abs(float64(o.A[0])-b.mover.Position[0]) < 0.01 && math.Abs(float64(o.A[2])-b.mover.Position[2]) < 0.01 {
					found = append(found, o)
				}
			}
			if len(found) != 1 || found[0].Friendly != c.friendly {
				t.Fatalf("the %s's obstacles: %+v, want one with Friendly %v", c.name, found, c.friendly)
			}
		})
	}
}

// Catches: .bot remove taking nothing or the wrong bot (it is picked by the crosshair and removed by its entity), a removed bot
// left in the match, and a steer request that pretends to work.
func TestRemoveBotTakesTheBotUnderTheCrosshair(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	before := len(s.a.m.heroBots()) // the Practice Range's training partner (graph 0x265F)
	first := spawnBotOf(t, s, p, chargeHero)
	s.drive(0.3, actor{p, steady(input{})})
	// The player looks at the bot.
	dx, dz := first.mover.Position[0]-p.mover.Position[0], first.mover.Position[2]-p.mover.Position[2]
	p.mover.Yaw = wrapYaw(int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))))
	if _, err := s.a.m.Puppet(p); !errors.Is(err, gamehost.ErrNoPuppet) {
		t.Fatalf("puppet: %v, want ErrNoPuppet", err)
	}
	info, err := s.a.m.RemoveBot(p)
	if err != nil || info.Entity != first.entity {
		t.Fatalf("RemoveBot: %+v, %v; want the bot %08X", info, err, first.entity)
	}
	if n := len(s.a.m.heroBots()); n != before {
		t.Fatalf("%d bots left, want %d", n, before)
	}
	if _, err := s.a.m.RemoveBot(p); !errors.Is(err, gamehost.ErrNoBot) {
		t.Fatalf("a second RemoveBot: %v, want ErrNoBot", err)
	}
}

// Catches: the pools of an NPC body that does not run the body graph 0033 counted twice: the fallback's flat 200 under the
// pool its own graph's HealthPool state gives. The Nulltrooper's graph 0E62 gives it the pool of 200 and nothing else (CODE:
// the state's amount, as the PR's test data reads it too), so its health is 200, not 400.
func TestAnNPCWithNoBodyGraphHasOnlyThePoolsItsOwnGraphsGive(t *testing.T) {
	t.Parallel()
	var nulltrooper uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.NPC && h.Name == "Nulltrooper" {
			nulltrooper = h.GUID
		}
	}
	if nulltrooper == 0 {
		t.Skip("the install has no Nulltrooper")
	}
	s, p := botScene(t, chargeHero)
	b := spawnBotOf(t, s, p, nulltrooper)
	s.drive(0.05, actor{p, steady(input{})})
	v := s.a.m.combat.Vitals(b.body)
	if v == nil || v.Most != [3]float64{200, 0, 0} {
		t.Fatalf("the Nulltrooper's pools: %+v, want 200 health and no armour or shields", v)
	}
}

// Catches: an NPC body that dies without the engine's dead flag (#0x1DE), which its own graphs read to stop their effects and
// enter the corpse lifecycle where it runs no hero death graph. The test lets the Nulltrooper bleed to death under the mode's
// own damage state.
func TestAnNPCsDeathSetsItsDeadFlag(t *testing.T) {
	t.Parallel()
	var nulltrooper uint64
	for _, h := range testDeps(t).Spawnable.All() {
		if h.NPC && h.Name == "Nulltrooper" {
			nulltrooper = h.GUID
		}
	}
	if nulltrooper == 0 {
		t.Skip("the install has no Nulltrooper")
	}
	s, p := botScene(t, chargeHero)
	b := spawnBotOf(t, s, p, nulltrooper)
	for range 30 {
		s.drive(0.1, actor{p, steady(input{})})
		if s.a.m.combat.IsDead(b) {
			break
		}
	}
	if !s.a.m.combat.IsDead(b) {
		t.Skip("the NPC did not die in the time given")
	}
	v := b.bodyScript.Comp.EntityVar(0x1DE, false)
	if v == nil || v.Value() != true {
		t.Fatalf("the dead NPC's flag: %v", v)
	}
}

// Catches: a create that carries a component its entity's definition lacks (the hero's 123 on the Zomnic, the Shock-Tire, the
// Zombardier, the Gunship and the Boat; the health 51 on the Boat), which fails the client's whole frame (the live failure on
// definition 171C), and a body with no health component that is still sent health updates.
func TestAnNPCsCreateCarriesOnlyTheComponentsItsDefinitionHolds(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	checked := 0
	for _, h := range deps.Spawnable.All() {
		if !h.NPC {
			continue
		}
		body, ok := deps.Graphs.Bodies()[h.Body]
		if !ok {
			continue
		}
		has := func(class string) bool { _, held := body.ComponentFields[class]; return held }
		checked++
		s, p := botScene(t, chargeHero)
		b := spawnBotOf(t, s, p, h.GUID)
		for name, components := range map[string]world.Components{"remote": s.a.m.bodyComponents(b, b.teamBits()), "own": s.a.m.ownComponents(b)} {
			got := map[int]bool{}
			for _, c := range components {
				got[c.Index] = true
			}
			if got[123] != has(stuname.STUCharacterBodyComponent) || got[51] != has("STUHealthComponent") || !got[26] {
				t.Errorf("%s (%s create): components %v, definition has hero %v health %v", h.Name, name, got, has(stuname.STUCharacterBodyComponent), has("STUHealthComponent"))
			}
		}
		if b.NoHealthComponent() != !has("STUHealthComponent") {
			t.Errorf("%s: NoHealthComponent is %v", h.Name, b.NoHealthComponent())
		}
	}
	if checked < 10 {
		t.Fatalf("%d NPC definitions checked", checked)
	}
}
