// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/vec"
)

// Spectate and static camera tests, after main's spectate_test.go (origin/main); the view target is read from what the
// match queued for the spectator's player entity (watchSent: the 44 update's second field, showWatched) instead of
// decoding the record. The spectate controls' values (actions 10/11/17-28/41, Lock On 0x10) are from the client's tables
// (spectate.go); the clicks and Space follow retail as the user described it (2026-11-22).

// spectateBench is a Practice Range match with Alpha (Soldier) and Bravo (Genji) on team 0 and the spectator Charlie.
func spectateBench(t *testing.T) (a *bench, alpha, bravo, watcher *Player) {
	t.Helper()
	a = newBench(t, practice([2]int{2, 0}))
	alpha, bravo = a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	watcher = a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	for _, p := range []*Player{alpha, bravo, watcher} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroSoldier76)
	a.pick(bravo, guidname.HeroGenji)
	a.run(0.5)
	return a, alpha, bravo, watcher
}

// spectatorUpdates counts the updates queued for the spectator's own player entity (its 44 view target among them).
func spectatorUpdates(a *bench, p *Player) int {
	n := 0
	for _, u := range a.boxes[p].entities {
		if u.Entity == p.entity && u.Op == world.OpUpdate {
			n++
		}
	}
	return n
}

// pressAction gives the spectator a command with the action, then one that keeps it (no second press).
func pressAction(a *bench, frame *uint32, p *Player, action int) {
	*frame++
	p.TakeCommands([]commands.Command{
		{Frame: *frame, Action: action, Subframe: commands.NoSubframe},
		{Frame: *frame + 1, Action: action, Subframe: commands.NoSubframe},
	})
	*frame++
	a.run(0.1)
}

