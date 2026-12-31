// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// The user's flow from the match's start, as two clients see it (first live run of the port: an empty office, no actors, SELECT
// buttons that sent nothing, and DEFEAT when the select's time ran out with no bodies). This is the gate of the line-up.

// gateMatch is a Retribution match of two players who have loaded, both past their spawn steps.
func gateMatch(t *testing.T) (a *bench, p, q *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	a = &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p, q = a.join(1, "A", 0), a.join(2, "B", 0)
	gateViews[a] = map[*Player]*clientview.Client{p: viewOf(t, a, p), q: viewOf(t, a, q)}
	a.m.MapLoaded(p, a.now)
	a.m.MapLoaded(q, a.now)
	a.run(1.5)
	if p.stepsDone < 4 || q.stepsDone < 4 {
		t.Fatalf("spawn steps %d, %d", p.stepsDone, q.stepsDone)
	}
	return a, p, q
}

// runningOnClients is how many map objects run the graph with its state on, and whether each viewer was sent a chunk of each.
func runningOnClients(a *bench, index, state int, viewers ...*Player) (running int, chunks bool) {
	chunks = true
	for _, b := range a.m.bodies {
		for _, inst := range b.script.Comp.Instances() {
			if inst.Graph.Index != index || (state >= 0 && (inst.State(state) == nil || !inst.State(state).Active)) {
				continue
			}
			running++
			for _, v := range viewers {
				got := false
				for _, u := range a.boxes[v].entities {
					if u.Entity == b.Entity() && u.Chunk != nil {
						got = true
					}
				}
				chunks = chunks && got
			}
		}
	}
	return running, chunks
}

// gateRun runs the match with both clients taking what they are sent: an object's frames follow its create's arrival.
func gateRun(a *bench, seconds float64, p, q *Player) {
	if gateClients[a] == nil {
		gateClients[a] = []*clientCopies{newClientCopies(a.t, a, p, nil), newClientCopies(a.t, a, q, nil)}
	}
	for end := a.now + seconds; a.now < end; {
		a.run(0.05)
		for _, c := range gateClients[a] {
			c.apply()
		}
		// the map entity's "Waiting For Players" 0xC36, live until the entity's life ended, 83 s in
		for viewer, c := range gateViews[a] {
			for _, e := range c.IDs() {
				if c.Exists(e) && c.Instance(e, 0xC36) != 0 {
					a.t.Fatalf("%s's entity %08X runs Waiting For Players 0xC36", viewer.name, e)
				}
			}
		}
	}
}

var (
	gateClients = map[*bench][]*clientCopies{}
	gateViews   = map[*bench]map[*Player]*clientview.Client{} // what each client holds, from what it was sent (package clientview)
)

