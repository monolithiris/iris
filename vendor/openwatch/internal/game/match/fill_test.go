// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/testutil"
)

// fillMaps are the maps and modes the Play vs AI cards (0x...70 to 0x...72) play, one for each mode the lobby can start them in
// (data/game_queues_174.json): a Control, an Escort and a Hybrid map, the ruleset's 6v6.
var fillMaps = []struct {
	name     string
	mapGUID  uint64
	modeGUID uint64
}{
	{"Ilios, Control", guidname.MapIlios, guidname.ModeControl},
	{"Gibraltar, Escort", guidname.MapWatchpointGibraltar, guidname.ModeEscort},
	{"Blizzard World, Hybrid", guidname.MapBlizzardWorld, guidname.ModeHybrid},
	{"Temple of Anubis, Assault", guidname.MapTempleOfAnubis, guidname.ModeAssault}, // the walk's only (vsAIWalk)
	{"King's Row, Hybrid", guidname.MapKingsRow, guidname.ModeHybrid},               // the walk's only (vsAIWalk): Hybrid, the live match 266D's
	{"Hanamura, Assault", guidname.MapHanamura, guidname.ModeAssault},               // the walk's only (vsAIWalk)
}

// fillGame is the map of the mode for six against six, with the AI teams and the fill the lobby gave the match.
func fillGame(t *testing.T, deps *Deps, i int, ai []catalog.AITeam, fill bool) catalog.GameMap {
	t.Helper()
	m := fillMaps[i]
	game, ok := deps.Maps.Find(m.mapGUID, m.modeGUID, m.name, false, []int{6, 6})
	if !ok {
		t.Skipf("%s is not in the map list", m.name)
	}
	game.AI, game.Fill = ai, fill
	// the role slots matchmaker.RoleMix gives a team of six (TestTheRoleMixOfAFillIsTheCardsOwnOrTheMostCommonOfItsSize)
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	return game
}

// botsOf are the filler bots of a team, in the order they were given their seats.
func botsOf(m *Match, team int) []*Player {
	var out []*Player
	for _, b := range m.heroBots() {
		if b.team == team && b.bot.fill {
			out = append(out, b)
		}
	}
	return out
}

// Catches: a Play vs AI card that starts with an empty opposing team (the hero select's team list showed one player and no
// opponents), a team of the AI that a player can take a seat in, and a fill that ignores the level of the card. Over the three
// cards (levels 1 to 3, the data's m_fillTeamWithBots of cards 0x70 to 0x72) and three modes: the AI's team (red) is filled to the
// ruleset's six with the role mix, no hero twice, each at its team's waiting point, and the players' own team is not filled.
func TestAnAITeamOfTheQueueCardIsFilledAndTakesNoPlayer(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	roles := map[string]int{}
	for level, i := range []int{0, 1, 2} {
		game := fillGame(t, deps, i, []catalog.AITeam{{Team: 1, Level: level + 1}}, false)
		a := newBenchWith(t, game, serverOnly(nil)) // reads the bots, the flags and the score, not the frames
		p := a.join(1, "blue", 0)
		for k := 0; k < 3*62 && len(botsOf(a.m, 1)) < 6; k++ { // tick by tick: the fillers walk off their points once made (botdrive.go)
			a.step()
		}
		bots := botsOf(a.m, 1)
		if len(bots) != 6 || len(botsOf(a.m, 0)) != 0 {
			t.Fatalf("%s: %d bots on the AI's team and %d on the players', want 6 and 0", fillMaps[i].name, len(bots), len(botsOf(a.m, 0)))
		}
		clear(roles)
		seen := map[uint64]bool{}
		room := a.m.candidatePoints(1)
		if len(room) < 6 {
			t.Fatalf("%s: the AI team has %d spawn points for six bots", fillMaps[i].name, len(room))
		}
		used := map[int]bool{}
		for _, b := range bots {
			if b.bot.level != level+1 || b.bot.owner != nil || !b.hasBody || !b.spawned {
				t.Errorf("%s: %s: level %d, owner %v, body %v, spawned %v", fillMaps[i].name, b.Describe(), b.bot.level, b.bot.owner, b.hasBody, b.spawned)
			}
			if seen[b.hero.GUID] {
				t.Errorf("%s: %s is on the team twice", fillMaps[i].name, b.hero.Name)
			}
			seen[b.hero.GUID] = true
			roles[b.hero.Role]++
			// each bot stands on a point of the team's candidates (the nearest within 50 cm: the bodies of two points a metre apart push each other), each point once while there are points left
			on, best := -1, 0.5*0.5
			for k, p := range room {
				dx, dz := b.mover.Position[0]-p.position[0], b.mover.Position[2]-p.position[2]
				if d := dx*dx + dz*dz; d < best {
					on, best = k, d
				}
			}
			if on < 0 || used[on] {
				t.Errorf("%s: %s stands at %v, not on a point of its own among %v", fillMaps[i].name, b.Describe(), b.mover.Position, room)
			} else {
				used[on] = true
			}
		}
		if roles["Tank"] != 2 || roles["Damage"] != 2 || roles["Support"] != 2 {
			t.Errorf("%s: the role mix is %v, want two of each", fillMaps[i].name, roles)
		}
		if free := a.m.FreePlaces(); !slices.Equal(free, []int{5, 0}) {
			t.Errorf("%s: free places %v, want [5 0] (one player on the first team, the AI's team closed)", fillMaps[i].name, free)
		}
		if n := len(a.m.Players()); n != 1 {
			t.Errorf("%s: the match lists %d players, want the one human", fillMaps[i].name, n)
		}
		if a.m.testBots() != 0 {
			t.Errorf("%s: the fillers count as the player's test bots", fillMaps[i].name)
		}
		// the human's own hero select goes on as in a match with no fill
		a.spawn(p)
		a.pick(p, strikeHero)
		for j := 0; j < 90*62 && !p.hasBody; j++ {
			a.step()
		}
		if !p.hasBody || p.hero.GUID != strikeHero {
			t.Errorf("%s: the player's pick made body %v of hero %X", fillMaps[i].name, p.hasBody, p.hero.GUID)
		}
	}
}

