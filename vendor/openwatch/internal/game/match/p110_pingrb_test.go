// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// meiChunks is Mei casting Ice Wall on the map's floor and Blizzard among two foes, her client trip ticks away (ackDelay):
// for each owner chunk of her body, by its CmFD (the command frame her client applies it as), what it leaves her client holding
// of Ice Wall's (0x622) and Blizzard's (0x64A) instances and of the entity variables Blizzard stacks (0x34A, 0x3926). watch,
// when set, sees each sent variable of 0x622 at every tick.
func meiChunks(t *testing.T, trip int, watch func(frame int, inst, id int, value expr.Value)) map[int]string {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"A", tankHero, 1}, sceneHero{"B", tankHero, 1})
	mei, a, b := s.order[0], s.order[1], s.order[2]
	s.placeFrom(mei, mei, [3]float64{0, 0, 30})
	s.placeFrom(a, mei, [3]float64{-2, 0, 8})
	s.placeFrom(b, mei, [3]float64{2, 0, 8})
	s.a.ackDelay(mei, trip, nil)
	stream := mei.bodyScript.Stream
	chunks := map[int]string{}
	look := func() {
		snap := stream.LastSent()
		if snap == nil || stream.CMFD() == 0 {
			return
		}
		var lines []string
		for _, e := range snap.States.Flat() {
			if g := snap.Instances[e.Key[0]].Graph; (g == 0x622 || g == 0x64A) && e.Value.Active {
				lines = append(lines, fmt.Sprintf("graph %X state %d", g, e.Key[1]))
			}
		}
		for _, e := range snap.Vars.Flat() {
			g := snap.Instances[e.Key[0]].Graph
			if e.Key[0] == 0 && e.Key[1] != 0x34A && e.Key[1] != 0x3926 || e.Key[0] != 0 && g != 0x622 && g != 0x64A {
				continue
			}
			if watch != nil && g == 0x622 {
				watch(mei.bodyScript.Frame, e.Key[0], e.Key[1], e.Value.Value)
			}
			lines = append(lines, fmt.Sprintf("graph %X var %X = %#v %v", g, e.Key[1], e.Value.Value, e.Value.Bindings))
		}
		chunks[stream.CMFD()] = strings.Join(lines, "\n")
	}
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	step := func(seconds float64, in input) {
		for i := 0; i < int(seconds/0.016); i++ {
			s.drive(0.016, actor{mei, steady(in)}, idle(a), idle(b))
			look()
		}
	}
	step(0.5, input{pitch: 2500})
	step(0.1, input{buttons: btnAbility2, held: true, pitch: 2500}) // Ice Wall's aim
	step(0.4, input{pitch: 2500})
	step(0.1, input{buttons: btnPrimary, held: true, pitch: 2500}) // its confirm
	step(1, input{pitch: 2500})
	if len(s.madeOf(iceWallPillar)) == 0 {
		t.Fatal("Ice Wall stood no piece")
	}
	if _, err := s.a.m.FillUltimate(mei, 1); err != nil {
		t.Fatal(err)
	}
	step(0.3, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnUltimate, pitch: 4000, held: true}) // Blizzard: the throw follows its 0.5 s wait (0x64A n6)
	step(0.5, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnPrimary, pitch: 4000, held: true})
	step(1, input{pitch: 4000, held: true})
	return chunks
}

// Catches: a server that runs its owner's graphs differently when the owner's client is far away (p110_pingrb: Mei at
// 230 ms, 77 rollback rows against 5 near). A chunk her client applies at a 230 ms trip leaves it with what the chunk of the
// same CmFD leaves a near client with: Ice Wall's and Blizzard's states and variables are those of the same command frame
// whatever the acknowledgements' delay. A misprediction that only shows far then comes from the client's own replay of its
// unconfirmed frames, not from a branch the server took on a late input or a timer read at another tick.
func TestMeisOwnGraphsRunTheSameFrameByFrameAtAHighPing(t *testing.T) {
	t.Parallel()
	near := meiChunks(t, 0, nil)
	far := meiChunks(t, pingTrip, nil)
	var frames []int
	for k := range far {
		if _, ok := near[k]; ok {
			frames = append(frames, k)
		}
	}
	slices.Sort(frames)
	if len(frames) < len(far)*9/10 {
		t.Fatalf("only %d of the %d chunks at a %d-tick trip have a near one of the same CmFD", len(frames), len(far), pingTrip)
	}
	t.Logf("%d chunks of the same CmFD compared (%d near, %d far)", len(frames), len(near), len(far))
	for _, k := range frames {
		if near[k] != far[k] {
			t.Fatalf("the chunk of CmFD %d leaves a near client with\n%s\nand one at a %d-tick trip with\n%s", k, near[k], pingTrip, far[k])
		}
	}
}

