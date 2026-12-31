// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// The lobby's Competitive cards (guidname.CardCompetitiveSeason32 0x...1B3, guidname.CardCompetitiveSeason32OpenQueue 0x...1B4) reach the match as the CreateMatch card
// (matchmaker Search -> Ticket.Card -> tryMatch -> start -> GameHost.CreateMatch -> Factory.NewMatch -> New -> playedRules), and
// each lists one premade ruleset per mode (1B3: 0x0FD...2B Assault, 2D Control, 2F Escort, 31 Hybrid; 1B4: 0x0FD...10B-10E)
// that sets Competitive Rules 0x2548 = true. The mode graph reads it through GetGameRulesetValue (the match's rules table).
const (
	modeBanks    = 0x2A36 // each team's time bank (0xF4A n193/n194 add to it, n171/n181/n182 read it)
	modeProgress = 0x9C3  // each team's progress (checkpoints/points; 0xF4A n166/n173 add 0x4874)
	modeRounds   = 0x1EDD // the rounds played (n99)
)

func TestTheCompetitiveCardsGiveTheModeGraphCompetitiveRules(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, card := range []uint64{guidname.CardCompetitiveSeason32, guidname.CardCompetitiveSeason32OpenQueue} {
		for _, mode := range []uint64{guidname.ModeAssault, guidname.ModeEscort, guidname.ModeHybrid, guidname.ModeControl} {
			p, ok := deps.Graphs.Premade().Of(card, mode)
			if !ok || p.Values[0x2548] != true {
				t.Errorf("card %#x mode %#x: premade ruleset %#x (found %v) has 0x2548 = %v, want true", card, mode, p.GUID, ok, p.Values[0x2548])
			}
		}
	}
	c := newCartRunCard(t, guidname.CardCompetitiveSeason32, nil)
	if got := c.a.m.rulesTable.Default(0x2548, 0, c.a.m.maps.ModeGUID); got != true {
		t.Errorf("the Escort match of the Role Queue card answers 0x2548 = %v to the mode graph, want true", got)
	}
}

// competitiveRoundTwo runs a Role Queue card's Gibraltar Escort: round 1's attackers (team 1) take one checkpoint, then the
// clock runs out off the cart (0xF4A n156: their bank 0x2A36 = the clock 0x517 left, 0), the sides swap and round 2's attack
// starts. It returns the run and a logger of the mode's round variables.
func competitiveRoundTwo(t *testing.T) (*cartRun, func(string)) {
	return competitiveRoundTwoAfter(t, 0)
}

// competitiveRoundTwoAfter is competitiveRoundTwo with round 1's attackers pushing the cart metres metres short of a checkpoint
// (0: to the first checkpoint) before the clock runs out.
func competitiveRoundTwoAfter(t *testing.T, metres float32) (*cartRun, func(string)) {
	c, log := competitiveRoundOneOver(t, metres)
	a, r := c.a, c.a.m.modePlay.mode
	for i := 0; i < 62*150 && modeStage(a) != 3; i++ {
		a.skipIdle(c.players[0][0], 4, 1, 2) // the round's end, round 2's assemble and setup: none is judged here
		c.tick(1)
	}
	log("round 2 attack")
	if modeStage(a) != 3 || expr.Int(modeVar(r, modeAttacking)) != 0 || expr.Int(modeVar(r, modeWinner)) != 1 {
		t.Fatalf("round 2: stage %d attacking %v winner %v, want 3, team 0, and team 1 the winner until passed (n164: 0x1D65 = 0x2A2C)",
			modeStage(a), modeVar(r, modeAttacking), modeVar(r, modeWinner))
	}
	pickAgain(t, c)
	return c, log
}

// competitiveRoundOneOver runs round 1 of competitiveRoundTwoAfter to its end (stage 4, the sides about to swap).
func competitiveRoundOneOver(t *testing.T, metres float32) (*cartRun, func(string)) {
	c := newCartRunCard(t, guidname.CardCompetitiveSeason32, nil)
	a, r := c.a, c.a.m.modePlay.mode
	log := func(what string) {
		t.Logf("%s: stage %d rounds %v attacking %v banks %v progress %v winner %v clock %v over %v", what, modeStage(a), modeVar(r, modeRounds),
			modeVar(r, modeAttacking), modeVar(r, modeBanks), modeVar(r, modeProgress), modeVar(r, modeWinner), modeVar(r, 0x517), a.m.over())
	}
	c.set(3, 0)
	if metres == 0 {
		c.nearCheckpoint() // tf3: the walk to it is TestTheEscortsCheckpoints...'s, in real time; its last metres and the checkpoint play here
	}
	for i := 0; i < 62*300 && modeStage(a) == 3 && progressOf(c, 1) < 1 && (metres == 0 || c.cart.Distance() < metres); i++ {
		c.tick(1)
	}
	c.set(0, 0)
	clock := 1.0 // nobody on the cart: the clock runs out with no overtime and leaves the bank 0x2A36 at 0 (n156)
	if _, err := a.m.SetRemainingTime(c.players[0][0], clock); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 62*80 && modeStage(a) == 3; i++ {
		c.tick(1)
	}
	log("round 1 end")
	if want := map[bool]float64{true: 0, false: 1}[metres > 0]; progressOf(c, 1) != want || bankOf(c, 1) != 0 || modeStage(a) != 4 {
		t.Fatalf("round 1: progress %v bank %v stage %d, want %v checkpoints, bank 0 (n156: the clock left), stage 4", progressOf(c, 1), bankOf(c, 1), modeStage(a), want)
	}
	return c, log
}