// A spectator starts in its own camera, the free cam (its camera's 055A runs SpectateSelf at its entry, n53); Spectate Next
// watches the first player it can, and its player entity names that body as its view target; Spectate Next again the next
// player, Spectate Previous the one before, Spectate Player 1 the first team's first. Each change is sent.
func TestASpectatorsCameraFollowsAPlayer(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	w := a.m.watchable() // the range's training bots among them, in the match's order
	if len(w) < 3 {
		t.Fatalf("got %d watchable players, want Alpha, Bravo and more", len(w))
	}
	if watcher.watching != nil || watcher.watchSent != watcher.camera {
		t.Fatalf("at the start: got the spectator watching %v (sent %X), want its own camera %X", watcher.watching, watcher.watchSent, watcher.camera)
	}
	frame := uint32(a.tick)
	pressAction(a, &frame, watcher, spectateNext)
	at := 0
	if watcher.watching != w[at] || watcher.watchSent != w[at].body {
		t.Fatalf("Spectate Next from the free cam: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, w[at].name)
	}
	pressAction(a, &frame, watcher, 0) // let go: the next Spectate Next is a new press
	pressAction(a, &frame, watcher, spectateNext)
	pressAction(a, &frame, watcher, 0)
	at = 1 // not Spectate Player 1's (w[0]), so each step below changes the view
	if watcher.watching != w[at] || watcher.watchSent != w[at].body {
		t.Fatalf("Spectate Next again: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, w[at].name)
	}
	next := func(k int) *Player { return w[(at+k)%len(w)] }
	first := a.m.spectatedPlayer(0)
	if first == nil {
		t.Fatal("Spectate Player 1 names nobody")
	}
	steps := []struct {
		name   string
		action int
		want   *Player
	}{
		{"Spectate Next", spectateNext, next(1)},
		{"Spectate Previous", spectatePrevious, next(0)},
		{"Spectate Player 1", spectatePlayer1, first},
	}
	for _, s := range steps {
		before := spectatorUpdates(a, watcher)
		pressAction(a, &frame, watcher, s.action)
		if watcher.watching != s.want || watcher.watchSent != s.want.body {
			t.Fatalf("%s: got %s (sent %X), want %s body %X", s.name, watcher.watching.name, watcher.watchSent, s.want.name, s.want.body)
		}
		if spectatorUpdates(a, watcher) == before {
			t.Fatalf("%s: no view target update was sent", s.name)
		}
	}
	// a held action is no second press: a later command that keeps Spectate Next leaves the watch where the press put it
	// (a command keeps the action of the one before unless it changes it; another action is a new press)
	pressAction(a, &frame, watcher, spectateNext)
	held := watcher.watching
	frame++
	watcher.TakeCommands([]commands.Command{{Frame: frame, Action: spectateNext, Subframe: commands.NoSubframe}})
	a.run(0.1)
	if watcher.watching != held {
		t.Fatalf("a kept action moved the watch from %s to %s", held.name, watcher.watching.name)
	}
}

// A spectator is no player of a team: it has no hero and the team players never watch.
func TestASpectatorIsNotWatchable(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	for _, p := range a.m.watchable() {
		if p == watcher {
			t.Fatal("the spectator is among the players a spectator can watch")
		}
	}
	if watcher.hasBody {
		t.Fatal("the spectator has a hero body")
	}
}

// Left click (Lock On, button 0x10) watches the next player, right click (Target Under Reticle, action 41) the one before,
// and Space (Toggle 3P, action 14) goes to the free cam, which stays until a click (user, 2026-11-22: retail's controls).
func TestSpectatorClicksCycleAndSpaceGoesToTheFreeCam(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	w := a.m.watchable()
	if watcher.watching != nil || watcher.watchSent != watcher.camera {
		t.Fatalf("at the start: got %v (sent %X), want the free cam %X", watcher.watching, watcher.watchSent, watcher.camera)
	}
	frame := uint32(a.tick)
	click := func() {
		frame++
		watcher.TakeCommands([]commands.Command{
			{Frame: frame, Subframe: commands.NoSubframe},
			{Frame: frame + 1, Buttons: spectateLockOn, Subframe: commands.NoSubframe},
			{Frame: frame + 2, Subframe: commands.NoSubframe},
		})
		frame += 2
		a.run(0.1)
	}
	click()
	at := 0
	if watcher.watching != w[at] || watcher.watchSent != w[at].body {
		t.Fatalf("left click from the free cam at the start: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, w[at].name)
	}
	click()
	if want := w[(at+1)%len(w)]; watcher.watching != want || watcher.watchSent != want.body {
		t.Fatalf("left click: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, want.name)
	}
	pressAction(a, &frame, watcher, spectateReticle)
	if want := w[at]; watcher.watching != want || watcher.watchSent != want.body {
		t.Fatalf("right click: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, want.name)
	}
	pressAction(a, &frame, watcher, spectateToggle3P)
	a.run(0.5)
	if watcher.watching != nil || watcher.watchSent != watcher.camera {
		t.Fatalf("Space: got %v (sent %X), want the free cam %X", watcher.watching, watcher.watchSent, watcher.camera)
	}
	click()
	if watcher.watching != w[0] || watcher.watchSent != w[0].body {
		t.Fatalf("left click in the free cam: got %v (sent %X), want %s", watcher.watching, watcher.watchSent, w[0].name)
	}
}

// Static Camera 1 to 9 (actions 29 to 37) put a spectator's view on the static cameras where its camera runs no graphs (graph
// data without the camera; with them the camera flies there, TestAStaticCameraKeyFliesTheSpectatorsCameraThere): the first
// press makes its static camera entity there and names it the view target, the next moves it with a jump (a new break
// count), and Spectate Next takes the view back to a player. Each camera looks at the point it shows; only spectators are
// sent the cameras (20312).
func TestASpectatorLooksThroughStaticCameras(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	a := newBench(t, game)
	if cams := a.m.staticCameras(); len(cams) < 2 { // a second team's spawn gives a second camera
		sp := a.m.maps.Spawns[0]
		a.m.maps.Spawns = append([]catalog.Spawn{}, a.m.maps.Spawns...)
		a.m.maps.Spawns = append(a.m.maps.Spawns, catalog.Spawn{Team: 1 - max(sp.Team, 0), Position: [3]float64{sp.Position[0] + 20, sp.Position[1], sp.Position[2]}, Yaw: sp.Yaw + 90})
	}
	cams := a.m.staticCameras()
	if len(cams) < 2 {
		t.Fatalf("got %d static cameras, want two", len(cams))
	}
	at, facing := [3]float64{10, 5, -20}, [3]float64{0, 0, 1}
	c := a.m.staticCameraAt(at, facing)
	if look := vec.Normalize(vec.Sub(at, c.position)); vec.Dot(combat.Aim(c.yaw, c.pitch), look) < 0.9999 {
		t.Fatalf("a camera at %v with yaw %d and pitch %d does not look at %v", c.position, c.yaw, c.pitch, at)
	}
	alpha := a.join(1, "Alpha", 0)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	a.spawn(alpha)
	a.spawn(watcher)
	a.pick(alpha, guidname.HeroSoldier76)
	a.run(0.5)
	watcher.cameraScript = nil // the server's own view entity: a camera without graphs (the Objective Camera's too)
	frame := uint32(a.tick)
	pressAction(a, &frame, watcher, staticCamera1)
	var made, moved *world.EntityUpdate
	for _, u := range a.boxes[watcher].entities {
		if u.Entity == watcher.staticView && u.Op == world.OpCreate {
			made = u
		}
	}
	if watcher.staticView == 0 || made == nil || made.Movement == nil || made.Movement.Position != cams[0].position {
		t.Fatalf("no static camera entity at %v after Static Camera 1", cams[0].position)
	}
	if watcher.watchSent != watcher.staticView || !watcher.staticOn {
		t.Fatalf("got view target %X after Static Camera 1, want the static camera %X", watcher.watchSent, watcher.staticView)
	}
	pressAction(a, &frame, watcher, staticCamera1+1)
	for _, u := range a.boxes[watcher].entities {
		if u.Entity == watcher.staticView && u.Op != world.OpCreate && u.Movement != nil {
			moved = u
		}
	}
	if moved == nil || moved.Movement.Position != cams[1].position || moved.Movement.Break != 1 {
		t.Fatalf("the static camera was not moved to %v with a jump after Static Camera 2", cams[1].position)
	}
	pressAction(a, &frame, watcher, spectateNext)
	if watcher.staticOn || watcher.watchSent != alpha.body {
		t.Fatalf("got view target %X after Spectate Next, want Alpha's body %X", watcher.watchSent, alpha.body)
	}
	sent := 0
	for _, m := range a.boxes[watcher].sent {
		if m.id != messages.StaticCameraID {
			continue
		}
		entry := jamcodec.MessageAt(m.value, "+0x78")
		if key, index := jamcodec.UintAt(entry, "+0x0"), jamcodec.UintAt(entry, "+0x20"); key != a.m.maps.MapGUID || index != uint64(sent%len(cams)) {
			t.Fatalf("20312 %d has key 0x%X and index %d, want the map's GUID 0x%X and %d", sent, key, index, a.m.maps.MapGUID, sent)
		}
		sent++
	}
	if sent == 0 {
		t.Fatal("the spectator was sent no static camera (20312)")
	}
	for _, m := range a.boxes[alpha].sent {
		if m.id == messages.StaticCameraID {
			t.Fatal("a player on a team was sent a static camera")
		}
	}
}

// joinWithSpec adds a player of the spec whose game is connected (main's bench helper).
func (a *bench) joinWithSpec(spec gamehost.PlayerSpec) *Player {
	a.t.Helper()
	p := a.add(spec)
	box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
	p.Attach(box)
	a.boxes[p] = box
	return p
}

// A spectator's cameras are made with their movement state at the tick (world.CreateFrameBack), as a body is: the static
// camera (the server's view entity of a camera without graphs) jumps by records at the next presses, which the client takes
// only above the create's frame; one frame back (0xFFFFFFFE) it stayed at the first camera on
// the client.
func TestASpectatorsCamerasAreMadeAtTheTick(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	watcher.cameraScript = nil
	frame := uint32(a.tick)
	pressAction(a, &frame, watcher, staticCamera1)
	cams := a.m.staticCameras()
	comps := world.Components{{Index: 26, Values: []any{uint64(spectatorBit)}}}
	for _, c := range []struct {
		name     string
		entity   uint32
		at       [3]float32
		rotation [4]float32
	}{
		{"own camera", watcher.camera, [3]float32{}, [4]float32{}},
		{"static camera", watcher.staticView, floats(cams[0].position), rotation(cams[0].yaw)},
	} {
		var made *world.EntityUpdate
		for _, u := range a.boxes[watcher].entities {
			if u.Entity == c.entity && u.Op == world.OpCreate {
				made = u
			}
		}
		if made == nil || made.Build == nil || made.Movement == nil {
			t.Fatalf("%s: no create of %X", c.name, c.entity)
		}
		got, err := made.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		o := world.DefaultCreate()
		o.Flags = bodyFlags
		o.Position, o.Rotation = c.at, c.rotation
		if c.name == "own camera" {
			o.Position, o.Rotation = watcher.spectatorView()
		}
		o.Movement = made.Movement
		o.FrameBack = world.CreateFrameBack(a.m.tick)
		want, err := world.Create(0, guidname.EntityCamera, comps, o)
		if err != nil {
			t.Fatal(err)
		}
		gb, _ := got.Bytes()
		wb, _ := want.Bytes()
		if !slices.Equal(gb, wb) {
			t.Fatalf("%s: the create's movement state is not at the tick %d", c.name, a.m.tick)
		}
	}
}

// A spectator's camera is made under its first body's id (p.camera = p.body), so a hero body for it would be a create of the
// camera's entity with the own body's components: the client took it as an update of the camera (definition 0123) and left
// ("Failed to deserialize component update for 0x0400000000000123 PE:{A0001101}/51, 0 of 3", Assert.log 2026-11-22 01:05:31).
// The lobby's hero command is refused for a spectator, and so is a move to a team with no room (the bench's team 2 has no
// places); the camera stays the one create of its id. A move to a team with room is TestASpectatorJoinsATeamWhileTheMatchRuns.
func TestASpectatorGetsNoHeroBody(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	a.m.SwitchHero(watcher, guidname.HeroGenji)
	a.run(0.5)
	if watcher.hasBody {
		t.Fatal("the lobby's hero command gave a spectator a hero body")
	}
	if err := a.m.changeTeam(watcher, 1); !errors.Is(err, gamehost.ErrNoTeam) || watcher.team != gamehost.SpectatorTeam {
		t.Fatalf("a spectator moved to team 2 while the match runs: got %v, team %d; want %v and the spectators", err, watcher.team, gamehost.ErrNoTeam)
	}
	a.m.SwitchHero(watcher, guidname.HeroGenji)
	a.run(0.5)
	creates := 0
	for _, u := range a.boxes[watcher].entities {
		if u.Entity == watcher.camera && u.Op == world.OpCreate {
			creates++
		}
	}
	if watcher.hasBody || creates != 1 {
		t.Fatalf("got a spectator with a hero body %v and %d creates of its camera's id %X, want none and one", watcher.hasBody, creates, watcher.camera)
	}
}

// In a mode whose controllers run from their graphs a spectator runs none, with hero select
// shut: the mode's team controller (0C90 for Control) opens hero select at its state 1, which a spectator got live (2026-11-22
// 21:12:29, "controller runs from its graph 0C90", then a Hanzo pick).
func TestASpectatorsControllerDoesNotRunATeamsGraph(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	blue := a.join(1, "blue", 0)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	a.spawn(blue)
	a.spawn(watcher)
	a.run(2)
	if !a.m.controllerFromGraph() || blue.controller == nil {
		t.Fatal("the bench's controllers do not run from their graphs")
	}
	if watcher.controller != nil || watcher.selectOpen {
		t.Fatalf("got the spectator's controller from a graph %v, hero select open %v; want none, shut", watcher.controller != nil, watcher.selectOpen)
	}
}

// A spectator with nobody to watch looks through its own camera, retail's free cam (user, 2026-11-22: with no heroes yet
// the spectator flies around). Its camera's 055A put it there (SpectateSelf, n53), so it stays there once a player has a
// body, until a click watches that player.
func TestASpectatorWithNobodyToWatchLooksThroughItsOwnCamera(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	blue := a.join(1, "blue", 0)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	a.spawn(blue)
	a.spawn(watcher)
	a.run(1)
	if len(a.m.watchable()) != 0 {
		t.Fatal("someone can be watched before a pick")
	}
	if watcher.watchSent != watcher.camera || watcher.staticView != 0 {
		t.Fatalf("got view target %X (static camera %X), want the own camera %X", watcher.watchSent, watcher.staticView, watcher.camera)
	}
	a.pickBody(blue, guidname.HeroSoldier76)
	a.run(0.5)
	if watcher.watchSent != watcher.camera {
		t.Fatalf("blue has a body: got view target %X, want the own camera %X still", watcher.watchSent, watcher.camera)
	}
	frame := uint32(a.tick)
	pressAction(a, &frame, watcher, spectateNext)
	a.run(0.2)
	if watcher.watching != blue || watcher.watchSent != blue.body {
		t.Fatalf("Spectate Next: got view target %X, want blue's body %X", watcher.watchSent, blue.body)
	}
}

// A spectator's client gets no controller frame: both team controllers (0C90 n215, the Practice Range's 13C1 n114) start
// graph 20E4, whose n24 (LocalPlayer == Owner) shows the own hero HUD (5A7, 59D with the ultimate icon), and a spectator has
// none (user: retail shows only the watched player's HUD). Seen in game 2026-11-22: a disabled ultimate icon on a static camera.
func TestASpectatorGetsNoControllerFrame(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	a.run(1)
	if n := watcher.script.Last(); n != 0 {
		t.Fatalf("the spectator's client got %d controller frames, want none", n)
	}
}

// A spectator's camera runs its graphs (0B6B, then the free cam 055A) with the spectator's commands, and its client is sent
// their frames: its flight state n81 (gravity 0, the throttle as velocity) is on, where the camera walked on the ground without
// it (game check 2026-11-22; retail's free cam flies, user). Its keys are the camera's buttons: E (bit 0x04, button 113) holds
// n21's Stack n22 on the up/down variable 9 while it is down. 055A's n50 (ViewTarget(PrimaryPossessor(camera)) != camera,
// opcode 38) takes the follow branch n175 while the spectator watches a player, and the free cam's n37 (its left click,
// button 110) while it looks through its camera.
func TestASpectatorsCameraRunsTheFreeCamsFlight(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	freeCam := deps.Graphs.Graph(0x55A)
	if _, ok := deps.Graphs.Definition(guidname.EntityCamera); !ok || freeCam == nil {
		t.Skip("the graph data has no spectator camera")
	}
	a := newBench(t, practice([2]int{2, 0}))
	alpha, bravo := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	client := viewOf(t, a, watcher)
	a.ackDelay(watcher, 0, nil) // its client acknowledges what it is sent: the camera's owner frames follow its full frame
	for _, p := range []*Player{alpha, bravo, watcher} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroSoldier76)
	a.pick(bravo, guidname.HeroGenji)
	a.run(0.5)
	if watcher.cameraScript == nil {
		t.Fatal("the spectator's camera runs no graphs")
	}
	frame := uint32(a.tick)
	fly := func(action, buttons int, held bool) { // a second of the client's commands, one each frame, flying forward
		var cs []commands.Command
		for k := range 60 {
			c := commands.Command{Frame: frame + uint32(k), Action: action, Forward: 1, Subframe: commands.NoSubframe}
			if k == 1 || held && k > 0 {
				c.Buttons = buttons
			}
			cs = append(cs, c)
		}
		frame += 60
		watcher.TakeCommands(cs)
		a.run(1)
	}
	on := func(node int) bool {
		n := freeCam.Node(node)
		if n == nil || !n.IsState() {
			t.Fatalf("055A has no state n%d", node)
		}
		return client.State(watcher.camera, 0x55A, n.State)
	}
	fly(spectateToggle3P, 0, false) // Space: the free cam
	if watcher.watchSent != watcher.camera {
		t.Fatalf("Space: the view target is %X, want the camera %X", watcher.watchSent, watcher.camera)
	}
	if !on(81) || !on(37) || on(175) {
		t.Fatalf("free cam: the client has the flight n81 %v, the free cam n37 %v, the follow n175 %v; want on, on, off", on(81), on(37), on(175))
	}
	fly(0, 0x04, true) // E held: up
	if !on(22) {
		t.Fatal("E held in the free cam: the client has no n22 (up)")
	}
	fly(0, 0, false)
	if on(22) {
		t.Fatal("E let go: the client still has n22 (up)")
	}
	fly(0, spectateLockOn, false) // a left click: the next player
	if watcher.watching == nil {
		t.Fatal("the left click watches no one")
	}
	if on(37) || !on(175) {
		t.Fatalf("watching %s: the client has the free cam n37 %v, the follow n175 %v; want off, on", watcher.watching.name, on(37), on(175))
	}
}

// The free cam relays the custom spectator options to the server (055A n230/n231 send 0x151F and 0x15D4 on the spectator's own
// camera, which 055A whitelists): the server's 055A takes them (n221 -> n236 writes #34497 from the message's 0x94A), where the
// server had dropped them as addressed to an entity not the player's own.
func TestTheSpectatorCamerasClientMessagesReachItsGraphs(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	if watcher.cameraScript == nil {
		t.Skip("the graph data has no spectator camera")
	}
	freeCam := watcher.cameraScript.Comp.Running(0x55A)
	if freeCam == nil {
		t.Fatal("the camera runs no 055A")
	}
	// the bag: the message's three words and flag byte, one parameter 0x094A (a mask of two bytes), the bool true, sender and instigator
	bag := append([]byte{0, 0, 0, 0, 1, 0x03, 0x4A, 0x09, 1, 1}, make([]byte, 8)...)
	a.m.GameMessage(watcher, gameMessageTo(watcher.camera, 0x024000000000151F, bag, freeCam.ID), a.now)
	a.run(0.2)
	if watcher.refused.total != 0 {
		t.Fatalf("the camera's 0x151F was dropped (%d drops)", watcher.refused.total)
	}
	v := freeCam.FindVar(0, 34497, false)
	if v == nil || !expr.Truthy(v.Value()) {
		t.Fatalf("055A's #34497 after 0x151F: %v, want true", v)
	}
}

// A Static Camera key runs the camera's own graphs: 0D04 n34 takes the static camera the server answers
// (STUConfigVarGetCameraBookmark, the entry of 20312 its client has), and its 0x6D4 makes 0D08 fly the camera along the line
// from where it stands (the server-only path class, #375 sent with the follow state n2) at min(25, #8769) m/s, while the
// spectator looks through its camera, not the server's view entity. n2 ends at the static camera. A camera that the
// spectator flew is where the server's camera mover flew it (camerascript.go), so the next key flies it from there.
func TestAStaticCameraKeyFliesTheSpectatorsCameraThere(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	route := deps.Graphs.Graph(0xD08)
	if _, ok := deps.Graphs.Definition(guidname.EntityCamera); !ok || route == nil {
		t.Skip("the graph data has no spectator camera")
	}
	a := newBench(t, practice([2]int{2, 0}))
	alpha, bravo := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	client := viewOf(t, a, watcher)
	a.ackDelay(watcher, 0, nil)
	for _, p := range []*Player{alpha, bravo, watcher} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroSoldier76)
	a.pick(bravo, guidname.HeroGenji)
	a.run(0.5)
	cams := a.m.staticCameras()
	if len(cams) == 0 || watcher.cameraScript == nil {
		t.Fatalf("got %d static cameras and the camera's graphs %v, want both", len(cams), watcher.cameraScript != nil)
	}
	goal := cams[0].position
	frame := uint32(a.tick)
	send := func(seconds float64, action, forward int) { // the client's commands, one a frame, half a second at a time
		for left := int(seconds * 60); left > 0; left -= 30 {
			var cs []commands.Command
			for k := range min(left, 30) {
				cs = append(cs, commands.Command{Frame: frame + uint32(k), Action: action, Forward: forward, Subframe: commands.NoSubframe})
			}
			frame += uint32(len(cs))
			watcher.TakeCommands(cs)
			a.run(float64(len(cs)) / 60)
		}
	}
	flying := func() bool { return client.State(watcher.camera, 0xD08, route.Node(2).State) }
	from := func(at [3]float64) float64 { return vec.Length(vec.Sub(at, goal)) }
	send(0.5, spectateToggle3P, 0) // the free cam, where its create put it: the spawn's eye, under the spawn's static camera
	send(1, 0, 127)
	send(1, 0, 0)
	length := from(watcher.cameraAt)
	if length < 4 {
		t.Fatalf("flown for a second the camera is %.2f m from Static Camera 1, want more than 4 m", length)
	}
	send(0.5, staticCamera1, 0)
	if !flying() || from(watcher.cameraAt) < 1 || watcher.staticView != 0 || watcher.watchSent != watcher.camera {
		t.Fatalf("Static Camera 1: flying %v, %.1f m from it, view entity %X, view target %X; want flying, on the way, none, the camera %X",
			flying(), from(watcher.cameraAt), watcher.staticView, watcher.watchSent, watcher.camera)
	}
	if path, ok := client.Var(watcher.camera, 0xD08, 375).(expr.Array); !ok || len(path) < 2 {
		t.Fatalf("the client's path #375 is %v, want the line to the static camera", client.Var(watcher.camera, 0xD08, 375))
	}
	send(length/8+0.5, 0, 0)
	if flying() || from(watcher.cameraAt) > 0.25 {
		t.Fatalf("after the flight: flying %v, %.2f m from the static camera; want stopped there", flying(), from(watcher.cameraAt))
	}
	send(1, 0, 127) // flown away by its input: the server's mover flies it as its client does
	flown := from(watcher.cameraAt)
	if flown < 1 || !watcher.cameraKnown {
		t.Fatalf("flown forward for a second: %.2f m from the static camera, known %v; want more than 1 m off, known", flown, watcher.cameraKnown)
	}
	send(0.2, staticCamera1, 0)
	if !flying() {
		t.Fatalf("Static Camera 1 from a flown camera %.1f m off: not flying, want the flight from where it flew", flown)
	}
	send(flown/8+0.5, 0, 0)
	if flying() || from(watcher.cameraAt) > 0.25 {
		t.Fatalf("after the second flight: flying %v, %.2f m from the static camera; want stopped there", flying(), from(watcher.cameraAt))
	}
}

// STUConfigVarGetEntityAtSlot (the camera's 1165, Spectate Player 1 to 12) is the pawn of a team's participant at a slot, the
// null entity for a slot nobody holds.
func TestTheEntityAtASlotIsItsPlayersBody(t *testing.T) {
	t.Parallel()
	a, alpha, _, watcher := spectateBench(t)
	if watcher.cameraScript == nil {
		t.Skip("the graph data has no spectator camera")
	}
	inst := watcher.cameraScript.Comp.Running(0x55A)
	if inst == nil {
		t.Fatal("the camera runs no 055A")
	}
	ask := func(slot int) expr.Value {
		return inst.Evaluate(expr.Config{"$": expr.EntityAtSlotClass, "m_team": 0, "m_slot": slot}, nil)
	}
	if got := ask(int(int8(alpha.slot))); got != (expr.Entity{ID: alpha.body}) {
		t.Fatalf("the entity at Alpha's slot is %v, want Alpha's body %X", got, alpha.body)
	}
	if got := ask(40); got != (expr.Entity{}) {
		t.Fatalf("the entity at an empty slot is %v, want the null entity", got)
	}
	_ = a
}

// The Objective Camera is the camera's own graphs too: the mode holds 0xC49 up for everyone (Assault's 0xF4A n460: the
// objective's place 1.5 m up), the camera's 0D04 n35 holds it as a body's script does (holdModeSignals), and Objective
// Camera (action 38, #8550 9) sums the camera's place from it (n27 to n33: 8 m back and 2 m up, or where a 10 m cast from the
// place hits) and sends the camera 0x6D4: 0D08 flies it there, looking at the place.
func TestTheObjectiveCameraFliesToTheModesObjective(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura Assault in the map list")
	}
	a := newBench(t, game)
	alpha, bravo := a.join(1, "Alpha", 0), a.join(2, "Bravo", 1)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	client := viewOf(t, a, watcher)
	a.ackDelay(watcher, 0, nil)
	for _, p := range []*Player{alpha, bravo, watcher} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroSoldier76)
	a.pick(bravo, guidname.HeroGenji)
	route := a.m.deps.Graphs.Graph(0xD08)
	frame := uint32(a.tick)
	send := func(seconds float64, action int) {
		for left := int(seconds * 60); left > 0; left -= 30 {
			var cs []commands.Command
			for k := range min(left, 30) {
				cs = append(cs, commands.Command{Frame: frame + uint32(k), Action: action, Subframe: commands.NoSubframe})
			}
			frame += uint32(len(cs))
			watcher.TakeCommands(cs)
			a.run(float64(len(cs)) / 60)
		}
	}
	const objective = 0x0240000000000C49
	for range 20 {
		if watcher.cameraScript != nil && watcher.cameraScript.Comp.Holds(objective) {
			break
		}
		send(1, 0)
	}
	if watcher.cameraScript == nil || route == nil {
		t.Skip("the graph data has no spectator camera")
	}
	if !watcher.cameraScript.Comp.Holds(objective) {
		t.Fatal("the spectator's camera does not hold the mode's objective 0xC49 after 20 s")
	}
	var place expr.Vec3
	for _, v := range watcher.cameraScript.Comp.Running(0xD04).Vars() {
		if v.ID == 8792 {
			place, _ = v.Value().(expr.Vec3)
		}
	}
	at := [3]float64{place.X, place.Y, place.Z}
	send(0.5, spectateToggle3P)
	start := vec.Length(vec.Sub(watcher.cameraAt, at))
	send(0.5, objectiveCamera)
	if !client.State(watcher.camera, 0xD08, route.Node(2).State) {
		t.Fatalf("Objective Camera with the objective %v held up: the camera does not fly", at)
	}
	send(start/8+1, 0)
	if d := vec.Length(vec.Sub(watcher.cameraAt, at)); d > 10.5 || d >= start {
		t.Fatalf("after the flight the camera is %.1f m from the objective (it began %.1f m off); want within the 10 m cast", d, start)
	}
}

// cameraBench is spectateBench with the spectator's client view (its acknowledgements at once) and a sender of its commands,
// one a frame, half a second at a time (the flight advanced only between such batches).
func cameraBench(t *testing.T) (a *bench, watcher *Player, send func(seconds float64, action, forward int)) {
	t.Helper()
	deps := testDeps(t)
	if _, ok := deps.Graphs.Definition(guidname.EntityCamera); !ok || deps.Graphs.Graph(0xD08) == nil {
		t.Skip("the graph data has no spectator camera")
	}
	a = newBench(t, practice([2]int{2, 0}))
	alpha, bravo := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	watcher = a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	a.ackDelay(watcher, 0, nil)
	for _, p := range []*Player{alpha, bravo, watcher} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroSoldier76)
	a.pick(bravo, guidname.HeroGenji)
	a.run(0.5)
	if watcher.cameraScript == nil {
		t.Fatal("the spectator's camera runs no graphs")
	}
	frame := uint32(a.tick)
	send = func(seconds float64, action, forward int) {
		for left := int(seconds * 60); left > 0; left -= 30 {
			var cs []commands.Command
			for k := range min(left, 30) {
				cs = append(cs, commands.Command{Frame: frame + uint32(k), Action: action, Forward: forward, Subframe: commands.NoSubframe})
			}
			frame += uint32(len(cs))
			watcher.TakeCommands(cs)
			a.run(float64(len(cs)) / 60)
		}
	}
	return a, watcher, send
}

