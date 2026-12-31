// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

const (
	gameOverSignal = 0x0240000000000695 // the graphs' game over, held up with the winner as gameOverWinner
	gameOverWinner = 0x3A6
)

// endBench is a match of a mode on the first map that hosts it, with four players on two teams in turn (one team in a free-for-all
// and a mission), their maps loaded.
func endBench(t *testing.T, mode, card uint64, freeForAll bool, sizes []int, tune func(*Deps)) (*bench, []*Player) {
	t.Helper()
	maps := testDeps(t).Maps
	var game catalog.GameMap
	found := false
	for _, c := range maps.Catalog() {
		guid, err := strconv.ParseUint(c.GUID, 0, 64)
		if err != nil {
			t.Fatal(err)
		}
		if game, found = maps.Find(guid, mode, "", freeForAll, sizes); found {
			break
		}
	}
	if !found {
		t.Fatalf("no map hosts mode %X", mode)
	}
	a := newBenchCard(t, game, card, serverOnly(tune))
	var players []*Player
	for i := range 4 {
		team := i % 2
		if len(sizes) == 1 || i < 3 && sizes[1] == 1 {
			team = 0
		}
		players = append(players, a.join(uint64(i+1), string(rune('A'+i)), team))
	}
	for _, p := range players {
		a.spawn(p)
	}
	return a, players
}

// toStage plays the match on to a stage of its mode's graph, each player on a hero, its countdowns cut short.
func (a *bench) toStage(players []*Player, stage int) {
	a.t.Helper()
	heroes := []uint64{strikeHero, chargeHero, guidname.HeroTracer, guidname.HeroMercy}
	if a.m.junkensteinMode() { // it waits for picks of its own defenders
		heroes = []uint64{guidname.HeroCassidy, guidname.HeroAna, guidname.HeroHanzo, guidname.HeroSoldier76}
	}
	for i, p := range players {
		if modeStage(a) < stage {
			a.pick(p, heroes[i])
		}
	}
	for i := 0; modeStage(a) != stage; i++ {
		if i > 200*62 || a.m.over() {
			a.t.Fatalf("the mode is at stage %d (over %v), never at %d", modeStage(a), a.m.over(), stage)
		}
		for s := range stage {
			a.skipIdle(players[0], s)
		}
		a.step()
	}
}

// endsAs ends the match by the command for the player's team and checks the end to its last step: the winner the graph names and
// tells every client with its game over, each player's one result, the end sequence played and the players sent home by it.
func (a *bench) endsAs(p *Player, end gamehost.GameEnd) {
	a.t.Helper()
	if err := a.m.EndGame(p, end); err != nil {
		a.t.Fatalf("%s: %v", end, err)
	}
	winner := map[gamehost.GameEnd]int{gamehost.GameVictory: p.team, gamehost.GameDefeat: 1 - p.team, gamehost.GameDraw: nodes.NoWinner}[end]
	for limit := a.now + 2; !a.m.over() && a.now < limit; {
		a.step()
	}
	a.run(0.1)
	if a.m.maps.FreeForAll {
		if a.m.ffaWinner != p.entity {
			a.t.Fatalf("%s: over %v, the winner is controller %X, want %X", end, a.m.over(), a.m.ffaWinner, p.entity)
		}
	} else if got, named := a.m.wonBy(); !named || got != winner {
		a.t.Fatalf("%s: over %v, the winner is %d (named %v), want %d", end, a.m.over(), got, named, winner)
	}
	d, held := a.m.modePlay.mode.BestHeld(gameOverSignal)
	for limit := a.now + 60; !held && a.m.waves != nil && a.now < limit; { // a mission plays its own closing first
		a.step()
		d, held = a.m.modePlay.mode.BestHeld(gameOverSignal)
	}
	if !held {
		a.t.Fatalf("%s: the graph does not hold its game over at stage %d", end, modeStage(a))
	}
	if !a.m.maps.FreeForAll && expr.Int(d.Params.ByID[gameOverWinner]) != winner {
		a.t.Errorf("%s: the clients are told winner %v, want %d", end, d.Params.ByID[gameOverWinner], winner)
	}
	if err := a.m.EndGame(p, end); !errors.Is(err, gamehost.ErrMatchEnded) {
		a.t.Errorf("a second %s: %v, want %v", end, err, gamehost.ErrMatchEnded)
	}
	got := map[uint64]int{}
	for _, r := range a.m.Results() {
		if _, twice := got[r.Account]; twice {
			a.t.Errorf("%s: account %d has two results", end, r.Account)
		}
		got[r.Account] = r.Outcome
	}
	for _, q := range a.m.players {
		if q.bot != nil {
			continue
		}
		want := accounts.Loss
		switch {
		case end == gamehost.GameDraw:
			want = accounts.Draw
		case a.m.maps.FreeForAll && q == p, !a.m.maps.FreeForAll && q.team == winner:
			want = accounts.Win
		}
		if outcome, ok := got[q.account]; !ok || outcome != int(want) {
			a.t.Errorf("%s: %s (team %d) has outcome %d (filed %v), want %d", end, q.name, q.team, outcome, ok, want)
		}
	}
	for limit := a.now + missionEndCap; !a.m.Finished(); {
		if a.now > limit {
			a.t.Fatalf("%s: the end is not played, stage %d: the players stay", end, modeStage(a))
		}
		a.step()
	}
}