// pickAgain is round 2's hero select: the second assemble ends every controller's StateHero (the pawns go: dropPawn), the cart
// runner is the same one, reset to its start, and the push rule follows 0x2A2B (team 0 now listed in 0x1A9F); a player is back
// on the map only after the pick its hero select screen sends (1361), as at the match's start. This is the stock data, not a
// server gap (cm8, TestACompetitiveEscortSideSwapReopensTheHeroSelectWithTheLastHero): 0x669 clears the hero 0x3AC and 0x288B
// n84 the lock 0x842, so nothing but a pick (n31) brings a StateHero back.
func pickAgain(t *testing.T, c *cartRun) {
	heroes := []uint64{chargeHero, strikeHero, guidname.HeroTracer}
	for _, team := range c.players {
		for k, p := range team {
			c.a.pick(p, heroes[k])
		}
	}
	all := func() bool {
		for _, team := range c.players {
			for _, p := range team {
				if !p.hasBody {
					return false
				}
			}
		}
		return true
	}
	for i := 0; i < 62*20 && !all(); i++ {
		c.a.step()
	}
	for _, team := range c.players {
		for _, p := range team {
			if !p.hasBody {
				t.Fatalf("round 2: %s has no pawn 20 s after its pick", p.name)
			}
		}
	}
}

func progressOf(c *cartRun, team int) float64 { return teamVar(c, modeProgress, team) }
func bankOf(c *cartRun, team int) float64     { return teamVar(c, modeBanks, team) }
func teamVar(c *cartRun, id, team int) float64 {
	if v, ok := modeVar(c.a.m.modePlay.mode, id).(expr.Array); ok && len(v) > team {
		return expr.Float(v[team])
	}
	return 0
}

// Round 2's attackers make no progress and the clock runs out: n181/n182 (no bank left) -> n195 stage 5, round 1's attackers
// ahead on progress.
func TestACompetitiveEscortEndsAfterTwoRoundsWithTheProgressLeaderWinning(t *testing.T) {
	t.Parallel()
	c, log := competitiveRoundTwo(t)
	a := c.a
	c.set(0, 0)
	if _, err := a.m.SetRemainingTime(c.players[0][0], 5); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 62*80 && modeStage(a) == 3; i++ {
		c.tick(1)
	}
	log("round 2 end (clock)")
	if got := expr.Int(modeVar(a.m.modePlay.mode, modeWinner)); modeStage(a) != 5 || !a.m.over() || got != 1 {
		t.Errorf("round 2's clock out with no progress: stage %d over %v winner %d, want stage 5 (n195), over, team 1 (n164: 0x1D65 = the defenders, ahead)", modeStage(a), a.m.over(), got)
	}
}

// Round 2's attackers (team 0) push to the checkpoint round 1's attackers reached with no time banked: 0xF4A n171 (a round
// played, the defenders' bank 0x2A36 = 0) -> n172 (0x9C3[att] > 0x9C3[def]) -> n173 (0x9C3[att] += 0x4874) -> n174 (winner
// 0x1D65 = 0x2A2B) -> n175 (stage 4) -> stage 5: the match is over the moment they arrive, round 2's attackers the winner.
func TestRoundTwosAttackersWinACompetitiveEscortWhenTheyPassRoundOnesProgress(t *testing.T) {
	t.Parallel()
	c, log := competitiveRoundTwo(t)
	a := c.a
	c.set(0, 3) // team 0, round 2's attackers (c.attack is round 1's)
	c.tick(5)
	c.nearCheckpoint()
	for i := 0; i < 62*300 && modeStage(a) == 3; i++ {
		c.tick(1)
	}
	log("round 2 pass")
	if got := expr.Int(modeVar(a.m.modePlay.mode, modeWinner)); modeStage(a) != 5 || !a.m.over() || got != 0 || progressOf(c, 0) <= progressOf(c, 1) {
		t.Errorf("round 2's attackers at round 1's checkpoint: stage %d over %v winner %d progress %v/%v, want stage 5, over, team 0 ahead (n172-n175)",
			modeStage(a), a.m.over(), got, progressOf(c, 0), progressOf(c, 1))
	}
}

