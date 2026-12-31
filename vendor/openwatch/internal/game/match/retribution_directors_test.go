// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: a map director's own graphs never running (PLAN-2 step 4.2; the mission audit: 0x1289 n0 never ran, the old-form
// spawn requests of 0x128A never registered), the director's list overrides read as their first item (0x1289's #13187, its
// fight types, read as no list: n18 found no fight), a fight's units not counted as its own (#12970: 0x128A n46 arms the fight's
// ends on its count), and a director the encounter runtime runs still played by the hand director too.
//
// DATA: director 472 (the opera house) has one fight, whose constraints are black doors; it runs 0x1289 with its overrides (#13187 [0x31ED], #13186 [1], #13249 2.5) and 0x129C, whose stack of #12899 lets
// 0x1289 n13 begin the encounter state n0 while 0x9E4 is held (0x105C's task 2, the rendezvous). A player in its trigger area
// fires n0's m_encounterTriggerHit; after #13249 n18 asks for a fight of type 0x31ED, the director's one fight "Intro -
// IntroFight1" (0x128A with #12871 15, #12872 10, #12660 300, #12689 300, #13564 true) begins and its spawn request n10 brings
// units as made bodies; once its shortest is over, its spawns done and its smart-object units (none) dead, n37 -> n42 and the
// voice line's n43 abort its AIFight n0, the fight is over, 0x1289 moves on (#59 2: 0x8D3 to itself ends n0, #59 3).
//
// ASSISTED: the player is invulnerable (OW174_GOD_MODE), moved to the rendezvous and into the trigger area, and the breach's
// charge is filled (toRendezvous); it proves no ordinary play.
func TestARetributionDirectorRunsItsOwnGraphsAndItsFight(t *testing.T) {
	const director, typesVar, switchVar, longestVar, budgetVar = 472, 13187, 59, 12871, 12660
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	toRendezvous(t, a, p)
	d := graphDirector(t, a, director)
	running := func(index int) *runtime.Instance {
		for _, inst := range d.runner.Comp.Instances() {
			if inst.Graph.Index == index && !inst.Stopped {
				return inst
			}
		}
		return nil
	}
	encounter := running(0x1289)
	if encounter == nil || running(0x129C) == nil {
		t.Fatal("0x1289 and 0x129C do not run on the director's entity")
	}
	if v := encounter.FindVar(expr.InstanceScope, typesVar, false); v == nil {
		t.Fatal("0x1289 has no fight types #13187")
	} else if types, ok := v.Value().(expr.Array); !ok || len(types) != 1 {
		t.Fatalf("0x1289's #13187 is %#v, want the override's list of one fight type", v.Value())
	}
	centre := d.trigger[0].Centre
	p.mover.Position = [3]float64{centre[0], centre[1], centre[2]}
	var fight *runtime.Instance
	fought := 0
	for waited := 0.0; waited < 40; waited += 0.5 {
		a.live(0.5, p)
		if f := running(0x128A); f != nil {
			fight = f
			if v := f.FindVar(expr.InstanceScope, fightUnitsVar, false); v != nil {
				fought = max(fought, len(expr.Entities(v.Value())))
			}
		}
		if v := encounter.FindVar(expr.InstanceScope, switchVar, false); fight != nil && v != nil && expr.Int(v.Value()) == 3 {
			break
		}
	}
	if fight == nil {
		t.Fatal("no fight 0x128A ran on the director's entity 40 s after a player came into its trigger area")
	}
	if v := fight.FindVar(expr.InstanceScope, longestVar, false); v == nil || expr.Float(v.Value()) != 15 {
		t.Errorf("the fight's #12871 is %v, want its override 15", v)
	}
	if v := fight.FindVar(expr.InstanceScope, budgetVar, false); v == nil || expr.Float(v.Value()) != 300 {
		t.Errorf("the fight's #12660 is %v, want its override 300", v)
	}
	if fought == 0 {
		t.Error("the fight's #12970 never held a unit: its spawn request brought none, or none was counted as the fight's")
	}
	if !fight.Stopped {
		t.Error("the fight's script still runs 40 s on: its AIFight state never ended")
	}
	if v := encounter.FindVar(expr.InstanceScope, switchVar, false); v == nil || expr.Int(v.Value()) != 3 {
		t.Errorf("0x1289's #59 is %v, want 3: the director did not move on past its last fight", v)
	}
}