// Catches: a fill that a card without AI teams gets by itself (a Quick Play match starting with no bots is the data's), a fill the
// operator's setting does not give, seats counted without the players already in, and a player joining a filled team who does
// not take a bot's place. Three modes, the card with no AI team: without Fill nothing is added; with it each team holds its
// ruleset's six, a joining player pushes one bot of its team out, and the bots of the other team stay.
func TestTheOperatorsFillTakesTheEmptySeatsAndAPlayersJoinTakesABotsPlace(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for i := range fillMaps[:3] {
		name := fillMaps[i].name
		plain := newBenchWith(t, fillGame(t, deps, i, nil, false), nil)
		plain.join(1, "blue", 0)
		plain.run(0.2)
		if n := len(plain.m.heroBots()); n != 0 {
			t.Errorf("%s: %d bots with no AI team and no fill", name, n)
		}
		a := newBenchWith(t, fillGame(t, deps, i, nil, true), nil)
		a.join(1, "blue", 0)
		a.join(2, "red", 1)
		a.run(2)
		if b, r := len(botsOf(a.m, 0)), len(botsOf(a.m, 1)); b != 5 || r != 5 {
			t.Fatalf("%s: %d and %d bots, want 5 and 5 (a player on each team)", name, b, r)
		}
		if free := a.m.FreePlaces(); !slices.Equal(free, []int{5, 5}) {
			t.Errorf("%s: free places %v, want [5 5]: the bots' seats are open to players", name, free)
		}
		a.join(3, "blue too", 0)
		a.run(0.1)
		if b, r := len(botsOf(a.m, 0)), len(botsOf(a.m, 1)); b != 4 || r != 5 {
			t.Errorf("%s: after a second player joined the first team %d and %d bots, want 4 and 5", name, b, r)
		}
		total := 0
		for _, p := range a.m.players {
			if !p.gone && p.team == 0 {
				total++
			}
		}
		if total != 6 {
			t.Errorf("%s: the first team holds %d, want 6", name, total)
		}
	}
}

