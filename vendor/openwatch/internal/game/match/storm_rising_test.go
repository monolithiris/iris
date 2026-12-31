// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: the data refusing Storm Rising (its loading waits for its mode graph, which the server runs), the mode graph 0x19A3 not
// playing the mission record's three scripts (its selectors, expr.MissionFlowScriptClass ...), or the story card offering another
// hero than its ruleset's four.
func TestStormRisingIsHostedAndPlaysItsMissionScripts(t *testing.T) {
	a, _ := stormBench(t, stormStoryNormal, 1, false)
	if a.m.mode == nil || a.m.mode.Graph != stormEntry {
		t.Fatal("the mode graph 19A3 does not run")
	}
	if a.m.waves == nil || a.m.waves.mission.Difficulty != 1 {
		t.Fatalf("the mission %+v", a.m.waves)
	}
	a.run(2)
	for _, g := range []int{stormCommon, stormSpecific, stormFlow} {
		if a.m.mode.Comp.Running(g) == nil {
			t.Errorf("the mission script %#x does not run", g)
		}
	}
	for _, hero := range []uint64{guidname.HeroMercy, guidname.HeroGenji, guidname.HeroTracer, guidname.HeroWinston} {
		if !a.m.heroAllowed(0, hero) {
			t.Errorf("the story hero %X is refused", hero)
		}
	}
	if a.m.heroAllowed(0, guidname.HeroMoira) {
		t.Error("the story card lets a player pick a hero it does not offer")
	}
}

// Catches: Storm Rising held in its hero select. Its stage is not the mode graph 0x19A3's but its common script 0x197B's (#59), and
// 0x197B leaves the hero select (n27 -> n28) when four picks reached it or its own #8613 is set, which the server sets once the
// whole team picked: set on 0x19A3 instead, a team of fewer than four never played.
func TestStormRisingPlaysOnceItsPlayersPicked(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 2, false)
	a.stormToPlay(players)
	if got, ok := a.m.mode.Stage(); !ok || got != 3 || a.m.mode.StageInstance().Graph.Index != stormCommon {
		t.Fatalf("stage %d %v, kept by %#x", got, ok, a.m.mode.StageInstance().Graph.Index)
	}
	for _, p := range players {
		if !p.hasBody || !a.m.heroAllowed(0, p.hero.GUID) {
			t.Errorf("%s: body %v, hero %X", p.name, p.hasBody, p.hero.GUID)
		}
	}
}

// Catches: Storm Rising starting on its second card. The flow 0x1954 begins its first card itself once 0x197B found the players
// (n4 -> n2 on #8892 -> n1); the server's mission start 0x85A, which Retribution's objective graph waits for, moved it on to the
// next card (n0 -> n1.m_nextObjective), skipping "Exit the Garage" (0x1279 and its encounters 0x1B31).
func TestStormRisingBeginsWithItsFirstCard(t *testing.T) {
	t.Skip("FINDING, open: the earlier restoration, which plays Storm Rising since the hand switch went, begins every card with " +
		"the flow (modescript.Config.EveryCard, nodes/steps.go): 0x1279, 0x100E and 0x19A6 all run under 0x1954 from the first " +
		"tick of play, so the second card's 0x100E runs at once; the row 'every card begins with the flow' is open by the " +
		"coordinator's decision, with both sides' evidence")
	a, players := stormBench(t, stormStoryNormal, 2, false)
	a.stormToPlay(players)
	a.run(5)
	if a.m.mode.Comp.Running(0x1279) == nil || a.m.mode.Comp.Running(0x1B31) == nil {
		t.Fatalf("the first card's graphs: 0x1279 %v, 0x1B31 %v", a.m.mode.Comp.Running(0x1279) != nil, a.m.mode.Comp.Running(0x1B31) != nil)
	}
	if a.m.mode.Comp.Running(0x100E) != nil {
		t.Error("the second card runs")
	}
}

