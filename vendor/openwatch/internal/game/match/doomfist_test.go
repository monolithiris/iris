// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"slices"
	"strconv"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/catalog"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/path"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Doomfist's checks, after glorp-1.74's gameserver/match/doomfist_test.go.
const (
	doomUppercut  = 0x08 // Rising Uppercut (graph 3544)
	doomSlam      = 0x10 // Seismic Slam (graph 2855)
	doomPunch     = 0x02 // Rocket Punch (graph 3334)
	doomUltimate  = 0x20 // Meteor Strike (graph 3153)
	doomHandCanon = 0x01
)

// doomVersus is Doomfist (team 0) and a Reaper (team 1) standing where offset says from him (yaw 0: along +z), on the
// test stage's floor (his slam casts against the map) with the blocks.
func doomVersus(t *testing.T, offset [3]float64, blocks ...block) (a *bench, doom, other *Player) {
	return doomVersusOn(t, offset, func(game catalog.GameMap) *collision.Library { return stageLibrary(t, game, blocks...) })
}

// doomVersusOn is doomVersus on the stage the library makes.
func doomVersusOn(t *testing.T, offset [3]float64, library func(catalog.GameMap) *collision.Library) (a *bench, doom, other *Player) {
	return doomAgainst(t, guidname.HeroReaper, offset, library)
}

// doomAgainst is doomVersusOn with the target playing hero.
func doomAgainst(t *testing.T, hero uint64, offset [3]float64, library func(catalog.GameMap) *collision.Library) (a *bench, doom, other *Player) {
	game := practice([2]int{1, 1})
	a = newBenchWith(t, game, func(d *Deps) { d.Collision = library(game) })
	doom = a.join(1, "Doom", 0)
	other = a.join(2, "Target", 1)
	a.spawn(doom)
	a.spawn(other)
	a.pick(doom, guidname.HeroDoomfist)
	a.pick(other, hero)
	a.run(1)
	outOfSpawnRoom(doom) // port: main runs the Practice Range's rooms (0xC8E), whose heal and enemy damage glorp-doom's stage lacked
	here := doom.mover.Position
	other.mover.Relocate([3]float64{here[0] + offset[0], here[1] + offset[1], here[2] + offset[2]})
	a.run(0.2)
	return a, doom, other
}

// press sends ticks of commands with buttons held for the first held ticks, the view at yaw and pitch.
func (a *bench) press(p *Player, buttons, held, ticks, yaw, pitch int) {
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < ticks; i++ {
		b := 0
		if i < held {
			b = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// The VoiceLine class (nodes.voiceLine) on his kill line, 0D06 n110 (state 58, stimulus 0x83F), with the world saying
// the line for 1.14 s: a test of the class on his node, not of the match; the test sends Eliminated with 0x355 (#7287,
// which n105 reads for 0x2C26) itself (the match's is TestDoomfistsKillsTellHimEliminated). The state asks 0.75 s
// (m_preWait) after its begin, in the late pass; the said line's timer (at 0 ms) follows m_onStartVoicePlug, n109 (an
// ArrayClear of #1839), at the next frame's start; the state ends once the line and its tail (m_wait, 0 s) are over
// since the ask. n110 names no m_out_TotalDuration (null in the data), so the length is written nowhere.
func TestDoomfistsKillLineWaitsThreeQuartersOfASecond(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	script := doom.bodyScript
	line := stateOn(script.Comp, 0xD06, 58)
	if line == nil {
		t.Fatal("no 0D06 on his body")
	}
	if line.Node.Fields["m_out_TotalDuration"] != nil {
		t.Fatal("0D06 n110 names an m_out_TotalDuration now: check that it gets the length and the tail")
	}
	const length = 1.14
	asked, plugged := -1, -1
	speak := script.World.Speech
	script.World.Speech = func(s nodes.Speech) (float64, bool) {
		if s.Stimulus != guidname.VoiceRocketPunchSuccessful {
			if speak == nil {
				return 0, false
			}
			return speak(s)
		}
		if asked < 0 {
			asked = script.Comp.Frame
		}
		return length, true
	}
	ran := script.Comp.Ran
	script.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == 0xD06 && node.Pos == 109 && plugged < 0 {
			plugged = script.Comp.Frame
		}
		if ran != nil {
			ran(inst, node)
		}
	}
	a.press(doom, 0, 0, 2, 0, 0) // his commands' frames from here on, with no jump between them
	script.Comp.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: map[int]expr.Value{
		0x15: expr.Entity{ID: other.body}, 0x91: true, 0x355: expr.Array{expr.Asset{GUID: guidname.IdentifierRocketPunchTag}},
	}}, doom.body)
	a.press(doom, 0, 0, 1, 0, 0) // the message's entry runs in this frame's updates
	if !line.Active {
		t.Fatal("the kill line did not begin")
	}
	begun, ended := script.Comp.Frame, -1
	for range 400 {
		a.press(doom, 0, 0, 1, 0, 0)
		if !line.Active && ended < 0 {
			ended = script.Comp.Frame
		}
	}
	// begun in a frame's updates, on its clock, the first late pass 750 ms or more after it is the 47th frame's (752 ms);
	// 1.14 s after the ask is the 72nd frame's late pass (1152 ms), whose finish ends the state at the next frame's start
	if asked-begun != 47 {
		t.Errorf("asked %d frames after the begin, want 47", asked-begun)
	}
	if plugged-asked != 1 {
		t.Errorf("m_onStartVoicePlug's n109 ran %d frames after the ask, want 1", plugged-asked)
	}
	if want := int(math.Ceil(length*1000/16)) + 1; ended-asked != want {
		t.Errorf("the line ended %d frames after the ask, want %d (its length and tail)", ended-asked, want)
	}
}

func TestDoomfistsUppercutHurtsWhatItHitsOnce(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 2})
	before := pr109HealthOf(a, other)
	a.press(doom, doomUppercut, 3, 120, 0, 0)
	if lost := before - pr109HealthOf(a, other); lost <= 0 || lost > 100 {
		t.Fatalf("the uppercut took %v, want one hit", lost)
	}
}

func TestDoomfistsRocketPunchHurtsWhatItHitsOnce(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 1}) // inside the hit's 1.25 m (+ #7726 * #9339)
	before := pr109HealthOf(a, other)
	a.pressVersus(doom, other, doomPunch, 30, 150)
	if lost := before - pr109HealthOf(a, other); lost <= 0 || lost > 150 {
		t.Fatalf("the punch took %v, want one hit", lost)
	}
}

func TestDoomfistsMeteorStrikeHurtsWhatIsNearTheLanding(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{4, 0, 0})
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	before := pr109HealthOf(a, other)
	a.press(doom, 0, 0, 5, 0, 0)
	a.press(doom, doomUltimate, 5, 300, 0, 0)
	a.press(doom, doomHandCanon, 2, 400, 0, 0) // fire lands it early
	if lost := before - pr109HealthOf(a, other); lost <= 0 {
		t.Fatalf("the meteor took %v", lost)
	}
}

// Meteor Strike's notice (graph 0C51 node 156: message 0x0BB to STUConfigVarSeenByEntitiesList's everyone but him, with his team) reaches
// graph 01CA on the other bodies: an ally waits 2 s for his line about the ultimate (node 238, state 42; Hanzo has one
// about Doomfist's), an enemy waits 0.5 s for its criteria (node 24, state 3).
func TestDoomfistsMeteorStrikeNoticeReachesAlliesAndEnemies(t *testing.T) {
	const hanzo, noticeGraph, allyWait, enemyWait = guidname.HeroHanzo, 0x01CA, 42, 3
	a := newBench(t, practice([2]int{2, 1}))
	doom, ally, enemy := a.join(1, "Doom", 0), a.join(2, "Ally", 0), a.join(3, "Enemy", 1)
	for _, p := range []*Player{doom, ally, enemy} {
		a.spawn(p)
	}
	a.pick(doom, guidname.HeroDoomfist)
	a.pick(ally, hanzo)
	a.pick(enemy, guidname.HeroReaper)
	a.run(1)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	allyHeard, enemyHeard, selfHeard := false, false, false
	frame := uint32(200000)
	for i := 0; i < 120; i++ {
		frame++
		for _, p := range []*Player{doom, ally, enemy} {
			buttons := 0
			if p == doom {
				buttons = doomUltimate
			}
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		}
		a.run(0.016)
		on := func(p *Player, index int) bool {
			s := stateOn(p.bodyScript.Comp, noticeGraph, index)
			return s != nil && s.Active
		}
		allyHeard = allyHeard || on(ally, allyWait)
		enemyHeard = enemyHeard || on(enemy, enemyWait)
		selfHeard = selfHeard || on(doom, allyWait)
	}
	if !allyHeard || !enemyHeard || selfHeard {
		t.Fatalf("the notice: ally %v enemy %v Doomfist himself %v, want true true false", allyHeard, enemyHeard, selfHeard)
	}
}

// Meteor Strike's aim moves his body as a column (MoveAsColumn, graph 0C51 node 70: the mover's column controller,
// reach 10 m with right click up): it keeps to the ground under him, so he goes into a room under its roof instead of
// over it, and over a low wall in his way; the drop then lands him on the floor.
func TestDoomfistsMeteorStrikeAimGoesUnderARoofAndOverALowWall(t *testing.T) {
	roof := block{40, 70, 4, 5, stageZ + 3, stageZ + 10}  // a roof 3 m over the floor, 3 m ahead
	wall := block{40, 70, 1, 3, stageZ + 14, stageZ + 15} // 2 m high, 14 m ahead
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0}, wall, roof)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	step := func(buttons, forward int) {
		frame := uint32(200000)
		if doom.lastCommand != nil {
			frame = doom.lastCommand.Frame
		}
		doom.TakeCommands([]commands.Command{{Frame: frame + 1, Buttons: buttons, Forward: forward, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	for i := 0; i < 5; i++ {
		step(doomUltimate, 0)
	}
	under := false
	for i := 0; i < 300; i++ {
		b := 0
		if i == 150 {
			b = doomHandCanon // land
		}
		f := 127
		if i >= 150 {
			f = 0
		}
		step(b, f)
		p := doom.mover.Position
		if p[2] > stageZ+4 && p[2] < stageZ+9 && p[1] < 4 {
			under = true
		}
		if p[2] > stageZ+4 && p[2] < stageZ+9 && p[1] > 4.5 {
			t.Fatalf("over the roof at tick %d (feet %.2f)", i, p[1])
		}
	}
	if !under {
		t.Fatalf("never under the roof; at %v", doom.mover.Position)
	}
	if y := doom.mover.Position[1]; math.Abs(y-1) > 0.05 || doom.mover.Airborne() {
		t.Fatalf("after the drop his feet are at %.2f (airborne %v), want on the floor at 1", y, doom.mover.Airborne())
	}
}

// With right click held (logical button 29, the Rocket Punch bit) the meteor's column takes the reach of #10967 and
// tries its places from the top (node 70's m_maxColumnHeight and m_useLowestResultInsteadOfHighest): he goes high over a roof, past its edge he is
// the reach over the floor instead (the client makes the column again every tick, so no floor is kept: mover.SetColumn),
// and he lets down again when it is let go.
func TestDoomfistsMeteorStrikeAimGoesHighWithRightClick(t *testing.T) {
	roof := block{40, 70, 4, 5, stageZ + 8, stageZ + 20}
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0}, roof)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	step := func(buttons, forward int) {
		frame := uint32(200000)
		if doom.lastCommand != nil {
			frame = doom.lastCommand.Frame
		}
		doom.TakeCommands([]commands.Command{{Frame: frame + 1, Buttons: buttons, Forward: forward, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	for i := 0; i < 5; i++ {
		step(doomUltimate, 0)
	}
	high, over, past := 0.0, false, math.Inf(1)
	for i := 0; i < 190; i++ {
		b := 0
		if i >= 30 && i < 160 {
			b = doomPunch
		}
		step(b, 127)
		p := doom.mover.Position
		high = math.Max(high, p[1])
		over = over || p[2] > stageZ+10 && p[2] < stageZ+18 && p[1] > 5
		if b != 0 && p[2] > stageZ+20.5 {
			past = math.Min(past, p[1])
		}
	}
	// the roof's top is 4 m over the floor (1 to 5)
	if math.IsInf(past, 1) || math.Abs(past-(high-4)) > 0.5 {
		t.Fatalf("past the roof's edge with right click held his feet went to %.2f (highest %.2f): want 4 m lower", past, high)
	}
	if high < 10 || !over {
		t.Fatalf("highest %.2f, over the roof %v: want high over the roof with right click held", high, over)
	}
	if y := doom.mover.Position[1]; y > 1.5 {
		t.Fatalf("let go, his feet stay at %.2f", y)
	}
}

// airSlamMode slams Doomfist from height m up, looking pitch (positive down); it reports the slam's mode (#59 when the
// press began it: 1 the ground slam, 2 the air dive) and whether it landed (state 58).
func airSlamMode(t *testing.T, height float64, pitch int) (any, bool) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + height, base[2]})
	var mode any
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 1 && i < 4 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, pitch)
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 {
				continue
			}
			if i == 3 {
				mode = inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 59, "m_global": 0}, nil)
			}
			if inst.State(58) != nil && inst.State(58).Active {
				return mode, true
			}
		}
	}
	return mode, false
}

// The air dive's landing (graph 0B27 st18, its effect) begins in the frame the dive arrives, the one after the step that
// snapped the body onto its point, as the owner's client begins it: begun a frame later, the server's frame of the
// arrival still had the dive on, the client went back into it and cut its landing effect (the slam with no VFX,
// logs/dll-game1-20261030-010743 frames 1962/1963).
func TestDoomfistsAirSlamLandsInTheFrameItsDiveArrives(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	base := doom.mover.Position
	doom.mover.Relocate([3]float64{base[0], base[1] + 9, base[2]})
	var places [][3]float64
	for i := range 150 {
		b := 0
		if i >= 1 && i < 4 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, 8000)
		places = append(places, doom.mover.Position)
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 || inst.State(18) == nil || !inst.State(18).Active {
				continue
			}
			if i < 2 || places[i] != places[i-1] || places[i-1] == places[i-2] {
				t.Fatalf("the landing began at command %d at %v; the two before at %v and %v: want the frame after the snap",
					i, places[i], places[max(i-1, 0)], places[max(i-2, 0)])
			}
			return
		}
	}
	t.Fatal("the dive never landed")
}