// A test command ends the whole match for the admin's team in every mode whose graph takes the order, at any stage of it and against
// the score: the team that is behind wins. Catches: a graph that names the score's winner, an end that stops at the round, and one
// whose sequence never plays (the players would stay in a match that is over: 0xCE4 left its last stage again).
func TestEndGameEndsTheMatchForThePlayersTeamInEveryMode(t *testing.T) {
	t.Parallel()
	const (
		freezethaw    = guidname.TypeMode | 0x46
		snowballFFA   = guidname.TypeMode | 0x59
		victory       = gamehost.GameVictory
		defeat        = gamehost.GameDefeat
		draw          = gamehost.GameDraw
		assembleStage = 1
		setupStage    = 2
	)
	versus := []int{2, 2}
	for _, c := range []struct {
		name  string
		mode  uint64
		sizes []int
		stage int // -1: a graph that keeps none plays from its start
		end   gamehost.GameEnd
	}{
		{"Assault, assembling", guidname.ModeAssault, versus, assembleStage, victory},
		{"Assault, setup", guidname.ModeAssault, versus, setupStage, defeat},
		{"Assault, playing", guidname.ModeAssault, versus, stageRound, draw},
		{"Escort, assembling", guidname.ModeEscort, versus, assembleStage, draw},
		{"Escort, playing", guidname.ModeEscort, versus, stageRound, victory},
		{"Hybrid, playing", guidname.ModeHybrid, versus, stageRound, defeat},
		{"Control, assembling", guidname.ModeControl, versus, assembleStage, defeat},
		{"Control, setup", guidname.ModeControl, versus, setupStage, draw},
		{"Control, playing", guidname.ModeControl, versus, stageRound, victory},
		{"Capture the Flag, assembling", guidname.ModeCaptureTheFlag, versus, assembleStage, victory},
		{"Capture the Flag, playing", guidname.ModeCaptureTheFlag, versus, stageRound, defeat},
		{"Capture the Flag, between rounds", guidname.ModeCaptureTheFlag, versus, stageRoundEnd, draw},
		{"Team Deathmatch, assembling", guidname.ModeTeamDeathmatch, versus, assembleStage, defeat},
		{"Team Deathmatch, playing", guidname.ModeTeamDeathmatch, versus, stageRound, victory},
		{"Elimination, assembling", guidname.ModeElimination, versus, assembleStage, draw},
		{"Elimination, playing", guidname.ModeElimination, versus, stageRound, victory},
		{"Skirmish", guidname.ModeSkirmish, versus, -1, victory},
		{"Skirmish, draw", guidname.ModeSkirmish, versus, -1, draw},
		{"Mei's Snowball Offensive, assembling", guidname.ModeMeisSnowballOffensive, versus, assembleStage, victory},
		{"Mei's Snowball Offensive, playing", guidname.ModeMeisSnowballOffensive, versus, stageRound, draw},
		{"Yeti Hunter, setup", guidname.ModeYetiHunter, []int{5, 1}, setupStage, defeat},
		{"Yeti Hunter, playing", guidname.ModeYetiHunter, []int{5, 1}, stageRound, victory},
		{"Freezethaw Elimination, assembling", freezethaw, versus, assembleStage, victory},
		{"Freezethaw Elimination, playing", freezethaw, versus, stageRound, defeat},
		{"Deathmatch, assembling", guidname.ModeDeathmatch, []int{4}, assembleStage, victory},
		{"Deathmatch, playing", guidname.ModeDeathmatch, []int{4}, stageRound, victory},
		{"Snowball Deathmatch, playing", snowballFFA, []int{4}, stageRound, victory},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			freeForAll := len(c.sizes) == 1
			a, players := endBench(t, c.mode, 7, freeForAll, c.sizes, nil)
			admin := players[1]
			if c.stage >= 0 {
				a.toStage(players, c.stage)
			}
			ahead := 1 - admin.team
			if c.end == gamehost.GameDefeat {
				ahead = admin.team
			}
			if !freeForAll && c.mode != guidname.ModeYetiHunter { // which keeps no score: a point is its win
				a.m.modePlay.mode.Comp.Set(teamScoreVars+ahead, 1) // under every other mode's score limit
			}
			a.endsAs(admin, c.end)
		})
	}
}

