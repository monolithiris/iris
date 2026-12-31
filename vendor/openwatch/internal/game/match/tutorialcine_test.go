// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/jamcodec"
)

// Athena's tutorial lines have no fixed key: the announcer's set gives one, and its length for the mode graph's VoiceLine
// state, and the line goes to every client as 27500 from the game mode entity.
func TestAthenasTutorialLineIsDrawnFromTheAnnouncersSetWithItsLength(t *testing.T) {
	t.Parallel()
	s := wheelScene(t)
	seconds, said := s.a.m.speakFor(nodes.Speech{Speaker: GameModeEntity, Stimulus: guidname.VoiceTutorialAthenaHello})
	if !said || seconds != 3.542 {
		t.Fatalf("said %v for %v s, want a line of 3.542 s", said, seconds)
	}
	for _, p := range s.order {
		var last jamcodec.Message
		for _, m := range s.a.boxes[p].sent {
			if m.id == messages.VoiceLineID {
				last = m.value
			}
		}
		if last == nil {
			t.Errorf("%s's client got no line", p.name)
			continue
		}
		if key := jamcodec.UintAt(last, "+0x90"); key != guidname.VoiceLineAthenaHello {
			t.Errorf("%s got key %016X, want Athena's 0x0760000000007A86", p.name, key)
		}
		if speaker := uint32(jamcodec.UintAt(jamcodec.MessageAt(last, "+0x78"), "+0x0")); speaker != GameModeEntity {
			t.Errorf("%s got speaker %08X", p.name, speaker)
		}
	}
	// A fixed key has its length too: "Five" (0x57) is 0.862 s.
	if seconds, said := s.a.m.speakFor(nodes.Speech{Speaker: GameModeEntity, Stimulus: 0x57}); !said || seconds != 0.862 {
		t.Errorf("Five: said %v for %v s, want 0.862 s", said, seconds)
	}
}

// A made entity speaks with its definition's set: the tutorial's guide (0x350B, a copy of Tracer's body) says her line of the
// step graph 0xB55 pos 86 (0x5B8, 0.870 s) to every client that has it.
func TestTheTutorialsGuideSpeaksWithItsHerosSet(t *testing.T) {
	t.Parallel()
	s := wheelScene(t)
	maker := s.order[0]
	guide, ok := s.a.m.madeSet().MakeEntity(nodes.Making{Maker: maker.body, Definition: guidname.EntityTutorialGuide})
	if !ok {
		t.Fatal("the guide was not made")
	}
	s.a.run(0.1) // its create reaches the clients first
	seconds, said := s.a.m.speakFor(nodes.Speech{Speaker: guide, Stimulus: guidname.VoiceTutorialGuideWaitForMe})
	if !said || seconds != 0.87 {
		t.Fatalf("said %v for %v s, want a line of 0.870 s", said, seconds)
	}
	for _, p := range s.order {
		got := 0
		for _, m := range s.a.boxes[p].sent {
			if m.id == messages.VoiceLineID && uint32(jamcodec.UintAt(jamcodec.MessageAt(m.value, "+0x78"), "+0x0")) == guide {
				got++
			}
		}
		if got != 1 {
			t.Errorf("%s's client got %d lines of the guide, want 1", p.name, got)
		}
	}
}

// The mode entity's entities go to the clients, its lists stay out: the tutorial's client-only nodes send to the player the mode
// keeps in 0xC6B.
func TestTheModeEntityKeepsItsEntitiesForTheClients(t *testing.T) {
	t.Parallel()
	snap := &driver.Snapshot{Instances: map[int]driver.InstanceInfo{}, Vars: driver.TableOf(driver.Table[driver.VarKey, driver.SnapVar]{
		{Key: driver.VarKey{0, 0xC6B}, Value: driver.SnapVar{Value: expr.Entity{ID: 0x0B000001}}},
		{Key: driver.VarKey{0, 0x16D4}, Value: driver.SnapVar{Value: expr.Array{expr.Entity{ID: 1}, expr.Entity{ID: 2}}}},
	})}
	modeAdjust(snap)
	if _, kept := snap.Vars.Get(driver.VarKey{0, 0xC6B}); !kept {
		t.Error("the player entity 0xC6B was left out")
	}
	if _, kept := snap.Vars.Get(driver.VarKey{0, 0x16D4}); kept {
		t.Error("a list was kept")
	}
}