// In the air the Seismic Slam takes its mode from !#417 || #2413 (graph 0B27 node 13): near the ground (within 3 m of
// a ray 0.25 m over the bottom of his capsule, STUConfigVarGetEntityBasePosition: his feet + his pogo height 0.5, client) the
// ground slam; higher the air dive, to the point his finder found, and none without a point.
// The in-air flag 417 is his owner frames' in every frame (driver vars.go).
func TestDoomfistsAirSlamTakesItsModeFromTheHeight(t *testing.T) {
	for _, c := range []struct {
		height  float64
		pitch   int
		mode    float64
		landing bool
	}{
		{2, 0, 1, true},      // near the ground: the ground slam
		{2.5, 8000, 2, true}, // the ray (0.75 m over his feet, 3 m long) ends over the floor: the dive
		{3, 8000, 2, true},   // the air dive to the floor ahead
		{9, 8000, 2, true},   // looking down from high up: the dive
		{9, -8000, 2, false}, // looking up: no point, no slam
	} {
		if mode, landed := airSlamMode(t, c.height, c.pitch); expr.Float(mode) != c.mode || landed != c.landing {
			t.Errorf("%.1f m up, pitch %d: mode %v landed %v, want %v %v", c.height, c.pitch, mode, landed, c.mode, c.landing)
		}
	}
}

func TestDoomfistsHandCannonDoesAllItsPellets(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 3})
	before := pr109HealthOf(a, other)
	a.press(doom, doomHandCanon, 1, 30, 0, 0)
	if lost := before - pr109HealthOf(a, other); lost < 60 {
		t.Fatalf("the Hand Cannon took %v, want at least one shot of 66", lost)
	}
}

// createdAs is the definition a create makes: the low 32 bits of its GUID (world.Create: a bit, then 1 + 12, 01 + 20 or
// 00 + 32 bits).
func createdAs(t *testing.T, u *world.EntityUpdate) uint64 {
	t.Helper()
	record, err := u.Build(0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := record.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(raw)
	r.Bit()
	switch {
	case r.Bit():
		return r.Bits(12)
	case r.Bit():
		return r.Bits(20)
	}
	return r.Bits(32)
}

// slamLoss slams Doomfist from the floor (the hop carries him 8.22 m) with the target at (dx, dz) from where he lands.
func slamLoss(t *testing.T, dx, dz float64, walls ...float64) float64 {
	// target is where the other stands (nil: 200 m away)
	slam := func(target *[3]float64, blocks ...block) (float64, [3]float64) {
		a, doom, other := doomVersus(t, [3]float64{200, 0, 0}, blocks...)
		before := pr109HealthOf(a, other)
		var land [3]float64
		for i := 0; i < 150; i++ {
			if target != nil {
				other.mover.Relocate(*target)
			}
			b := 0
			if i >= 2 && i < 6 {
				b = doomSlam
			}
			a.press(doom, b, 1, 1, 0, 0)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0xB27 && land == ([3]float64{}) && inst.State(58) != nil && inst.State(58).Active {
					land = doom.mover.Position
				}
			}
		}
		return before - pr109HealthOf(a, other), land
	}
	_, land := slam(nil)
	if land == ([3]float64{}) {
		t.Fatal("Doomfist did not land")
	}
	var blocks []block
	for _, w := range walls { // a wall across his way, w metres past the landing
		blocks = append(blocks, block{40, 70, 1, 6, land[2] + w, land[2] + w + 0.5})
	}
	lost, _ := slam(&[3]float64{land[0] + dx, land[1], land[2] + dz}, blocks...)
	return lost
}

// The slam hurts what is within 8 m of his landing in the 60 degree front of his facing (0B27 node 95's Shockwave:
// m_coneWidthInDegrees 60 about yaw #501, 30 degrees each side) and under him, nothing beyond, behind or 45 degrees aside.
func TestDoomfistsSlamHurtsWhatIsNearTheLanding(t *testing.T) {
	ahead, under, far := slamLoss(t, 0, 4), slamLoss(t, 0, 0.4), slamLoss(t, 0, 10)
	slight, aside, behind := slamLoss(t, 4*math.Sin(math.Pi/12), 4*math.Cos(math.Pi/12)), slamLoss(t, 4*math.Sqrt2/2, 4*math.Sqrt2/2), slamLoss(t, 0, -3)
	t.Logf("ahead %v under %v far %v, 15 degrees aside %v, 45 %v, behind %v", ahead, under, far, slight, aside, behind)
	if ahead <= 0 || under <= 0 || slight <= 0 {
		t.Errorf("no damage ahead (%v), under him (%v) or 15 degrees aside (%v)", ahead, under, slight)
	}
	if far != 0 || aside != 0 || behind != 0 {
		t.Errorf("damage beyond 8 m (%v), 45 degrees aside (%v) or behind (%v)", far, aside, behind)
	}
}

// A wall between the landing and a target keeps the Seismic Slam's wave off it: the wave (graph 0B27 node 95, the
// Shockwave whose list #375 node 93 hurts) is a sweep of rays from its sight point, so its
// search takes only what that point sees.
func TestDoomfistsSlamDoesNotHitThroughAWall(t *testing.T) {
	if lost := slamLoss(t, 0, 4, 2); lost != 0 {
		t.Fatalf("the wave hurt a target behind a wall: %v", lost)
	}
}

// On flat ground the Seismic Slam hops and carries him 8.22 m (the wiki), wherever he looks: its leap is at the pitch of
// his level facing raised 0.3, the view sets only its yaw (STUConfigVarClampDirectionVectorToAngles, pitch limit 0 to the second vector).
func TestDoomfistsSlamHopsTheSameWhereverHeLooks(t *testing.T) {
	for _, pitch := range []int{-4000, 0, 7500, 16000} {
		a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
		start := doom.mover.Position
		peak := 0.0
		for i := 0; i < 90; i++ {
			b := 0
			if i >= 2 && i < 6 {
				b = doomSlam
			}
			a.press(doom, b, 1, 1, 0, pitch)
			peak = math.Max(peak, doom.mover.Position[1]-start[1])
		}
		p := doom.mover.Position
		if forward := math.Hypot(p[0]-start[0], p[2]-start[2]); math.Abs(forward-8.22) > 0.1 || peak < 0.3 {
			t.Errorf("pitch %d: %.2f m forward, %.2f m up; want 8.22 m and a hop", pitch, forward, peak)
		}
	}
}

func TestDoomfistsUppercutGoesWhereHeLooks(t *testing.T) {
	worst := 0.0
	for yaw := 0; yaw < 65536; yaw += 65536 / 8 {
		a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
		var v [3]float64
		for i := 0; i < 14; i++ {
			b := 0
			if i >= 2 && i < 6 {
				b = doomUppercut
			}
			a.press(doom, b, 1, 1, yaw, 0)
			if i == 12 {
				v = doom.mover.Velocity
			}
		}
		h := math.Hypot(v[0], v[2])
		if h < 0.5 {
			t.Errorf("yaw %d: no horizontal speed %v", yaw, v)
			continue
		}
		ys, yc := math.Sin(float64(yaw)*2*math.Pi/65536), math.Cos(float64(yaw)*2*math.Pi/65536)
		worst = math.Max(worst, math.Acos(math.Max(-1, math.Min(1, (v[0]*ys+v[2]*yc)/h)))*180/math.Pi)
	}
	if worst > 5 {
		t.Errorf("the uppercut left %.1f degrees off the view", worst)
	}
}

// The uppercut's ModifyHealth has knockback rings (graph 0DD8 node 17): what it hits is launched, 14 m/s up and 7 m/s
// away from him (statuses.go knockback).
func TestDoomfistsUppercutLaunchesWhatItHits(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{0, 0, 2})
	start := other.mover.Position[1]
	peak := start
	launched := false
	for i := 0; i < 90; i++ {
		b := 0
		if i < 3 {
			b = doomUppercut
		}
		a.press(other, 0, 0, 1, 0, 0)
		a.press(doom, b, 1, 1, 0, 0)
		peak = max(peak, other.mover.Position[1])
		launched = launched || other.bodyScript.Comp.Running(0xE7D) != nil
	}
	if peak-start < 2 {
		t.Fatalf("the target rose %.2f m, want a launch of more than 2 m", peak-start)
	}
	// 0DD8 node 55 filters the hits (STUConfigVarArrayChoose) into #14366, and node 22 launches 0E7D on them: its momentum reset
	// (a speed of 0 for a frame) must come before the knock, not after it.
	if !launched {
		t.Fatal("the uppercut did not launch graph 0E7D on what it hit")
	}
}

// A training bot is launched too (carryBots); the push is made on Doomfist's command, before the update that carries it.
func TestDoomfistsUppercutLaunchesATrainingBot(t *testing.T) {
	game := practice([2]int{1, 0})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 1 && !b.Walking() && !b.Shooter() {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("the Practice Range has no standing red bot")
	}
	here := doom.mover.Position
	bot.Position = [3]float64{here[0], here[1], here[2] + 2}
	a.run(0.2)
	start := bot.Position[1]
	peak := start
	for i := 0; i < 90; i++ {
		b := 0
		if i < 3 {
			b = doomUppercut
		}
		a.press(doom, b, 1, 1, 0, 0)
		peak = max(peak, bot.Position[1])
	}
	if peak-start < 2 {
		t.Fatalf("the bot rose %.2f m, want a launch of more than 2 m", peak-start)
	}
}

// The slam's wave (graph 0B27 node 85) pulls what it hits 3 m/s toward him and lifts it 6 m/s (statuses.go knockback):
// a target 4 m beyond his landing ends up nearer and has been off the ground.
func TestDoomfistsSlamPullsWhatItHits(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{200, 0, 0})
	p := doom.mover.Position
	other.mover.Relocate([3]float64{p[0], p[1], p[2] + 8.22 + 4}) // the hop carries him 8.22 m
	start := other.mover.Position
	peak := start[1]
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(other, 0, 0, 1, 0, 0)
		a.press(doom, b, 1, 1, 0, 0)
		peak = max(peak, other.mover.Position[1])
	}
	if pulled, rose := start[2]-other.mover.Position[2], peak-start[1]; pulled < 1 || rose < 0.5 {
		t.Fatalf("pulled %.2f m toward him and lifted %.2f m, want about 2 and 1", pulled, rose)
	}
}

// slamStops notes the frame each of the speed limit slots 33 and 34 is set to 0 for one frame by the mods: the stop of
// aura 0x265's graph 0B4F (node 3, STUStatescriptActionMovementModOp_Set_Float on m_float 1 and 2).
// port: main hangs a movement action's caps as the mover's velocity entries (mover.Pushes, cap 0x21 and 0x22), where
// glorp-doom hung them as mods of slots 33 and 34.
func slamStops(m *mover.Mover, stopped map[int]int) {
	for _, e := range m.Pushes() {
		if (e.Cap == mover.CapHorizontal || e.Cap == mover.CapVertical) && e.Op == mover.OpSet && e.Value == 0 && e.End == e.Start+1 {
			stopped[e.Cap] = e.Start
		}
	}
}

// The slam's strike (0B27 nodes 93 and 154) puts aura 0x265 on what it hits, and its graph 0B4F stops it for the knock's
// frame (node 3): another entity's aura pushes the body as a graph it launched there does, whatever the hero. The stop
// acts in the frame the knock sets his velocity in, before it (the client's order: the speed limits, then the vector
// mods), so the knock's whole velocity, 3 m/s toward him and 6 up, is his in that frame and goes on in the next. The
// Reaper stands before the hit, so a stop a frame early would not show in his velocity: the frames compared catch it.
func TestDoomfistsSlamStopsWhatItHitsInTheKnocksFrame(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{200, 0, 0})
	p := doom.mover.Position
	other.mover.Relocate([3]float64{p[0], p[1], p[2] + 8.22 + 4})
	start := other.mover.Position
	peak := start[1]
	stopped := map[int]int{}
	knock := 0              // the frame the knock set his velocity in
	var at, next [3]float64 // his velocity in that frame and in the next
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(other, 0, 0, 1, 0, 0)
		slamStops(other.mover, stopped)
		switch frame := int(other.lastCommand.Frame); {
		case knock == 0 && other.mover.Velocity[1] > 1:
			knock, at = frame, other.mover.Velocity
		case knock != 0 && frame == knock+1:
			next = other.mover.Velocity
		}
		a.press(doom, b, 1, 1, 0, 0)
		peak = max(peak, other.mover.Position[1])
	}
	if knock == 0 || stopped[33] != knock || stopped[34] != knock {
		t.Fatalf("stopped on slot 33 in frame %d, on slot 34 in %d; the knock in %d: want both in the knock's", stopped[33],
			stopped[34], knock)
	}
	if math.Abs(at[1]-6) > 1e-6 || math.Abs(math.Hypot(at[0], at[2])-3) > 1e-6 || next[1] < 5 ||
		math.Abs(math.Hypot(next[0], next[2])-3) > 1e-6 {
		t.Fatalf("his velocity %v in the knock's frame and %v in the next, want 3 m/s toward him and 6 up, then still going",
			at, next)
	}
	if pulled, rose := start[2]-other.mover.Position[2], peak-start[1]; pulled < 1 || rose < 0.5 {
		t.Fatalf("pulled %.2f m toward him and lifted %.2f m, want about 2 and 1", pulled, rose)
	}
}

// holds reports whether a value holds the entity, in it or in a list in it.
func holds(v expr.Value, entity uint32) bool {
	switch x := v.(type) {
	case expr.Entity:
		return x.ID == entity
	case expr.Array:
		for _, item := range x {
			if holds(item, entity) {
				return true
			}
		}
	}
	return false
}

