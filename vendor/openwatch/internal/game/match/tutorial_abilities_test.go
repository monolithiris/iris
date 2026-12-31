// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/jamcodec"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The tutorial's ability step (0xB58) and its highlighted areas.
const (
	sprintAreaMarker  = 53     // the marker tagged 0x2DF, where 0xB58 shows its sprint area (n1579)
	beyondDoorMarker  = 162    // the marker tagged 0x2A6, where 0xB56 shows the area beyond the ledge door (n61)
	sprinted          = 0x18BF // 0xB58's: the player sprinted (n44)
	sprintedAgain     = 0x1A93 // 0xB58's: the sprint lesson is over (n50)
	tutorialEPress    = 0x18C4 // the body's: Biotic Field went off (0x257 n224 holds it)
	tutorialHealDone  = 0x1A90 // 0xB58's: the player is back to full health (n1111)
	bioticFieldDamage = 125    // what 0xB58 n1272 takes from the player
	isSprinting       = 0x18BB // the body's IsSprinting, which 0xB58 n31 waits for
)

// stepInstance is the mode entity's instance of a step graph.
func (a *bench) stepInstance(graph int) *runtime.Instance {
	for _, inst := range a.m.mode.Comp.Instances() {
		if inst.Graph.Index == graph {
			return inst
		}
	}
	a.t.Fatalf("the mode runs no graph %04X", graph)
	return nil
}

// The client shows a highlighted area as a cosmetic at the marker its tag names (CosmeticEntity 0x1365 at FindEntityByTags), so it
// must have the marker: the match makes the map's markers for every client, as it makes the statics; the entry's own (152 and
// 167) once only.
func TestTheTutorialsClientsHaveTheMarkersItsHighlightedAreasStandAt(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	box := a.boxes[p]
	for _, placeable := range []int{beyondDoorMarker, sprintAreaMarker, 186} { // 186: the ledge's 0x2B5
		if !box.shows(0x80000000 | uint32(placeable)) {
			t.Errorf("the client was not given the marker %d", placeable)
		}
	}
	for _, o := range a.m.statics.list {
		if o.Placeable == 152 || o.Placeable == 167 {
			t.Errorf("the entry's placeable %d is made twice", o.Placeable)
		}
	}
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	a.play(p, 0, 5) // its first line, then the sprint area (n1563, n1579)
	shown := false
	snap := modeSnapshot(a.m) // what the clients are sent of the mode entity
	for _, entry := range snap.States.Flat() {
		key, s := entry.Key, entry.Value
		shown = shown || (snap.Instances[key[0]].Graph == 0xB58 && s.Class == "STUStatescriptStateCosmeticEntity" && s.Active)
	}
	if !shown {
		t.Fatal("the sprint area's cosmetic is not on the mode entity's statescript")
	}
}

// The Biotic Field lesson: once the player has sprinted, Athena takes 125 from him (0xB58 n1272, a ModifyHealth on the mode
// entity's graph with the player as its target and m_behavior 1), waits for his Biotic Field (the body's TutorialEPress) and
// then for his health back at its most (n1098, the pool natives STUConfigVarGetEntityHealth and STUConfigVarGetEntityMaxHealth of the player's body), and goes on.
func TestTheTutorialsBioticFieldLessonHurtsThePlayerAndWaitsForHisHeal(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	a.play(p, 0, 3)
	step := a.stepInstance(0xB58)
	step.Write(expr.VarRef{Scope: expr.InstanceScope, ID: sprinted}, true, true) // the sprint lesson, which the bench's input does not play
	step.Write(expr.VarRef{Scope: expr.InstanceScope, ID: sprintedAgain}, true, true)
	health := func() float64 { now, _, _ := a.m.combat.PoolsOf(p.body); return now[0] }
	full := health()
	for waited := 0.0; health() == full; waited += 0.5 {
		if waited > 30 {
			t.Fatal("the lesson did not hurt the player")
		}
		a.play(p, 0, 0.5)
	}
	if got := full - health(); got != bioticFieldDamage {
		t.Fatalf("the lesson took %v, want %v", got, bioticFieldDamage)
	}
	a.play(p, 0, 5)
	p.bodyScript.Comp.Set(tutorialEPress, true) // his Biotic Field went off
	a.play(p, 0, 1)
	if v := step.FindVar(expr.InstanceScope, tutorialHealDone, false); v != nil && expr.Truthy(v.Value()) {
		t.Fatal("the heal is done before the player is healed")
	}
	a.m.combat.HealEntity(p.body, bioticFieldDamage) // the field's heal
	a.play(p, 0, 1)
	if v := step.FindVar(expr.InstanceScope, tutorialHealDone, false); v == nil || !expr.Truthy(v.Value()) {
		t.Fatal("the heal is not done once the player is back at full health")
	}
}