// The command ends the match between two rounds, in overtime and in a paused custom game too, and before anyone has loaded it.
func TestEndGameEndsTheMatchAtItsOddMoments(t *testing.T) {
	t.Parallel()
	t.Run("between the rounds of Elimination", func(t *testing.T) {
		t.Parallel()
		a, players := endBench(t, guidname.ModeElimination, 7, false, []int{2, 2}, nil)
		a.toStage(players, stageRound)
		a.run(1)
		for _, p := range players {
			if p.team == 0 {
				a.m.combat.Kill(p, players[1])
			}
		}
		for i := 0; i < 62*10 && modeStage(a) == stageRound; i++ {
			a.step()
		}
		if s := modeStage(a); s == stageRound || a.m.over() {
			t.Fatalf("stage %d, over %v: the round did not end by the kills", s, a.m.over())
		}
		a.endsAs(players[0], gamehost.GameVictory) // the team that lost the round
	})
	t.Run("between the rounds of a competitive Escort", func(t *testing.T) {
		t.Parallel()
		a, players := endBench(t, guidname.ModeEscort, 7, false, []int{2, 2}, func(d *Deps) { d.Settings.Rules = map[int]expr.Value{0x2548: true} })
		a.toStage(players, stageRound)
		if _, err := a.m.SetRemainingTime(players[0], 0.5); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 62*20 && modeStage(a) == stageRound; i++ {
			a.step()
		}
		if s := modeStage(a); s != stageRoundEnd || a.m.over() {
			t.Fatalf("stage %d, over %v: the first round did not end", s, a.m.over())
		}
		a.endsAs(players[0], gamehost.GameDraw)
	})
	t.Run("in overtime", func(t *testing.T) {
		t.Parallel()
		c := newCartRun(t, nil)
		c.set(1, 0)
		c.tick(62)
		if _, err := c.a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
			t.Fatal(err)
		}
		c.tick(62 * 2)
		if expr.Float(modeVar(c.a.m.modePlay.mode, modeOvertime)) == 0 {
			t.Fatal("no overtime at 0:00 with an attacker on the cart")
		}
		c.a.endsAs(c.players[1][0], gamehost.GameDefeat)
	})
	t.Run("in a paused custom game", func(t *testing.T) {
		t.Parallel()
		game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{2, 2})
		if !ok {
			t.Fatal("no Temple of Anubis Assault data")
		}
		a := newCustomBench(t, game, Custom{On: true, Owner: 1})
		var players []*Player
		for i := range 2 {
			p := a.join(uint64(i+1), string(rune('A'+i)), i)
			a.spawn(p)
			players = append(players, p)
		}
		a.m.StartGameMode()
		a.toStage(players, stageRound)
		a.m.Pause(players[0], true)
		a.run(1)
		if !a.m.Paused() {
			t.Fatal("the match is not paused")
		}
		a.endsAs(players[1], gamehost.GameVictory)
	})
	t.Run("before anyone has loaded", func(t *testing.T) {
		t.Parallel()
		game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
		if !ok {
			t.Fatal("no Ilios Control data")
		}
		a := newBenchWith(t, game, serverOnly(nil))
		p := a.join(1, "A", 0)
		a.join(2, "B", 1)
		a.endsAs(p, gamehost.GameDefeat)
	})
}