// The free cam flies on the server as on its client: the camera's mover steps the spectator's commands with the movement mods
// its graphs have on (055A n31 no gravity and no walk, n20 the throttle as velocity, n108 the cap), so a second's throttle
// moves it along its view, it stops once let go and does not fall.
func TestTheServerFliesTheFreeCamAsItsClientDoes(t *testing.T) {
	t.Parallel()
	_, watcher, send := cameraBench(t)
	send(0.5, spectateToggle3P, 0)
	start := watcher.cameraAt
	send(1, 0, 127)
	send(1, 0, 0)
	moved := vec.Sub(watcher.cameraAt, start)
	if moved[2] < 3 || math.Abs(moved[0]) > 0.1 || math.Abs(moved[1]) > 0.1 {
		t.Fatalf("a second's throttle looking along +Z moved the camera by %.2f; want over 3 m along +Z, nothing else", moved)
	}
	stopped := watcher.cameraAt
	send(0.5, 0, 0)
	if d := vec.Length(vec.Sub(watcher.cameraAt, stopped)); d > 0.01 {
		t.Fatalf("let go for a second, the camera still drifted %.3f m", d)
	}
}

// A spectator's 42700 changes its options as its client changes them (by set type: toggle, set, clear; one view bit
// of 0x10, 0x20, 0x40 kept after a toggle or a set).
func TestSpectateOptionsChangeAsTheClientsDo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		flags, options uint64
		setType        int
		want           uint64
	}{
		{0, 1, 0, 1}, {1, 1, 0, 0}, // toggle
		{0x10, 0x20, 0, 0x10}, {0x20, 0x20, 0, 0}, {0x40, 0x41, 0, 0x01}, // a toggle keeps the first view bit it leaves on
		{0x21, 0x10, 1, 0x11}, {0x40, 0x01, 1, 0x01}, {0, 0x48, 1, 0x48}, // a set: the view bit it names, else none
		{0x41, 0x01, 2, 0x40}, // clear
		{0x41, 0x01, 3, 0x41}, // any other set type leaves them
	} {
		if got := spectateFlags(c.flags, c.options, c.setType); got != c.want {
			t.Errorf("flags %#x, options %#x, set type %d: got %#x, want %#x", c.flags, c.options, c.setType, got, c.want)
		}
	}
}