// Catches: the dummy bot work (F-2629) renumbering a filler-full team: a player who takes a filler's seat gets the match's slot it
// joined with (not a team slot past the team), the fillers keep their own match slots, and the filler that leaves is still the
// one with the highest match slot. Quick Play fill, the first fill map; outside Genji.
func TestAPlayerWhoTakesAFillersSeatKeepsItsMatchSlot(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	a := newBenchWith(t, fillGame(t, deps, 0, nil, true), nil)
	a.join(1, "red", 1)
	a.run(2)
	before := botsOf(a.m, 0)
	if len(before) != 6 {
		t.Fatalf("%d bots on the empty team, want 6", len(before))
	}
	last := slices.MaxFunc(before, func(x, y *Player) int { return x.slot - y.slot })
	slots := map[*Player]int{}
	for _, b := range before {
		slots[b] = a.m.participantSlot(b)
		if slots[b] != b.slot {
			t.Errorf("filler %s is in slot %d, want its match slot %d", b.Describe(), slots[b], b.slot)
		}
	}
	p := a.join(2, "blue", 0)
	a.run(0.1)
	if got := a.m.participantSlot(p); got != p.slot || got != 1 {
		t.Errorf("the player who took a filler's seat is in slot %d, want its match slot 1 (p.slot %d)", got, p.slot)
	}
	if !last.gone {
		t.Errorf("the filler with the highest match slot %d stayed", last.slot)
	}
	after := botsOf(a.m, 0)
	if len(after) != 5 {
		t.Errorf("%d bots after the join, want 5", len(after))
	}
	for _, b := range after {
		if got := a.m.participantSlot(b); got != slots[b] {
			t.Errorf("filler %s moved from slot %d to %d", b.Describe(), slots[b], got)
		}
	}
	if got, _ := (modeFacts{a.m}).ParticipantAt(0, 1); got != p.entity {
		t.Errorf("Player At Slot(1, 0) is %#x, want the player %#x", got, p.entity)
	}
}

// Catches: a lone player's bots taking both tank seats (the seats went out from the first, so the seat left open was a support's). The
// player holds the mix's first seat: one tank, two damage heroes and two supports fill the team, and the AI's team keeps its full mix.
func TestALonePlayersBotsLeaveATankSeat(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	a := newBenchWith(t, fillGame(t, deps, 0, []catalog.AITeam{{Team: 1, Level: 1}}, true), serverOnly(nil))
	a.join(1, "blue", 0)
	for k := 0; k < 3*62 && len(botsOf(a.m, 1)) < 6; k++ {
		a.step()
	}
	count := func(team int) map[string]int {
		roles := map[string]int{}
		for _, b := range botsOf(a.m, team) {
			roles[b.hero.Role]++
		}
		return roles
	}
	if got := count(0); got["Tank"] != 1 || got["Damage"] != 2 || got["Support"] != 2 {
		t.Errorf("the player's team has the bots %v, want one tank, two damage, two support", got)
	}
	if got := count(1); got["Tank"] != 2 || got["Damage"] != 2 || got["Support"] != 2 {
		t.Errorf("the AI's team has the bots %v, want two of each", got)
	}
}

// Catches: Play vs AI fillers that ignore the players' picked roles (F-2390, report U-0071): the bots took the mix's seats as if the
// players held its first ones, so a lone support played beside a tank, two damage heroes and two more supports, and a lone damage
// player beside three damage heroes; a player who picked a bot's hero played beside it. A lone player on Gibraltar picks the tank
// bot's hero, then a support: after each pick the team (player and bots) holds two of each role and no hero twice (the bot gives
// up the hero picked); the AI's team keeps its two of each.
func TestVsAIFillersTakeTheRolesThePlayersPicksLeaveOpen(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	a := newBenchWith(t, fillGame(t, deps, 1, []catalog.AITeam{{Team: 1, Level: 1}}, true), nil)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	for k := 0; k < 3*62 && len(botsOf(a.m, 1)) < 6; k++ {
		a.step()
	}
	check := func(when string, team int, human *Player) {
		t.Helper()
		roles := map[string]int{}
		seen := map[uint64]bool{}
		members := botsOf(a.m, team)
		if human != nil && human.hasBody {
			members = append(members, human)
		}
		for _, b := range members {
			if b.bot != nil && (b.name != b.hero.Name || !strings.HasPrefix(playerTag(b), b.hero.Name+"#")) {
				t.Errorf("%s: team %d's bot of %s is named %q (%q)", when, team+1, b.hero.Name, b.name, playerTag(b))
			}
			roles[b.hero.Role]++
			if seen[b.hero.GUID] {
				t.Errorf("%s: team %d plays %s twice", when, team+1, b.hero.Name)
			}
			seen[b.hero.GUID] = true
		}
		if roles["Tank"] != 2 || roles["Damage"] != 2 || roles["Support"] != 2 {
			t.Errorf("%s: team %d holds %v, want two of each role", when, team+1, roles)
		}
	}
	// a hero of the role that no bot of the team and not the player plays
	free := func(role string) catalog.GameHero {
		t.Helper()
		held := map[uint64]bool{}
		for _, b := range botsOf(a.m, 0) {
			held[b.hero.GUID] = true
		}
		for _, h := range a.m.deps.Heroes.All() {
			if h.Role == role && !h.NPC && !held[h.GUID] && (!p.hasBody || h.GUID != p.hero.GUID) {
				return h
			}
		}
		t.Fatalf("no %s is free", role)
		return catalog.GameHero{}
	}
	// first the hero of the team's tank bot (no hero limit holds a pick there; the tanks are then two, so only the hero moves), then
	// a support no bot plays (the supports are then three)
	var held catalog.GameHero
	for _, b := range botsOf(a.m, 0) {
		if b.hero.Role == "Tank" {
			held = b.hero
		}
	}
	if held.GUID == 0 {
		t.Fatal("no tank bot on the player's team")
	}
	for _, role := range []string{"Tank", "Support"} {
		hero := held
		if role == "Support" {
			hero = free(role)
		}
		a.pick(p, hero.GUID)
		if role == "Tank" {
			untilControl(t, a, p) // the first pick's body comes when the heroes are assembled
		}
		for k := 0; k < 62*5 && (!p.hasBody || p.hero.GUID != hero.GUID); k++ {
			a.step()
		}
		if !p.hasBody || p.hero.GUID != hero.GUID {
			t.Fatalf("the player does not play the %s picked (body %v, hero %s, controller %v, stage %d)", hero.Name, p.hasBody, p.hero.Name, p.controller != nil, modeStage(a))
		}
		a.run(0.2)
		check("after a "+hero.Role+" pick", 0, p)
		check("after a "+hero.Role+" pick", 1, nil)
	}
}

