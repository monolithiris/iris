// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/vec"
)

// The bench matrix: one row per loadout of every playable hero's record (graphmap.Kit, the source cmd/kitrows writes the
// real-game matrix's rows from), played on the flat practice floor as a player would: an enemy tank 6 m ahead (idle: it
// never shoots back), a hurt teammate to the side, the hero hurt by 100 (so self heals show), the ultimate filled for the
// ultimate row. The weapons are held 1 s; an ability is tapped 3 ticks walking forward (movement abilities need a forward
// throttle: Sprint's RunningForward); a crouch ability is taken in the air; an ultimate gets a primary tap 1 s later to
// confirm a placement. The server's state is then read for 6.4 s (an ultimate 16 s): the ability states the row's logical button starts
// (nodes.Ability with MatrixButton() == the button) began, ended, started their cooldown (cur > 0) or spent a charge, and the
// effect: the enemy's health lost, the teammate's or the hero's own health gained, the hero (or its pet) moved beyond the
// walk, the enemy moved, an entity made.

// benchRow is one loadout row of the kit data.
type benchRow struct {
	hero    string
	guid    uint64
	slot    string
	ability string
	button  int
}

// benchSlot names a loadout's slot as cmd/kitrows does (by its logical button, else its category).
func benchSlot(l graphmap.Loadout) string {
	switch l.Button {
	case 20:
		return "primary"
	case 29:
		return "secondary"
	case 35:
		return "ability1"
	case 36:
		return "ability2"
	case 37:
		return "ultimate"
	}
	switch l.Category {
	case graphmap.LoadoutPassive:
		return "passive"
	case graphmap.LoadoutWeapon:
		return "weapon"
	}
	if l.Button >= 0 {
		return fmt.Sprintf("button%d", l.Button)
	}
	return fmt.Sprintf("category%d", l.Category)
}