// The last step (0xB59): the player walks to the area by the point (the marker tagged 0x2AC, n472), the step holds its start message
// 0x79E up on the point it names by the tag 0x2A1 (n622, n581), the point (placeable 121, graph 0xE8E) counts him in its zone (its
// area, read from the tutorial map's area chunk), he captures it (the point's 0x2694 as 0x19EB, n635; its 0x7A2 as the captured
// flag, n653 and n626), "COMPLETE!" shows and the step's last node (n1, STUStatescriptActionEndMatch) ends the match. The player plays the
// second team, as the matchmaker seats him: the point turns his team's with the capture (0xE8E n240's 0x7A2).
func TestTheTutorialsLastStepIsCapturedAndEndsTheMatch(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBench(t, game)
	p := a.join(1, "A", 1)
	a.spawn(p)
	if zonePoints(a.m) != 1 {
		t.Fatalf("%d points with a zone, want the tutorial's one", zonePoints(a.m))
	}
	a.play(p, 0, 2) // the tutorial begins (step 1)
	a.m.mode.Comp.Set(tutorialPhaseVar, 5)
	a.play(p, 0, 3)
	for waited := 0.0; a.stepVar(0x0B59, 0x19F6) != true; waited++ {
		if waited > 20 {
			t.Fatalf("the step did not see the player reach the area by the point (step %d, %v)", a.phase(), a.stepVar(0x0B59, 0x19F6))
		}
		p.mover.Relocate([3]float64{-74.333496, 5, 4.5756884}) // the marker tagged 0x2AC
		a.play(p, 0, 1)
	}
	if a.stepVar(0x0B59, 0x19E9) == true {
		t.Fatal("captured before the player stood on the point")
	}
	for waited := 0.0; !a.m.over(); waited += 0.1 {
		if waited > 90 {
			t.Fatalf("not over: captured %v", a.stepVar(0x0B59, 0x19E9))
		}
		p.mover.Relocate([3]float64{-86.46647, 5, 21.943089}) // in the point's area (the bench has no floor there)
		a.play(p, 0, 0.1)
	}
	if a.stepVar(0x0B59, 0x19E9) != true {
		t.Fatal("the match ended without the capture")
	}
	// user decision 2026-11-03: the graph's own end gives the Tutorial done and no match result, cards or summary
	if results := a.m.Results(); len(results) != 1 || !results[0].Tutorial {
		t.Fatalf("the results at the end: %+v, want the Tutorial done", results)
	}
	for _, m := range a.boxes[p].sent {
		if m.id == messages.PostGameCardsID || m.id == messages.MatchSummaryID || m.id == messages.HeroSummaryID {
			t.Errorf("the Tutorial's end sent %d", m.id)
		}
	}
}