// The server keeps the options of a spectator's 42700, so its camera graphs switch on them as its client's do: option 1 on
// (114D n11's toggle), 0B6B n15 (STUConfigVarUXAreSpectateOptionsSet, any of 9) begins its movement mod n17 on the server and
// on the client, which takes the state only from the server's frames; toggled off again, it ends.
func TestASpectatorsOptionsSwitchItsCameraGraphs(t *testing.T) {
	t.Parallel()
	a, watcher, send := cameraBench(t)
	client := viewOf(t, a, watcher)
	mod := a.m.deps.Graphs.Graph(0xB6B).Node(17)
	if mod == nil || !mod.IsState() {
		t.Fatal("0B6B has no state n17")
	}
	on := func() (bool, bool) {
		inst := watcher.cameraScript.Comp.Running(0xB6B)
		return inst != nil && inst.State(mod.State).Active, client.State(watcher.camera, 0xB6B, mod.State)
	}
	if server, seen := on(); server || seen {
		t.Fatalf("no options: 0B6B n17 on the server %v, on the client %v; want off", server, seen)
	}
	toggle := jamcodec.Message{"+0x78": uint64(1), "+0x7c": uint64(0)}
	a.m.SpectateOptions(watcher, toggle)
	send(0.5, 0, 0)
	if server, seen := on(); !server || !seen || watcher.spectateOptions != 1 {
		t.Fatalf("option 1 toggled on (%#x): 0B6B n17 on the server %v, on the client %v; want on", watcher.spectateOptions, server, seen)
	}
	a.m.SpectateOptions(watcher, toggle)
	send(0.5, 0, 0)
	if server, seen := on(); server || seen {
		t.Fatalf("option 1 toggled off: 0B6B n17 on the server %v, on the client %v; want off", server, seen)
	}
}