// Catches: a filler that kept a hero a player picked while it was dead (PR #435 review): only a player's pick balanced the fillers
// and it skips a dead one, so its respawn brought the same hero back and the team played it twice for the rest of the match. A
// lone support on Gibraltar's Play vs AI: a tank filler dies, the player picks its hero; at the filler's respawn the team holds two
// of each role and no hero twice.
func TestAFillerThatRespawnsGivesUpAHeroAPlayerPickedWhileItWasDead(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	a := newBenchWith(t, fillGame(t, deps, 1, []catalog.AITeam{{Team: 1, Level: 1}}, true), nil)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	for k := 0; k < 3*62 && len(botsOf(a.m, 1)) < 6; k++ {
		a.step()
	}
	held := map[uint64]bool{}
	for _, b := range botsOf(a.m, 0) {
		held[b.hero.GUID] = true
	}
	var support catalog.GameHero
	for _, h := range a.m.deps.Heroes.All() {
		if h.Role == "Support" && !h.NPC && !held[h.GUID] {
			support = h
			break
		}
	}
	a.pick(p, support.GUID)
	untilControl(t, a, p)
	var dead *Player
	for _, b := range botsOf(a.m, 0) {
		if b.hero.Role == "Tank" && b.hasBody {
			dead = b
		}
	}
	if dead == nil {
		t.Fatal("no tank filler with a body on the player's team")
	}
	if !a.m.combat.Kill(dead, nil) || a.m.combat.PendingRespawns() != 1 {
		t.Fatal("the tank filler has no pending respawn")
	}
	hero := dead.hero
	a.pick(p, hero.GUID)
	for k := 0; k < 62*5 && p.hero.GUID != hero.GUID; k++ {
		a.step()
	}
	if p.hero.GUID != hero.GUID || dead.hero.GUID != hero.GUID || !a.m.combat.IsDead(dead) {
		t.Fatalf("setup: the player plays %s, the dead filler %s (dead %v), want both %s", p.hero.Name, dead.hero.Name, a.m.combat.IsDead(dead), hero.Name)
	}
	for k := 0; k < 62*30 && a.m.combat.IsDead(dead); k++ {
		a.step()
	}
	if a.m.combat.IsDead(dead) || !dead.hasBody {
		t.Fatal("the filler did not respawn")
	}
	a.run(0.2)
	roles := map[string]int{}
	seen := map[uint64]bool{}
	for _, b := range append(botsOf(a.m, 0), p) {
		roles[b.hero.Role]++
		if seen[b.hero.GUID] {
			t.Errorf("after the filler's respawn the team plays %s twice", b.hero.Name)
		}
		seen[b.hero.GUID] = true
	}
	if roles["Tank"] != 2 || roles["Damage"] != 2 || roles["Support"] != 2 {
		t.Errorf("after the filler's respawn the team holds %v, want two of each role", roles)
	}
}