// benchRows reads the rows from the install the way cmd/kitrows does.
func benchRows(t *testing.T) []benchRow {
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	m := graphmap.NewMapper(reg)
	heroes, err := m.Roster(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []benchRow
	for _, h := range heroes {
		kit, err := m.Kit(src, h.GUID)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range kit {
			rows = append(rows, benchRow{h.Name, h.GUID, benchSlot(l), strings.TrimSpace(l.Name), l.Button})
		}
	}
	return rows
}

// benchResult is what one row did.
type benchResult struct {
	began, running            bool // an ability on the button began; one with an end route (not bare) still runs at the end
	cooled, charged           bool // its cooldown started; it spent a charge
	wantCool, wantCharge      bool // its data has a cooldown variable / a charge variable
	shapes                    []string
	ran                       int // ticks the longest ability ran
	foeLoss, allyGain, selfUp float64
	selfMove, foeMove         float64
	made                      int
	confirm                   int  // the tick of the press's placement confirm tap (-1: none)
	allyAhead                 bool // the row played with the teammate in the crosshair and the enemy to the side
}

func (r benchResult) effect() bool {
	return r.foeLoss > 0.5 || r.allyGain > 0.5 || r.selfUp > 0.5 || r.selfMove > 2 || r.foeMove > 0.5 || r.made > 0
}

// classes are the row's failures, worst first: "never begins" (no Ability state on the button ran and nothing happened),
// "never ends" (an ability with an end route still runs at the end; a bare one runs on in the client too), "no cooldown",
// "no charge spent", "no effect". An effect with no Ability state (a weapon volley, a button node) counts as a begin.
func (r benchResult) classes(row benchRow) []string {
	var out []string
	if !r.began && !r.effect() {
		return []string{"never begins"}
	}
	if r.running {
		out = append(out, "never ends")
	}
	if r.wantCool && !r.cooled {
		out = append(out, "no cooldown")
	}
	if r.wantCharge && !r.charged {
		out = append(out, "no charge spent")
	}
	if !r.effect() {
		out = append(out, "no effect")
	}
	return out
}

// benchQuiet is the ticks (1.6 s) a passing row's facts stand unchanged, with nothing running, before it ends early.
const benchQuiet = 100

// benchPlay plays one row on a fresh scene (its own spawn: rows never share a position or bots).
func benchPlay(t *testing.T, row benchRow, allyAhead bool) benchResult {
	bit := os1Bits[row.button]
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
		d.Log = &me5Log{}
		d.Settings.NoViewerFrames = true // the row reads the server state, not the frames the clients are sent
	}, sceneHero{"Alpha", row.guid, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Charlie", tankHero, 0})
	a, foe, ally := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{}
	idle := []actor{{foe, steady(input{})}, {ally, steady(input{})}}
	for i := 0; i < 20 && a.handingOver(); i++ {
		s.drive(0.1, append([]actor{{a, steady(input{})}}, idle...)...)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	foeAt, allyAt := [3]float64{0, 0, 6}, [3]float64{-4, 0, 3}
	if allyAhead { // the teammate in the crosshair (a beam, a target ability), the enemy to the side
		foeAt, allyAt = [3]float64{4, 0, 3}, [3]float64{0, 0, 6}
	}
	s.placeFrom(foe, a, foeAt)
	s.placeFrom(ally, a, allyAt)
	if row.button == 37 {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatalf("fill: %v", err)
		}
	}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	s.a.m.combat.VitalsOf(ally).Damage(250)
	s.a.m.combat.VitalsOf(a).Damage(100)
	// The aim is at the middle of the target's model, where a client's crosshair sits: its feet are the floor between its legs, which
	// its hit volumes leave open (Reinhardt's from 0.3 m up), and a shot there lands on the floor. A placement's aim (confirm below)
	// looks at the floor at the target instead, as a client does to place on it.
	aimAt := func(height float64) int {
		return int(math.Round(math.Atan2(eyeHeight(a)-height, 6) / (2 * math.Pi) * 65536))
	}
	pitch, floorPitch := aimAt(bodyMiddle(s, foe)), aimAt(0)
	madeBefore := map[uint32]bool{}
	for _, e := range s.madeAll() {
		madeBefore[e.ID] = true
	}
	selfAt := func() [3]float64 { mv, _ := a.steered(); return mv.Position }
	p0, f0 := selfAt(), foe.mover.Position
	lf, la, ls := healthOf(s, foe), healthOf(s, ally), healthOf(s, a)
	var r benchResult
	made := map[uint32]bool{}
	type track struct {
		ran     int
		now     bool
		charges float64
		hasC    bool
		bare    bool // the ability's data has no end route (ends=bare): it runs on in the client too (ae1)
		starts  int  // the runs it had begun at the last look
	}
	seen := map[string]*track{}
	abilities := func(f func(key string, st *runtime.State, ab *nodes.Ability)) {
		_, bs := a.steered()
		if bs == nil || bs.Comp == nil {
			return
		}
		for _, inst := range bs.Comp.Instances() {
			for _, st := range inst.States() {
				if ab, ok := st.H.(*nodes.Ability); ok && ab.MatrixButton() == row.button {
					f(fmt.Sprintf("%X n%d", inst.Graph.Index, st.Node.Pos), st, ab)
				}
			}
		}
	}
	before := map[string]*track{} // the starts and charges before the first press (a press can start a run on tick 0)
	abilities(func(key string, _ *runtime.State, ab *nodes.Ability) {
		tr := &track{starts: ab.MatrixStarts()}
		tr.charges, tr.hasC = ab.MatrixCharges()
		before[key] = tr
	})
	shapes := map[string]bool{}
	weapon := row.button == 20 || row.button == 29
	press := 3
	if weapon || row.button == 11 {
		press = 62
	}
	window := 400 // 6.4 s
	if row.button == 37 {
		window = 1000 // 16 s: the ultimates run 6-15 s after a cast (Dragonblade, Whole Hog, Valkyrie)
	}
	confirm := -1           // the tick a placement aim (STUStatescriptStateFindGround) was first seen: an ability's placement is confirmed with a primary tap
	quiet, settled := 0, "" // ticks the verdict facts have stood unchanged; the facts
	for i := 0; i < window; i++ {
		in := input{held: true, pitch: pitch}
		if confirm >= 0 {
			in.pitch = floorPitch
		}
		if confirm >= 0 && i < confirm+3 {
			in.buttons |= btnPrimary
		}
		switch {
		case row.button == 12: // a crouch ability is taken in the air: a jump, then the crouch
			if i < 3 {
				in.buttons = btnJump
			} else if i >= 25 && i < 40 {
				in.buttons = bit.bits
			}
		case i < press:
			in.buttons = bit.bits
		}
		// The ultimate's confirm primary: a tap 1 s after the cast, and another at 1.6 s for an ultimate whose deploy holds
		// the weapon past the first (Tactical Visor 0x259: the rifle fires from tick ~75 on).
		if row.button == 37 && (i >= 63 && i < 66 || i >= 100 && i < 103) {
			in.buttons |= btnPrimary
		}
		if press == 3 && row.button != 12 && i < press+10 { // the abilities walk forward; the jump and crouch rows stand
			in.forward = 127
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
		if _, bs := a.steered(); confirm < 0 && press == 3 && bs != nil && bs.Comp != nil {
			for _, inst := range bs.Comp.Instances() {
				for _, st := range inst.States() {
					if st.Active && nodes.MatrixPlacementAim(st.H) {
						confirm = i + 10 // aimed for 0.16 s, then confirmed
					}
				}
			}
		}
		for _, tr := range seen {
			tr.now = false // an instance gone (the body swapped: Echo's Duplicate) ends what ran in it
		}
		abilities(func(key string, st *runtime.State, ab *nodes.Ability) {
			tr := seen[key]
			if tr == nil {
				if tr = before[key]; tr == nil {
					tr = &track{}
					tr.charges, tr.hasC = ab.MatrixCharges()
				}
				seen[key] = tr
			}
			tr.now = st.Active && ab.Flags&nodes.AbilityRunning != 0
			started := ab.MatrixStarts() > tr.starts // a run that ended within the tick (a transition out of its state)
			tr.starts = ab.MatrixStarts()
			if !tr.now && !started && !(st.Active && expr.Float(ab.Payload()["cur"]) > 0) && !tr.hasC {
				return // an ability that has not run yet: its shape is asked only once it runs
			}
			if tr.now || started {
				tr.ran++
				r.began = true
				ends, cool := ab.MatrixShape()
				tr.bare = ends == "bare"
				shapes[fmt.Sprintf("%s ends=%s cool=%s", key, ends, cool)] = true
				r.wantCool = r.wantCool || (cool == "cooldown" && ab.MatrixCooldownNamed())
				r.wantCharge = r.wantCharge || cool == "charges"
			}
			if st.Active && expr.Float(ab.Payload()["cur"]) > 0 {
				r.cooled = true
			}
			if c, ok := ab.MatrixCharges(); ok && tr.hasC && c < tr.charges {
				r.charged = true
			}
		})
		for _, e := range s.madeAll() {
			if !madeBefore[e.ID] {
				made[e.ID] = true
			}
		}
		f, al, h := healthOf(s, foe), healthOf(s, ally), healthOf(s, a)
		r.foeLoss += max(0, lf-f)
		r.allyGain += max(0, al-la)
		r.selfUp += max(0, h-ls)
		lf, la, ls = f, al, h
		r.selfMove = max(r.selfMove, vec.Length(vec.Sub(selfAt(), p0)))
		r.foeMove = max(r.foeMove, vec.Length(vec.Sub(foe.mover.Position, f0)))
		// A row that already passes (no failure class: the facts only turn true) ends early once nothing runs and the facts have
		// stood for benchQuiet ticks, every input of the row long past; a failing row plays the whole window (a cooldown
		// or an effect can still come, as Mei's Ice Wall cooldown does after 5 s) (BM_FULL=1 plays the whole window: the full tier before a deploy).
		running := false
		for _, tr := range seen {
			running = running || tr.now
		}
		facts := fmt.Sprint(r.began, r.cooled, r.charged, r.wantCool, r.wantCharge, r.effect(), len(made) > 0, running)
		if facts != settled {
			settled, quiet = facts, 0
		} else {
			quiet++
		}
		if !running && len(r.classes(row)) == 0 && quiet >= benchQuiet && i >= 110 && (confirm < 0 || i >= confirm+10) && os.Getenv("BM_FULL") == "" {
			break
		}
	}
	for _, tr := range seen {
		r.ran = max(r.ran, tr.ran)
		r.running = r.running || (tr.now && !tr.bare)
	}
	r.made = len(made)
	r.confirm = confirm
	for k := range shapes {
		r.shapes = append(r.shapes, k)
	}
	sort.Strings(r.shapes)
	return r
}

// benchExpected are the rows known to fail today, by Hero/Slot, with the failure classes they show (joined by "+"). A row
// that fails otherwise, or passes, fails the test: a newly broken or newly fixed row shows up. Rebuild with BM_OUT=<file>.
// benchFail is an expected failure: the classes the row shows and why.
type benchFail struct{ classes, why string }

var benchExpected = map[string]benchFail{
	"Ana/secondary":           {"never begins", "a scope: zoom changes nothing the bench reads"},
	"Ashe/secondary":          {"never begins", "a scope: zoom changes nothing the bench reads"},
	"Baptiste/passive":        {"never begins", "a movement passive needs a wall or an air press: the bench floor gives neither"},
	"Bastion/ability1":        {"no effect", "Reconfigure runs a tick and switches configuration (0x12F n28 -> n37): no damage or movement to read"},
	"Brigitte/primary":        {"no cooldown", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Brigitte/primary_2":      {"no cooldown", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Brigitte/secondary":      {"no cooldown+no effect", "Barrier Shield is held 1 s: its cooldown var is written only when #586 == 1 (0xEE3 n49 -> SetVar n47), and the idle enemy never shoots it"},
	"D.Va/secondary":          {"no effect", "a state effect (damage reduction, deflect, wraith, grasp, matrix) the bench does not read"},
	"Echo/passive":            {"never begins", "a movement passive needs a wall or an air press: the bench floor gives neither"},
	"Genji/ability2":          {"no effect", "a state effect (damage reduction, deflect, wraith, grasp, matrix) the bench does not read"},
	"Genji/passive":           {"never begins", "a movement passive needs a wall or an air press: the bench floor gives neither"},
	"Hanzo/ability1":          {"no cooldown+no effect", "Sonic Arrow is the next primary shot: its cooldown (0xC1 SetVar n9 / n20 on message 0x9E1) waits for the shot the bench does not fire"},
	"Hanzo/ability2":          {"no effect", "Storm Arrows are the next primary shots: the bench presses no primary after it"},
	"Hanzo/button11":          {"no cooldown+no effect", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Hanzo/passive":           {"no cooldown+no effect", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Lúcio/passive":           {"never begins", "a movement passive needs a wall or an air press: the bench floor gives neither"},
	"Mercy/ability2":          {"never begins", "Resurrect needs a dead teammate"},
	"Mercy/button11":          {"never begins", "Angelic Descent is a held jump in the air: the bench stands on the floor"},
	"Mercy/secondary":         {"never begins", "needs a teammate in the crosshair (beam); the bench aims at the enemy"},
	"Moira/ability2":          {"never ends+no cooldown+no effect", "the orb kind is chosen with primary/secondary after the press: the bench presses neither"},
	"Orisa/ability1":          {"no effect", "a state effect (damage reduction, deflect, wraith, grasp, matrix) the bench does not read"},
	"Reaper/ability1":         {"no effect", "a state effect (damage reduction, deflect, wraith, grasp, matrix) the bench does not read"},
	"Reinhardt/primary":       {"never begins", "melee reach is below the bench target distance (6 m)"},
	"Reinhardt/secondary":     {"no cooldown", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Sigma/ability1":          {"no effect", "a state effect (damage reduction, deflect, wraith, grasp, matrix) the bench does not read"},
	"Sigma/secondary":         {"no cooldown+no effect", "a bare ability runs on (ae1: the client too); its cooldown starts only when it ends. Its push (0x0EE3 n15: push 3, floor 1, no centre, no velocity) is HYPOTHESIS (kn1): away from Brigitte (combat.knockOf), 0.99 m on a training bot, 0.96 m on a hero bot (TestKn1MineAndBashMoveBothTargets); refuted by a recorded Shield Bash whose push is not away from her"},
	"Soldier: 76/ability1":    {"no effect", "Sprint for 13 ticks of forward moves under the 2 m movement threshold"},
	"Sombra/ability1":         {"never ends+no cooldown+no effect", "Stealth has no time limit in 1.74 and no damage or movement to read"},
	"Sombra/secondary":        {"no effect", "Hack runs (hold button 29; its 8 s cooldown starts): the hacked status is not read"},
	"Symmetra/ability2":       {"no cooldown", "the cooldown var 61 is written on game message 0x53 (0x1571 n112 -> SetVar n111), after the teleporter is placed: not within the 6.4 s window (HYPOTHESIS: its end)"},
	"Widowmaker/secondary":    {"never begins", "a scope: zoom changes nothing the bench reads"},
	"Wrecking Ball/button12":  {"never begins", "bench gap (ab9): Piledriver 160A n54 needs #9570, pushed only when RayCast n95 (3.5 m down from feet+0.25) hits nothing (n96 !#2413e); the bench jump is lower, so data says no start; TestHeroBotKnocksMoveAsTrainingBots/Piledriver starts it 6 m over a floor (kn2: 3.5 m lift)"},
	"Wrecking Ball/secondary": {"never begins", "Grappling Claw needs a wall to hook: the bench floor has none"},
	"Zenyatta/ability2":       {"never begins", "Orb of Discord is a debuff: no damage, heal or movement for the bench to read"},
}

// Catches: a hero ability that no longer begins on its button, never ends, starts no cooldown or spends no charge its data
// has, or does nothing (no damage, heal, movement, made entity) -- for every loadout row of the kit data, against the
// expected-fail table benchExpected.
func TestTheBenchMatrixPlaysEveryKitRow(t *testing.T) {
	t.Parallel()
	rows := benchRows(t)
	_ = testDeps(t)
	var mu sync.Mutex
	var lines []string
	names := map[string]int{}
	t.Run("rows", func(t *testing.T) {
		for _, row := range rows {
			row := row
			name := row.hero + "/" + row.slot
			names[name]++
			if names[name] > 1 {
				name = fmt.Sprintf("%s_%d", name, names[name])
			}
			if _, ok := os1Bits[row.button]; !ok {
				mu.Lock()
				lines = append(lines, fmt.Sprintf("%s\t%s\tnone\t\t", name, row.ability))
				mu.Unlock()
				continue // a passive or a weapon record with no button the player presses
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := benchPlay(t, row, false)
				got := strings.Join(r.classes(row), "+")
				// a teammate-target ability (a beam, a bubble, an orb, a pack): again with the teammate ahead; also kept when the
				// first pass healed nobody and this one heals him (Nano Boost: the first pass passes on the confirm taps' damage)
				if got != "" || (r.allyGain <= 0.5 && row.button != 20 && row.button != 29) {
					if r2 := benchPlay(t, row, true); len(r2.classes(row)) < len(r.classes(row)) ||
						len(r2.classes(row)) == len(r.classes(row)) && r.allyGain <= 0.5 && r2.allyGain > 0.5 {
						r, got = r2, strings.Join(r2.classes(row), "+")
						r.allyAhead = true
					}
				}
				verdict := "PASS"
				if got != "" {
					verdict = "FAIL"
				} else if !r.began {
					verdict = "PASS-nostate" // an effect, but no Ability state on the button ran (a weapon, a button node)
				}
				t.Logf("%s %q: %s %s; ran %d ticks, foe -%.0f ally +%.0f self +%.0f, moved %.1f m, foe moved %.1f m, made %d; %v",
					name, row.ability, verdict, got, r.ran, r.foeLoss, r.allyGain, r.selfUp, r.selfMove, r.foeMove, r.made, r.shapes)
				mu.Lock()
				// allyahead and confirm tell tools/matrix.py gen how to play the row in the game: the teammate in the crosshair,
				// and the placement confirm's primary tap at that tick after the press start (-1: none)
				ahead := 0
				if r.allyAhead {
					ahead = 1
				}
				lines = append(lines, fmt.Sprintf("%s\t%s\t%s\t%s\tran=%d foe=%.0f ally=%.0f self=%.0f move=%.1f foemove=%.1f made=%d allyahead=%d confirm=%d %s",
					name, row.ability, verdict, got, r.ran, r.foeLoss, r.allyGain, r.selfUp, r.selfMove, r.foeMove, r.made, ahead,
					r.confirm, strings.Join(r.shapes, ";")))
				mu.Unlock()
				if want := benchExpected[name].classes; want != got {
					switch {
					case want == "":
						t.Errorf("%s %q newly fails: %s", name, row.ability, got)
					case got == "":
						t.Errorf("%s %q now passes (expected %s): take it out of benchExpected", name, row.ability, want)
					default:
						t.Errorf("%s %q fails as %s, expected %s", name, row.ability, got, want)
					}
				}
			})
		}
	})
	if out := os.Getenv("BM_OUT"); out != "" {
		sort.Strings(lines)
		if err := os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Catches: the bench reading of an ability losing a run that ends within its tick (Bastion's Configuration: Tank 0x23B n3),
// one started by its hold button alone (Sombra's Hack 0xB1B n99), a charge spent on the press tick through a linked charge
// variable (Tracer's Blink 0x24 n90), or asking a cooldown no node of the graph writes (Cassidy's Deadeye 0x22F n1: var 61).
func TestTheBenchSeesTickRunsHoldStartsChargesAndUnwrittenCooldowns(t *testing.T) {
	t.Parallel()
	want := map[string]func(benchResult) bool{
		"Bastion/ultimate": func(r benchResult) bool { return r.began },
		"Sombra/secondary": func(r benchResult) bool { return r.began && r.cooled },
		"Tracer/ability1":  func(r benchResult) bool { return r.began && r.wantCharge && r.charged },
		"Cassidy/ultimate": func(r benchResult) bool { return r.began && !r.wantCool },
	}
	_ = testDeps(t)
	for _, row := range benchRows(t) {
		check, ok := want[row.hero+"/"+row.slot]
		if !ok {
			continue
		}
		delete(want, row.hero+"/"+row.slot)
		t.Run(row.hero+"/"+row.slot, func(t *testing.T) {
			t.Parallel()
			if r := benchPlay(t, row, false); !check(r) {
				t.Errorf("%s: began %v cooled %v wantCool %v charged %v wantCharge %v; %v", row.ability, r.began, r.cooled, r.wantCool,
					r.charged, r.wantCharge, r.shapes)
			}
		})
	}
	if len(want) > 0 {
		t.Errorf("rows not in the kit: %v", want)
	}
}

// bodyMiddle is the height over its feet of the middle of a body's hit volumes.
func bodyMiddle(s *scene, p *Player) float64 {
	low, high := math.Inf(1), math.Inf(-1)
	for _, v := range (arena{s.a.m}).BodyVolumes(p.body, p.bodyGUID()) {
		low, high = min(low, v.A[1]-v.Radius, v.B[1]-v.Radius), max(high, v.A[1]+v.Radius, v.B[1]+v.Radius)
	}
	return (low + high) / 2
}