// Tactical Visor stays locked into the ability step: 0xB40 holds TutorialDisableUlt (0x18E7, n119) and the charge (0x156) at 0
// (n169) until 0xB58 sends 0x575 (n208, the charge let go), 0x576 (n531, the lock let go) and 0x57B (n665, the charge set to its
// most, 0xB40 n304).
func TestTheTutorialsVisorIsLockedUntilTheAbilityStepGivesIt(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	a.play(p, 0, 3)
	value := func(id int) expr.Value {
		if v := p.bodyScript.Comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	if value(0x18E7) != true || expr.Float(value(0x156)) != 0 {
		t.Fatalf("at the step's start: lock %v, charge %v", value(0x18E7), value(0x156))
	}
	for _, m := range []uint64{guidname.MessageTutorialChargeReleased, guidname.MessageTutorialLockReleased, guidname.MessageTutorialChargeFull} {
		p.bodyScript.Comp.SendMessage(m, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
		a.play(p, 0, 0.5)
	}
	if value(0x18E7) == true || expr.Float(value(0x156)) <= 0 {
		t.Fatalf("once the step gave it: lock %v, charge %v", value(0x18E7), value(0x156))
	}
}

// sentToOwner reports whether the plays kept for the body's own client name a client message node of the graph (its uid).
func sentToOwner(plays []runtime.Play, comp *runtime.Component, graph, uid int) bool {
	for _, play := range plays {
		if inst := comp.Instance(play.Instance); inst != nil && inst.Graph.Index == graph && play.Node.UID == uid {
			return true
		}
	}
	return false
}

// When the ability step shows an ability's HUD icon (it lets go of the mode's 0x171C, 0x171D or 0x171E), the ability's graph
// sends its client message for the body's HUD graph 0x1CF to highlight the icon: Sprint's 8A3 (0x255 n28, uid 116), Biotic
// Field's 58B (0x257, uid 48), Helix's 8A2 (0x254 n706, uid 341). The node has a remote index and is no client-only one, so the
// own client takes it from the RM item of its owner frame.
func TestTheTutorialsAbilityIconsAreHighlightedOnTheOwnClientWhenShown(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	comp := p.bodyScript.Comp
	var kept []runtime.Play
	for waited := 0.0; !presenterOn(p, 0x255, 114); waited += 0.1 {
		if waited > 10 {
			t.Fatal("the step did not show Sprint's icon")
		}
		a.play(p, 0, 0.1)
		kept = append(kept, comp.TakeOwnerPlays()...)
	}
	if !sentToOwner(kept, comp, 0x255, 116) {
		t.Fatal("Sprint's highlight (8A3) is not kept for the player's own client")
	}
	for _, c := range []struct{ modeVar, graph, uid int }{{0x171D, 0x257, 48}, {0x171E, 0x254, 341}} {
		a.m.mode.Comp.Set(c.modeVar, false) // as the step does when it introduces the ability
		a.play(p, 0, 0.5)
		if !sentToOwner(comp.TakeOwnerPlays(), comp, c.graph, c.uid) {
			t.Errorf("graph %04X's highlight is not kept for the player's own client", c.graph)
		}
	}
}

// 0xB58's sprint lesson, as the graph has it: line 520 (n11) and, from its start, the wait for the player's IsSprinting (n31: its
// begin sets 0x18BF, n44, and 1.5 s later 0x1A93, n50). When the line ends, n61 lets the step on when the player stands in the
// sprint area (his 0x1CEB, which 0xB40 n597 to n609 holds while the area's marker, tagged 0x2DF, is within 5 m) or has sprinted,
// once Athena is quiet; else it shows the area and sends 0x60C (n1563). n72 then waits for the sprint itself (0x18BF), saying 521
// and on (n1428) until then; n91 for 0x1A93. So the area alone does not end the lesson; a sprint anywhere does.
func TestTheTutorialsSprintAreaLetsTheStepOnButTheSprintEndsIt(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	var area [3]float64
	for _, o := range a.m.deps.Objects.Markers(a.m.maps.MapGUID, a.m.maps.ModeGUID) {
		if o.Placeable == sprintAreaMarker {
			area = o.Position
		}
	}
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	stateOn := func(uid int) bool {
		for _, s := range a.stepInstance(0xB58).States() {
			if s.Active && s.Node.UID == uid {
				return true
			}
		}
		return false
	}
	for waited := 0.0; !stateOn(427); waited += 0.1 { // n1579, the area's cosmetic: the player is away and has not sprinted
		if waited > 10 {
			t.Fatal("the step did not show the sprint area")
		}
		a.play(p, 0, 0.1)
	}
	for waited := 0.0; !stateOn(199); waited += 0.1 { // n72: past the area gate
		if waited > 10 {
			t.Fatal("standing in the sprint area did not let the step on")
		}
		p.mover.Relocate(area)
		a.play(p, 0, 0.1)
	}
	a.play(p, 0, 3)
	if a.stepVar(0xB58, sprintedAgain) == true || !stateOn(199) {
		t.Fatal("the lesson ended without a sprint")
	}
	p.bodyScript.Comp.Set(isSprinting, true) // as Sprint's 0x255 n202 holds it
	a.play(p, 0, 2)
	p.bodyScript.Comp.Set(isSprinting, false)
	for waited := 0.0; a.stepVar(0xB58, sprintedAgain) != true; waited += 0.5 {
		if waited > 10 {
			t.Fatal("the sprint did not end the lesson")
		}
		a.play(p, 0, 0.5)
	}
}

// Athena's 125 (0xB58 n1272) reaches the player's client as a hit does: component 51's health (the hit screen's and the HUD's)
// and 25000, from the body itself, with what was taken; then her heal back.
func TestTheTutorialsBioticFieldDamageIsToldToThePlayersClient(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	box := a.boxes[p]
	box.sent = nil
	if !a.m.combat.ScriptHealth(p.body, -bioticFieldDamage) {
		t.Fatal("the player's body took no script damage")
	}
	var taken jamcodec.Message
	for _, m := range box.sent {
		if m.id == combat.TakenNotice {
			taken = m.value
		}
	}
	if taken == nil {
		t.Fatal("the player's client was told nothing of the damage")
	}
	if got, _ := taken["+0xC0"].(float64); got != bioticFieldDamage {
		t.Fatalf("25000 tells %v taken, want %v", got, bioticFieldDamage)
	}
	if from, _ := taken["+0x7C"].(jamcodec.Message); from["+0x0"] != uint64(p.body) {
		t.Fatalf("25000's source %v, want the body itself", from)
	}
	now, most, _ := a.m.combat.PoolsOf(p.body)
	if now[0] != most[0]-bioticFieldDamage {
		t.Fatalf("health %v of %v after the damage", now[0], most[0])
	}
	a.m.combat.ScriptHealth(p.body, bioticFieldDamage)
	if now, _, _ = a.m.combat.PoolsOf(p.body); now[0] != most[0] {
		t.Fatalf("health %v of %v after the heal", now[0], most[0])
	}
}

// spoken is the place in the client's messages of the first voice line of the stimulus, by anyone; -1 for none.
func (o *testBox) spoken(stimulus uint64) int {
	for i, m := range o.sent {
		if m.id == messages.VoiceLineID && m.value["+0x88"] == stimulus {
			return i
		}
	}
	return -1
}

// The sprint lesson in retail's order, on a floor as the map's hall has it (its top at y 5, where the area's marker lies 2.5 cm
// under it): Athena asks the player to go to the highlighted area (520, then 5B3), he WALKS in without sprinting, the step goes
// on (n61) and only then she teaches Sprint (521, n1428). The body's search for the marker (0xB40 n597) asks for a clear line from
// 1.5 m over his feet, which the floor cut short of the marker's point; it failed live and passed on the floorless bench.
func TestTheTutorialsSprintAreaIsReachedByWalkingOnTheHallsFloor(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision = stageLibrary(t, game, block{-70, -28, 4, 5, -6, 24}) // the hall's floor
	})
	p := a.join(1, "A", 1)
	a.spawn(p)
	a.play(p, 0, 3)
	var area [3]float64
	for _, o := range a.m.deps.Objects.Markers(a.m.maps.MapGUID, a.m.maps.ModeGUID) {
		if o.Placeable == sprintAreaMarker {
			area = o.Position
		}
	}
	a.handOver(p) // the step is started by its number: the intro's lock is lifted as 0xB55 and 0xB56 lift it
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	stateOn := func(uid int) bool {
		for _, s := range a.stepInstance(0xB58).States() {
			if s.Active && s.Node.UID == uid {
				return true
			}
		}
		return false
	}
	a.play(p, 0, 8) // the lines that send him there, and the area's light (n1579)
	box := a.boxes[p]
	if !stateOn(427) || box.spoken(guidname.VoiceTutorialSprintBegin) < 0 || box.spoken(guidname.VoiceTutorialGoToCenter) < 0 {
		t.Fatal("the step did not send the player to the highlighted area")
	}
	p.mover.Relocate([3]float64{area[0], 5.05, area[2] - 8}) // on the floor, 8 m short of the area
	a.play(p, 0, 0.5)
	if box.spoken(guidname.VoiceTutorialSprintTry) >= 0 {
		t.Fatal("Sprint was taught before the player reached the area")
	}
	walked := len(box.sent)
	for steps := 0; !stateOn(199); steps++ { // n72: past the area
		if steps > 600 {
			t.Fatalf("walking to the area did not let the step on (at %v, the area at %v)", p.mover.Position, area)
		}
		a.holdForward(p, 0, 1) // forward, no sprint
	}
	a.play(p, 0, 6)
	if at := box.spoken(guidname.VoiceTutorialSprintTry); at < walked {
		t.Fatalf("Sprint was not taught once the player reached the area (line 521 at %d, the walk from %d)", at, walked)
	}
	if a.stepVar(0xB58, sprinted) == true {
		t.Fatal("the walk counted as a sprint")
	}
}