// The slam's prop search (0B27 node 85, TrackTargets of kinds 0x80 into #468, whose node 84 deals 500) asks a kind no
// hero body's filter word has: neither he nor the Reaper
// by his landing is ever in #468.
func TestDoomfistsSlamPropSearchFindsNoHero(t *testing.T) {
	a, doom, other := doomVersus(t, [3]float64{200, 0, 0})
	p := doom.mover.Position
	other.mover.Relocate([3]float64{p[0], p[1], p[2] + 8.22 + 2})
	ran := false
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = doomSlam
		}
		a.press(other, 0, 0, 1, 0, 0)
		a.press(doom, b, 1, 1, 0, 0)
		inst := doom.bodyScript.Comp.Running(0xB27)
		if inst == nil {
			continue
		}
		for _, s := range inst.States() {
			ran = ran || (s.Node.Pos == 85 && s.Counter > 0)
		}
		if v := inst.FindVar(expr.InstanceScope, 468, false); v != nil && (holds(v.Value(), doom.body) || holds(v.Value(), other.body)) {
			t.Fatalf("tick %d: #468 holds %v (him %08X, the Reaper %08X)", i, v.Value(), doom.body, other.body)
		}
	}
	if !ran {
		t.Fatal("the slam's node 85 never ran")
	}
}

// The air slam's finder does not aim onto a surface no body stands on (a sloped tile roof): looking down at a platform
// ahead it aims at its top, at the same platform with such a top it does not.
func TestDoomfistsSlamDoesNotAimOntoASurfaceNoBodyStandsOn(t *testing.T) {
	platform := block{40, 70, 1, 2.2, stageZ + 3, stageZ + 14}
	landing := func(slippery bool) float64 {
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) {
			if slippery {
				d.Collision = stageLibraryNotGround(t, game, nil, []block{platform})
			} else {
				d.Collision = stageLibrary(t, game, platform)
			}
		})
		doom := a.join(1, "Doom", 0)
		a.spawn(doom)
		a.pick(doom, guidname.HeroDoomfist)
		a.run(1)
		outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
		base := doom.mover.Position
		doom.mover.Relocate([3]float64{base[0], base[1] + 6, base[2]}) // in the air: the slam aims with its finder
		target := math.NaN()
		for i := 0; i < 30; i++ {
			b := 0
			if i >= 1 && i < 4 {
				b = doomSlam
			}
			a.press(doom, b, 1, 1, 0, 6000)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if v, ok := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 431, "m_global": 0}, nil).(expr.Vec3); ok && inst.Graph.Index == 0xB27 && !(v.Y <= target) {
					target = v.Y // the finder's point (#431), which the dive goes to: its highest
				}
			}
		}
		return target
	}
	if y := landing(false); !(y > 2) {
		t.Fatalf("onto the plain platform the slam aims at height %.2f, want its top at 2.2", y)
	}
	if y := landing(true); y > 2 {
		t.Fatalf("onto the slippery platform the slam aims at height %.2f, its top", y)
	}
}

// The air slam's finder queries as his team, as his body moves (and: the category gives for
// his filter word, 0x08 or 0x10): looking down at a platform whose surfaces hold one team's bit alone (as a spawn
// wall's), he aims at its top when the bit is his team's and through it at the floor when it is the other team's.
func TestDoomfistsSlamAimsThroughWhatOnlyTheOtherTeamMeets(t *testing.T) {
	platform := block{40, 70, 1, 2.2, stageZ + 3, stageZ + 14}
	landing := func(bit uint16) (target float64, team int) {
		game := practice([2]int{1, 1})
		var triangles []collision.Triangle9
		var masks []uint16
		for _, b := range []block{stageFloor, platform} {
			mask := uint16(collision.Kept)
			if b == platform {
				mask = bit | collision.Shots
			}
			for _, tri := range blockTriangles(b) {
				triangles, masks = append(triangles, tri), append(masks, mask)
			}
		}
		a := newBenchWith(t, game, func(d *Deps) {
			d.Collision = stageLibraryOf(t, game, triangles, masks, make([]uint16, len(triangles)))
		})
		doom := a.join(1, "Doom", 0)
		a.spawn(doom)
		a.pick(doom, guidname.HeroDoomfist)
		a.run(1)
		outOfSpawnRoom(doom) // port: out of the Practice Range room (0xC8E), as doomAgainst
		base := doom.mover.Position
		doom.mover.Relocate([3]float64{base[0], base[1] + 6, base[2]}) // in the air: the slam aims with its finder
		target = math.NaN()
		for i := 0; i < 30; i++ {
			b := 0
			if i >= 1 && i < 4 {
				b = doomSlam
			}
			a.press(doom, b, 1, 1, 0, 6000)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if v, ok := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 431, "m_global": 0}, nil).(expr.Vec3); ok && inst.Graph.Index == 0xB27 && !(v.Y <= target) {
					target = v.Y // the finder's point (#431): its highest
				}
			}
		}
		return target, doom.team
	}
	for _, bit := range []uint16{collision.Team0, collision.Team1} {
		y, team := landing(bit)
		own := bit == [2]uint16{collision.Team0, collision.Team1}[team]
		if own && !(y > 2) {
			t.Fatalf("team %d, a platform of his team's bit %#x: the slam aims at height %.2f, want its top at 2.2",
				team, bit, y)
		}
		if !own && !(y < 1.5) {
			t.Fatalf("team %d, a platform of the other team's bit %#x: the slam aims at height %.2f, want the floor at 1",
				team, bit, y)
		}
	}
}

// Over solid ground Meteor Strike's landing teleports him to the aimed point in 0.2 s (graph 0C51 node 109: the deadly
// drop native STUConfigVarIsAboveKillVolume false, so node 9, TeleportOverDuration): from high over a roof he is on it within 0.25 s of
// the press and stays, with no hover and no 60 m/s fall (that branch is a pit's).
func TestDoomfistsMeteorStrikeLandingTeleportsToItsPointOverSolidGround(t *testing.T) {
	roof := block{40, 70, 4, 5, stageZ + 8, stageZ + 20}
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0}, roof)
	doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
	a.run(0.2)
	step := func(buttons, forward int) {
		frame := doom.lastCommand.Frame
		doom.TakeCommands([]commands.Command{{Frame: frame + 1, Buttons: buttons, Forward: forward, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	a.press(doom, 0, 0, 1, 0, 0)
	for i := 0; i < 5; i++ {
		step(doomUltimate, 0)
	}
	pressed := -1
	for i := 0; i < 160; i++ {
		b, f := 0, 127
		if i >= 20 && i < 100 {
			b = doomPunch // high, over the roof
		}
		if doom.mover.Position[2] > stageZ+13 || i >= 100 {
			f = 0
		}
		if i == 101 {
			b |= doomHandCanon
			pressed = i
		}
		step(b, f)
		if pressed >= 0 && i-pressed == 16 { // 0.25 s
			if y := doom.mover.Position[1]; math.Abs(y-5) > 0.05 {
				t.Fatalf("0.25 s after the landing press his feet are at %.2f, want on the roof at 5", y)
			}
		}
	}
	if y := doom.mover.Position[1]; math.Abs(y-5) > 0.05 {
		t.Fatalf("after the landing his feet are at %.2f, want on the roof at 5", y)
	}
}

// Rocket Punch into a wall ends its dash at the wall (graph 0D06: the wall test node 17, then TrackRay node 156 sets
// #2413, and node 18 `#2413 || #2814` takes the punch to its ending, state 9).
func TestDoomfistsRocketPunchEndsAtAWall(t *testing.T) {
	wall := block{40, 70, 1, 6, stageZ + 5, stageZ + 6}
	a, doom, other := doomVersus(t, [3]float64{200, 0, 0}, wall)
	ended := false
	for i := 0; i < punchFull+60 && !ended; i++ {
		b := 0
		if i < punchFull {
			b = doomPunch
		}
		a.pressVersus(doom, other, b, 1, 1)
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xD06 && inst.State(9) != nil && inst.State(9).Active {
				ended = true
			}
		}
	}
	if !ended {
		t.Fatalf("the punch never took its wall ending (state 9); his feet at %.2f", doom.mover.Position)
	}
}

// stairsFrom is a stage of stairs as the maps have them (the Practice Range's at x -22..-18, z 130), beginning z metres
// ahead of the stage's start: 15 steps of 0.2 m by 0.3 m in the detailed hull, a ramp over them in the mover's, and a
// landing 3 m up.
func stairsFrom(t *testing.T, z float64) func(catalog.GameMap) *collision.Library {
	return func(game catalog.GameMap) *collision.Library {
		var triangles []collision.Triangle9
		var masks []uint16
		add := func(tris []collision.Triangle9, mask uint16) {
			triangles = append(triangles, tris...)
			for range tris {
				masks = append(masks, mask)
			}
		}
		add(blockTriangles(stageFloor), collision.Kept)
		for i := 0; i < 15; i++ {
			at := stageZ + z + 0.3*float64(i)
			add(blockTriangles(block{40, 70, 1, 1 + 0.2*float64(i+1), at, at + 0.3}), collision.Shots)
		}
		z0, z1 := stageZ+z, stageZ+z+4.5
		add([]collision.Triangle9{{40, 1, z0, 40, 4, z1, 70, 4, z1}, {40, 1, z0, 70, 4, z1, 70, 1, z0}}, collision.Mover)
		add(blockTriangles(block{40, 70, 1, 4, z1, z1 + 20}), collision.Kept)
		return stageLibraryOf(t, game, triangles, masks, make([]uint16, len(triangles)))
	}
}

// Rocket Punch climbs stairs (stairsFrom): its wall ray (graph 0D06 node 156, a radius over the feet, 3 radii ahead)
// counts only a wall of what a body moves on (nodes.WallCaster), so neither a step nor the ramp ends it (state 9).
func TestDoomfistsRocketPunchClimbsStairs(t *testing.T) {
	a, doom, other := doomVersusOn(t, [3]float64{200, 0, 0}, stairsFrom(t, 3))
	highest := 0.0
	for i := 0; i < punchFull+60; i++ {
		b := 0
		if i < punchFull {
			b = doomPunch
		}
		a.pressVersus(doom, other, b, 1, 1)
		highest = max(highest, doom.mover.Position[1])
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xD06 && inst.State(9) != nil && inst.State(9).Active && doom.mover.Position[2] < stageZ+7.5 {
				t.Fatalf("the punch took its wall ending on the stairs at %.2f", doom.mover.Position)
			}
		}
	}
	if highest < 2 {
		t.Fatalf("the punch never went up the stairs (feet at most %.2f)", highest)
	}
}

// slamRun is what slamAfterUppercut saw: the commands in which the slam started (graph 0B27 st0 busy), its dive (st9,
// node 18) began and its ring (st5) was first on with neither #983 nor #1627 true (the ring's hide, n14 m_hidden, is
// !entity || !#983 && !#1627), -1 for none; and the ms at which the dive and its finder (st6) last began.
type slamRun struct{ started, dived, hidden, diveAt, findAt int }

// slamAfterUppercut is his uppercut (pressed for the first 3 commands; it ends in command 37) with the slam held from
// command from up to command to, looking down at pitch.
func slamAfterUppercut(t *testing.T, from, to, pitch int) slamRun {
	a, doom, _ := doomVersus(t, [3]float64{0, 0, 30})
	r := slamRun{-1, -1, -1, -1, -1}
	for i := range 80 {
		b := 0
		if i < 3 {
			b = doomUppercut
		}
		if i >= from && i < to {
			b |= doomSlam
		}
		a.press(doom, b, 1, 1, 0, pitch)
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0xB27 {
				continue
			}
			if ab, ok := inst.State(0).H.(interface{ Busy() bool }); ok && ab.Busy() && r.started < 0 {
				r.started = i
			}
			if s := inst.State(9); s != nil && s.Active && r.dived < 0 {
				r.dived, r.diveAt, r.findAt = i, s.Start, inst.State(6).Start
			}
			truthy := func(id int) bool {
				return expr.Truthy(inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id, "m_global": 0}, nil))
			}
			if s := inst.State(5); s != nil && s.Active && r.hidden < 0 && !truthy(983) && !truthy(1627) {
				r.hidden = i
			}
		}
	}
	return r
}

// The slam held through the uppercut's end dives in the frame the slam starts, as his client does (34 of 34 held cases
// in the probe runs of 2026-10-31 and 11-01): the finder (0B27 n15) begins with the slam, its hold tick (client vt+0x70
// , while #1321) searches at once, in the update the finder begins in (the client ticks
// a state in its begin's update:), and #1627 && #1321 (n155) takes the dive in that update. With
// the late pass alone the dive began in the next frame's run, and the client undid its own dive for a frame
// (logs/dll-game1-20261101-003045: dive at clock 32463, st6 back without st9 at 32495, the dive again at 32511). The
// finder's end leaves #1627 true, so the ring stays on.
func TestDoomfistsHeldSlamDivesInTheFrameItStarts(t *testing.T) {
	r := slamAfterUppercut(t, 33, 47, 3000) // from 4 commands before the uppercut's end to 10 after it
	if r.started < 0 || r.dived != r.started {
		t.Fatalf("the slam started in command %d and dived in command %d, want the dive in the slam's command", r.started, r.dived)
	}
	if r.diveAt != r.findAt {
		t.Errorf("the dive began at %d ms, its finder at %d; want the dive in the finder's begin update", r.diveAt, r.findAt)
	}
	if r.hidden >= 0 {
		t.Errorf("in command %d the ring (st5) was on with #983 and #1627 both false, which hides it", r.hidden)
	}
}

// A slam held into the uppercut's end and let go soon after it starts still dives, and so does one tapped after the end:
// the dive's transition (n155) goes before the release, whose button-up path (n157, n158) cancels the slam (the
// rejected slams of 2026-10-28 22:23). The holds of the bench of 2026-10-29. A guard: it passes with the late pass alone.
func TestDoomfistsSlamTappedAroundTheUppercutsEndDives(t *testing.T) {
	for _, hold := range [][2]int{{1, 38}, {2, 40}, {5, 38}, {5, 39}, {5, 60}, {36, 38}, {40, 43}} {
		if r := slamAfterUppercut(t, hold[0], hold[1], 3000); r.started < 0 || r.dived < 0 {
			t.Errorf("the slam held from command %d up to %d started in %d and dived in %d, want a dive", hold[0], hold[1], r.started, r.dived)
		}
	}
}