// Catches: a fight's rule-set, difficulty and bonus smart-object constraints not read (STUAIFightConstraint_GameRuleSet,
// _Difficulty, _BonusSmartObjects), so the runtime took no director that has one and the hand director played the breach's
// director 618, whose fights carry bonus objects; and a fight drawn whatever the mission's rule or difficulty.
//
// DATA (the map's placeables): 618 ("Encounter First Holdout Part A") has black-door fights, three with a bonus of tag 0x567,
// 0x568 or 0x569 from Expert under the All Heroes rule 0x27CA, and reaches no vehicle's spawn location. 1422's
// "MiddleFightsPhaseOne" (fight 1) asks the Story rule 0x294C, its fight 2 the All Heroes rule 0x27CA; 2195's "End - Phase2 -
// Brute" (fight 23) is from Normal to Expert, its Legendary one (fight 24) on Legendary alone. 1606's "Intro - Story Mode"
// (fight 0) adds one smart object of tag 0x561 at every difficulty with no rule asked (0 to 255 players, chance 1); the map's\n// one smart object so tagged, placeable 1673, serves from Expert (its own m_constraintsForSpawn), so the bonus comes on\n// Legendary and not on Normal.
//
// ASSISTED: the player is invulnerable and moved to the breach's prompt; it proves no ordinary play.
func TestADirectorsFightReadsItsRuleSetDifficultyAndBonusConstraints(t *testing.T) {
	for _, card := range []uint64{guidname.CardRetributionStoryNormal, guidname.CardRetributionStoryLegendary} {
		a, p := retributionOnTheMap(t, card)
		setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
		a.runToPlay()
		a.live(2, p)
		graphDirector(t, a, 618)
		fights := map[int]data.List{}
		for _, pl := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
			if inst := pl.Instances[encounterInstanceClass]; inst != nil {
				fights[pl.Index] = data.Lst(inst["m_fights"])
			}
		}
		serves := func(director, fight int) bool { return a.m.fightServes(data.Obj(fights[director][fight])) }
		legendary := card == guidname.CardRetributionStoryLegendary
		if !serves(1422, 1) || serves(1422, 2) {
			t.Errorf("card %X: 1422's Story fight serves %v, its All Heroes fight %v; want true, false", card, serves(1422, 1), serves(1422, 2))
		}
		if serves(2195, 23) == legendary || serves(2195, 24) != legendary {
			t.Errorf("card %X: 2195's Normal-to-Expert Brute serves %v, its Legendary one %v", card, serves(2195, 23), serves(2195, 24))
		}
		square := graphDirector(t, a, 1606)
		handles, met := a.m.fightHandles(square, data.Obj(fights[1606][0]), true)
		bonus := 0
		for _, h := range handles {
			bonus += len(expr.Entities(h.Value))
		}
		if want := map[bool]int{false: 1, true: 2}[legendary]; !met || bonus != want {
			t.Errorf("card %X: 1606's Story intro drew %d smart objects (met %v), want %d", card, bonus, met, want)
		}
		if legendary {
			continue
		}
		// the breach's director plays its own fights: its black-door requests bring made units, counted as its fights'
		d := graphDirector(t, a, 618)
		a.placeBreach(p)
		fought := 0
		for end := a.now + 120; a.now < end && fought == 0; {
			a.live(0.5, p)
			for _, f := range d.fights {
				fought = max(fought, len(f.units))
			}
		}
		if fought == 0 {
			t.Errorf("director 618's fights brought no unit in 120 s of the breach")
		}
	}
}

