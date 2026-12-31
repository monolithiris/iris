// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
)

// The Archives mission Retribution (mode 0x25 on map 0x79F), as the bench plays it: docs/RETRIBUTION.md.

// retributionBench is a Retribution match of the card with its mode graph on and one player of team 0 who has spawned.
// clientCamera makes the next retributionBench leave the line-up to the client's staged camera (the default, round 19).
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
var clientCamera bool

func retributionBench(t *testing.T, card uint64) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	return a, p
}

// Catches: the map losing its mode's hero list, start point or graph, the story card offering another hero, or the mission
// playing before its hero select (the setup stage, with the opening movie: round 6).
func TestRetributionIsHostedWithItsGraphAndTheStoryHeroesOnly(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	if a.m.mode == nil || a.m.mode.Graph != 0x100B {
		t.Fatal("the mode graph 100B does not run")
	}
	if a.m.phase != combat.PhaseAssemble || a.m.assembled {
		t.Fatalf("phase %v, assembled %v: the mission does not open on its hero select", a.m.phase, a.m.assembled)
	}
	if len(archives.StoryHeroes) != 4 || len(a.m.maps.Spawns) == 0 {
		t.Fatalf("heroes %X, spawns %v", archives.StoryHeroes, a.m.maps.Spawns)
	}
	if a.m.heroAllowed(0, guidname.HeroSoldier76) {
		t.Error("the story card lets a player pick a hero it does not offer")
	}
	for _, h := range archives.StoryHeroes {
		if !a.m.heroAllowed(0, h) {
			t.Errorf("the story hero %X is refused", h)
		}
	}
	if a.m.waves == nil || a.m.waves.mission.Difficulty != archives.Normal || a.m.waves.mission.AllHeroes {
		t.Fatalf("the mission %+v", a.m.waves)
	}
	_ = p
}

// Catches: an All Heroes card keeping the story's four heroes, or a card's difficulty not reaching the waves.
func TestARetributionCardSetsItsDifficultyAndHeroRule(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionAllHeroesHard)
	if !a.m.heroAllowed(0, guidname.HeroSoldier76) {
		t.Fatal("the All Heroes card refuses a hero")
	}
	if a.m.waves.mission.Difficulty != archives.Hard {
		t.Fatalf("difficulty %d", a.m.waves.mission.Difficulty)
	}
}

// Catches: a mission that goes on with every player dead: the mode graph's own count of the living players (FindEntities,
// 0x100B n18) ends it at its stage 4 (n19, n131, 0x71B, n98).
func TestRetributionIsLostWhenEveryPlayerIsDead(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryLegendary)
	a.runToPlay()
	a.run(4) // n18 begins 3 s into the play stage (n26)
	if a.m.over() {
		team, named := a.m.wonBy()
		t.Fatalf("the mission is over with its player alive (dead %v, stage %d, winner %d %v)", a.m.combat.IsDead(p), a.m.stage(), team, named)
	}
	a.m.combat.Kill(p, nil)
	a.run(2)
	if !a.m.over() || a.m.stage() != 4 {
		t.Fatalf("over %v at stage %d after the last player died", a.m.over(), a.m.stage())
	}
	if team, named := a.m.wonBy(); named && team == 0 {
		t.Fatal("the players won a mission they all died in")
	}
}

// runToPlay runs a Retribution match until its mode graph's play stage (3): the team's picks reach it (0x68E) and its countdown
// (0x100B n142, n29) ends.
func (a *bench) runToPlay() {
	a.t.Helper()
	for waited := 0.0; a.m.stage() < 3; waited += 0.5 {
		if waited > 150 { // the opening movie first: 117 s of the movie graph (archives.MovieGraph)
			a.t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		a.pickLineup()
		a.run(0.5)
	}
	a.run(0.5)
}

// runToFight runs to the play stage, then brings the units (3 troopers when none is named) at the mansion's points the
// rounds 1-22 waves came at, at least 25 m from the player, as the spawn service makes them (stormMake), and returns their made
// bodies: the encounter's own arrivals wait for its directors.
func (a *bench) runToFight(kinds ...uint64) []*entities.Entity {
	a.t.Helper()
	a.runToPlay()
	if len(kinds) == 0 {
		kinds = []uint64{guidname.HeroTrooper, guidname.HeroTrooper, guidname.HeroTrooper}
	}
	spots := [][3]float64{{-104.04, 6.61, -110.04}, {-113.71, 6.84, -97.86}, {-103.97, 5.8, -90.97}}
	var units []*entities.Entity
	for i, k := range kinds {
		if u := a.stormMake(k, spots[i%len(spots)], [3]float64{-105, 2, -101}); u != nil {
			units = append(units, u)
		}
	}
	a.run(0.5)
	return units
}

// pickLineup picks, once the opening movie is over, a hero no teammate has for each player who has none (the line-up:
// lineup.go).
func (a *bench) pickLineup() {
	if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
		return
	}
	for _, p := range a.m.players {
		if p.bot == nil && !p.hasBody && !p.picked.IsSet() {
			if hero, ok := a.m.freeHero(p); ok {
				a.pick(p, hero.GUID)
			}
		}
	}
}

// Catches: the mode graph not leaving its setup once the picks reach it, not starting the mission's objective graph (0x105C, the
// breaching device) at its play stage, ending the mission with a player alive, a story hero's pick not taken, or no wave coming.
func TestRetributionsGraphRunsOnItsMapWithNoMissionCode(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.pick(p, guidname.HeroReaper)
	last := 0
	for i := 0; i < 150; i++ { // the opening movie (117 s) holds the setup first
		a.run(1)
		if s := a.m.stage(); s < last {
			t.Fatalf("the stage went from %d to %d", last, s)
		} else {
			last = s
		}
	}
	if a.m.over() {
		a.t.Fatalf("over at stage %d", last)
	}
	if last != 3 || a.m.mode.Comp.Running(0x105C) == nil || p.hero.GUID != guidname.HeroReaper || !p.hasBody {
		t.Fatalf("after 150 s: stage %d, objective graph %v, hero %X, body %v", last,
			a.m.mode.Comp.Running(0x105C) != nil, p.hero.GUID, p.hasBody)
	}
}

// Catches: a story hero speaking the mission's lines from his hero's voice set and not his Blackwatch skin's: the line keys of
// the client's set (the theme's override, round 20) are not in the base set, and Reaper's base set holds no mission line. The
// breach-placed stimulus 0x951 (0x105C) is in Blackwatch Cassidy's 0x12E.
func TestARetributionStoryHeroSpeaksWithHisBlackwatchSet(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	if a.m.voice == nil {
		t.Skip("no comms")
	}
	ask := a.m.voiceAsk(nodes.Speech{Speaker: p.body, Stimulus: guidname.VoiceBreachStarting}, p)
	set, _ := a.m.deps.Comms.SetFor(ask.Body, ask.Theme)
	base, _ := a.m.deps.Comms.SetOf(ask.Body)
	if theme, ok := a.m.waves.mission.Skin(p.hero.GUID); !ok || ask.Theme&0xFFFFFFFF != theme&0xFFFFFFFF || set == base {
		t.Fatalf("%s: theme %X, set %X (base %X)", p.hero.Name, ask.Theme, set, base)
	}
	if _, said := a.m.voice.Say(ask); !said && a.m.deps.Comms.Answers(set, ask.Stimulus) {
		t.Fatalf("%s did not say the breach line of his set %X", p.hero.Name, set)
	}
}