// A press of the punch (or the uppercut) while another ability holds the top of his stack waits out its early-press
// window and the ability starts the frame the other's entry goes, as the client does (2026-10-29: the punch pressed
// 35 frames into the uppercut began on the client when the uppercut ended; the server used the press up and refused).
func TestDoomfistsPressDuringAnotherAbilityStartsWhenItEnds(t *testing.T) {
	for _, c := range []struct {
		name             string
		first, second    int
		graph            int
		pressAt, holdFor int
	}{
		{"punch in the uppercut", doomUppercut, doomPunch, 0xD06, 30, 1},
		{"uppercut in the melee", btnMelee, doomUppercut, 0xDD8, 30, 1},
		// pressed 2 ms before the melee's end: the client began it at the end and rolled it back (02:06:16.810)
		{"uppercut in the melee's last frames", btnMelee, doomUppercut, 0xDD8, 32, 1},
		// held from 15 frames in, past the early-press window by the melee's end: the client began it there (02:06:13)
		{"punch held in the melee", btnMelee, doomPunch, 0xD06, 15, 30},
	} {
		a, doom, _ := doomVersus(t, [3]float64{0, 0, 30})
		comp := doom.bodyScript.Comp
		started := false
		for i := range 60 {
			b := 0
			if i < 3 {
				b = c.first
			}
			if i >= c.pressAt && i < c.pressAt+c.holdFor { // before the first ability's end (the uppercut's 37 frames, the melee's 33)
				b = c.second
			}
			a.press(doom, b, 1, 1, 0, 0)
			for _, inst := range comp.Instances() {
				if inst.Graph.Index == c.graph && inst.State(0) != nil && inst.State(0).Active {
					if ab, ok := inst.State(0).H.(interface{ Busy() bool }); ok && ab.Busy() {
						started = true
					}
				}
			}
		}
		if !started {
			t.Errorf("%s: the second ability never started", c.name)
		}
	}
}

// slamChunk is an owner chunk of the air slam scene (slamScene) as the client reads it: its numbers and CmFD, its C bit
// and the states of graph 0B27 it lists (on or off); the command frame the server had run when the chunk went (sent), or
// that it went unsent (dropped: a newer one took its place, server.Client.takesWaitingPlace); the stream's apply lead when it
// was made (driver.Stream.ApplyLead).
type slamChunk struct {
	first, last, cmfd, sent, lead int
	correction, dropped           bool
	states                        map[int]bool
	u                             *world.EntityUpdate
}

// setSwitches sets the body switches of the match a plays, the others left as they were.
func setSwitches(a *bench, switches map[string]string) {
	if len(switches) == 0 {
		return
	}
	body := a.m.deps.Settings.Body
	a.m.deps.Settings.Body = bodyscript.NewSettings(func(name string) string {
		if value, ok := switches[name]; ok {
			return value
		}
		return body.Text(name)
	})
}

// pacedLink plays a player's body frames to its client as the server's transport does: the newest of a tick's chunks of the
// stream takes the place of the older ones that wait with it (server.Client.takesWaitingPlace), which are lost; the client's
// acknowledgement of a frame comes link ticks after it went. chunks are the body's chunks as the client
// reads them, with the states of instance inst they list.
type pacedLink struct {
	t               *testing.T
	p               *Player
	box             *testBox
	cl              *decode.ClientBody
	inst            int
	chunks, waiting []*slamChunk
	due             map[int][]*world.EntityUpdate
	tick, read      int
	link            int
}

func newPacedLink(t *testing.T, a *bench, p *Player, inst int) *pacedLink {
	t.Helper()
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	cl, err := dec.BodyForHero(p.hero.GUID)
	if err != nil {
		t.Fatal(err)
	}
	return &pacedLink{t: t, p: p, box: a.boxes[p], cl: cl, inst: inst, due: map[int][]*world.EntityUpdate{}}
}

func arrive(u *world.EntityUpdate) {
	if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
		s.Arrived(u.ChunkLast)
	}
}

// landingChunk is the first chunk with data from the landing's frame on.
func landingChunk(chunks []*slamChunk, landed int) *slamChunk {
	for _, c := range chunks {
		if c.correction && !c.dropped && c.cmfd >= landed {
			return c
		}
	}
	return nil
}

// lateUndos are the C = 1 chunks with a CmFD after the dive's begin and before the landing that the client (clientPicks)
// applies after its own landing when it takes each chunk link steps after it went, as CmFDs from the landing: each one
// takes the landing back (gap-air-slam-late-landing; one applied at the landing's next step counts, as driver's landing
// takes it). early are the ones with a CmFD up to the begin's: no rule can hold those back.
func lateUndos(chunks []*slamChunk, link, dive, landed int) (late, early []int) {
	clientPicks(chunks, link, func(step int, c *slamChunk) {
		switch {
		case !c.correction || c.cmfd >= landed || step <= landed:
		case c.cmfd > dive:
			late = append(late, c.cmfd-landed)
		default:
			early = append(early, c.cmfd-landed)
		}
	})
	return late, early
}

// clientPicks runs the client's take of the scene's chunks (gap-timed-finish-batched-frames) and tells took of each chunk
// it applies, with the step. A chunk is queued in the step it arrives at, link ticks after it went (unless it went unsent):
// the enqueue drops one that ends at or below the newest applied, else deletes each queued chunk it
// covers and appends it. Once a step the pick goes through the slots in order, drops a chunk that ends
// at or below the newest applied and takes one that begins at most one past it, moving the last slot into the place of
// either; once it applied a C = 1 chunk, whose replay sets +0x733, it takes nothing more that step
// . The chunks before the scene's were all applied. It returns the newest chunk applied.
func clientPicks(chunks []*slamChunk, link int, took func(step int, c *slamChunk)) int {
	arrivals := map[int][]*slamChunk{}
	end := 0
	for _, c := range chunks {
		if !c.dropped {
			arrivals[c.sent+link] = append(arrivals[c.sent+link], c)
			end = max(end, c.sent+link)
		}
	}
	applied := chunks[0].last - 1
	var queued []*slamChunk
	for step := chunks[0].sent; step <= end+20; step++ { // 20 more steps: the chunks still queued at the end
		for _, c := range arrivals[step] {
			if c.last <= applied {
				continue
			}
			queued = slices.DeleteFunc(queued, func(q *slamChunk) bool { return c.first <= q.first && c.last >= q.last })
			queued = append(queued, c)
		}
		held := false
		for i := 0; i < len(queued); {
			q := queued[i]
			switch {
			case q.last <= applied:
			case !held && q.first <= applied+1:
				applied, held = q.last, q.correction
				took(step, q)
			default:
				i++
				continue
			}
			queued[i] = queued[len(queued)-1]
			queued = queued[:len(queued)-1]
		}
	}
	return applied
}

// A server-only game message to his body between two command frames leaves the air slam's landing where his client has
// it. The Practice Range's objects ping graph 0x1CA's server-only entry (node 35, 0x02400000000000B8) about every 0.3 s
// at the body's time after its last command frame; the next frame's update then came at that frame's start, where the
// dive (0B27 st9) stepped, arrived and began the 0.1 s landing wait (st45) 15 ms before the client's, which has no such
// event and updates at the frame's end. The crouch the wait holds (st43) then ended at A + 7, not A + 8: the landing's
// record +44 failed the client's compare (flags 0x2, +28, +34, +38, +3C; game run 22:44 check 12, 9 landings; a
// replay of logs/commands-20261102-222726.jsonl gave the server's A + 7 at frames 22253 and 24141).
func TestAServerOnlyMessageLeavesTheSlamsLandingWhereTheClientHasIt(t *testing.T) {
	const ping = guidname.MessageTeamID // 0x1CA node 35's message
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	slam := stateOn(doom.bodyScript.Comp, 0xB27, 9)
	if slam == nil {
		t.Fatal("no 0B27 on his body")
	}
	inst := slam.Inst
	a.press(doom, 0, 1, 40, 0, 0)
	landed, stood := -1, -1
	for i := 0; i < 90; i++ {
		b := 0
		if i == 39 {
			at := doom.mover.Position
			doom.mover.Relocate([3]float64{at[0], at[1] + 4, at[2]})
		}
		if i >= 40 && i < 43 {
			b = doomSlam
		}
		if i >= 40 && doom.bodyScript.Comp.SendMessage(ping, nil, 0xC0001000) == 0 {
			t.Fatal("no node takes 0x1CA's ping")
		}
		a.press(doom, b, 1, 1, 0, 8000)
		cmd := int(doom.lastCommand.Frame)
		if inst.State(58).Active && landed < 0 {
			landed = cmd
			if wait := inst.State(45); !wait.Active || wait.Start != 16*cmd+15 {
				t.Errorf("the landing wait (st45) began at %d ms, want %d: the frame's end", wait.Start, 16*cmd+15)
			}
		}
		if landed > 0 && stood < 0 && cmd > landed+1 && !doom.mover.Crouched() {
			stood = cmd
		}
	}
	if landed < 0 || stood-landed != 8 {
		t.Fatalf("landed at %d, stood up %d frames on: want 8, as the client", landed, stood-landed)
	}
}

// doomKills runs his ability against a Reaper left with 1 health and returns the nodes his body's graphs ran, by graph
// and position, and the kill-line states (0D06 st58, 0C51 st77) that began.
func doomKills(t *testing.T, a *bench, doom, other *Player, use func()) (ran map[[2]int]bool, lines map[[2]int]bool) {
	t.Helper()
	v := a.m.combat.VitalsOf(other)
	v.Damage(v.Total() - 1)
	ran, lines = map[[2]int]bool{}, map[[2]int]bool{}
	comp := doom.bodyScript.Comp
	prev := comp.Ran
	comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		ran[[2]int{inst.Graph.Index, node.Pos}] = true
		// port: main's bench says the line for its length, so it can be over before use returns; its begin counts
		for _, k := range [][2]int{{0xD06, 58}, {0xC51, 77}} {
			if s := stateOn(comp, k[0], k[1]); s != nil && inst.Graph.Index == k[0] && node == s.Node {
				lines[k] = true
			}
		}
		if prev != nil {
			prev(inst, node)
		}
	}
	defer func() { comp.Ran = prev }()
	watch := func() {
		for _, k := range [][2]int{{0xD06, 58}, {0xC51, 77}} {
			if s := stateOn(comp, k[0], k[1]); s != nil && s.Active {
				lines[k] = true
			}
		}
	}
	use()
	for range 60 {
		a.press(doom, 0, 0, 1, 0, 0)
		watch()
	}
	if kills := doom.Stats().Value(guidname.StatFinalBlows); kills != 1 {
		t.Fatalf("Doomfist has %v final blows, want 1 (the Reaper has %v health)", kills, pr109HealthOf(a, other))
	}
	return ran, lines
}

// A player's kill of a player tells the killer "Eliminated" (0093.025) with the victim and the final blow (0x1C7 n130,
// the kill sound) and 0x355, the blow's tags: Rocket Punch's kill line (0D06 n172 -> n173 final blow -> n106 the victim
// -> n105 0x2C26, 0D07's tag -> n108, and the line, st58) begins on a punch's kill, Meteor Strike's (0C51 n184 -> n185 ->
// n147 0x2AC4, n7's tag -> st77) on the meteor's, and the slam's server-only entry (0B27 n61 -> n63 0x2AD5, its tag -> n64) takes it.
func TestDoomfistsKillsTellHimEliminated(t *testing.T) {
	t.Run("punch", func(t *testing.T) {
		a, doom, other := doomVersus(t, [3]float64{0, 0, 1})
		ran, lines := doomKills(t, a, doom, other, func() { a.pressVersus(doom, other, doomPunch, 30, 150) })
		for _, n := range [][2]int{{0x1C7, 130}, {0xD06, 172}, {0xD06, 173}, {0xD06, 105}, {0xD06, 108}} {
			if !ran[n] {
				t.Errorf("%04X n%d did not run", n[0], n[1])
			}
		}
		if !lines[[2]int{0xD06, 58}] || lines[[2]int{0xC51, 77}] {
			t.Errorf("kill lines begun %v, want the punch's (0D06 st58) alone", lines)
		}
	})
	t.Run("meteor", func(t *testing.T) {
		a, doom, other := doomVersus(t, [3]float64{4, 0, 0})
		doom.bodyScript.SetUltCharge(doom.bodyScript.UltCost())
		a.run(0.2)
		ran, lines := doomKills(t, a, doom, other, func() {
			a.pressVersus(doom, other, 0, 0, 5)
			a.pressVersus(doom, other, doomUltimate, 5, 300)
			a.pressVersus(doom, other, doomHandCanon, 2, 120) // fire lands it early
		})
		for _, n := range [][2]int{{0x1C7, 130}, {0xC51, 184}, {0xC51, 185}, {0xC51, 147}} {
			if !ran[n] {
				t.Errorf("%04X n%d did not run", n[0], n[1])
			}
		}
		if !lines[[2]int{0xC51, 77}] || lines[[2]int{0xD06, 58}] {
			t.Errorf("kill lines begun %v, want the meteor's (0C51 st77) alone", lines)
		}
	})
	t.Run("slam", func(t *testing.T) {
		a, doom, other := doomVersus(t, [3]float64{200, 0, 0})
		p := doom.mover.Position
		other.mover.Relocate([3]float64{p[0], p[1], p[2] + 8.22 + 4}) // the hop carries him 8.22 m
		ran, lines := doomKills(t, a, doom, other, func() {
			for i := range 150 {
				b := 0
				if i >= 2 && i < 6 {
					b = doomSlam
				}
				a.press(other, 0, 0, 1, 0, 0)
				a.press(doom, b, 1, 1, 0, 0)
			}
		})
		for _, n := range [][2]int{{0x1C7, 130}, {0xB27, 61}, {0xB27, 63}, {0xB27, 64}} { // n63: 0x2AD5, the slam's tag
			if !ran[n] {
				t.Errorf("%04X n%d did not run", n[0], n[1])
			}
		}
		if len(lines) != 0 {
			t.Errorf("kill lines begun %v, want none (the slam has none)", lines)
		}
	})
}