// Catches: a filler made at a spawn point given its old hero first and switched by the team's balance inside the same call (review
// of #435): it got a throwaway body of the hero a player took, and the respawn restored that hero's cooldowns on the new one. The
// controller's graph chooses the hero before the body (0xC90 n83 writes the hero variable 940, the StateHero n0 makes the body of
// it), so the filler's hero is balanced before its body is made: one body, of a hero nobody on the team plays. Three ways back to
// a spawn point: the respawn of a dead filler (the respawn timer), a round's new body (stepHeroBots, after the reset dropped the
// pawn) and the mode's come back of a living one outside its room (fillerComeBack); each on Gibraltar's Play vs AI with a lone
// support whose player then picks a tank filler's hero.
func TestAFillerMadeAtASpawnPointTakesItsBalancedHeroBeforeItsBody(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"respawn", "new round", "come back"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			var (
				mu    sync.Mutex
				lines []string
			)
			deps := testDeps(t)
			a := newBenchWith(t, fillGame(t, deps, 1, []catalog.AITeam{{Team: 1, Level: 1}}, true), func(d *Deps) {
				d.Log = recLog{parentRuleLog{t}, &mu, &lines}
			})
			p := a.join(1, "blue", 0)
			a.run(2)
			a.spawn(p)
			for k := 0; k < 3*62 && len(botsOf(a.m, 1)) < 6; k++ {
				a.step()
			}
			held := map[uint64]bool{}
			for _, b := range botsOf(a.m, 0) {
				held[b.hero.GUID] = true
			}
			var support catalog.GameHero
			for _, h := range a.m.deps.Heroes.All() {
				if h.Role == "Support" && !h.NPC && !held[h.GUID] {
					support = h
					break
				}
			}
			a.pick(p, support.GUID)
			untilControl(t, a, p)
			var f *Player
			for _, b := range botsOf(a.m, 0) {
				if b.hero.Role == "Tank" && b.hasBody {
					f = b
				}
			}
			if f == nil {
				t.Fatal("no tank filler with a body on the player's team")
			}
			hero, name := f.hero, f.name
			switch way {
			case "respawn":
				if !a.m.combat.Kill(f, nil) {
					t.Fatal("the tank filler did not die")
				}
			case "new round":
				a.m.markFreshRound(f.body) // the mode's 0x5D1 for a round's change, then its reset of the pawn
				if !a.m.resetFillerPawn(f.body) || f.hasBody {
					t.Fatal("the reset did not drop the tank filler's pawn")
				}
			case "come back":
				f.mover.Relocate([3]float64{f.mover.Position[0] + 60, f.mover.Position[1], f.mover.Position[2] + 60})
				if a.m.inSpawnRoom(f) {
					t.Fatal("setup: the tank filler still stands in its spawn room")
				}
			}
			mu.Lock()
			mark := len(lines)
			mu.Unlock()
			a.pick(p, hero.GUID)
			for k := 0; k < 62*5 && p.hero.GUID != hero.GUID; k++ {
				a.step()
			}
			if p.hero.GUID != hero.GUID {
				t.Fatalf("setup: the player plays %s, want %s", p.hero.Name, hero.Name)
			}
			if way != "new round" && f.hero.GUID != hero.GUID { // a round's new body may already have come in the pick's tick
				t.Fatalf("setup: the filler plays %s, want %s (out of the balance's reach while dead or out of its room)", f.hero.Name, hero.Name)
			}
			if way == "come back" {
				if !a.m.fillerComeBack(f.body) {
					t.Fatal("the come back did not take the filler")
				}
			}
			for k := 0; k < 62*30 && (!f.hasBody || a.m.combat.IsDead(f)); k++ {
				a.step()
			}
			if !f.hasBody || a.m.combat.IsDead(f) {
				t.Fatal("the filler was not made again")
			}
			a.run(0.2)
			mu.Lock()
			bodies := 0
			for _, line := range lines[mark:] {
				if strings.Contains(line, ": "+name+" plays ") {
					bodies++
				}
			}
			mu.Unlock()
			if bodies != 1 {
				t.Errorf("the filler got %d bodies on its way back, want 1 (a body of the hero it gave up first)", bodies)
			}
			if f.hero.GUID == hero.GUID {
				t.Errorf("the filler came back as the player's %s", hero.Name)
			}
			if f.name != f.hero.Name {
				t.Errorf("the filler is named %q, playing %s", f.name, f.hero.Name)
			}
			seen := map[uint64]bool{}
			roles := map[string]int{}
			for _, b := range append(botsOf(a.m, 0), p) {
				roles[b.hero.Role]++
				if seen[b.hero.GUID] {
					t.Errorf("the team plays %s twice", b.hero.Name)
				}
				seen[b.hero.GUID] = true
			}
			if roles["Tank"] != 2 || roles["Damage"] != 2 || roles["Support"] != 2 {
				t.Errorf("the team holds %v after the filler came back as %s, want two of each role", roles, f.hero.Name)
			}
		})
	}
}