// A spectator's 21620 (SaveCameraBookmark: a Static Camera key with its modifier held) keeps its camera where the server's mover
// has it, looking as its command looks, at the key's index, and sends it back in 20312 with its field of view; that key then
// flies the camera there (0D04 n34's bookmark, 0D08) and gives it that field of view (n37's 0x17BA, 055A n237's #9362).
func TestASavedCameraIsWhereItsKeyFlies(t *testing.T) {
	t.Parallel()
	a, watcher, send := cameraBench(t)
	route := a.m.deps.Graphs.Graph(0xD08)
	flying := func() bool { return watcher.cameraScript.Comp.Running(0xD08).State(route.Node(2).State).Active }
	send(0.5, spectateToggle3P, 0)
	send(1, 0, 127)
	send(1, 0, 0)
	saved := watcher.cameraAt
	a.m.SaveCamera(watcher, jamcodec.Message{"+0x78": uint64(2), "+0x7c": 60.0})
	var answer jamcodec.Message
	for _, m := range a.boxes[watcher].sent {
		if entry := jamcodec.MessageAt(m.value, "+0x78"); m.id == messages.StaticCameraID && jamcodec.UintAt(entry, "+0x20") == 2 {
			answer = entry
		}
	}
	if answer == nil {
		t.Fatal("the saved camera was not sent back in 20312")
	}
	at := jamcodec.MessageAt(answer, "+0x8")
	got := [3]float64{msgFloat(at, "+0x0"), msgFloat(at, "+0x4"), msgFloat(at, "+0x8")}
	if vec.Length(vec.Sub(got, saved)) > 0.01 || msgFloat(answer, "+0x24") != 60 {
		t.Fatalf("20312 of the saved camera: at %.2f fov %v, want %.2f fov 60", got, answer["+0x24"], saved)
	}
	send(1, 0, -127)
	send(1, 0, 0)
	away := vec.Length(vec.Sub(watcher.cameraAt, saved))
	if away < 1 {
		t.Fatalf("flown back for a second the camera is %.2f m from where it was saved, want over 1 m", away)
	}
	send(0.2, staticCamera1+2, 0)
	if !flying() {
		t.Fatal("Static Camera 3 after its save: the camera does not fly")
	}
	send(away/8+0.5, 0, 0)
	if d := vec.Length(vec.Sub(watcher.cameraAt, saved)); flying() || d > 0.25 {
		t.Fatalf("after the flight: flying %v, %.2f m from the saved camera; want stopped there", flying(), d)
	}
	fov := watcher.cameraScript.Comp.Running(0x55A).FindVar(expr.EntityScope, 9362, false)
	if fov == nil || expr.Float(fov.Value()) != 60 {
		t.Fatalf("the camera's field of view #9362 after the key is %v, want the saved 60 (under 055A n222's cap #34497, 70)", fov)
	}
}

