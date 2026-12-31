// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
)

// timeScales are the rates of the clock (20307) a game was sent, in order.
func timeScales(box *testBox) []float32 {
	var out []float32
	for _, m := range box.sent {
		if m.id == messages.TimeScaleID {
			out = append(out, m.value["+0x78"].(float32))
		}
	}
	return out
}

// sentIDs are the ids of a game's reliable messages of these ids, in order.
func sentIDs(box *testBox, ids ...uint32) []uint32 {
	var out []uint32
	for _, m := range box.sent {
		for _, id := range ids {
			if m.id == id {
				out = append(out, id)
			}
		}
	}
	return out
}

// The owner of a custom game pauses its match: the games are told to stop their clock (20307 with 0) and the mode
// graph's countdown stands while the server's time goes on. When the owner resumes (or asks to pause again) the games
// are told it goes on in three seconds (20311), the match stays paused for them, and then the games go on (20307 with 1)
// and the countdown from where it stood. Another player may not pause it.
// pausedBench is a two-team match (Ilios, Control) whose mode graph counts its phases down; main's pvp(t, true).
func pausedBench(t *testing.T) *bench {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	return newBenchWith(t, game, nil)
}

// modeSeconds is the mode graph's countdown (modescript.Runner.Seconds); 0 without one.
func modeSeconds(a *bench) float64 {
	if a.m.modePlay.mode == nil {
		return 0
	}
	s, _ := a.m.modePlay.mode.Seconds()
	return s
}

func TestTheOwnerPausesACustomGame(t *testing.T) {
	t.Parallel()
	a := pausedBench(t)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	owner, other := a.join(1, "Owner", 0), a.join(2, "Other", 1)
	a.spawn(owner)
	a.spawn(other)
	a.pick(owner, chargeHero)
	a.pick(other, chargeHero)
	for i := 0; i < 60 && modeSeconds(a) <= 2; i++ {
		a.run(0.5)
	}
	a.m.custom = Custom{On: true, Owner: 1} // after the countdown began: a custom game's mode waits for its owner's start
	before := modeSeconds(a)
	if before <= 0 {
		t.Fatal("no countdown to watch")
	}
	a.m.Pause(other, true)
	if a.m.Paused() {
		t.Fatal("a player other than the owner paused the match")
	}
	a.m.Pause(owner, true)
	if !a.m.Paused() {
		t.Fatal("the owner could not pause the match")
	}
	a.run(5)
	if got := modeSeconds(a); got != before {
		t.Fatalf("the countdown went from %.2f to %.2f while paused, want it to stand", before, got)
	}
	a.m.Pause(owner, true) // a second Pause Match resumes, after the countdown
	a.run(2.5)
	if got := modeSeconds(a); !a.m.Paused() || got != before {
		t.Fatalf("paused %v, countdown %.2f during the three seconds before the match goes on; want it paused at %.2f", a.m.Paused(), got, before)
	}
	a.run(1.5)
	if got := modeSeconds(a); a.m.Paused() || math.Abs(before-got-1) > 0.1 {
		t.Fatalf("paused %v, countdown %.2f a second after it went on from %.2f; want it a second further on", a.m.Paused(), got, before)
	}
	for _, p := range []*Player{owner, other} {
		want := []uint32{messages.TimeScaleID, messages.ResumeID, messages.TimeScaleID}
		if got := sentIDs(a.boxes[p], messages.TimeScaleID, messages.ResumeID); !slices.Equal(got, want) {
			t.Errorf("%s was sent %v, want 20307, 20311, 20307", p.name, got)
		}
		if got := timeScales(a.boxes[p]); len(got) != 2 || got[0] != pauseScale || got[1] != runScale {
			t.Errorf("%s was sent the clock rates %v, want [0 1]", p.name, got)
		}
	}
}

// A Pause Match during the countdown before a paused match goes on keeps it paused: the games are told the rate 0
// again, which clears the countdown.
func TestAPauseDuringTheCountdownKeepsTheMatchPaused(t *testing.T) {
	t.Parallel()
	a := pausedBench(t)
	a.m.custom = Custom{On: true, Owner: 1}
	owner := a.join(1, "Owner", 0)
	a.spawn(owner)
	a.m.Pause(owner, true)
	a.m.Pause(owner, false)
	a.run(1)
	a.m.Pause(owner, true)
	a.run(5)
	if !a.m.Paused() {
		t.Fatal("the match went on after a Pause Match during its countdown")
	}
	if got := timeScales(a.boxes[owner]); !slices.Equal(got, []float32{pauseScale, pauseScale}) {
		t.Errorf("got the clock rates %v, want [0 0]", got)
	}
}

// A queue match is not paused, whoever asks.
func TestAQueueMatchIsNotPaused(t *testing.T) {
	t.Parallel()
	a := pausedBench(t)
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.m.custom.Owner = 1
	a.m.Pause(p, true)
	if a.m.Paused() || len(timeScales(a.boxes[p])) != 0 {
		t.Fatal("a queue match was paused")
	}
}

// With Pause Game on Player Disconnect, a player whose game drops pauses a custom game's match; without it the match goes
// on. When the owner's game dropped, the players left in the match may resume it.
func TestADroppedGamePausesTheMatch(t *testing.T) {
	t.Parallel()
	for _, setting := range []bool{false, true} {
		a := pausedBench(t)
		a.m.custom = Custom{On: true, Owner: 1, PauseOnDisconnect: setting}
		owner, other := a.join(1, "Owner", 0), a.join(2, "Other", 1)
		a.spawn(owner)
		a.spawn(other)
		a.m.Disconnected(owner)
		a.m.Leave(owner, "left")
		if a.m.Paused() != setting {
			t.Fatalf("setting %v: paused %v after a game dropped", setting, a.m.Paused())
		}
		if !setting {
			continue
		}
		a.m.Pause(other, false)
		a.run(3.5)
		if a.m.Paused() {
			t.Fatal("the player left in the match could not resume it while the owner is away")
		}
	}
}

// The clients' frames go on through a pause (they follow the server's packet frames): after the match goes on, a
// command of the frame after the packet frame is taken. A match whose ticks left the pause out dropped every command
// as hundreds of frames ahead (seen in game after a resume).
func TestCommandsAreTakenAfterAPause(t *testing.T) {
	t.Parallel()
	a := pausedBench(t)
	a.m.custom = Custom{On: true, Owner: 1}
	owner := a.join(1, "Owner", 0)
	a.spawn(owner)
	command := func() {
		owner.TakeCommands([]commands.Command{{Frame: uint32(a.tick) + 1, Subframe: commands.NoSubframe}})
	}
	a.onTick = command
	a.run(1)
	a.m.Pause(owner, true)
	a.run(4)
	a.m.Pause(owner, false)
	a.run(3.5)
	if a.m.Paused() {
		t.Fatal("the match did not go on")
	}
	a.run(0.5)
	if got := owner.NewestFrame(); got != a.tick+1 {
		t.Fatalf("the newest command taken is of frame %d at packet frame %d, want %d", got, a.tick, a.tick+1)
	}
}