// The tutorial's intro cutscene on the player's body: 0xB41 plays 0xB40 there (its n1) and 0xB55 sends it 0x604, which turns on
// the intro animation (pos 86, alias 0x457, 13.5 s in Soldier: 76's own set) and under it the animated camera (pos 100); 13.2 s
// on the fade (pos 109) begins, the camera ends with the animation, giving the view back, and the fade ends after its length.
func TestTheTutorialIntroCutsceneRunsOnThePlayersBodyAndEnds(t *testing.T) {
	t.Parallel()
	const soldier, playerGraph, cutscene = guidname.HeroSoldier76, 0x0B40, guidname.MessageTutorialCutscene
	const intro, camera, fade = 86, 100, 109
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", soldier, 0})
	alpha := s.order[0]
	still := actor{alpha, steady(input{})}
	s.drive(0.5, still)
	comp := alpha.bodyScript.Comp
	inst := comp.Launch(runtime.Launch{Graph: s.a.m.deps.Graphs.Graph(playerGraph), Sender: GameModeEntity})
	if inst == nil {
		t.Fatal("0xB40 was not launched on the body")
	}
	s.drive(0.3, still)
	comp.SendMessage(cutscene, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	on := func(pos int) bool {
		for _, st := range inst.States() {
			if st.Node.Pos == pos {
				return st.Active
			}
		}
		return false
	}
	s.drive(1, still)
	if !on(intro) || !on(camera) || on(fade) {
		t.Fatalf("1 s in: intro %v, camera %v, fade %v; want the intro and its camera", on(intro), on(camera), on(fade))
	}
	s.drive(12.4, still)
	if !on(camera) || !on(fade) {
		t.Errorf("13.4 s in: camera %v, fade %v; want both", on(camera), on(fade))
	}
	s.drive(0.3, still)
	if on(intro) || on(camera) {
		t.Errorf("13.7 s in: intro %v, camera %v; want the view given back", on(intro), on(camera))
	}
	// The fade lasts its 0.3 s in, 0.6 s black and 0.3 s out, then ends itself as the client's does; kept on, it began again
	// on the client with every frame and the screen flashed black.
	s.drive(0.9, still)
	if on(fade) {
		t.Error("14.6 s in: the fade is still on, want it over 1.2 s after it began")
	}
}

// The door behind the tutorial's spawn (placeable 207, graph 0x42, opening on objective 10 and shutting on 11) opens for the
// intro's camera and shuts again: 0xB55's own start, in the frame 0xB41 begins step 1 (n12, n68), broadcasts 0x71 with 0x55 = 10
// after 3 s and 11 nine seconds on (pos 772, 781), and the door's DoorState (0x192) follows (pos 198, 188). Its closing
// animation (pos 3, alias 0x15) lasts the placeable's ClosingDuration, 5 s, so the door is shut 17 s in, after the intro's camera
// (13.5 s, its fade black from 13.5 s): the graphs' own timing, which the live log of 2026-10-20 20:14 matched to the second.
func TestTheTutorialsSpawnDoorOpensForTheIntroAndShuts(t *testing.T) {
	t.Parallel()
	const doorState, closing, camera = 0x192, 3, 100
	// tu16 (coordinator's decision): the times are measured from phase 1's start, stepped from the map's load. Our body frames
	// run without commands, so phase 1 starts 0.752 s after the load, inside tutorialBench's spawn second (main's body frames
	// wait for the first command, so its phase 1 started on the first play): from the end of that second the times read 0.25 s
	// early although the graphs' own timing from phase 1 is the same.
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{1, 0})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBenchWith(t, game, func(d *Deps) {})
	p := a.join(1, "A", 0)
	a.m.MapLoaded(p, a.now)
	var door *mapobjs.Runner
	for _, e := range a.m.objects.All() {
		if r := a.m.objects.Runner(e); r != nil && r.Placeable == 207 {
			door = r
		}
	}
	if door == nil {
		t.Fatal("the tutorial's spawn door 207 runs no graph")
	}
	var root *runtime.Instance
	for _, inst := range door.Roots {
		if inst.Graph.Index == swingDoor {
			root = inst
		}
	}
	state := func() int { return expr.Int(root.FindVar(expr.InstanceScope, doorState, false).Value()) }
	on := func(inst *runtime.Instance, pos int) *runtime.State {
		for _, s := range inst.States() {
			if s.Node.Pos == pos && s.Active {
				return s
			}
		}
		return nil
	}
	start := -1.0
	opened, shut, cameraOff := -1.0, -1.0, -1.0
	for ticks := 0; ticks < 21*62; ticks++ {
		if p.lastCommand != nil {
			a.play(p, 0, 0.016)
		} else {
			a.run(0.016)
		}
		if start < 0 {
			if a.phase() != 1 {
				continue
			}
			start = a.m.now
		}
		at := a.m.now - start
		if opened < 0 && state() == 1 {
			opened = at
		}
		if opened >= 0 && shut < 0 && state() == 0 {
			shut = at
			anim := on(root, closing)
			if anim == nil {
				t.Fatal("the door shut with no closing animation")
			}
			if d := expr.Float(anim.Evaluate(anim.Field(stuname.M_playOverDuration), false)); d != 5 {
				t.Errorf("the closing animation lasts %v s, want the placeable's ClosingDuration 5", d)
			}
		}
		if intro := p.bodyScript.Comp.Running(0x0B40); cameraOff < 0 && at > 1 && intro != nil && on(intro, camera) == nil {
			cameraOff = at
		}
	}
	near := func(got, want float64) bool { return got > want-0.1 && got < want+0.1 }
	if !near(opened, 3) || !near(shut, 12) || !near(cameraOff, 13.6) {
		t.Errorf("into step 1: the door opened at %.2f s and shut at %.2f s, the camera ended at %.2f s; want 3, 12 and 13.6",
			opened, shut, cameraOff)
	}
}