// Catches: director 410 ("Encounter End Room"), suppressed in the data (its STUECAIEncounterInstanceData m_debugSuppress), started by
// the hand director as the players came into its start box on the way to the rendezvous; the encounter runtime takes none so marked,
// and no other path plays a director.
func TestASuppressedDirectorIsNotStarted(t *testing.T) {
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)
	for _, d := range a.m.waves.directors {
		if d.index == 410 {
			t.Error("the encounter runtime runs director 410, which the data suppresses")
		}
	}
}

// graphDirector is the director the encounter runtime runs by its graphs at the placeable index; the test fails when the
// runtime does not run it.
func graphDirector(t *testing.T, a *bench, index int) *directorGraph {
	t.Helper()
	for _, d := range a.m.waves.directors {
		if d.index == index {
			return d
		}
	}
	t.Fatalf("the encounter runtime does not run director %d", index)
	return nil
}

// Catches: a fight's smart-object constraint never filled and its AISpawnSmartObjectLocs bringing nothing (the runtime finished
// it at once with no unit, and took no director with such a constraint, so the hand director played ten of the eleven), and a
// smart object's spawn location brought as the hand director's spot rather than as its definition's performance.
//
// DATA: director 2196 ("Encounter End Holdout", the extraction) runs 0x1289 with #13187 [0x3615] and 0x1452, whose stack of
// #12899 lets its encounter state begin while 0x105C holds 0xA07 (the dropship phase). Its fight of type 0x3615, "Final Escape
// Brutes", asks one smart object of tag 0x53B into #12865 (0x3241): the map has one, placeable 11, whose spawn locations 958
// (m_extraSpawnDelay 15) and 1543 (6) stand on definition 0x20DC, whose STUAISmartObjectSpawnLocationComponent names the
// performance 0x31FE of the ecology 0x0AB...02 (one Heavy Assault); both locations run 0x121D on their unit.
//
// ASSISTED: the player is invulnerable, the objective graph is put in its dropship phase (jumpToPhase) and the player into the
// director's trigger area; it proves no ordinary play.
func TestADirectorsFightBringsItsSmartObjectsPerformancesAtTheirSpawnLocations(t *testing.T) {
	const director, handlesVar, outVar, locationScript = 2196, 12865, 12911, 0x121D
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	a.jumpToPhase(archives.PhaseDropship)
	a.live(1, p)
	d := graphDirector(t, a, director)
	locations := map[int][3]float64{}
	for _, loc := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
		if loc.Index == 958 || loc.Index == 1543 {
			locations[loc.Index] = loc.Position
		}
	}
	centre := d.trigger[0].Centre
	p.mover.Position = [3]float64{centre[0], centre[1], centre[2]}
	var fight *runtime.Instance
	handles, out := 0, 0
	came := map[int]uint32{}
	for waited := 0.0; waited < 60 && len(came) < 2; waited += 0.5 {
		a.live(0.5, p)
		for _, inst := range d.runner.Comp.Instances() {
			if inst.Graph.Index == 0x128A && !inst.Stopped {
				fight = inst
				if v := inst.FindVar(expr.InstanceScope, handlesVar, false); v != nil {
					handles = max(handles, len(expr.Entities(v.Value())))
				}
				if v := inst.FindVar(expr.InstanceScope, outVar, false); v != nil {
					out = max(out, len(expr.Entities(v.Value())))
				}
			}
		}
		for _, u := range a.m.waves.spawning.units {
			e := a.m.made.Get(u.body)
			if e == nil || e.Component() == nil {
				continue
			}
			for index, at := range locations {
				if _, seen := came[index]; !seen && across([3]float64{e.Position.X, e.Position.Y, e.Position.Z}, at) < 2 && e.Component().Running(locationScript) != nil {
					came[index] = u.body
				}
			}
		}
	}
	if fight == nil {
		t.Fatal("no fight 0x128A ran on director 2196's entity 60 s after a player came into its trigger area")
	}
	if handles != 1 {
		t.Errorf("the fight's #12865 held %d smart objects, want the one of tag 0x53B", handles)
	}
	for index := range locations {
		if _, ok := came[index]; !ok {
			t.Errorf("no unit running 0x121D came at spawn location %d", index)
		}
	}
	if out == 0 {
		t.Error("the fight's #12911 (m_out_Entities) never held a unit")
	}
}