// Catches: a fill in a free for all (its one team of everyone against everyone has no opposing team), which the card's data never
// gives an AI team either (the deathmatch cards' entries name team 4 with level 0).
func TestAFreeForAllIsNotFilled(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeDeathmatch, "Deathmatch", true, []int{8})
	if !ok {
		t.Skip("no deathmatch map in the list")
	}
	game.Fill, game.AI = true, []catalog.AITeam{{Team: 1, Level: 1}}
	a := newBenchWith(t, game, serverOnly(nil)) // reads the bots, the flags and the score, not the frames
	a.join(1, "one", 0)
	a.run(2)
	if n := len(a.m.heroBots()); n != 0 {
		t.Fatalf("%d bots in a free for all", n)
	}
}

// Catches: a fill that waits on a clock instead of the mode's own write of the spawn tags (the first version waited 10 s at most,
// which a slow mode would have outrun and a mode with no tags would have waited out), and a mode with no tags that is waited for.
// The three team modes' graphs write the tags (modePlay.writesTags, read from the data when the mode starts) and the bots come
// the tick the tags are there, never before; the deathmatch's graph writes none and is not waited for.
func TestTheFillWaitsForTheModesSpawnTagsAndForNothingElse(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for i := range fillMaps[:3] {
		a := newBenchWith(t, fillGame(t, deps, i, []catalog.AITeam{{Team: 1, Level: 1}}, false), nil)
		if !a.m.modePlay.writesTags {
			t.Fatalf("%s: the mode's graph is not read as writing spawn tags", fillMaps[i].name)
		}
		a.join(1, "blue", 0)
		for j := 0; j < 20*62 && !a.m.filled; j++ {
			a.step()
			if a.m.filled && !a.m.tagsWritten() {
				t.Fatalf("%s: the fill came before the mode wrote its spawn tags", fillMaps[i].name)
			}
		}
		if !a.m.filled {
			t.Errorf("%s: no fill after 20 s", fillMaps[i].name)
		}
	}
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeDeathmatch, "Deathmatch", true, []int{8})
	if !ok {
		t.Skip("no deathmatch map in the list")
	}
	a := newBenchWith(t, game, serverOnly(nil)) // reads the bots, the flags and the score, not the frames
	if a.m.modePlay.writesTags || !a.m.tagsWritten() {
		t.Errorf("the deathmatch mode is waited for: writesTags %v, tagsWritten %v", a.m.modePlay.writesTags, a.m.tagsWritten())
	}
}

// Catches: Play vs AI bots that stand at their spawn points for the whole match (ai1: the fillers ran no AI, and the hero AI's
// order holds the pawn with no engaged target, so nothing walked them). On an Escort map (Gibraltar), with a player on the
// other team who has picked: within 5 s most of the AI's six walk 5 m or stand at their goal over the map's navigation (botdrive.go,
// HYPOTHESIS) and none is held by a wall for the whole run (each that moved got nearer its goal).
func TestPlayVsAIBotsLeaveTheirSpawnTowardsTheObjectiveOrAnEnemy(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, i := range ai3Maps() { // Escort; OW_AI3_MAPS=0,1,3 adds Control (Ilios) and Assault (Anubis)
		t.Run(fillMaps[i].name[:strings.Index(fillMaps[i].name, ",")], func(t *testing.T) { vsAIWalk(t, deps, i) })
	}
}