// Every voice line the tutorial's step graphs play (0xB55 to 0xB59) has a line in the set of who says it: the mode entity's
// (the announcer's set, for a state with no target or its own owner, and, as no body's set holds them, for the lines it names
// the match's bodies for), the guide's (0x350B, Tracer's set, for the ones that name it in 0x16D4); all but 0xB56 pos 84's
// 0x4C9, which asks the mode entity for a line only the guide's set holds. That one is said by nobody, and no 27500 goes.
func TestEveryTutorialVoiceLineHasALineOfItsSpeaker(t *testing.T) {
	t.Parallel()
	const guideVar, guide, soldierBody = 0x16D4, guidname.EntityTutorialGuide, guidname.EntitySoldier76
	d := testDeps(t)
	answers := func(body, stimulus uint64) bool {
		set, ok := d.Comms.SetOf(body)
		return ok && d.Comms.Answers(set, stimulus)
	}
	unsaid := map[uint64]bool{}
	for _, index := range []int{0x0B55, 0x0B56, 0x0B57, 0x0B58, 0x0B59} {
		for _, node := range d.Graphs.Graph(index).Nodes {
			if node.Class != stuname.STUStatescriptStateVoiceStimulus || node.ClientOnly {
				continue
			}
			stimulus := data.GUID(data.Obj(node.Fields["m_stimulus"])["m_voiceStimulus"])
			targets := data.Obj(node.Fields["m_targets"])
			said := answers(guidname.EntityGameMode, stimulus)
			switch class, _ := targets["$"].(string); {
			case class == "STUConfigVarDynamic" && data.Int(targets["m_identifier"]) == guideVar:
				said = answers(guide, stimulus)
			case class == stuname.STUConfigVarGameParticipantsBodyList:
				said = said || answers(soldierBody, stimulus)
			}
			if !said {
				unsaid[stimulus] = true
				t.Logf("%04X pos %d: stimulus %016X has no line of its speaker", index, node.Pos, stimulus)
			}
		}
	}
	if len(unsaid) != 1 || !unsaid[guidname.VoiceTutorialGuideNotMoved] {
		t.Errorf("the lines no speaker has: %v, want 0x4C9 alone", unsaid)
	}
	s := wheelScene(t)
	before := len(s.a.boxes[s.order[0]].sent)
	if seconds, said := s.a.m.speakFor(nodes.Speech{Speaker: GameModeEntity, Stimulus: guidname.VoiceTutorialGuideNotMoved}); said || seconds != 0 {
		t.Errorf("the mode entity said 0x4C9 for %v s", seconds)
	}
	for _, m := range s.a.boxes[s.order[0]].sent[before:] {
		if m.id == messages.VoiceLineID {
			t.Error("a 27500 went for a line nobody has")
		}
	}
}