// ownerClient plays a player's body chunks into a client body, as the player's game applies them, and acknowledges every chunk
// the way the transport does. After glorp-doom's matrixmeter_test.go.
type ownerClient struct {
	t      *testing.T
	a      *bench
	p      *Player
	dec    *decode.Decoder
	client *decode.ClientBody
	read   int
	frame  uint32
	frames []*decode.Frame // every chunk of the body the client applied, in order
}

func newOwnerClient(t *testing.T, a *bench, p *Player) *ownerClient {
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	return &ownerClient{t: t, a: a, p: p, frame: frame,
		dec: &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}}
}

// play sends ticks commands with the buttons and applies what the match queued for the body.
func (c *ownerClient) play(buttons, ticks int) {
	c.t.Helper()
	box := c.a.boxes[c.p]
	for i := 0; i < ticks; i++ {
		c.frame++
		c.p.TakeCommands([]commands.Command{{Frame: c.frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		c.a.run(0.016)
		for ; c.read < len(box.entities); c.read++ {
			u := box.entities[c.read]
			if stream, ok := u.Stream.(interface{ Arrived(int) }); ok {
				stream.Arrived(u.ChunkLast)
			}
			if u.Entity != uint32(c.p.Body()) || u.Chunk == nil {
				continue
			}
			if c.client == nil {
				body, err := c.dec.BodyForHero(c.p.hero.GUID)
				if err != nil {
					c.t.Fatal(err)
				}
				c.client = body
			}
			bytes, _ := u.Chunk.Bytes()
			f, err := c.client.Apply(bytes, u.Chunk.Len())
			if err != nil {
				c.t.Fatalf("the owner's client cannot read the body's chunk: %v", err)
			}
			c.frames = append(c.frames, f)
		}
	}
}

// The Hand Cannon (0D0A n5) is a SHOTS_ONLY volley his client predicts (m_localPrediction): his client makes each pellet itself
// under an id of its own and writes the last one's into #1752. So his
// client gets no server entity of the pellet (192F) and no shot record naming one, which it would fly as one more pellet
// , and no #1752 in his frames. The server's own #1752 still changes at each shot: the volley's begin writes its
// placeholder (nodes.WeaponVolley.madeEntity) at the shot frame's last stop, so st41 (n68, the watcher n66's) begins in the shot's
// own command (runtime.Instance.WriteNextFrame, MEASURED live 2026-11-08; glorp-doom had it a command later), and the server's
// own entity of the pellet takes the variable's place a frame later (combat.madeEntityVar). The other client gets no entity either, only one shot record a shot
// (TestAnObserverGetsEachShotsOnlyShotAsOneRecordAheadOfItsFrame). The Practice Range's training bots are off: their
// shots are server copies too.
func TestDoomfistsClientMakesHisHandCannonsPelletsItself(t *testing.T) {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game); d.Bots = &bots.Table{} })
	doom, other := a.join(1, "Doom", 0), a.join(2, "Target", 1)
	a.spawn(doom)
	a.spawn(other)
	a.pick(doom, guidname.HeroDoomfist)
	a.pick(other, guidname.HeroReaper)
	a.run(1)
	here := doom.mover.Position
	other.mover.Relocate([3]float64{here[0], here[1], here[2] + 3})
	a.run(0.2)
	inst := instanceOf(doom, 0xD0A)
	if inst == nil {
		t.Fatal("his body has no instance of 0D0A")
	}
	own, done := newOwnerClient(t, a, doom), 0
	command := func(buttons int) {
		own.play(buttons, 1)
		a.m.RemoteMovements(other) // the transport's call: the other client has his body from the frame after its create
		ack(a.boxes[other], &done)
	}
	for i := 0; i < 30; i++ {
		command(0)
	}
	if own.client == nil || !a.m.combat.Observers().Has(other, doom.body) {
		t.Fatal("a client has no statescript of his body")
	}
	ownFrom, otherFrom := len(a.boxes[doom].entities), len(a.boxes[other].entities)
	var wrote, began []int
	sent := -1
	last, counter := symVar(doom.bodyScript.Comp, 0xD0A, 1752), inst.State(41).Counter
	for i := 0; i < 90; i++ {
		command(doomHandCanon)
		if v := symVar(doom.bodyScript.Comp, 0xD0A, 1752); !expr.Equal(v, last) {
			if e, ok := v.(expr.Entity); ok && e.ID>>20 == 0xE { // the volley's placeholder (0x00E00000 on), not the server's entity
				wrote = append(wrote, i)
			}
			last = v
		}
		if c := inst.State(41).Counter; c != counter {
			began, counter = append(began, i), c
		}
		if _, ok := own.client.Vars[[2]int{inst.ID, 1752}]; ok && sent < 0 {
			sent = i
		}
	}
	if sent >= 0 {
		t.Errorf("his client was sent #1752 at command %d", sent)
	}
	if len(wrote) < 3 || len(began) != len(wrote) {
		t.Fatalf("#1752 written at commands %v, st41 begun at %v: want 3 shots or more, each with its begin", wrote, began)
	}
	for k := range wrote {
		if began[k] != wrote[k] {
			t.Errorf("shot %d: #1752 written at command %d, st41 begun at %d, want the same command", k, wrote[k], began[k])
		}
	}
	got := func(p *Player, from int) (creates, records int) {
		for _, u := range a.boxes[p].entities[from:] {
			// server copies and lease ids lie from SeenFirst up; the bots are off, so nothing else there is made
			if u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && createdAs(t, u) == 0x192F {
				creates++
			}
			if u.Entity == doom.body && u.Ch2 != nil {
				records++
			}
		}
		return creates, records
	}
	if creates, records := got(doom, ownFrom); creates != 0 || records != 0 {
		t.Errorf("his client got %d creates of the pellet's entity and %d shot records, want none", creates, records)
	}
	if creates, records := got(other, otherFrom); creates != 0 || records != len(wrote) {
		t.Errorf("the other client got %d creates of the pellet's entity and %d shot records for %d shots, want no create and one record a shot",
			creates, records, len(wrote))
	}
}

// step is a tick of the link, after the tick's command ran.
func (l *pacedLink) step() {
	l.tick++
	for ; l.read < len(l.box.entities); l.read++ {
		u := l.box.entities[l.read]
		if u.Chunk == nil || u.Entity != l.p.body {
			arrive(u)
			continue
		}
		raw, _ := u.Chunk.Bytes()
		f, err := l.cl.Apply(raw, u.Chunk.Len())
		if err != nil {
			l.t.Fatalf("the client cannot read chunk %d: %v", u.ChunkLast, err)
		}
		c := &slamChunk{first: f.First, last: u.ChunkLast, cmfd: f.CMFD, lead: l.p.bodyScript.Stream.ApplyLead(), correction: f.Correction,
			states: map[int]bool{}, u: u}
		if inst := f.Instances[l.inst]; inst != nil {
			for index, s := range inst.States {
				c.states[index] = s.Active
			}
		}
		l.chunks = append(l.chunks, c)
		if u.Resend { // a full frame goes when it comes
			c.sent = int(l.p.lastCommand.Frame)
			l.due[l.tick+l.link] = append(l.due[l.tick+l.link], u)
			continue
		}
		l.waiting = append(l.waiting, c)
	}
	// a delta takes the place of its stream's older ones that still wait and that it covers, which are then lost, but an ack does
	// not take a data delta's (server.Client.takesWaitingPlace)
	var slots []*slamChunk
	lose := func(c *slamChunk) {
		if s, ok := c.u.Stream.(interface{ Lost(int) }); ok {
			s.Lost(c.last)
		}
		c.dropped = true
	}
	ack := func(c *slamChunk) bool {
		s, ok := c.u.Stream.(interface{ AckOnly(int) bool })
		return ok && s.AckOnly(c.last)
	}
	for _, c := range l.waiting {
		if ack(c) && slices.ContainsFunc(slots, func(w *slamChunk) bool { return !ack(w) }) {
			lose(c)
			continue
		}
		slots = slices.DeleteFunc(slots, func(w *slamChunk) bool {
			if c.first > w.first {
				return false
			}
			lose(w)
			return true
		})
		slots = append(slots, c)
	}
	for _, slot := range slots {
		slot.sent = int(l.p.lastCommand.Frame)
		if s, ok := slot.u.Stream.(interface{ Sent(int) }); ok {
			s.Sent(slot.last)
		}
		l.due[l.tick+l.link] = append(l.due[l.tick+l.link], slot.u)
	}
	l.waiting = l.waiting[:0]
	for _, u := range l.due[l.tick] {
		arrive(u)
	}
	delete(l.due, l.tick)
}

// Both rules on a slow link whose frames also wait (OW174_FRAME_BURST 2 and 4, a link of 7 and 5 ticks: about 8 command
// frames from a frame's CmFD to its acknowledgement): the waiting chunks a newer one takes the place of go unsent, and the frames
// near the landing go as acks. No C = 1 frame with a CmFD before the landing A reaches the client after A, as the client
// applies them (one at A + 1 counts: whether it keeps the landing is OPEN), and the landing's frame goes with the dive off
// and the landing on: the landing is neither undone nor begun again. The chunks that went unsent leave the client behind
// nothing: it applies through the scene's last chunk. The client (clientPicks) takes a chunk in the step it arrives at,
// link ticks after it went, the scene's chunks before them all applied. After glorp-doom's test of the same name, whose link
// dropped a waiting chunk only where a newer one covered it (its BodyStream.Covered), as the transport here does again.
func TestTheAirSlamsLandingStaysWithBothRulesWhileItsFramesWait(t *testing.T) {
	for _, c := range []struct{ burst, link int }{{2, 7}, {4, 5}} {
		chunks, _, _, landed, _ := slamScene(t, c.link, 4500, map[string]string{bodyscript.EnvFrameBurst: strconv.Itoa(c.burst)}, 0, 0)
		dropped := 0
		for _, ch := range chunks {
			if ch.dropped {
				dropped++
			}
		}
		landing := landingChunk(chunks, landed)
		if landing == nil || landing.states[9] || !landing.states[58] {
			t.Fatalf("burst %d: the landing's frame %+v: want 0B27 st9 off and st58 on", c.burst, landing)
		}
		applied := clientPicks(chunks, c.link, func(step int, ch *slamChunk) {
			if ch.correction && ch.cmfd < landed && step > landed {
				t.Errorf("burst %d: the C = 1 chunk %d (CmFD A%+d) applied at the client's step A%+d: it undoes the landing", c.burst, ch.last, ch.cmfd-landed, step-landed)
			}
		})
		if last := chunks[len(chunks)-1].last; applied != last || applied < landing.last {
			t.Errorf("burst %d: the client applied up to chunk %d, not the landing's %d and the scene's last %d (%d went unsent)",
				c.burst, applied, landing.last, last, dropped)
		}
	}
}

// Two command frames between two ticks each leave the client a C = 1 chunk of its own, which it applies (driver.Stream.Join).
// The first one's chunk (flushBodyFrame) waited with the second's, which began at the same base and covered it: the transport
// put the second in its place and the client's enqueue deleted it too, so every state the first frame began
// or ended took the second frame's time on the client, 16 ms late (kit sweep 2026-11-13: a dozen rows at cframe = frame + 1).
func TestTwoCommandFramesBetweenTwoTicksEachReachTheClient(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	var inst int
	for _, i := range doom.bodyScript.Comp.Instances() {
		if i.Graph.Index == 0xB27 {
			inst = i.ID
		}
	}
	l := newPacedLink(t, a, doom, inst)
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		l.step()
	}
	l.chunks, l.link = nil, 4
	frame := doom.lastCommand.Frame
	for i := range 50 {
		var two []commands.Command
		for range 2 {
			frame++
			b := 0
			if i < 2 {
				b = doomUppercut
			}
			two = append(two, commands.Command{Frame: frame, Buttons: b, Subframe: commands.NoSubframe})
		}
		doom.TakeCommands(two)
		a.run(0.016)
		l.step()
	}
	l.flush()
	took := map[*slamChunk]bool{}
	clientPicks(l.chunks, l.link, func(_ int, c *slamChunk) { took[c] = true })
	data := 0
	for _, c := range l.chunks {
		if !c.correction {
			continue
		}
		data++
		if !took[c] {
			t.Errorf("the C = 1 chunk %d [%d..] (CmFD %d) never reached the client's step (unsent %v)", c.last, c.first, c.cmfd, c.dropped)
		}
	}
	if data < 20 {
		t.Fatalf("%d C = 1 chunks in 50 ticks of the uppercut, want more: the scene changes too little", data)
	}
}

// A client that hitches reads two ticks' chunks in one step and applies each (driver.Stream.chainOn). Each chunk began at the
// base, where the one before it, on its way, began too: the second covered the first and the client's enqueue deleted it
// , so every state the first began or ended took the second's time, 16 ms late (LIVE chunk trace, kit_dva
// 2026-11-13: the three rows at cframe = frame + 1 each had both chunks acknowledged in one datagram, 20 ms after the first
// went). Here every fifth chunk reaches the client a step late, with the next.
// Catches: an owner delta built while the one before it is on its way covering it.
func TestAHitchingClientAppliesBothChunksItReadsInOneStep(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	l := newPacedLink(t, a, doom, 0)
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		l.step()
	}
	l.chunks, l.link = nil, 4
	for i := range 60 {
		b := 0
		if i < 3 || i >= 30 && i < 33 {
			b = doomUppercut
		}
		a.press(doom, b, 1, 1, 0, 0)
		l.step()
	}
	l.flush()
	data := 0
	for _, c := range l.chunks {
		if c.correction {
			if data%5 == 0 {
				c.sent++ // the client hitches: it reads this chunk in the step it reads the next one
			}
			data++
		}
	}
	if data < 20 {
		t.Fatalf("%d C = 1 chunks in 60 ticks of two uppercuts, want more: the scene changes too little", data)
	}
	took := map[*slamChunk]bool{}
	clientPicks(l.chunks, l.link, func(_ int, c *slamChunk) { took[c] = true })
	for _, c := range l.chunks {
		if c.correction && !took[c] {
			t.Errorf("the C = 1 chunk %d [%d..] (CmFD %d) never reached the client's step (unsent %v)", c.last, c.first, c.cmfd, c.dropped)
		}
	}
}