// checkLineupOnClients holds what the 21:43 live run lacked, read from what each client was sent (decoded as a client decodes it,
// not from the server's own state: there the actors ran and the frames went, empty). Each is a byte-level difference from the build
// that played the line-up live (8a0ca2a5), docs/RETRIBUTION.md "The second live run of the port".
func checkLineupOnClients(a *bench, p, q *Player) {
	a.t.Helper()
	objects := func(index int) (out []uint32) {
		for _, b := range a.m.bodies {
			if b.script.Comp.Running(index) != nil {
				out = append(out, b.Entity())
			}
		}
		return out
	}
	for viewer, c := range gateViews[a] {
		// the actor's CosmeticEntity draws #1206 in the skin #8172, posed by its clips; the screen's SELECT is its hero, #940
		var heroes []uint64
		for _, e := range objects(0x1465) {
			hero, _ := c.Var(e, 0x1465, 940).(expr.Asset)
			heroes = append(heroes, hero.GUID)
			for _, id := range []int{1206, 8172, 13936, 13937, 13940, 13941, 14208} {
				if v, ok := c.Var(e, 0x1465, id).(expr.Asset); !ok || v.GUID == 0 {
					a.t.Errorf("%s's actor %08X has no #%d: %v", viewer.name, e, id, c.Var(e, 0x1465, id))
				}
			}
		}
		for _, hero := range archives.StoryHeroes {
			if !slices.Contains(heroes, hero) {
				a.t.Errorf("%s's actors' #940 are %X: no %X", viewer.name, heroes, hero)
			}
		}
		// the staged camera's AnimatedCamera follows the clips of its schema: with none it stays at the rig's origin
		for _, e := range objects(lineupCameraGraph) {
			for _, id := range []int{14132, 14133} {
				if v, ok := c.Var(e, lineupCameraGraph, id).(expr.Asset); !ok || v.GUID == 0 {
					a.t.Errorf("%s's staged camera %08X has no clip #%d: %v", viewer.name, e, id, c.Var(e, lineupCameraGraph, id))
				}
			}
		}
		if c.Var(viewer.entity, 0, heroselect.SelectShown) != true {
			a.t.Errorf("%s's controller holds #%d = %v, as the build that played it live sent it", viewer.name, heroselect.SelectShown, c.Var(viewer.entity, 0, heroselect.SelectShown))
		}
		// the select screen is the mission's 062A only through the mode HUD 0x1272: its client-only n24 holds 0xA19 with that
		// screen while #14145e (the story rule) is set, and 288B n162 presents #13984 from it in place of 008C
		if c.Instance(GameModeEntity, 0x1272) == 0 || c.Var(GameModeEntity, 0, archives.RuleStory) != true {
			a.t.Errorf("%s's mode entity runs 0x1272 %v with #%d = %v: the line-up gets the PvP select screen", viewer.name,
				c.Instance(GameModeEntity, 0x1272) != 0, archives.RuleStory, c.Var(GameModeEntity, 0, archives.RuleStory))
		}
		checkLineupSetup(a, viewer)
	}
}

// checkLineupSetup holds the game setup a mission's client is sent to the known good one's: the story's roster on the team, and the card's ruleset.
func checkLineupSetup(a *bench, viewer *Player) {
	a.t.Helper()
	for _, sent := range a.boxes[viewer].sent {
		if sent.id != messages.GameStructID {
			continue
		}
		setup := jamcodec.MessageAt(jamcodec.MessageAt(sent.value, "+0x78"), "+0x0")
		setup = jamcodec.MessageAt(setup, "+0x0")
		if _, named := setup["+0xA8"]; !named {
			a.t.Errorf("%s's game setup names no ruleset: the loading screen stays the generic one", viewer.name)
		}
		teams := jamcodec.ListAt(setup, "+0xC0")
		if len(teams) == 0 {
			a.t.Fatalf("%s's game setup has no team: %v", viewer.name, sent.value)
		}
		team := teams[0].(jamcodec.Message)
		if len(jamcodec.ListAt(team, "+0x48")) != len(archives.StoryHeroes) || team["+0x62"] != true {
			a.t.Errorf("%s's team has the roster %v, enabled %v; want the story's heroes", viewer.name, team["+0x48"], team["+0x62"])
		}
		return
	}
	a.t.Errorf("%s was sent no game setup", viewer.name)
}

// toLineup runs past the opening movie; skip has both players hold the skip button (the vote ends it).
func toLineup(a *bench, p, q *Player, skip bool) {
	a.t.Helper()
	for waited := 0.0; a.m.stage() < 2 || a.m.mode.Comp.Running(archives.MovieGraph) != nil; waited += 0.1 {
		if waited > 150 {
			a.t.Fatalf("no line-up: stage %d, movie %v", a.m.stage(), a.m.mode.Comp.Running(archives.MovieGraph) != nil)
		}
		if skip {
			for _, pl := range []*Player{p, q} {
				pl.TakeCommands([]commands.Command{{Frame: commandsOf(pl) + 1, Buttons: skipButton, Subframe: commands.NoSubframe}})
			}
		}
		gateRun(a, 0.1, p, q)
		if skip && waited > 20 {
			a.t.Fatal("both players hold the skip button and the movie plays on")
		}
	}
	gateRun(a, 1, p, q)
}