// Catches: Ice Wall put on the map's floor writing a null entity to its carrier variable (#1883 BasedEntity, the aim's
// m_out_surfaceEntity), which the client never writes from the aim: it keeps its own integer 0 (0x622 n100), and every confirm was
// a rollback (desync v075B0005 0.2 client / 0.A server, p110_g10delta's runs at 230 ms and the near p110_meicrash one).
func TestIceWallOnTheFloorLeavesItsCarrierVariableAsTheClientDoes(t *testing.T) {
	t.Parallel()
	seen := false
	meiChunks(t, 0, func(frame int, inst, id int, value expr.Value) {
		if id != 0x75B {
			return
		}
		seen = true
		if _, isEntity := value.(expr.Entity); isEntity {
			t.Fatalf("frame %d: Ice Wall on the floor sends #1883 (instance %d) as the entity %#v; the client holds its own 0", frame, inst, value)
		}
	})
	if !seen {
		t.Log("#1883 is not sent: the client keeps its own value")
	}
}

// Catches: a value watch (STUStatescriptStateWatch) that writes the old value into its Previous variable as the plain value. The client's
// drain copies the state's list of what it saw into the variable, so Doomfist's hand cannon left
// #7457 (0xD0A n62, the Previous of AmmoInClip) a list of one on his client and a number on the server: 50 real rollback
// rows in the user's 300 ms session (dll-game1-20261103-161746).
func TestAValueWatchLeavesThePreviousValueAsAListOfOne(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	s.a.ackDelay(df, pingTrip, nil)
	stream := df.bodyScript.Stream
	seen := 0
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	for i := 0; i < 220; i++ {
		in := input{held: true}
		if i >= 40 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{df, steady(in)}, idle(a))
		snap := stream.LastSent()
		if snap == nil {
			continue
		}
		for _, e := range snap.Vars.Flat() {
			if e.Key[0] == 0 || e.Key[1] != 7457 || snap.Instances[e.Key[0]].Graph != 0xD0A {
				continue
			}
			list, ok := e.Value.Value.(expr.Array)
			if !ok || len(list) != 1 {
				t.Fatalf("tick %d: Doomfist's #7457 (0xD0A n62's Previous) is %#v, the client's is a list of one", i, e.Value.Value)
			}
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("no shot changed Doomfist's AmmoInClip: #7457 never sent")
	}
}

// Catches: an owner frame that gives the owner's client the server's id of a projectile its client made itself. Doomfist's
// hand cannon (0xD0A n5, prediction byte set) writes the client's own shell into #1752; the server's
// id there, arriving a round trip after each shot, changed it again and ran n66 "when #1752 changes" and its Wait n68 on the
// client only (81 real episodes in the user's 300 ms session). Mei's Blizzard #5875 (0x64A n9) is one too.
func TestAnOwnerFrameLeavesTheClientsOwnProjectileInItsVolleysVariable(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	s.a.ackDelay(df, pingTrip, nil)
	stream := df.bodyScript.Stream
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	shots := 0
	for i := 0; i < 220; i++ {
		in := input{held: true}
		if i >= 40 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{df, steady(in)}, idle(a))
		for _, inst := range df.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0xD0A && inst.FindVar(expr.InstanceScope, 1752, false) != nil && inst.FindVar(expr.InstanceScope, 1752, false).Value() != nil {
				shots++
			}
		}
		snap := stream.LastSent()
		if snap == nil {
			continue
		}
		for _, e := range snap.Vars.Flat() {
			if e.Key[0] != 0 && e.Key[1] == 1752 && snap.Instances[e.Key[0]].Graph == 0xD0A {
				t.Fatalf("tick %d: Doomfist's client is given the server's #1752 = %#v over its own shell", i, e.Value.Value)
			}
		}
	}
	if shots == 0 {
		t.Fatal("the server's hand cannon never wrote #1752: no shot")
	}
}