// The player has no control through the tutorial's intro: its player graph clamps the throttles and the jump and crouch intents
// to 0 (0xB40 pos 14, the clamp mod STUStatescriptStateMovementModOp_Clamp_Float on indexes 17 to 21) and holds the view (pos 94) until the first step hands
// them over with 0x420 at the begin of Athena's 0x4AD (0xB55 pos 149, 0xB40 pos 174). A player holding forward and turning
// neither moves nor turns until then, and moves after.
func TestTheTutorialPlayerCannotMoveUntilAthenaHandsOverControl(t *testing.T) {
	t.Parallel()
	const lock = 14
	a, p := tutorialBench(t)
	aim := 0 // the yaw the commands ask for
	walk := func(seconds float64) {
		frame := uint32(200000)
		if p.lastCommand != nil {
			frame = p.lastCommand.Frame
		}
		for i := 0; i < int(seconds/0.016); i++ {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Forward: 127, Yaw: aim, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
	}
	locked := func() bool {
		if intro := p.bodyScript.Comp.Running(0x0B40); intro != nil {
			for _, s := range intro.States() {
				if s.Node.Pos == lock && s.Active {
					return true
				}
			}
		}
		return false
	}
	walk(1)
	if !locked() {
		t.Fatal("the intro's movement lock is not on")
	}
	start, yaw := p.mover.Position, p.mover.Yaw
	aim = yaw + 8000 // turned away while the view is held
	waited := 0.0
	for ; locked() && waited < 60; waited += 0.5 {
		walk(0.5)
		if moved := math.Hypot(p.mover.Position[0]-start[0], p.mover.Position[2]-start[2]); locked() && moved > 0.01 {
			t.Fatalf("%.1f s into the intro the player holding forward moved %.2f m", waited, moved)
		}
		if locked() && p.mover.Yaw != yaw {
			t.Fatalf("%.1f s into the intro the view turned from %d to %d", waited, yaw, p.mover.Yaw)
		}
	}
	if locked() {
		t.Fatal("control was not handed over in 60 s")
	}
	if waited < 25 {
		t.Errorf("control came back %.1f s in, want after Athena's 0x4AD (about 30 s)", waited)
	}
	from := p.mover.Position
	walk(1)
	if moved := math.Hypot(p.mover.Position[0]-from[0], p.mover.Position[2]-from[2]); moved < 1 {
		t.Errorf("after the handover the player holding forward moved %.2f m in 1 s", moved)
	}
	if p.mover.Yaw == yaw {
		t.Error("after the handover the view does not turn")
	}
}

// handOver gives the player control as the tutorial's first two steps do, for a test that starts a later step by its number: the
// intro's lock on the player's body (0xB40 pos 14 and 94) ends at 0x420 (pos 174), which only 0xB55 (pos 149, as Athena's 0x4AD
// begins) and 0xB56 (pos 965, at its start) send; every start of the player graph sends 0x1DC, which puts the tutorial back to
// step 1 (0xB41 pos 12 to 40), so the game itself never reaches a later step with the lock still on.
func (a *bench) handOver(p *Player) {
	p.bodyScript.Comp.SendMessage(guidname.MessageTutorialIntroUnlock, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	a.run(0.1)
}

// No path of the game leaves the player locked: the player graph played afresh on the body at a later step (a body made again)
// locks it again and sends 0x1DC, the tutorial goes back to step 1, and its 0xB55 hands control over again.
func TestTheIntroLockIsAlwaysLiftedWhenThePlayerGraphStartsAgain(t *testing.T) {
	t.Parallel()
	const lock = 14
	a, p := tutorialBench(t)
	a.handOver(p)
	a.m.mode.Comp.Set(tutorialPhaseVar, 3)
	a.play(p, 0, 2)
	p.bodyScript.Comp.Launch(runtime.Launch{Graph: a.m.deps.Graphs.Graph(0x0B40), Policy: runtime.LaunchRestart, Sender: GameModeEntity})
	locked := func() bool {
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x0B40 || inst.Stopped {
				continue
			}
			for _, s := range inst.States() {
				if s.Node.Pos == lock && s.Active {
					return true
				}
			}
		}
		return false
	}
	a.play(p, 0, 1)
	if !locked() || a.phase() != 1 {
		t.Fatalf("the player graph started again: locked %v at step %d, want locked at step 1", locked(), a.phase())
	}
	for waited := 0.0; locked(); waited += 1 {
		if waited > 60 {
			t.Fatal("the lock was not lifted in 60 s")
		}
		a.play(p, 0, 1)
	}
}