func checkLineup(a *bench, p, q *Player) {
	a.t.Helper()
	if n, sent := runningOnClients(a, 0x1465, 18, p, q); n != 4 || !sent {
		a.t.Errorf("%d line-up actors run 0x1465 with its 0xA0F state 18 on (want 4); their chunks reach both clients: %v", n, sent)
	}
	if n, sent := runningOnClients(a, lineupCameraGraph, 11, p, q); n != 1 || !sent {
		a.t.Errorf("%d staged cameras run 0x14A0 with state 11 on (want 1); chunks reach both clients: %v", n, sent)
	}
	if p.hasBody || q.hasBody {
		a.t.Error("a body in the line-up")
	}
	if !p.selectOpen || !q.selectOpen || p.controller != nil {
		a.t.Errorf("the hand controller with the screen open: %v %v, graph controller %v", p.selectOpen, q.selectOpen, p.controller != nil)
	}
	if a.m.over() || a.m.stage() != 2 {
		a.t.Fatalf("over %v at stage %d in the line-up", a.m.over(), a.m.stage())
	}
	checkLineupOnClients(a, p, q)
}

// toMission waits for the play stage and holds that each player has the hero, and that no defeat follows the graph's count of the
// living players (0x100B n18, 3 s into the stage).
func toMission(a *bench, p, q *Player, heroP, heroQ uint64) {
	a.t.Helper()
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 120 {
			a.t.Fatalf("stage %d %.0f s after the line-up; over %v", a.m.stage(), waited, a.m.over())
		}
		a.run(0.5)
	}
	a.run(0.1)
	if !p.hasBody || !q.hasBody {
		a.t.Fatalf("no body as the mission plays: %v %v", p.hasBody, q.hasBody)
	}
	if heroP != 0 && (p.hero.GUID != heroP || q.hero.GUID != heroQ) {
		a.t.Errorf("heroes %X, %X; want %X, %X", p.hero.GUID, q.hero.GUID, heroP, heroQ)
	}
	if p.hero.GUID == q.hero.GUID {
		a.t.Errorf("both play %X", p.hero.GUID)
	}
	a.live(10, p, q)
	if a.m.over() {
		team, named := a.m.wonBy()
		a.t.Fatalf("the mission is over (%d, %v) 10 s into its play", team, named)
	}
	if !a.m.playing() || !a.m.waves.begun || a.m.mode.Comp.Running(0x1424) == nil {
		a.t.Errorf("playing %v, begun %v, breach objective %v", a.m.playing(), a.m.waves.begun, a.m.mode.Comp.Running(0x1424) != nil)
	}
	// one objective's card at a time: the others' presenters overlapped it
	for _, later := range []int{0x1428, 0x14D9, 0x1458} {
		if a.m.mode.Comp.Running(later) != nil {
			a.t.Errorf("objective graph %04X runs at the breach", later)
		}
	}
}

// Catches: the live flow with picks: the actors and the camera run for both clients, a pick is taken and shows to the teammate,
// a hero is one player's, and the mission starts as the picks.
func TestARetributionGateTheLineupToTheMissionWithPicks(t *testing.T) {
	a, p, q := gateMatch(t)
	toLineup(a, p, q, false)
	checkLineup(a, p, q)
	const reaper, cassidy = guidname.HeroReaper, guidname.HeroCassidy
	a.pick(p, reaper)
	a.run(0.2)
	if !p.picked.IsSet() || p.picked.Get() != reaper {
		t.Fatal("the pick was not taken")
	}
	a.pick(q, reaper)
	a.run(0.2)
	if q.picked.IsSet() {
		t.Fatal("a teammate's hero was taken a second time")
	}
	if shown := q.shown[p.entity]; shown == nil || !shown.lineupPick {
		t.Fatal("A's pick does not show to B")
	}
	a.pick(q, cassidy)
	toMission(a, p, q, reaper, cassidy)
}

// Catches (live, 20:54:08): the select's time ran out with nobody picked, the mission played with no bodies and the graph's count of
// the living players (0x100B n18) lost it 3 s in.
func TestARetributionGateTheSelectTimeRunsOutWithNoPicks(t *testing.T) {
	a, p, q := gateMatch(t)
	toLineup(a, p, q, false)
	checkLineup(a, p, q)
	toMission(a, p, q, 0, 0)
}