// The server's static cameras go out with the free cam's field of view (70), which the key gives the camera: with 0 there,
// 0D04 n37 made the camera's view 0 degrees wide.
func TestAStaticCameraKeepsTheFreeCamsFieldOfView(t *testing.T) {
	t.Parallel()
	a, watcher, send := cameraBench(t)
	sent := 0
	for _, m := range a.boxes[watcher].sent {
		if m.id == messages.StaticCameraID {
			sent++
			if fov := msgFloat(jamcodec.MessageAt(m.value, "+0x78"), "+0x24"); fov != cameraFov {
				t.Fatalf("20312 has the field of view %v, want %d", fov, cameraFov)
			}
		}
	}
	if sent == 0 {
		t.Fatal("the spectator was sent no static camera")
	}
	send(0.5, spectateToggle3P, 0)
	send(0.5, staticCamera1, 0)
	fov := watcher.cameraScript.Comp.Running(0x55A).FindVar(expr.EntityScope, 9362, false)
	if fov == nil || expr.Float(fov.Value()) != cameraFov {
		t.Fatalf("the camera's field of view #9362 after Static Camera 1 is %v, want %d", fov, cameraFov)
	}
}

// msgFloat is a float field of a message (0 when missing).
func msgFloat(m jamcodec.Message, key string) float64 {
	v, _ := m[key].(float64)
	return v
}