// A mission ends won or lost by its own order (0x71B, and Junkenstein's Revenge by its last stage), and knows no draw.
func TestEndGameWinsAndLosesAMission(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		bench func(t *testing.T) (*bench, *Player)
		lost  bool // only the defeat: a win before the play shows Storm Rising's film of 87 s first, past missionEndCap
	}{
		{"Uprising", func(t *testing.T) (*bench, *Player) {
			a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, false)
			return a, players[0]
		}, false},
		{"Uprising, playing", func(t *testing.T) (*bench, *Player) {
			a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, false)
			a.uprisingToPlay(players)
			return a, players[0]
		}, false},
		{"Retribution", func(t *testing.T) (*bench, *Player) {
			return retributionBench(t, guidname.CardRetributionStoryNormal)
		}, false},
		{"Retribution, playing", func(t *testing.T) (*bench, *Player) {
			a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
			a.runToPlay()
			return a, p
		}, false},
		{"Storm Rising", func(t *testing.T) (*bench, *Player) {
			a, players := stormBench(t, guidname.CardStormRisingStoryNormal, 2, false)
			return a, players[0]
		}, true},
		{"Storm Rising, playing", func(t *testing.T) (*bench, *Player) {
			a, players := stormBench(t, guidname.CardStormRisingStoryNormal, 2, false)
			a.stormToPlay(players)
			return a, players[0]
		}, false},
		{"Junkenstein's Revenge", func(t *testing.T) (*bench, *Player) {
			a, players := endBench(t, guidname.ModeJunkensteinsRevenge, guidname.TypeCard|0x3C, false, []int{4}, nil)
			return a, players[0]
		}, false},
		{"Junkenstein's Revenge, playing", func(t *testing.T) (*bench, *Player) {
			a, players := endBench(t, guidname.ModeJunkensteinsRevenge, guidname.TypeCard|0x3C, false, []int{4}, nil)
			a.toStage(players, 2)
			return a, players[0]
		}, false},
		{"Junkenstein Endless, playing", func(t *testing.T) (*bench, *Player) {
			a, players := endBench(t, guidname.TypeMode|0x2A, guidname.TypeCard|0x43, false, []int{4}, nil)
			a.toStage(players, 2)
			return a, players[0]
		}, false},
	} {
		for _, end := range []gamehost.GameEnd{gamehost.GameVictory, gamehost.GameDefeat} {
			if c.lost && end == gamehost.GameVictory {
				continue
			}
			t.Run(c.name+", "+string(end), func(t *testing.T) {
				t.Parallel()
				a, p := c.bench(t)
				if err := a.m.EndGame(p, gamehost.GameDraw); !errors.Is(err, gamehost.ErrNoDraw) {
					t.Errorf("a draw: %v, want %v", err, gamehost.ErrNoDraw)
				}
				a.endsAs(p, end)
			})
		}
	}
}