// The tutorial's point (placeable 121) runs the point graph 0xE8E and the phase-end graph 0xF4C. The clients must have it and its
// statescript, as a Control point's: the client-only part of 0xE8E draws the point's outline and effects and shows the capture
// meter (screen 153) from the point's synced state (the stage 0xE8E pos 198 that 0x79E starts, the bodies on it 0x266C/0x266D,
// the capturing team 0x62, the owner 0x63, the progress 0x268A, capturing 0x2694). The phase-end graph had kept it from the clients
// entirely: no create, no statescript, so no outline and no meter.
func TestTheTutorialsPointAndItsCaptureReachTheClient(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBench(t, game)
	p := a.join(1, "A", 1)
	a.spawn(p)
	const point = 0x80000079
	var body *objectBody
	for _, b := range a.m.bodies {
		if b.Entity() == point {
			body = b
		}
	}
	if body == nil {
		t.Fatal("the point's statescript is not sent to the clients")
	}
	a.play(p, 0, 2)
	if !a.boxes[p].shows(point) {
		t.Fatal("the client was not given the point")
	}
	snapshot := func() (stage bool, vars map[int]expr.Value) {
		snap := a.m.combat.Observers().SnapshotOf(body)
		vars = map[int]expr.Value{}
		for _, entry := range snap.Vars.Flat() {
			k, v := entry.Key, entry.Value
			if k[0] == 0 {
				vars[k[1]] = v.Value
			}
		}
		for _, entry := range snap.States.Flat() {
			k, s := entry.Key, entry.Value
			stage = stage || (snap.Instances[k[0]].Graph == 0xE8E && s.Class == stuname.STUStatescriptStateClientOnlyController && s.Active)
		}
		return stage, vars
	}
	a.m.mode.Comp.Set(tutorialPhaseVar, 5)
	a.play(p, 0, 3)
	for waited := 0.0; a.stepVar(0x0B59, 0x19F6) != true; waited++ {
		if waited > 20 {
			t.Fatal("the step did not see the player reach the area by the point")
		}
		p.mover.Relocate([3]float64{-74.333496, 5, 4.5756884}) // the marker tagged 0x2AC
		a.play(p, 0, 1)
	}
	stage, vars := snapshot()
	if !stage || expr.Int(vars[0x63]) != 0 {
		t.Fatalf("the point is not shown as the other team's objective: stage %v, owner %v", stage, vars[0x63])
	}
	var progress []float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 10; j++ {
			p.mover.Relocate([3]float64{-86.46647, 5, 21.943089}) // in the point's area (the bench has no floor there)
			a.play(p, 0, 0.1)
		}
		_, vars = snapshot()
		sent, _ := a.m.combat.Observers().SnapshotOf(body).Vars.Get(driver.VarKey{0, 0x268A})
		if len(sent.Bindings) != 1 {
			t.Fatalf("the capture's progress goes to the client as %+v, not bound to its chase", sent)
		}
		progress = append(progress, expr.Float(body.Script().Comp.EntityVar(0x268A, false).Value()))
		if vars[0x2694] != true || expr.Int(vars[0x62]) != 1 {
			t.Fatalf("the point is not shown being captured by the player's team: capturing %v, team %v", vars[0x2694], vars[0x62])
		}
	}
	if !(0 < progress[0] && progress[0] < progress[1] && progress[1] < progress[2]) {
		t.Fatalf("the capture's progress %v does not rise", progress)
	}
}