// A saved camera goes to the lobby (TakeCameraSaves) with the map, and a spectator whose account saved cameras before
// (gamehost.PlayerSpec.Cameras) gets those of the match's map in 20312, which its keys then fly to; another map's stay out.
func TestASavedCameraComesBackInTheNextMatch(t *testing.T) {
	t.Parallel()
	a, watcher, send := cameraBench(t)
	send(0.5, spectateToggle3P, 0)
	a.m.SaveCamera(watcher, jamcodec.Message{"+0x78": uint64(4), "+0x7c": 50.0})
	saves := a.m.TakeCameraSaves()
	if len(saves) != 1 || saves[0].Account != watcher.account || saves[0].Camera.Map != a.m.maps.MapGUID || saves[0].Camera.Index != 4 ||
		saves[0].Camera.FOV != 50 || saves[0].Camera.Position != watcher.cameraAt {
		t.Fatalf("the save reported %+v, want key 5 of map %#x at %.2f with fov 50", saves, a.m.maps.MapGUID, watcher.cameraAt)
	}
	if again := a.m.TakeCameraSaves(); len(again) != 0 {
		t.Fatalf("the save was reported twice: %+v", again)
	}
	kept := saves[0].Camera
	kept.Position[1]++
	elsewhere := kept
	elsewhere.Map, elsewhere.Index = kept.Map+1, 5
	later := a.joinWithSpec(gamehost.PlayerSpec{Account: 4, Name: "Delta", Team: gamehost.SpectatorTeam, Cameras: []gamehost.SavedCamera{kept, elsewhere}})
	a.spawn(later)
	a.run(0.5)
	found := map[uint64]jamcodec.Message{}
	for _, m := range a.boxes[later].sent {
		if m.id == messages.StaticCameraID {
			entry := jamcodec.MessageAt(m.value, "+0x78")
			found[jamcodec.UintAt(entry, "+0x20")] = entry
		}
	}
	entry := found[4]
	if entry == nil || msgFloat(entry, "+0x24") != 50 {
		t.Fatalf("the next match's 20312 of key 5: %v, want the saved camera (fov 50)", entry)
	}
	at := jamcodec.MessageAt(entry, "+0x8")
	if got := [3]float64{msgFloat(at, "+0x0"), msgFloat(at, "+0x4"), msgFloat(at, "+0x8")}; vec.Length(vec.Sub(got, kept.Position)) > 0.01 {
		t.Fatalf("the next match's key 5 is at %.2f, want %.2f", got, kept.Position)
	}
	if position, _, _, ok := a.m.cameraBookmark(later, 4); !ok || position != kept.Position {
		t.Fatalf("key 5's bookmark is %.2f (%v), want %.2f", position, ok, kept.Position)
	}
	if c, ok := found[5]; ok && msgFloat(c, "+0x24") == 50 {
		t.Fatalf("another map's camera reached the client: %v", c)
	}
}