// A slam held through the uppercut's end begins its dive B in the frame the uppercut's last timer ends in (0DD8 st21, a
// Wait of 0.35 s: MEASURED in a replay of the 2026-11-02 22:44 run, B 31601, the timer due at 31601.5). The owner's
// client runs that timer too and begins the dive at its own B. A C = 1 frame with a CmFD before B that it applies after B
// undoes the begin and puts the instance's queue back as that frame lists it, where the
// uppercut's timer is still due; the client runs the stale timer at its next update, and the slam begins again from st6,
// with st6's push (22:44: CHUNKAPPLY now 31604 cmfd 31592 c 1, B 31601 at L 12; STATEWATCH2 st6 on, st9 off; the
// record's vel y +14.6, reset by the next server record). From the press on (0B27's Ability waits with its button down:
// nodes.Ability.Waiting) the frames within L of a timer's end go as acks (driver begin), so with the client taking each
// chunk L or L + 1 steps after it went (L 12 and 17, and under OW174_FRAME_BURST 4) no C = 1 frame with a CmFD from the
// press to B reaches it after B, and the first one from B on lists the dive (st9) on. The press here is 14 frames before
// B (the run's 23 frames after the uppercut's); a frame from before it went before the server had the press, and no
// rule holds it back: logged (at L 17 the frame at B - 16).
func TestAHeldSlamsDiveIsNotUndoneOnASlowLink(t *testing.T) {
	for _, c := range []struct {
		name       string
		link, lead int
		switches   map[string]string
	}{
		{"L 12", 10, 12, nil},
		{"L 17", 15, 17, nil},
		{"burst 4", 5, 0, map[string]string{bodyscript.EnvFrameBurst: "4"}},
	} {
		chunks, dive, _, landed, pressed := slamScene(t, c.link, 4500, c.switches, 0, 23)
		if dive-pressed != 14 {
			t.Fatalf("%s: the dive began %d frames after the press, want 14", c.name, dive-pressed)
		}
		for _, delta := range []int{0, 1} {
			apply := c.lead + delta
			if c.lead == 0 { // under the burst the client takes a chunk in the step it arrives at
				apply = c.link + delta
			}
			var late, early []int
			clientPicks(chunks, apply, func(step int, ch *slamChunk) {
				switch {
				case !ch.correction || ch.cmfd >= dive || step <= dive:
				case ch.cmfd >= pressed:
					late = append(late, ch.cmfd-dive)
				default:
					early = append(early, ch.cmfd-dive)
				}
			})
			if len(late) > 0 {
				t.Errorf("%s, a step late %d: C = 1 frames at %v from the dive's begin B come after it", c.name, delta, late)
			}
			if len(early) > 0 {
				t.Logf("%s, a step late %d: C = 1 frames from before the press at %v from B come after B", c.name, delta, early)
			}
		}
		var first *slamChunk
		for _, ch := range chunks {
			if ch.correction && !ch.dropped && ch.cmfd >= dive {
				first = ch
				break
			}
		}
		if first == nil || !first.states[9] && first.cmfd < landed {
			t.Errorf("%s: the first frame with data from the dive's begin on (%+v) does not list 0B27 st9 on", c.name, first)
		}
	}
}

// Each datagram of the owner's commands tells the body's stream how far its newest command frame is past the newest
// frame the client acknowledged (TakeCommands -> driver.Stream.Commanded), and the stream's apply lead, which sizes
// a landing's window, takes the most of the newest ones: a datagram with commands 9 frames past the client's
// acknowledgements gives a lead of 9, though the stream's own measure of the round trip stays low (under a burst of frames
// frame - Confirmed was 4 to 5 against a lead of 0 to 1).
func TestTheOwnersDatagramsSetTheBodysApplyLead(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	c := newOwnerClient(t, a, doom)
	c.play(0, 80) // every frame acknowledged in its tick
	stream := doom.bodyScript.Stream
	if before := stream.ApplyLead(); before >= 9 {
		t.Fatalf("with every frame acknowledged in its tick the apply lead is %d", before)
	}
	frame := stream.Confirmed() + 9
	doom.TakeCommands([]commands.Command{{Frame: uint32(frame), Subframe: commands.NoSubframe}})
	if got := stream.ApplyLead(); got != 9 {
		t.Errorf("after a datagram with commands to 9 frames past the newest acknowledged CmFD the apply lead is %d, want 9", got)
	}
}

// flush sends the chunks still waiting, as the next ticks would.
func (l *pacedLink) flush() {
	for len(l.waiting) > 0 {
		l.step()
	}
}

// slamScene is the air slam after an uppercut of the 2026-10-31 19:26 run: Doomfist idle for 40 ticks, his frames
// acknowledged at once, then the uppercut (3 ticks of the button) and, after its 40 frames, the slam (3 ticks), looking down
// at pitch. With a height there is no uppercut: he is put that many metres up in the tick before the slam. Each frame goes
// to his client over a pacedLink: the newest chunk of a tick takes the place of the older ones waiting with it; the client's
// acknowledgement of a frame comes link ticks after it went. switches are set in the match: with OW174_FRAME_BURST N it holds his frames back
// until N wait; the ones still waiting at the end go in the ticks after. It returns the chunks from the uppercut's tick
// on and the command frames the dive began in (0B27 st9 on), switched in (st26 on) and landed in (st58 on). With held
// above 0 the slam is pressed from that tick of the uppercut's on and held for 60 ticks, as the 2026-11-02 22:44 run's
// slams were (the press 23 frames after the uppercut's): the dive begins when the uppercut ends. pressed is the command
// frame of the slam's first press.
func slamScene(t *testing.T, link, pitch int, switches map[string]string, height float64, held int) (chunks []*slamChunk, dive, switched, landed, pressed int) {
	t.Helper()
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	setSwitches(a, switches)
	var slam *runtime.Instance
	for _, inst := range doom.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0xB27 {
			slam = inst
		}
	}
	if slam == nil {
		t.Fatal("no instance of graph 0B27")
	}
	l := newPacedLink(t, a, doom, slam.ID)
	step := l.step
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		step()
	}
	l.chunks, l.link = nil, link
	dive, switched, landed = -1, -1, -1
	for i := 0; i < 130; i++ {
		b := 0
		if i < 3 && height == 0 {
			b = doomUppercut
		}
		if i == 39 && height > 0 {
			at := doom.mover.Position
			doom.mover.Relocate([3]float64{at[0], at[1] + height, at[2]})
		}
		if held == 0 && i >= 40 && i < 43 || held > 0 && i >= held && i < held+60 {
			b = doomSlam
		}
		a.press(doom, b, 1, 1, 0, pitch)
		cmd := int(doom.lastCommand.Frame)
		if b == doomSlam && pressed == 0 {
			pressed = cmd
		}
		if slam.State(9).Active && dive < 0 {
			dive = cmd
		}
		if slam.State(26).Active && switched < 0 {
			switched = cmd
		}
		if slam.State(58).Active && landed < 0 {
			landed = cmd
		}
		step()
	}
	l.flush()
	if dive < 0 || landed < 0 {
		t.Fatalf("pitch %d height %.0f: the dive began in %d and landed in %d", pitch, height, dive, landed)
	}
	return l.chunks, dive, switched, landed, pressed
}

// On a slow link the client applies a frame about L command frames after its CmFD (driver.Stream.ApplyLead), and a
// C = 1 one with a CmFD before the landing A that it applies after its own landing takes the landing back
// (gap-air-slam-late-landing): one with a CmFD in [A + 1 - L, A - 1], and the one before if it comes a step late. The
// frames in [A - L, A - 1] go as acks while the frame at A still comes in time for the client's 40 frames (driver
// landing). So with the client taking each chunk L or L + 1 steps after it went, no C = 1 frame from after the dive's
// begin reaches it after the landing, for dives of 19, 26, 37 and 46 frames (put 4, 6, 9 and 14 m up, looking down) and
// the slams after an uppercut (dives of 21, 38 and 40 frames at pitches 10000, 4500 and 2000), at L = 4, 6, 10, 14, 18
// and 19 (links of L - 2 ticks: the acknowledgement's round trip, plus 2). The begin's own frame, and those before it,
// cannot be held (the 19-frame dive's at L = 19 a step late): left out. No C = 1 frame reaches the client more than 40
// frames after the CmFD of the one before it: the client's own undo of every record (driver.AckRun) checks after the
// pick, the records stamped from that CmFD + 1 at the earliest (LIKELY). The landing's frame after the uppercut at
// pitch 4500 lists the dive off and the landing on; where the window held the dive's switch of st25 to st26 five frames
// before it lands (L of 5 or more), st25 off and st26 off if at all: the switch went in no frame on, and the frame with
// data after the window carries what it held (driver.Stream.hold). Above L = 19 no frame with data can make room for the
// window, and the frames go as before: the gap left.
func TestTheAirSlamsLandingIsNotUndoneOnASlowLink(t *testing.T) {
	type scene struct {
		pitch         int
		height        float64
		length, leads int
	}
	for _, s := range []scene{{8000, 4, 19, 0}, {8000, 6, 26, 0}, {8000, 9, 37, 0}, {8000, 14, 46, 0}, {10000, 0, 21, 0}, {4500, 0, 38, 1}, {2000, 0, 40, 0}} {
		for _, lead := range append([]int{4, 6, 10, 14, 18, 19}, []int{20}[:s.leads]...) {
			name := fmt.Sprintf("pitch %d height %.0f L %d", s.pitch, s.height, lead)
			chunks, dive, switched, landed, _ := slamScene(t, lead-2, s.pitch, nil, s.height, 0)
			if landed-dive != s.length {
				t.Fatalf("%s: the dive lasted %d frames, want %d", name, landed-dive, s.length)
			}
			for _, c := range chunks {
				if c.cmfd >= dive && c.cmfd <= landed && c.lead != lead {
					t.Fatalf("%s: the stream's apply lead at CmFD A%+d is %d", name, c.cmfd-landed, c.lead)
				}
			}
			if lead > 19 {
				if late, _ := lateUndos(chunks, lead, dive, landed); len(late) == 0 {
					t.Errorf("%s: no C = 1 frame comes after the landing: the gap above L = 19 is closed, update gap-air-slam-late-landing", name)
				}
				continue
			}
			for _, delta := range []int{0, 1} {
				late, early := lateUndos(chunks, lead+delta, dive, landed)
				if len(late) > 0 {
					t.Errorf("%s, a step late %d: C = 1 frames at %v from the landing come after it", name, delta, late)
				}
				if len(early) > 0 {
					t.Logf("%s, a step late %d: the begin's frame or one before it at %v comes after the landing (the dive is too short to hold)", name, delta, early)
				}
				prev := 0
				clientPicks(chunks, lead+delta, func(step int, c *slamChunk) {
					if c.correction && prev > 0 && step-prev > 40 && c.cmfd <= landed+30 {
						t.Errorf("%s, a step late %d: the C = 1 frame at CmFD A%+d applied at A%+d, %d frames after the CmFD of the one before (A%+d)",
							name, delta, c.cmfd-landed, step-landed, step-prev, prev-landed)
					}
					if c.correction {
						prev = c.cmfd
					}
				})
			}
			if s.pitch != 4500 {
				continue
			}
			if switched < landed-5 || switched > landed-1 {
				t.Fatalf("%s: the dive switched %d frames before it landed: want 1 to 5", name, landed-switched)
			}
			landing := landingChunk(chunks, landed)
			if landing == nil {
				t.Fatalf("%s: no frame with data from the landing on", name)
			}
			on9, has9 := landing.states[9]
			on25, has25 := landing.states[25]
			if held := switched >= landed-lead; !has9 || on9 || !landing.states[58] || held && (!has25 || on25 || landing.states[26]) {
				t.Errorf("%s: the landing's frame (CmFD A%+d) lists 0B27 %v: want 9 off and 58 on (with the switch at A%+d held, 25 off and 26 off or none)",
					name, landing.cmfd-landed, landing.states, switched-landed)
			}
		}
	}
}

// OW174_LANDING_HOLD 0, a test switch for an A/B of the landing window in the game, turns the window off: the frames
// before the landing go by the plain rule again (mayAck, unchanged). At L = 10 the dive's switch of st25 to st26, one to
// five frames before it lands, then goes as a C = 1 frame, which the client applies after its own landing: it takes the
// landing back (gap-air-slam-late-landing). Unset or any other value keeps the window, and that frame goes as an ack.
func TestTheLandingHoldSwitchTurnsTheWindowOff(t *testing.T) {
	if !slices.Contains(SwitchNames(), "OW174_LANDING_HOLD") {
		t.Error("the admin surface cannot set OW174_LANDING_HOLD: it is not in SwitchNames")
	}
	const lead = 10
	for _, value := range []string{"", "1", "0"} {
		chunks, dive, switched, landed, _ := slamScene(t, lead-2, 4500, map[string]string{"OW174_LANDING_HOLD": value}, 0, 0)
		if switched < landed-lead || switched >= landed {
			t.Fatalf("%q: the dive switched at A%+d, outside the window [A-%d, A-1]", value, switched-landed, lead)
		}
		var window []int // the C = 1 frames with a CmFD in [A - L, A - 1], as CmFDs from the landing
		for _, c := range chunks {
			if c.correction && !c.dropped && c.cmfd >= landed-lead && c.cmfd < landed {
				window = append(window, c.cmfd-landed)
			}
		}
		late, _ := lateUndos(chunks, lead, dive, landed)
		t.Logf("%q: the window's C = 1 frames at %v, the landing taken back by the ones at %v", value, window, late)
		off := value == "0"
		if sent := slices.Contains(window, switched-landed); sent != off || (len(late) > 0) != off {
			t.Errorf("%q: the switch at A%+d went as a C = 1 frame %v (the window's C = 1 frames at %v), the landing taken back by %v: want %v",
				value, switched-landed, sent, window, late, off)
		}
	}
}