// What the data has no order for is refused, and the match goes on: a free-for-all's defeat or draw, Lucioball, whose last stage
// compares the scores, the Practice Range, the Tutorial, and a spectator's victory. A spectator may draw.
func TestEndGameRefusesWhatTheModeHasNoOrderFor(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, a *bench, p *Player, want error, ends ...gamehost.GameEnd) {
		t.Helper()
		for _, end := range ends {
			if err := a.m.EndGame(p, end); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", end, err, want)
			}
		}
		a.run(2)
		if a.m.over() {
			t.Error("the match is over after a refusal")
		}
	}
	t.Run("Deathmatch", func(t *testing.T) {
		t.Parallel()
		a, players := endBench(t, guidname.ModeDeathmatch, 7, true, []int{4}, nil)
		refused(t, a, players[0], gamehost.ErrOnlyVictory, gamehost.GameDefeat, gamehost.GameDraw)
	})
	t.Run("Lucioball", func(t *testing.T) {
		t.Parallel()
		a, players := endBench(t, guidname.ModeLucioball, 7, false, []int{2, 2}, nil)
		refused(t, a, players[0], gamehost.ErrNoGameEnd, gamehost.GameVictory, gamehost.GameDefeat, gamehost.GameDraw)
	})
	t.Run("the Practice Range", func(t *testing.T) {
		t.Parallel()
		a := newBenchWith(t, practice([2]int{2, 2}), serverOnly(nil))
		p := a.join(1, "A", 0)
		a.spawn(p)
		refused(t, a, p, gamehost.ErrNoGameEnd, gamehost.GameVictory, gamehost.GameDefeat, gamehost.GameDraw)
		if a.m.HasResult() {
			t.Error("the Practice Range has a result to cancel")
		}
	})
	t.Run("the Tutorial", func(t *testing.T) {
		t.Parallel()
		game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
		if !ok {
			t.Fatal("the data cannot host the Tutorial")
		}
		a := newBenchWith(t, game, serverOnly(nil))
		p := a.join(1, "A", 1)
		a.spawn(p)
		refused(t, a, p, gamehost.ErrNoGameEnd, gamehost.GameVictory, gamehost.GameDefeat, gamehost.GameDraw)
		if a.m.HasResult() {
			t.Error("the Tutorial has a result to cancel")
		}
	})
	t.Run("a spectator", func(t *testing.T) {
		t.Parallel()
		a, _ := endBench(t, guidname.ModeTeamDeathmatch, 7, false, []int{2, 2}, nil)
		p := a.join(9, "Watcher", gamehost.SpectatorTeam)
		refused(t, a, p, gamehost.ErrNoTeam, gamehost.GameVictory, gamehost.GameDefeat)
		if err := a.m.EndGame(p, gamehost.GameDraw); err != nil {
			t.Errorf("a spectator's draw: %v", err)
		}
	})
}

// A match cancelled for a cheater keeps nothing: its recording goes and is not announced, what its players had met and not been told
// of goes, a player whose game dropped files no leaver's result, and nobody can win it any more.
// A cancel for a leave at the start keeps the recording and the result of the player who dropped, as before.
func TestACheatersCancelKeepsNothingOfTheMatch(t *testing.T) {
	for _, cheat := range []bool{true, false} {
		a, players, saved := replayedMatch(t)
		a.run(3)
		dir := a.m.deps.ReplaysDir
		files := func() []string {
			list, err := filepath.Glob(filepath.Join(dir, "*"))
			if err != nil {
				t.Fatal(err)
			}
			return list
		}
		if len(files()) == 0 {
			t.Fatal("the match does not record itself")
		}
		a.m.card = 0x121 // a queue match: its leavers file a result
		a.m.progress = append(a.m.progress, gamehost.Progress{Account: 1, Criteria: []uint64{1}})
		a.m.Disconnected(players[0])
		a.m.Leave(players[0], "its game dropped")
		a.m.Cancel(cheat)
		if err := a.m.EndGame(players[1], gamehost.GameVictory); !errors.Is(err, gamehost.ErrMatchEnded) {
			t.Errorf("cheat %v: a cancelled match can be won: %v", cheat, err)
		}
		a.run(1)
		if got := a.m.TakeProgress(); len(got) != 0 {
			t.Errorf("cheat %v: progress %+v of a cancelled match", cheat, got)
		}
		a.m.Leave(players[1], "sent home")
		a.m.EndReplay(5 * time.Second)
		results := a.m.Results()
		if cheat {
			if len(results) != 0 {
				t.Errorf("results %+v of a cancelled match", results)
			}
			if list := saved(); len(list) != 0 {
				t.Errorf("the lobby is told of a replay: %+v", list)
			}
			if list := files(); len(list) != 0 {
				t.Errorf("files left: %v", list)
			}
			continue
		}
		if len(results) != 1 || results[0].Account != players[0].account || !results[0].Left {
			t.Errorf("results %+v, want the dropped player's leaver result alone", results)
		}
		if list := saved(); len(list) != 1 || !slices.ContainsFunc(files(), func(name string) bool { return name == list[0].File }) {
			t.Errorf("the lobby is told of %+v with files %v, want the one recording", list, files())
		}
	}
}