// Catches (live): the movie's skip bar stalling: both players holding the skip button end it.
func TestARetributionGateTheMovieIsSkippedByBothPlayers(t *testing.T) {
	a, p, q := gateMatch(t)
	for waited := 0.0; a.m.mode.Comp.Running(archives.MovieGraph) == nil; waited += 0.1 {
		if waited > 20 {
			t.Fatal("no movie")
		}
		a.run(0.1)
	}
	toLineup(a, p, q, true)
	checkLineup(a, p, q)
}

// The hero select's "assembling" variable #25377 (0x288B n68, state 35, a synced Stack) is up only while 0x692 is held and
// 0xDEA, 0x6AF and 0x2DF are not (n64 -> n296 -> n66 -> n65 -> n68, DATA), and the movie graph 0x13A6 holds 0x6AF (n12) for
// its whole life on the server. The client's 0x288B n72 (client-only, on #25377) sends 0x22B 0.2 s after each rise (n74 ->
// n78), the "hero select is open" the music and voice graphs wait for (0x0F43 n54, 0x0E6B n3 / n40). Catches the hand frame's
// #25377 set from the start: 0x22B under the movie (the commander's line and the map's music over it).
func TestARetributionHeroSelectWaitsForTheMovieGraphToEnd(t *testing.T) {
	a, p, q := gateMatch(t)
	c := gateViews[a][p]
	rises, was := 0, false
	watch := func() bool {
		on := c.Var(p.entity, 0x288B, 25377) == true
		if on && !was {
			rises++
		}
		was = on
		return on
	}
	movie := false
	for waited := 0.0; !movie || a.m.mode.Comp.Running(archives.MovieGraph) != nil; waited += 0.1 {
		if waited > 150 {
			t.Fatalf("the movie graph runs %.0f s on", waited)
		}
		movie = movie || a.m.mode.Comp.Running(archives.MovieGraph) != nil
		gateRun(a, 0.1, p, q)
		if watch() && a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			t.Fatalf("%.1f s in, 0x13A6 running: the client holds #25377 = true, so its 0x288B n72 sends 0x22B under the movie", waited)
		}
	}
	gateRun(a, 2, p, q)
	watch()
	if rises != 1 || !was {
		t.Fatalf("after the movie graph: #25377 rose %d times and is %v; want one rise (one 0x22B), still up", rises, was)
	}
}

// Catches (the owner's run): no ring while the skip is held. 0x1194's button state n40 (state 19, logical button 11) begins its
// chase n39 (state 18: #154 to 1 over #9830 = 1 s) while the button is down, and the chase's ClientOnlyController n52 (state 27)
// runs the client's ring, n37 -> n36 (effect 0x0300...1D68 on the local player); the panel n2 fills by #154 (its property
// 0x65F2). The frame had none of the three states and #154 stayed 0 until the vote was in.
func TestARetributionHeldSkipShowsItsRing(t *testing.T) {
	a, p, q := gateMatch(t)
	for waited := 0.0; a.m.mode.Comp.Running(archives.MovieGraph) == nil; waited += 0.1 {
		if waited > 20 {
			t.Fatal("no movie")
		}
		gateRun(a, 0.1, p, q)
	}
	gateRun(a, 1, p, q)
	c := gateViews[a][p]
	if !c.State(p.entity, 0x1194, 19) || c.State(p.entity, 0x1194, 18) {
		t.Fatalf("before the hold: button state %v, chase %v; want the button listening, no chase", c.State(p.entity, 0x1194, 19), c.State(p.entity, 0x1194, 18))
	}
	for i := 0; i < 5; i++ {
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: skipButton, Subframe: commands.NoSubframe}})
		gateRun(a, 0.1, p, q)
	}
	if !c.State(p.entity, 0x1194, 18) || !c.State(p.entity, 0x1194, 27) || c.Var(p.entity, 0x1194, 9831) != false {
		t.Fatalf("half a second into the hold: chase %v, ring %v, vote %v", c.State(p.entity, 0x1194, 18), c.State(p.entity, 0x1194, 27), c.Var(p.entity, 0x1194, 9831))
	}
}