// Catches: Storm Rising's first encounter bringing nobody. Its script 0x1B31 registers spawn requests, which no client code serves:
// n1 (family 0x4AF0, the table 0x472D of the ecology 0x0AB...08's makeup 0x0EF...51: two Troopers and an Enforcer) at the points the
// clients make tagged 0x6F1, 10 to 55 m from the players, so as the mission begins; n2 (the table 0x472E: four Troopers and two
// Enforcers) at the server's points tagged 0x6F2, once the players come near the street (the family 0x4AF0's living 400 is under its
// 1100, n76). The server's spawning system makes them
// and gives each request its living units (n2's #18937). The reference video shows the first Talon standing down the street when
// the garage opens (3:25).
func TestStormRisingsStreetEncounterBringsItsUnits(t *testing.T) {
	t.Skip("FINDING, open: on the earlier restoration, which plays Storm Rising since the hand switch went, 0x1B31 n2 makes " +
		"its table 0x472E (four Troopers, two Enforcers) in the first second of play beside n1's 0x472D, with the players " +
		"still in the garage: pve_spawning.go's place choice (the flow window from the nearest living player, capped at 80 m) " +
		"takes n2's points tagged 0x6F2 at once, where the hand service (pvespawn.go) waited until the players came within " +
		"the slice's flow window; which reading the data holds is the spawn service's open question (its A3 3c)")
	a, players := stormBench(t, stormStoryNormal, 2, false)
	a.onTick = func() { a.keepAlive(players) }
	a.stormToPlay(players)
	a.run(1)
	if kinds := unitKinds(a); kinds[guidname.HeroTrooper] != 2 || kinds[guidname.HeroEnforcer] != 1 || len(kinds) != 2 {
		t.Fatalf("units at the start %v, want the table 0x472D's two Troopers and an Enforcer", kinds)
	}
	for _, p := range players {
		a.stormTeleport(p, [3]float64{-75, 4.1, -60}) // the street's west end, 25 to 40 m from its points
	}
	a.run(3)
	if kinds := unitKinds(a); kinds[guidname.HeroTrooper] != 6 || kinds[guidname.HeroEnforcer] != 3 || len(kinds) != 2 {
		t.Fatalf("units %v, want n2's four Troopers and two Enforcers more", kinds)
	}
	for _, u := range a.stormUnits() {
		if team := a.m.madeTeam(u); team != 1 {
			t.Errorf("%s is on team %d", u.Name(), team)
		}
	}
	street := a.m.mode.Comp.Running(0x1B31)
	if v := street.FindVar(expr.InstanceScope, 18937, false); v == nil || len(expr.Entities(v.Value())) < 6 {
		t.Errorf("n2's living units #18937: %v", v)
	}
}

// unitKinds counts the mission's living units by hero.
func unitKinds(a *bench) map[uint64]int {
	kinds := map[uint64]int{}
	for _, u := range a.stormUnits() {
		kinds[u.Hero]++
	}
	return kinds
}

// Catches: "Exit the Garage" never ending. Its card plays the wrapper 0x1279, whose objective 0x19C7 plays its task list (one task,
// the go-to 0x127A on the garage door), then ends its tasks past the list and completes (n4): the interact press near the door
// (0x1BAB on the player, logical button 30, message 0xD35) ends the task, and the card is done; "Get to the Distillery" (0x100E)
// follows. The reference video shows the door's prompt and the card's end 2 s apart (3:19, 3:21).
func TestStormRisingsGarageDoorEndsTheFirstCard(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.onTick = func() { a.keepAlive(players) } // the garage's first units are near: a lone player is not to fall
	a.stormToPlay(players)
	var door [3]float64
	a.stormWaitFor(30, "the go-to task on the door", func() bool {
		at, ok := a.stormTaskTarget(0x127A)
		door = at
		return ok
	})
	if a.stormCard() != 0 {
		t.Fatalf("card %d before the door", a.stormCard())
	}
	a.stormTeleport(players[0], [3]float64{door[0] - 1.5, door[1], door[2]})
	a.run(1)
	a.stormPress(players[0], interactButton)
	a.stormWaitFor(10, "the second card", func() bool { return a.stormCard() == 1 && a.m.mode.Comp.Running(0x100E) != nil })
}

// Catches: "Get to the Distillery" never ending. Its encounter 0x1B31 brings its waves as the players go down the street (spawn
// requests at points the clients make, tagged 0x6F1, and at the server's, its gunship at the client-made spawner 0x6FF; the flow
// trackers 0x1B31 n34, n66, n89 measure how far the players have still to go), and broadcasts 0xC86 once its waves are down,
// which ends the card (0xFE9 n11). The reference video shows the street's fight from 3:25 to the gate at 4:32.
func TestStormRisingsStreetLeadsToTheDistillery(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.stormToCard(players, 1)
	a.stormPast(players, stormRoute, 12, func() bool { return a.stormCard() >= 2 })
	if len(a.unitsSeen) < 15 {
		t.Errorf("%d units made on the street", len(a.unitsSeen))
	}
	if a.m.mode.Comp.Running(0x19A6) == nil {
		t.Error("the third card 0x19A6 does not run")
	}
}