// Equal progress (no checkpoint either side): n176 (0x9C3 equal) -> n177/n178 (0x268A, the objective's capture high-water mark
// 0x26AD.id(0x26AC) from 0x3060 up, against the defenders' 0x2A37) -> n179 (the distance 0x1DF > the defenders' 0x2A38): round 2's
// attackers win on distance; short of it round 1's attackers keep the win at the clock's end. On an Escort phase n178 never fires
// and stock leaves it so: 0x26AC (HighWaterMark) is written only by the control point's graph 0xE8E (n115 0x268A >= 0x26AC ->
// n116/n117 0x26AC := 0x268A; also 0x29, C38, C41), and an Escort objective 0x2937 is a phase end (121E/F4C) that runs none of
// them. The push's distance is 0x1DF (n283/n286: cart 0x1EF6 * 0x1D9F - 0x30DA), which n154 keeps for round 1's attackers in 0x2A38.
func TestACompetitiveEscortTieOnCheckpointsGoesToTheLongerPush(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		extra  float32
		winner int
	}{{"further", 15, 0}, {"shorter", -10, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, log := competitiveRoundTwoAfter(t, 25)
			a := c.a
			r := a.m.modePlay.mode
			first := teamVar(c, 0x2A38, 1)
			t.Logf("round 1's distance 0x2A38 %v (0x2A37 %v)", modeVar(r, 0x2A38), modeVar(r, 0x2A37))
			c.set(0, 3)
			for i := 0; i < 62*120 && modeStage(a) == 3 && c.cart.Distance() < float32(first)+tc.extra; i++ {
				c.tick(1)
			}
			c.set(0, 0)
			if modeStage(a) == 3 {
				if _, err := a.m.SetRemainingTime(c.players[0][0], 1); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 62*80 && !a.m.over(); i++ {
				c.tick(1)
			}
			log("round 2 end")
			t.Logf("distances 0x2A38 %v 0x1DF %v 0x2A37 %v 0x268A %v cart %.2f", modeVar(r, 0x2A38), modeVar(r, 0x1DF), modeVar(r, 0x2A37), modeVar(r, 0x268A), c.cart.Distance())
			if got := expr.Int(modeVar(r, modeWinner)); !a.m.over() || got != tc.winner {
				t.Errorf("tie on checkpoints, round 2 %+.0f m against round 1's %.2f m: over %v winner %d, want over, team %d (n176-n178)",
					tc.extra, first, a.m.over(), got, tc.winner)
			}
		})
	}
}

// Catches: a 20300 GameSetup without its ruleset. The client keeps 20300 +0x80 as its runtime team table (game
// client +0x290, vt+0xD8) and rebuilds the teams from a record's ruleset when it differs from the table's +0xA8
// ; a match on a Role Queue card names the card's premade ruleset for the mode there, with the mode and
// both teams' sizes, and a match on no card names none.
func TestTheGameSetupNamesTheCardsRuleset(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	premade, ok := deps.Graphs.Premade().Of(guidname.CardCompetitiveSeason32, game.ModeGUID)
	if !ok || premade.GUID == 0 {
		t.Fatalf("no premade ruleset of card %#x for mode %#x", uint64(guidname.CardCompetitiveSeason32), game.ModeGUID)
	}
	for _, c := range []struct {
		card uint64
		want uint64
	}{{guidname.CardCompetitiveSeason32, premade.GUID}, {0, 0}} {
		a := newBenchCard(t, game, c.card, serverOnly(nil))
		p := a.join(1, "a", 0)
		gs := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
		if got := jamcodec.UintAt(gs, "+0xA8"); got != c.want {
			t.Errorf("card %#x: GameSetup +0xA8 = %#x, want %#x", c.card, got, c.want)
		}
		if got := jamcodec.UintAt(gs, "+0xB0"); got != game.ModeGUID {
			t.Errorf("card %#x: GameSetup +0xB0 = %#x, want the mode %#x", c.card, got, game.ModeGUID)
		}
		teams := jamcodec.ListAt(gs, "+0xC0")
		if len(teams) != 2 {
			t.Fatalf("card %#x: %d teams, want 2", c.card, len(teams))
		}
		for i, e := range teams {
			team := e.(jamcodec.Message)
			if jamcodec.UintAt(team, "+0x60") != uint64(i) || jamcodec.UintAt(team, "+0x61") != 6 {
				t.Errorf("card %#x: team %d is %v, want number %d of 6", c.card, i, team, i)
			}
		}
	}
}