// An observer's client draws another body's SHOTS_ONLY shot from its shot record alone, in that volley state's own code:
// its tick and its end run the record pass, which plays every record of
// the state's key and activation as the shooter's own shot job, each projectile an entity of its own
// client. So it needs no entity and no ids, and one record a shot: two would draw the
// shot twice. A server entity that a record names would fly as one more projectile. Each volley here
// begins and ends its activation in the tick it shot; the client begins and ends it in the catch-up of the frame that
// carries its payload, so the record goes ahead of that frame, and the payload's volley counter, which
// keys the state there, is the record's. Three volleys of a projectile: the Hand Cannon (0D0A n5, its entity in #1752),
// Ana's Sleep Dart (0BDD n14, none kept) and Symmetra's turret (157E n30, thrown, a volley her client does not predict);
// before, the first gave the other client an entity and a record naming it after the frame, the second nothing. Only the Hand
// Cannon's row is live: the Sleep Dart's and the turret's are in doomfist_pending_test.go (main gives both a server entity named
// in the record, the turret on purpose: combat's FiredAs).
func TestAnObserverGetsEachShotsOnlyShotAsOneRecordAheadOfItsFrame(t *testing.T) {
	for _, c := range []struct {
		name                  string
		hero                  uint64
		buttons, graph, state int
		least                 int  // shots in 90 commands
		owned                 bool // the owner's client gets a create and a record naming it, one a shot
	}{
		{"the Hand Cannon", guidname.HeroDoomfist, doomHandCanon, 0xD0A, 2, 3, false},
	} {
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game); d.Bots = &bots.Table{} })
		p, other := a.join(1, "Shooter", 0), a.join(2, "Target", 1)
		a.spawn(p)
		a.spawn(other)
		a.pick(p, c.hero)
		a.pick(other, guidname.HeroReaper)
		a.run(1)
		here := p.mover.Position
		other.mover.Relocate([3]float64{here[0], here[1], here[2] + 5})
		a.run(0.2)
		inst := instanceOf(p, c.graph)
		if inst == nil {
			t.Fatalf("%s: the body has no instance of %04X", c.name, c.graph)
		}
		volley := inst.State(c.state)
		box, ownDone, done := a.boxes[other], 0, 0
		command := func(buttons int) {
			a.press(p, buttons, 1, 1, 0, 0)
			a.m.RemoteMovements(other) // the transport's call: the other client has the body from the frame after its create
			ack(a.boxes[p], &ownDone)
			ack(box, &done)
		}
		for range 30 {
			command(0)
		}
		if !a.m.combat.Observers().Has(other, p.body) {
			t.Fatalf("%s: the other client has no statescript of the body", c.name)
		}
		from, ownFrom := len(box.entities), len(a.boxes[p].entities)
		var shots []shotRead // each activation as the server's state has it
		counter := volley.Counter
		for range 90 {
			command(c.buttons)
			if volley.Counter != counter {
				counter = volley.Counter
				volleys := volley.H.(*nodes.WeaponVolley).Volleys & 0xFF
				shots = append(shots, shotRead{instance: inst.ID, state: volley.Index, activation: counter & 63, volleys: volleys})
			}
		}
		if len(shots) < c.least {
			t.Fatalf("%s: %d shots in 90 commands, want %d or more", c.name, len(shots), c.least)
		}
		dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
		client, err := dec.BodyForHero(c.hero)
		if err != nil {
			t.Fatal(err)
		}
		type at struct{ index, volleys int }
		framed := map[int]at{} // an activation -> the first frame of the body that carries it, and its volley counter
		var recordAt []int     // each record's place among the updates, and what it reads
		var read []shotRead
		creates := 0
		for i, u := range box.entities {
			if i >= from && u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
				creates++ // the bots are off: nothing else is made there
			}
			if u.Entity != p.body {
				continue
			}
			if u.Chunk != nil { // every frame from the full one on, as the other client applies them
				raw, _ := u.Chunk.Bytes()
				frame, err := client.Apply(raw, u.Chunk.Len())
				if err != nil {
					t.Fatalf("%s: the other client cannot read the body's frame %d: %v", c.name, i, err)
				}
				if item := frame.Instances[inst.ID]; item != nil && i >= from {
					if st, ok := item.States[volley.Index]; ok {
						n, _ := st.Payload["counter"].(int)
						v, _ := st.Payload["volleys"].(int)
						if _, seen := framed[n&63]; !seen {
							framed[n&63] = at{i, v}
						}
					}
				}
			}
			if u.Ch2 != nil && i >= from {
				raw, _ := u.Ch2.Bytes()
				s, ok := readShot(raw)
				if !ok {
					t.Fatalf("%s: update %d: the body's ch2 holds no shot record of form 2", c.name, i)
				}
				recordAt = append(recordAt, i)
				read = append(read, s)
			}
		}
		if creates != 0 {
			t.Errorf("%s: the other client got %d server projectiles, want none", c.name, creates)
		}
		if len(read) != len(shots) {
			t.Errorf("%s: the other client got %d shot records for %d shots, want one a shot", c.name, len(read), len(shots))
			continue
		}
		for k, want := range shots {
			if read[k] != want {
				t.Errorf("%s: shot %d: the record reads %+v, want %+v (no ids)", c.name, k, read[k], want)
			}
			frame, ok := framed[want.activation]
			switch {
			case !ok:
				t.Errorf("%s: shot %d: no frame of the body carries activation %d", c.name, k, want.activation)
			case recordAt[k] > frame.index:
				t.Errorf("%s: shot %d: its record went at update %d, after the frame of its activation (%d)", c.name, k, recordAt[k], frame.index)
			case frame.volleys != want.volleys:
				t.Errorf("%s: shot %d: the frame keys the volley %d, the record %d", c.name, k, frame.volleys, want.volleys)
			}
		}
		if !c.owned {
			continue
		}
		owned, named := 0, 0
		for _, u := range a.boxes[p].entities[ownFrom:] {
			if u.Op == world.OpCreate && u.Entity >= projectiles.SeenFirst && u.Entity < projectiles.SeenFirst+projectiles.SeenSpan {
				owned++
			}
			if u.Entity == p.body && u.Ch2 != nil {
				raw, _ := u.Ch2.Bytes()
				if s, ok := readShot(raw); ok && s.ids {
					named++
				}
			}
		}
		if owned != len(shots) || named != len(shots) {
			t.Errorf("%s: the owner's client got %d creates and %d records with ids for %d shots, want one of each a shot", c.name, owned, named, len(shots))
		}
	}
}

// The client draws its own body drawnLag commands behind its prediction, and its finder searches from there: the
// trail gives the place 3 commands back, the oldest while it is short, and starts over with a new body.
func TestTheDrawnBodyIsThreeCommandsBack(t *testing.T) {
	a := newBench(t, practice([2]int{1, 0}))
	p := a.join(1, "P1", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroDoomfist)
	a.run(0.5)
	p.drawn = drawnTrail{}
	place := func(y float64) [3]float64 {
		p.mover.Position = [3]float64{1, y, 2}
		return p.drawnPosition()
	}
	if got := place(10); got != [3]float64{1, 10, 2} {
		t.Fatalf("first place: %v", got)
	}
	for y := 9.0; y > 4; y-- {
		place(y)
	}
	// places 10 9 8 7 6 5, then 4: 3 back is 7
	if got := place(4); math.Abs(got[1]-7) > 1e-9 {
		t.Fatalf("3 back: y %v, want 7", got[1])
	}
	p.body++
	if got := place(-1); got[1] != -1 {
		t.Fatalf("a new body's first place: %v", got)
	}
}

// Rank-pass's control on the Practice Range (logs/commands-20261031-155314.jsonl, frames 2052-2091): Doomfist strafes right
// into a Reaper bot, slides round it and stops in the corner between it and a slanted map shape. The client's move never moves
// another body, so its prediction holds the bot where the last
// snapshot put it, and it solves the corner with the bot's contact behind the slanted shape's (contacts.SetObstacles). With the
// bot's contact made again at the head every tick the server left him 6-7 mm inside the bot, the bot's own move pushed it
// 3.4 cm away and he followed it: every record of the corner failed the client's compare (POSWATCH, logs/dll-game1-20261031-155304.log
// 15:53:22.528-22.862, comp59 +0x760 moving each frame). Before the contact the path is the logged server's, whose records the
// client took (+0x760 held at 1987 through them).
// On main his client poses the bot from the records it was sent (obstaclesFor), so the bench sends them (RemoteMovements); the
// bot stands in his spawn room, whose drain takes an enemy on main, so damage is off (glorp-doom had no rooms).
func TestDoomfistStopsInTheCornerOfABotWithoutPushingIt(t *testing.T) {
	library := replayCollision(t)
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Collision = library
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	frame := uint32(300000)
	step := func(right int) {
		frame++
		doom.TakeCommands([]commands.Command{{Frame: frame, Right: right, Yaw: -32768, Subframe: commands.NoSubframe}})
		a.run(0.016)
		a.m.RemoteMovements(doom) // the transport's call: his client poses the bot from the records it was sent (obstaclesFor)
	}
	if err := a.m.Teleport(doom, [3]float64{55.9697265625, 1, 39.23046875}); err != nil {
		t.Fatal(err)
	}
	step(0)
	// He stands in his spawn room, where main refuses an enemy bot (the room's drain would kill it); glorp-doom had no rooms,
	// and an ally's contact is soft (contacts.Obstacle.Friendly), so the rooms go for this test.
	a.m.rooms = nil
	setSwitches(a, map[string]string{bodyscript.EnvNoDamage: "on"}) // and its drain still took the bot (glorp-doom had none)
	if _, err := a.m.SpawnBot(doom, guidname.HeroReaper); err != nil {
		t.Fatal(err)
	}
	var bot *Player
	for _, p := range a.m.players {
		if p.bot != nil {
			bot = p
		}
	}
	step(0)
	if err := a.m.Teleport(doom, [3]float64{54.5703125, 1, 34.4296875}); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		step(0)
	}
	stand := bot.mover.Position
	logged := [][2]float64{{54.619140625, 34.4296875}, {54.6962890625, 34.4296875}, {54.7841796875, 34.4296875}, {54.8720703125, 34.4296875},
		{54.9599609375, 34.4296875}, {55.0478515625, 34.4296875}}
	var path [][3]float64
	for i := range 40 {
		step(127)
		path = append(path, doom.mover.Position)
		if i < len(logged) && (doom.mover.Position[0] != logged[i][0] || doom.mover.Position[2] != logged[i][1]) {
			t.Fatalf("frame %d: at %v, the logged server's record is %v", 2052+i, doom.mover.Position, logged[i])
		}
		if bot.mover.Position != stand {
			t.Fatalf("frame %d: the bot moved from %v to %v", 2052+i, stand, bot.mover.Position)
		}
	}
	rest := path[len(path)-1]
	for i := 33; i < 40; i++ { // in the corner from frame 2085 on he stays where he is
		if path[i] != rest {
			t.Errorf("frame %d: at %v, then at %v: he creeps on in the corner", 2052+i, path[i], rest)
		}
	}
	if math.Abs(rest[0]-56.167) > 0.002 || math.Abs(rest[2]-34.0518) > 0.002 {
		t.Errorf("he stops at %v, want the corner at 56.167, 34.0518", rest)
	}
}