// A spectator's client gets every team player's controller graph (0C90, from the mode's m_controllerScript) on that player's
// entity as its root instance alone (showController): its client-only entry n172 plays 1A36 there, which adds the player to
// the spectator's team bar (MatchStatus' Players, with the hero icon). Nothing else of the runner goes: no state (the hero
// filter n6), no variable (the switch notice v4513 to v4515, which would post the switch line once a copy) and no other
// instance (the hero select 288B). A team player's client gets none of another's: it has the 288D team entry there.
func TestASpectatorsClientGetsThePlayersControllers(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	blue := a.join(1, "blue", 0)
	red := a.join(2, "red", 1)
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 3, Name: "Charlie", Team: gamehost.SpectatorTeam})
	spectator, other := viewOf(t, a, watcher), viewOf(t, a, red)
	a.ackDelay(watcher, 0, nil) // its client acknowledges what it is sent: the deltas follow the full frame
	for _, p := range []*Player{blue, red, watcher} {
		a.spawn(p)
	}
	a.pickBody(blue, guidname.HeroSoldier76)
	a.run(1)
	if !a.m.controllerFromGraph() || blue.controller == nil {
		t.Fatal("the bench's controllers do not run from their graphs")
	}
	if index := blue.controller.Comp.Instances()[0].Graph.Index; index != 0xC90 {
		t.Fatalf("blue's controller runs %04X, want the team controller 0C90", index)
	}
	if spectator.Instance(blue.entity, 0xC90) == 0 {
		t.Fatal("the spectator's client has no 0C90 on blue's entity")
	}
	// what the runner holds that must stay on the server: a remote state on, and a switch notice (controllerNotice's write)
	root := blue.controller.Comp.Instances()[0]
	g := root.Graph
	on := 0
	for _, st := range root.States() {
		if st.Active && slices.Contains(g.RemoteNodes, st.Node) {
			on++
		}
	}
	if on == 0 {
		t.Fatal("blue's 0C90 has no remote state on: the bench shows nothing that must stay back")
	}
	root.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 4513}, true, expr.Asset{GUID: guidname.HeroReaper})
	root.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 4514}, true, expr.Asset{GUID: guidname.HeroTracer})
	root.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 4515}, true, expr.Entity{ID: blue.entity})
	a.run(10)
	c := spectator.Entity(blue.entity)
	if len(c.Body.Instances) != 1 {
		t.Errorf("the spectator's client has %d instances on blue's entity, want 0C90's root alone: %v", len(c.Body.Instances), c.Body.Instances)
	}
	for key, on := range c.Body.States {
		if on {
			t.Errorf("state %v is on on the spectator's copy of blue's controller", key)
		}
	}
	for _, v := range []int{4513, 4514, 4515} {
		if got := spectator.Var(blue.entity, 0xC90, v); got != nil {
			t.Errorf("the spectator's copy of blue's 0C90 has v%d = %v", v, got)
		}
	}
	if other.Instance(blue.entity, 0xC90) != 0 {
		t.Fatal("red's client got blue's controller")
	}
}

// A static camera with a wall between it and the camera is not flown to through the wall: the flight path is none
// (cameraFlight), and 0D08 n6 n7 put the camera there at once.
func TestAStaticCameraBehindAWallIsNotFlownThrough(t *testing.T) {
	t.Parallel()
	a, _, _, watcher := spectateBench(t)
	at := [3]float64{0, 2, 0}
	watcher.cameraAt, watcher.cameraKnown = at, true
	goal := [3]float64{0, 2, 10}
	if path, ok := a.m.cameraFlight(watcher, at, goal); !ok || len(path) != 2 {
		t.Fatalf("with nothing between them the path is %v (%v), want the line", path, ok)
	}
	a.stand(60000, boxShape(block{-5, 5, -5, 5, 0, 0.3}, collision.Kept), [3]float64{0, 0, 5}, false)
	if path, ok := a.m.cameraFlight(watcher, at, goal); ok {
		t.Fatalf("with a wall between them the path is %v, want none", path)
	}
}