// Catches: a volley that changes the type of its ammunition variable. Doomfist's AmmoInClip #53 is a float once a shell regrew
// (0xD0A n35, #53 + 1.0); his client's volley leaves that float in the variable at its begin, so the Previous of n62 (#7457)
// takes the float at the shot, and its output is an integer (getter slot 0: type 2; end bake: integer
// setter). The server's begin wrote an integer (#7457 1 against the client's 1.0, run 20261103-165146, 300 ms),
// and af9d81dd made its output a float (#53 0.0 against the client's integer 0).
func TestAVolleyKeepsItsAmmunitionAFloatWhenItsVariableHeldOne(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	var cannon *runtime.Instance
	value := func(id int) expr.Value {
		if v := cannon.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	shots, lastStart := 0, -1
	for i := 0; i < 190; i++ {
		in := input{held: true}
		if i >= 40 { // four shells, then the first one that regrows, fired as it comes (about tick 163)
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{df, steady(in)}, idle(a))
		for _, inst := range df.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0xD0A {
				cannon = inst
			}
		}
		volley := cannon.MadeState(2) // n5
		if volley == nil || volley.Start == lastStart || volley.Start == 0 {
			continue
		}
		lastStart, shots = volley.Start, shots+1
		if shots < 5 { // the clip's own four shells
			continue
		}
		if now := value(53); !isIntBelow4(now) {
			t.Fatalf("tick %d: Doomfist's #53 after the shot of a regrown shell is %#v (%T), want the output's integer", i, now, now)
		}
		if list, ok := value(7457).(expr.Array); !ok || len(list) != 1 || !isFloatBelow4(list[0]) {
			t.Fatalf("tick %d: Doomfist's #7457 (n62's Previous) after the shot of a regrown shell is %#v, want a list of the regrown float", i, value(7457))
		}
		return
	}
	t.Fatalf("%d shots, no shot of a regrown shell", shots)
}

func isIntBelow4(v expr.Value) bool { n, ok := v.(int); return ok && n < 4 }

func isFloatBelow4(v expr.Value) bool { f, ok := v.(float64); return ok && f < 4 }

// Catches: a volley's made-entity write landing at the next frame's start. The client's is a queued kind-4 write stamped with
// the clock the frame's Statescript update leaves, 16S+15, and its record of the shot's frame S already
// has what it begins: Doomfist's 0xD0A n66 "when #1752 changes" has its 0.05 s Wait n68 (DLL slot i10n64) on at the end of S.
// Live 20261108-live_7cc6ed57 (match 65460959, taps): 34 rollbacks, each at the frame of a press shot (44775: #53 3 -> 2,
// fire anims n51/n54 on both sides), client n68 on, server off (the server's write ran at 16(S+1)); none a frame later. Its
// end at 16S+65 is in S+4, so n68 holds S..S+3 (p110 2745: the client's n68 still on at shot+3 where a write at the
// begin's 16S ended it a frame early).
func TestAVolleysMadeEntityWriteLandsAtItsFramesEnd(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0}, sceneHero{"A", tankHero, 1})
	df, a := s.order[0], s.order[1]
	s.placeFrom(df, df, [3]float64{0, 0, 30})
	s.placeFrom(a, df, [3]float64{0, 0, 8})
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	const volley, wait = 2, 41 // 0xD0A n5 (state 2) and n68 (state 41)
	shots, shotFrame := 0, -1
	for i := 0; i < 160; i++ {
		in := input{held: true}
		if i >= 40 && i%32 < 7 { // taps of 7 frames, 32 apart, as the recording's
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{df, steady(in)}, idle(a))
		var inst *runtime.Instance
		for _, each := range df.bodyScript.Comp.Instances() {
			if each.Graph != nil && each.Graph.Index == 0xD0A {
				inst = each
			}
		}
		if inst == nil || inst.MadeState(volley) == nil {
			continue
		}
		frame, ms := inst.Comp.Frame, inst.Comp.FrameMS
		if v := inst.MadeState(volley); v.Start/ms == frame && v.Start != 0 {
			shots, shotFrame = shots+1, frame
		}
		w := inst.MadeState(wait)
		on := w != nil && w.Active
		switch {
		case frame == shotFrame && (!on || w.Start != frame*ms+ms-1):
			t.Fatalf("shot %d (frame %d): n68 is not begun at the shot frame's end (%d ms): %v", shots, frame, frame*ms+ms-1, w)
		case frame > shotFrame && frame <= shotFrame+3 && !on:
			t.Fatalf("shot %d: n68 is off at shot+%d; the client's holds it to shot+3", shots, frame-shotFrame)
		case frame == shotFrame+4 && on:
			t.Fatalf("shot %d: n68 is still on at shot+4 (begun %d ms); its 50 ms end at %d is in that frame", shots, w.Start, (shotFrame+1)*ms+49)
		}
	}
	if shots < 3 {
		t.Fatalf("%d shots of the hand cannon, want at least 3", shots)
	}
}