// Catches: "Secure the Distillery" never ending. The street's script 0x1B31 brings the distillery's last wave (n60) when the players
// are within 60 m of its end tagged 0x702 by its tracker n66 (#19019), then sends 0xD13 once that wave is down (n69 -> n70), which
// ends the card's task 0x19BA (n6). The tracker measured the bodies by the mode world's Position, which knows no body, so it held
// the value it had at the street's end. The reference video shows the card from 4:39 to 5:03.
func TestStormRisingsDistilleryIsSecured(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.stormToCard(players, 2)
	a.stormPast(players, stormDistillery, 15, func() bool { return a.stormCard() >= 3 })
	a.stormWaitFor(10, "the survival's task 0x1972", func() bool { return a.m.mode.Comp.Running(0x1972) != nil })
}

// Catches: "Survive the Incoming Talon Forces" never ending. The survival's script 0x1B54 caps its family 0x4AF8 by the difficulty
// (n100: STUConfigVarDifficultyNum, 200 on Normal, which the mode world did not answer), asks for tables of 400 and more (so the cap bounds
// what lives, not the sum), and goes on from its requests' ends (n25 -> n26, n161 -> n47: a request dies with its lifetime) to its
// last wave and its 0xCDE (n44), which ends the card (0x1954 n68 -> n69, 0x9EA). The reference video shows the survival from
// 5:23 to 7:32, the Heavy Assault last.
func TestStormRisingsSurvivalEnds(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.stormToCard(players, 2)
	a.stormPast(players, stormDistillery, 15, func() bool { return a.stormCard() >= 3 })
	heavy := false
	alive := a.onTick
	a.onTick = func() {
		alive()
		for _, u := range a.stormUnits() {
			heavy = heavy || u.Hero == guidname.HeroHeavyAssault
		}
	}
	a.stormPast(players, slices.Repeat(stormDistillery, 4), 15, func() bool { return a.stormCard() >= 4 })
	if !heavy {
		t.Error("no Heavy Assault came in the survival")
	}
}

// Catches: "Take the Truck to the Sea Fort" stopping. The task 0xFEF starts the truck (0x714 to the payload tagged 0x70D, which runs
// 0x1A52 on its parametric route) and ends on its arrival; the escort's script 0x1B61 brings its waves meanwhile. The reference
// video shows the escort from 8:00 to 9:50.
func TestStormRisingsTruckReachesTheSeaFort(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.stormToCard(players, 4)
	start, _, _ := a.stormTruck().Pose()
	a.stormEscort(players)
	end, _, _ := a.stormTruck().Pose()
	if across(start, end) < 60 {
		t.Errorf("the truck went from %v to %v", start, end)
	}
	a.stormWaitFor(10, "the sea fort's encounter 0x1D17", func() bool { return a.m.mode.Comp.Running(0x1D17) != nil })
}

// Catches: the mission not ending at the truck. "Clear the Sea Fort" ends on the fort's script 0x1D17 (0xCE1, n45); "Arm the Truck"
// (0x1971) prompts the players within 4 m of the truck (its search n7 around #13628, the truck, a map object that is no pickup,
// which the search world did not place) and ends on the interact press; then the flow's last card is done (0x1954 n1 ->
// n41 -> n3: 0x71B with success), 0x197B keeps the result (#8617) and the mission is won. The reference video shows the
// fort cleared at 11:14, the prompt at 11:28 and the end at 11:35.
func TestStormRisingsArmedTruckWinsTheMission(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	a.stormToCard(players, 6)
	truck := a.stormTruck()
	a.stormWaitFor(30, "the arming task 0x1971", func() bool { return a.m.mode.Comp.Running(0x1971) != nil })
	at, _, _ := truck.Pose()
	a.stormTeleport(players[0], [3]float64{at[0] - 1.5, at[1], at[2]})
	a.run(1)
	a.stormPress(players[0], interactButton)
	a.stormWaitFor(30, "the mission's end", a.m.over)
	if team, named := a.m.wonBy(); !named || team != 0 {
		t.Errorf("won by %d (named %v), want the players' team 0", team, named)
	}
}