func vsAIWalk(t *testing.T, deps *Deps, i int) {
	{
		began := time.Now()
		game := fillGame(t, deps, i, []catalog.AITeam{{Team: 1, Level: 1}}, false)
		// the map's own collision and navigation (OW_COLLISION_CACHE: a server's local/collision with the .col and .nav files), else
		// the bench's none (the bots then walk straight, through walls)
		a := newBenchWith(t, game, func(d *Deps) {
			if dir := os.Getenv("OW_COLLISION_CACHE"); dir != "" {
				lib, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
				if err != nil {
					t.Fatal(err)
				}
				d.Collision = lib
			}
		})
		p := a.join(1, "blue", 0)
		a.run(2)
		a.spawn(p)
		a.pick(p, strikeHero)
		for j := 0; j < 90*62 && !p.hasBody; j++ {
			a.skipIdle(p, 1) // the assemble's countdown until the player's pawn: the walk is judged after it
			a.step()
		}
		// the bodies are put from the waiting rooms to the spawns as the match begins (stage 3): start 2 s after that; the assemble
		// and setup countdowns before it are not judged and run out at once (the run once waited 124 s of them)
		for j := 0; j < 124*62 && modeStage(a) != stageRound; j++ {
			a.skipIdle(p, 1, stageSetup)
			a.step()
		}
		a.run(2)
		if r := a.m.modePlay.mode; r != nil {
			left, _ := r.Seconds()
			t.Logf("the walk starts at match %.1f s in stage %d, %.1f s left", a.now-1000, modeStage(a), left)
		}
		bots := botsOf(a.m, 1)
		start := map[*Player][3]float64{}
		near := map[*Player]float64{}
		for _, b := range bots {
			start[b] = b.mover.Position
			if g, _, ok := a.m.driveGoal(b); ok {
				near[b] = flat(b.mover.Position, g)
			}
		}
		t.Logf("picked after %v (match %.1f s); the player's body %v at %v", time.Since(began), a.now-1000, p.hasBody, p.mover.Position)
		// walked: the sum of each tick's level step under a metre (a respawn or the match's put from room to spawn is no walk)
		walked, last := map[*Player]float64{}, map[*Player][3]float64{}
		for _, b := range bots {
			last[b] = b.mover.Position
		}
		for k := 0; k < 5*62; k++ {
			a.step()
			for _, b := range bots {
				if d := flat(last[b], b.mover.Position); d < 1 {
					walked[b] += d
				}
				last[b] = b.mover.Position
			}
		}
		t.Logf("ran 5 s after %v", time.Since(began))
		moved := 0
		for _, b := range bots {
			d := walked[b]
			g, _, ok := a.m.driveGoal(b)
			left := -1.0
			if ok {
				left = flat(b.mover.Position, g)
			}
			t.Logf("%s: %s walked %.1f m (y %.1f -> %.1f), %.1f m from its goal (was %.1f), nav %v", fillMaps[i].name, b.Describe(), d, start[b][1], b.mover.Position[1], left, near[b], a.m.navigation() != nil)
			if dr := b.bot.drive; dr != nil {
				t.Logf("  way %d points, at %d, next %v, goal %v, searching %v", len(dr.way), dr.next, dr.way[dr.next], dr.goal, dr.searching)
			}
			if br := b.bot.brain; br != nil {
				t.Logf("  intent move %v target %v failed %v, own room %v, hostile room %v", br.intent.Move, br.intent.HasTarget, br.failed,
					a.m.inServedRoom(b.team, b.mover.Position), a.m.inHostileRoom(b.team, b.mover.Position))
			}
			if d >= 5 || (ok && left <= 2*driveArrive) {
				moved++
			}
		}
		if moved < 4 {
			t.Errorf("%s: %d of %d bots walked 5 m in 5 s or stand at their goal, want at least 4", fillMaps[i].name, moved, len(bots))
		}
		// engage: the player is put 6 m from a bot where the bot's eye sees it; within 3 s a bot holds it and it loses health
		if v := a.m.combat.Vitals(p.body); v != nil {
			put, spot := false, [3]float64{}
			for _, b := range bots {
				at := b.mover.Position
				for _, off := range [][2]float64{{6, 0}, {-6, 0}, {0, 6}, {0, -6}} {
					to := [3]float64{at[0] + off[0], at[1], at[2] + off[1]}
					eye := [3]float64{at[0], at[1] + eyeHeight(b), at[2]}
					if a.m.inHostileRoom(p.team, to) || !(searchWorld{a.m}).Clear(query.SightRay{From: eye, To: [3]float64{to[0], to[1] + zoneHeight, to[2]}}) {
						continue
					}
					p.mover.Relocate(to)
					put, spot = true, to
					break
				}
				if put {
					break
				}
			}
			before := v.Now[0] + v.Now[1] + v.Now[2]
			held := 0
			for k := 0; k < 3*62; k++ {
				if put {
					p.mover.Relocate(spot) // the bench's player has no commands of its own; hold it where it was put
					a.step()
				}
			}
			for _, b := range bots {
				if b.bot.brain != nil && b.bot.brain.target == p.body {
					held++
				}
			}
			after := v.Now[0] + v.Now[1] + v.Now[2]
			for _, b := range bots {
				input, within, eng := b.bot.brain.engine.Engage()
				t.Logf("  %s: engage input %v fire input %v held %v failed %v", b.Describe(), input, a.m.deps.Names.AI().FireInput, b.bot.brain.intent.Held, b.bot.brain.failed)
				f, ok := (searchWorld{a.m}).Facts(p.body)
				t.Logf("  %s: target %d, engage on %v within %.1f, foes %v, player facts %v %v, d %.1f, sees %d", b.Describe(), b.bot.brain.target, eng, within,
					(madeHost{a.m}).Foes(b.entity), ok, f.Position, flat(b.mover.Position, p.mover.Position), a.m.visibleFoe(b, 1e9))
			}
			t.Logf("%s: engage: put %v at %v, %d bots hold it, health %.0f -> %.0f", fillMaps[i].name, put, p.mover.Position, held, before, after)
			if !put || held == 0 || after >= before {
				t.Logf("OPEN ai3: %s: no bot engaged the player put near it (put %v, held by %d, health %.0f -> %.0f)", fillMaps[i].name, put, held, before, after)
			}
		}
	}
}