// The slam's point on an object that carries a body (a deck, as a lift or a platform) is kept in the object's frame, and
// the dive lands where the object has taken it. The client's finder writes #1883 the entity its point lies on
// and #431 the point in that entity's frame; the dive's MoveTo (0B27 n18,
// m_destinationEntity #1883, destination #431) turns it back out of the entity's frame at every step (
// ). From the dive's start one deck goes 3 m/s along x, another, turned a quarter about +Y with the point 2 m
// off its centre, turns 90 degrees a second: the dive ends on the point the finder found, where the deck has taken it;
// before, it ended where the point had been. The dive's target leads the point by the deck's velocity times the step
// , so the step after the snap, which the deck takes on a step, ends the dive on the point (within
// 5 mm); without the lead it ended a step's slide short (48 mm). The landing window's estimate of the arrival (n18's
// FramesLeft, from the flight's first step on) names the frame the dive ends in: the deck's motion is measured over its
// own tick, so it holds when the commands come two or three in one tick and none in the next (a slow link); measured
// from step to step, a burst's second step saw the deck stand still and the estimate came early.
// On main the follow and its lead are mover.pullFollow and the estimate mover.PullFramesLeft (the point carried on by its
// drift); the deck stands until the dive begins, as glorp-doom's did.
func TestDoomfistsSlamOnAMovingDeckLandsWhereTheDeckTookItsPoint(t *testing.T) {
	for _, c := range []struct {
		name    string
		at      [3]float64 // the deck's centre; the slam of this bench finds (54.6, 1.0, 88.9) on the bare floor (+30: outOfSpawnRoom)
		slide   float64    // how far it goes along x each tick
		horizon int        // the estimates checked: those at most this many frames ahead
		burst   int        // during the dive, the commands come this many in one tick every this many ticks
	}{
		{"sliding", [3]float64{54.5, 1.5, 59 + 30}, 3 * 0.016, 64, 1},
		// main: glorp-doom's "turned and turning" deck (yaw pi/2, turning pi/2 a second, the point 2 m off its centre) is not
		// built: a carrier says where it stood a tick before (the lead) only from its route or its runner's trail
		// (solid.poseBefore), and a route does not turn in place.
		{"sliding, two commands a tick", [3]float64{54.5, 1.5, 59 + 30}, 3 * 0.016, 64, 2},
		{"sliding, three commands a tick", [3]float64{54.5, 1.5, 59 + 30}, 3 * 0.016, 64, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, doom, _ := doomVersus(t, [3]float64{0, 0, 30})
			at := c.at
			deck := a.stand(60001, boxShape(block{-3, 3, -0.5, 0, -3, 3}, collision.Kept), at, true)
			entity := a.m.solids[deck].object.Entity()
			// main: the deck goes along a straight route at the slide's speed (a platform's follower, by the match's clock), so it
			// says where it stood a tick before (solid.poseBefore), as the cart does. The route goes on from where the deck stands
			// at the command after the dive's begin: the clock is the last command's frame time (Match.seeCommand), and the
			// bench's frames are not its ticks (bench-command-frames-trap).
			solid := &a.m.solids[deck]
			drive := func() {
				speed := float32(c.slide / 0.016)
				start := path.Vec{float32(at[0]) - speed*float32(a.m.clock()), float32(at[1]), float32(at[2])}
				up := path.Vec{0, 1, 0} // one segment, 1 km along x; the second waypoint only ends it
				solid.route = path.New([]path.Waypoint{{C: path.Vec{1000, 0, 0}, D: start, Up: up}, {D: path.Vec{start[0] + 1000, start[1], start[2]}, Up: up}})
				solid.follower = mapobjs.Follower{Speed: speed, Mode: path.ModeOnce}
			}
			frame := func() expr.Frame { // the deck's pose, as the match has it now
				a.m.refresh(solid, deck)
				at = solid.at
				q := solid.rotation
				return expr.Frame{Origin: expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, Rotation: [4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])}}
			}
			now := frame()
			before := now            // the deck's pose a tick before now
			var local, aim expr.Vec3 // the finder's point, in the deck's frame; the target of the dive's last step
			diving, ended, steps := false, false, 0
			estimates := map[int]int{} // command frame -> the command frame its arrival estimate names
			command := a.m.tick        // frames on the ticks: a route's clock is the command's frame time (bench-command-frames-trap)
			for i := range 120 {
				b := 0
				if i < 3 {
					b = doomUppercut
				}
				if i >= 33 && i < 47 {
					b |= doomSlam
				}
				before = now
				a.run(0.016)
				now = frame() // the deck moves in the match's tick, and the commands that come after it see it there
				n := 1        // the commands that come after this tick, each looked at once it ran
				if diving && c.burst > 1 {
					n = 0
					if i%c.burst == 0 {
						n = c.burst
					}
				}
				for range n {
					command++
					doom.TakeCommands([]commands.Command{{Frame: uint32(command), Buttons: b, Pitch: 3000, Subframe: commands.NoSubframe}})
					if solid.route == nil && diving { // the deck goes from the dive's start, as glorp-doom's
						drive()
					}
					for _, inst := range doom.bodyScript.Comp.Instances() {
						s := inst.State(9)
						if inst.Graph.Index != 0xB27 || s == nil {
							continue
						}
						v := func(id int) expr.Value {
							return inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id, "m_global": 0}, nil)
						}
						switch {
						case s.Active && !diving:
							diving = true
							point, _ := v(431).(expr.Vec3)
							if expr.ToEntity(v(1883)) == entity {
								local = point
							} else { // a world point: where it lies on the deck
								local = now.ToLocal(point)
							}
							if math.Abs(now.ToWorld(local).Y-at[1]) > 0.1 {
								t.Fatalf("the dive's point %v is not on the deck's top (y %.2f)", now.ToWorld(local), at[1])
							}
						case !s.Active && diving && !ended:
							// the step before snapped the body onto its target and this one, the arrival, left it there
							// (n18's exit caps are 0)
							ended = true
							if !near3(doom.mover.Position, [3]float64{aim.X, aim.Y, aim.Z}, 0.005) {
								t.Fatalf("command %d, the dive ended at %v, want the point the deck took to %v and its lead, %v (#1883 %v)",
									command, doom.mover.Position, now.ToWorld(local), aim, v(1883))
							}
							for from, arrival := range estimates {
								if arrival != command {
									t.Errorf("after command %d the dive's arrival was put at command %d; it ended in %d", from, arrival, command)
								}
							}
						}
						if s.Active && diving {
							// the client's target: the point where the deck has it, led by the deck's velocity times the step
							p := now.ToWorld(local)
							aim = expr.Vec3{X: p.X + now.Origin.X - before.Origin.X, Y: p.Y + now.Origin.Y - before.Origin.Y, Z: p.Z + now.Origin.Z - before.Origin.Z}
							if steps++; steps >= 2 { // st9 begins, then the flight's first step
								flight, has := inst.NodeState(inst.Graph.Node(18)).H.(interface{ FramesLeft() (int, bool) })
								if !has {
									t.Fatal("n18 has no arrival estimate (FramesLeft)")
								}
								if left, ok := flight.FramesLeft(); ok && left <= c.horizon {
									estimates[command] = command + left
								}
							}
						}
					}
				}
			}
			if !ended || len(estimates) == 0 {
				t.Fatalf("the dive began %v and ended %v, with %d estimates of its arrival", diving, ended, len(estimates))
			}
		})
	}
}

// A walking training bot brushes past Doomfist where he stands (the retries check's teleport to 93.767, -4, 20; game run
// 2026-11-03 12:15:11, logs/dll-game1-20261103-121259.log DIVEREC 9160-9165, commands-20261103-121309.jsonl). The server
// stepped him against the bot where it stood and pushed him from record 9160 on; his client steps him against the bot
// where it posed it, its records sampled at the command's frame time less its view delay (Extra 55 ms) and each put on the
// 1/256 m grid before the blend, and pushed him from 9161 on, less each step: 4 records reset. Each client step below is its
// first prediction from the state it had then: its own 9161, then 9162-9165 from the records 9160-9163 it was reset to (h
// DIVEREC lines). Before the ring sample (the bot where it stood, 1/256): the first push 42BB9180 419FDE00, not 9161's.
// On main the bots walk where their AI graphs send them (botBrain), and none walks past him there; the client draws a bot from the
// records it was sent (botAsSeen, sampleRing), so the records his client had are the walk glorp-doom's bot made on this bench
// (bot 12, its ticks 4556-4589: the walk of the game run, whose pushes it gave bit for bit), each tick's put in his view of the
// bot before the step.
func TestABodyMeetsAWalkingBotWhereItsClientDrewIt(t *testing.T) {
	library := replayCollision(t)
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Collision = library
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	walk := [][3]float64{ // glorp-doom's bot 12 at the end of its ticks 4556 on (1/1024 grid)
		{90.8818359375, -3.1904296875, 19.466796875}, // 4556
		{90.9541015625, -3.2333984375, 19.513671875}, // 4557
		{91.0263671875, -3.2763671875, 19.560546875}, // 4558
		{91.0986328125, -3.3193359375, 19.607421875}, // 4559
		{91.169921875, -3.3623046875, 19.654296875},  // 4560
		{91.2421875, -3.4052734375, 19.701171875},    // 4561
		{91.314453125, -3.4482421875, 19.748046875},  // 4562
		{91.38671875, -3.4912109375, 19.794921875},   // 4563
		{91.458984375, -3.5341796875, 19.841796875},  // 4564
		{91.53125, -3.5771484375, 19.888671875},      // 4565
		{91.6025390625, -3.6201171875, 19.935546875}, // 4566
		{91.6748046875, -3.6630859375, 19.982421875}, // 4567
		{91.7470703125, -3.7060546875, 20.029296875}, // 4568
		{91.8193359375, -3.7490234375, 20.076171875}, // 4569
		{91.8916015625, -3.7919921875, 20.123046875}, // 4570
		{91.962890625, -3.8349609375, 20.169921875},  // 4571
		{92.03515625, -3.8779296875, 20.216796875},   // 4572
		{92.107421875, -3.9208984375, 20.263671875},  // 4573
		{92.1796875, -3.9638671875, 20.310546875},    // 4574
		{92.2548828125, -4, 20.359375},               // 4575
		{92.3349609375, -4, 20.412109375},            // 4576
		{92.4150390625, -4, 20.46484375},             // 4577
		{92.4951171875, -4, 20.517578125},            // 4578
		{92.5751953125, -4, 20.5703125},              // 4579
		{92.6552734375, -4, 20.623046875},            // 4580
		{92.7353515625, -4, 20.67578125},             // 4581
		{92.8154296875, -4, 20.728515625},            // 4582
		{92.8955078125, -4, 20.78125},                // 4583
		{92.9755859375, -4, 20.833984375},            // 4584
		{93.0556640625, -4, 20.88671875},             // 4585
		{93.1357421875, -4, 20.939453125},            // 4586
		{93.2158203125, -4, 20.9921875},              // 4587
		{93.2958984375, -4, 21.044921875},            // 4588
		{93.3759765625, -4, 21.09765625},             // 4589
	}
	const first = 4556 // glorp-doom's tick of walk[0]
	bot := a.m.bots[12]
	view := doom.botViews[bot]
	if view == nil {
		t.Fatal("his client has no view of the bot")
	}
	offset := 0 // glorp-doom's tick less the bench's
	step := func() {
		view.ring = view.ring[:0]
		for i, at := range walk {
			if tick := first + i - offset; tick <= a.m.tick {
				view.ring = append(view.ring, seenRecord{tick: tick, at: at})
			}
		}
		// the client's commands ran 2 frames ahead of the server's tick, with 55 ms of view delay (commands log)
		doom.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 2), Yaw: -39, Pitch: 2006, Extra: 55,
			Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
	bits := func(v float64) uint32 { return math.Float32bits(float32(v)) }
	at := func(x, z uint32) [3]float64 {
		return [3]float64{float64(math.Float32frombits(x)), -4, float64(math.Float32frombits(z))}
	}
	if err := a.m.Teleport(doom, [3]float64{93.767, -4.0, 20.0}); err != nil {
		t.Fatal(err)
	}
	offset = -1 << 20 // no records yet: the stand
	step()
	stand := doom.mover.Position
	offset = 4558 - a.tick // glorp-doom's steps from its tick 4558 (the first whose sample has two records) to its first push
	for a.tick+offset < 4584 {
		step()
		if doom.mover.Position != stand {
			t.Fatalf("pushed from %v to %v at glorp-doom's tick %d, before the client's first push", stand, doom.mover.Position, a.tick+offset)
		}
	}
	step()
	check := func(record string, wantX, wantZ uint32, touching bool) {
		t.Helper()
		got := doom.mover.Position
		if bits(got[0]) != wantX || bits(got[2]) != wantZ || doom.mover.Flags()&mover.Touching != 0 != touching {
			t.Fatalf("%s: at x %08X z %08X touching %v, the client's step %08X %08X touching %v", record, bits(got[0]),
				bits(got[2]), doom.mover.Flags()&mover.Touching != 0, wantX, wantZ, touching)
		}
	}
	check("first push (the client's 9161)", 0x42BB8D80, 0x419FF000, true)
	for _, c := range []struct {
		record       string
		fromX, fromZ uint32
		wantX, wantZ uint32
		touching     bool
	}{
		{"9162 from record 9160", 0x42BB9180, 0x419FDE00, 0x42BB9600, 0x419FCC00, true},
		{"9163 from record 9161", 0x42BB9900, 0x419FC000, 0x42BB9C00, 0x419FB400, true},
		{"9164 from record 9162", 0x42BB9D80, 0x419FAA00, 0x42BB9E80, 0x419FA400, true},
		{"9165 from record 9163", 0x42BB9F00, 0x419FA200, 0x42BB9F00, 0x419FA200, false},
	} {
		doom.mover.Relocate(at(c.fromX, c.fromZ))
		step()
		check(c.record, c.wantX, c.wantZ, c.touching)
	}
}

// The slam's wave (0B27 st44, the data's one instant Shockwave) goes in none of his own frames: his client begins it by its own
// chain (37 -> 60 -> 44), and a frame with it on that reached him before his own begin began it from the frame, which follows
// no link to node 102, the explosion (glorp-doom, 2026-10-14; nodes.shockwave.OwnersOwn). The server still begins it, and the
// other clients get it on in one frame (TestS120SlamWaveGoesOnToTheEnemysClient). Ground slams and air slams, the air ones
// also into a wall halfway along the way.
func TestHisOwnFramesNeverCarryTheSlamsWaveOn(t *testing.T) {
	for _, c := range []struct {
		raise float64
		pitch int
		wall  *block
	}{{0, 0, nil}, {6, 7500, nil}, {6, 3000, nil}, {6, 7500, &block{44, 64, 1, 4.5, 76.3, 76.8}}, {6, 3000, &block{44, 64, 1, 3.5, 79.3, 79.8}}} {
		var blocks []block
		if c.wall != nil {
			blocks = append(blocks, *c.wall)
		}
		a, doom, _ := doomVersus(t, [3]float64{200, 0, 0}, blocks...)
		if c.raise > 0 {
			at := doom.mover.Position
			doom.mover.Relocate([3]float64{at[0], at[1] + c.raise, at[2]})
			a.run(0.016)
		}
		slam := stateOn(doom.bodyScript.Comp, 0xB27, 44)
		if slam == nil {
			t.Fatal("no 0B27 state 44 on his body")
		}
		l := newPacedLink(t, a, doom, slam.Inst.ID)
		for i := range 150 {
			b := 0
			if i >= 2 && i < 6 {
				b = doomSlam
			}
			a.press(doom, b, 1, 1, 0, c.pitch)
			l.step()
		}
		l.flush()
		name := fmt.Sprintf("raise %.0f pitch %d wall %v", c.raise, c.pitch, c.wall != nil)
		if slam.Begun == 0 {
			t.Fatalf("%s: the server never began the wave", name)
		}
		// nor its subgraph's states (n93, the damage on #375): his client ends them with its own wave, inside its begin's
		// frame, and a frame with n93 on rolled it back (ZZ_slam_over at 80 ms, 2026-11-20)
		kids := slam.Inst.FollowStates(slam.Node, "m_subgraphPlug")
		if len(kids) == 0 {
			t.Fatalf("%s: the wave has no subgraph states", name)
		}
		for _, chunk := range l.chunks {
			if chunk.states[44] {
				t.Fatalf("%s: his frame at CmFD %d carries the wave on", name, chunk.cmfd)
			}
			for _, kid := range kids {
				if chunk.states[kid.Index] {
					t.Fatalf("%s: his frame at CmFD %d carries the wave's state %d on", name, chunk.cmfd, kid.Index)
				}
			}
		}
	}
}