// Catches: a director's fight never said its line. A fight's 0x128A begins its VoiceStimulus n41 with the fight's stimulus
// (#10122, the fight's 0x278A override) among #14247 (global, which n52's FilterArray fills with the match's bodies of filter flag
// 0x80000) as it begins, and its m_onFinishedPlug ends a lull fight (n43 -> abort of its AIFight). A map object's world was no
// nodes.TimedSpeaker, so the pool was never asked: the line was asked of the director's own entity, which has no voice set, and
// nothing was said; and n52's filter (m_acceptBitmask 0x80000) passed no body, since the search facts' word of a body lacked the
// speaker flag the server's flag directory gives it (flags.go); the lull ended after the state's 2 s wait (#14185) instead of the line. The hand director said these lines
// itself (beginEntry), with the pilot's speaker in the pool.
//
// DATA: director 2195 ("Encounter End Holdout", the hold) begins with its fight "FightLull - Encounter Intro" (0x128A, #10122
// 0x96A, #13690 0x7C2); 0x1297's stack lets its encounter state begin while 0x105C is in its hold phase.
//
// ASSISTED: the player is invulnerable, the objective graph is put in its hold phase (jumpToPhase) and the player into the
// director's trigger area; it proves no ordinary play.
func TestADirectorsFightSaysItsLineAmongTheMatchsBodies(t *testing.T) {
	const director, introLine = 2195, 0x0EE000000000096A
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	a.jumpToPhase(archives.PhaseHold)
	a.live(1, p)
	d := graphDirector(t, a, director)
	centre := d.trigger[0].Centre
	p.mover.Position = [3]float64{centre[0], centre[1], centre[2]}
	box := a.boxes[p]
	seen, said := len(box.sent), false
	for waited := 0.0; waited < 20 && !said; waited += 0.5 {
		a.live(0.5, p)
		for ; seen < len(box.sent); seen++ {
			if m := box.sent[seen]; m.id == messages.VoiceLineID && m.value["+0x88"] == uint64(introLine) {
				said = true
			}
		}
	}
	if !said {
		t.Fatal("director 2195's first fight did not say its line 0x96A in 20 s after a player came into its trigger area")
	}
}

// DATA: the Initial Road, Docks, Town Square and Gallery Entrance reuse smart-object tags. Their m_encounterArea places
// the street's opening units and Sniper, the docks' boat, the square's Assassin and the gallery's Heavy Assault in distinct
// groups along the route.
func TestARetributionIntroFightsUseTheirOwnEncountersSmartObjects(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.run(2)
	a.m.random = expr.NewRand(1)
	for _, c := range []struct {
		director int
		fight    string
		object   int
	}{
		{1422, "Intro - Story Mode", 1425},
		{1422, "MiddleFightsPhaseOne - MiddleFightsPhaseOne", 1427},
		{1422, "Outro", 1011},
		{1105, "Intro - Boats", 1109},
		{1606, "Intro - Story Mode", 1607},
		{461, "Intro - IntroFight1", 719},
	} {
		t.Run(c.fight, func(t *testing.T) {
			d := graphDirector(t, a, c.director)
			var fight data.Object
			for _, raw := range data.Lst(d.data["m_fights"]) {
				f := data.Obj(raw)
				if data.Str(f["m_name"]) == c.fight {
					fight = f
					break
				}
			}
			if fight == nil {
				t.Fatalf("director %d has no fight %q", c.director, c.fight)
			}
			want, _ := a.m.placeableEntity(c.object)
			for range 10 {
				values, met := a.m.fightHandles(d, fight, true)
				var got []uint32
				for _, v := range values {
					if v.ID == 12865 {
						got = expr.Entities(v.Value)
						break
					}
				}
				if !met || len(got) == 0 || got[0] != want {
					t.Fatalf("director %d drew smart objects %v (met %v), want placeable %d (%08X)", c.director, got, met, c.object, want)
				}
			}
		})
	}
}