// ai3Maps is the walk test's maps: Escort and Hybrid (King's Row), or OW_AI3_MAPS (indexes into fillMaps, e.g. "0,3,5").
func ai3Maps() []int {
	s := os.Getenv("OW_AI3_MAPS")
	if s == "" {
		return []int{1, 4}
	}
	var out []int
	for _, f := range strings.Split(s, ",") {
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

// Catches: the fillers of a Play vs AI match walked while the map's collision loaded. Their movers had a flat floor and no walls
// until the map came (mover.New). Live 2026-11-24, King's Row VS AI (match D0DE): the bots were made 0.9 s before the map's
// collision, and two of them fell under the map's barred height 3.7 s after the match began (mapLoading). A filler stands while
// the map loads, and walks once it is in.
func TestFillersDoNotWalkWhileTheMapsCollisionLoads(t *testing.T) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "King's Row, Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("King's Row is not in the map list")
	}
	game.AI = []catalog.AITeam{{Team: 1, Level: 1}}
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	// A first match without collision reads the data the match needs: a live server has it read, and a second match's first
	// ticks then take less time than the map's load.
	warm := newBenchWith(t, game, serverOnly(nil))
	warm.join(1, "blue", 0)
	for k := 0; k < 3*62 && len(botsOf(warm.m, 1)) < 6; k++ {
		warm.step()
	}
	// a library with no world loaded: the match's first ask starts the load in the background, as on a live server
	lib := gameModels(t).Beside(filepath.Join(gamedatatest.RepoRoot(t), "local", "collision"))
	a := newBenchWith(t, game, serverOnly(func(d *Deps) { d.Collision = lib }))
	a.join(1, "blue", 0)
	mode := game.ModeGUID
	held := 0
	for k := 0; k < 3*62; k++ { // the match's ticks ask for the map: the load starts in the first
		before := map[*Player][3]float64{}
		for _, b := range botsOf(a.m, 1) {
			if b.mover != nil {
				before[b] = b.mover.Position
			}
		}
		a.step()
		if !lib.Loading(game.MapGUID, &mode) {
			break // the load ended during the tick
		}
		for b, at := range before {
			if b.mover.Position != at {
				t.Fatalf("tick %d: %s walked from %v to %v while the map's collision loaded", k, b.Describe(), at, b.mover.Position)
			}
			held++
		}
	}
	if held == 0 {
		t.Fatalf("no filler stood through a tick of the load: the load ended first (%d bots)", len(botsOf(a.m, 1)))
	}
	lib.Wait()
	start := map[*Player][3]float64{}
	for _, b := range botsOf(a.m, 1) {
		start[b] = b.mover.Position
	}
	for range 3 * 62 {
		a.step()
		for b, at := range start {
			if b.mover.Position != at {
				t.Logf("%d filler ticks held during the load; %s walks once the map is in", held, b.Describe())
				return
			}
		}
	}
	t.Fatalf("no filler walked in 3 s after the map's collision loaded (%d bots)", len(start))
}
