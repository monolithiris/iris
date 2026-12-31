// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// A server stall drops none of the commands the client sent on time. During a tick of 300 ms the match's tick stands while the
// client's frames go on with real time; the datagrams of the stall are taken after it, and judged against the stalled tick their
// frames were more than the client's lead (16) ahead: dropped, the moves lost (the server's logs, after ticks of more than 256 ms).
// The runner tells the match the tick its grid has reached (GridTick), and the pace judges against that. A frame past the
// grid's tick by more than the lead is still not the client's.
// Catches: the pace judging a stall's commands against the stalled tick; a pace that no longer bounds a client ahead of real time.
func TestAStallDropsNoCommandTheClientSentOnTime(t *testing.T) {
	m := &Match{deps: &Deps{Log: quiet{}}, tick: 100}
	p := &Player{m: m, name: "p", pace: commands.Pace{Rate: 1, MaxStep: driver.PlayerCatchUp + 1, MaxCredit: driver.MaxGap, ClientLead: 16}}
	if !p.paced(commands.Command{Frame: 100}) {
		t.Fatal("the first command dropped")
	}
	m.GridTick(119) // the tick of 300 ms: the grid went 19 ticks on, the match's tick stood
	for f := uint32(101); f <= 135; f++ {
		if !p.paced(commands.Command{Frame: f}) {
			t.Fatalf("the command of frame %d dropped after a stall, the grid at 119, the match's tick at %d", f, m.tick)
		}
	}
	if p.paced(commands.Command{Frame: 136}) {
		t.Error("a command 17 frames ahead of the grid taken: the pace no longer bounds a client ahead of real time")
	}
}

// A player's own pace takes every command after a dropout of 5.5 s. Catches: newPlayer giving it another step than the frames a gap
// makes the server run (driver.PlayerCatchUp and the command's own): with driver.MaxGap one jump takes the credit of the next
// commands (live 2026-12-22: 3.1 s refused).
func TestAPlayersPaceTakesTheCommandsAfterADropout(t *testing.T) {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, nil)
	pace := a.join(1, "Drop", 0).pace
	const begin, out = 5000, 344
	for f := begin; f < begin+500; f++ {
		pace.Admit(uint32(f), f)
	}
	back := begin + 500 + out
	for f := begin + 500; f <= back; f++ {
		pace.Admit(uint32(f), back)
	}
	for f := back + 1; f < back+300; f++ {
		if !pace.Admit(uint32(f), f) {
			t.Fatalf("the command %d ticks after the dropout is refused", f-back)
		}
	}
}

// A server stall leaves the owner's client no lasting backlog of its own body's frames. After a stall of 15 ticks the
// datagram that ends it carries the 15 commands' frames (flushBodyFrame), and the client applies one C = 1 chunk a step: the
// pick goes through its queue while a chunk is applied, the apply refuses every chunk while
// +0x733 is set, which the replay of a C = 1 chunk sets and clears after the step. Chained one past
// another (driver.Stream.Join), 15 chunks went in that datagram, and with a command (a C = 1 frame) every tick after it the
// queue never got shorter: each chunk was applied 15 steps after its CmFD instead of 1, until the frames went as acks (C = 0,
// which the pick takes with no replay). In the game (D.Va, 0 ms) the pilot's applied frame stayed 20 to 24
// frames behind after a tick of 230 ms. Past the first join, the frames of a stall that begin or end no state go covered
// (driver.Stream.Join), and past three joins every one does, so the client is at most three more steps behind.
// Catches: a stall's frames each chained one past another, a backlog the client keeps.
func TestAServerStallLeavesTheClientNoBacklogOfItsBodysFrames(t *testing.T) {
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	l := newPacedLink(t, a, doom, 0)
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		l.step()
	}
	l.chunks, l.link = nil, 1
	yaw := 0
	ticks := func(n, buttons int) {
		frame := doom.lastCommand.Frame
		var in []commands.Command
		for range n {
			frame++
			yaw += 300
			in = append(in, commands.Command{Frame: frame, Buttons: buttons, Yaw: yaw, Subframe: commands.NoSubframe})
		}
		doom.TakeCommands(in)
		a.run(0.016)
		l.step()
	}
	stall := 0
	for i := range 60 {
		b := 0
		if i%20 < 3 { // an uppercut every 20 ticks: frames with data
			b = doomUppercut
		}
		if i == 10 {
			ticks(15, b) // the stall: 15 ticks' commands in one
			stall = int(doom.lastCommand.Frame)
			continue
		}
		ticks(1, b)
	}
	l.flush()
	before, after, data := 0, 0, 0
	clientPicks(l.chunks, l.link, func(step int, c *slamChunk) {
		if !c.correction {
			return
		}
		switch lag := step - c.cmfd; {
		case c.cmfd < stall-15:
			before = max(before, lag)
		case c.cmfd > stall+2:
			after = max(after, lag)
			data++
		}
	})
	if data < 5 {
		t.Fatalf("%d C = 1 chunks after the stall, want more: the scene changes too little", data)
	}
	if after > before+3 {
		t.Errorf("after the stall the client applied a C = 1 chunk %d steps after its CmFD, before it %d: a backlog it keeps", after, before)
	}
}

// A client whose commands jump 100 frames (a loss burst longer than its record) has only the last driver.PlayerCatchUp missed
// frames run, by its body's graph and by its controller's; one line goes out for the gap, and the commands after it run in step.
// Catches: every missed frame run (up to driver.MaxGap of each graph in one command), a line per graph or per command, a
// script's frame out of step with the commands after the skip, a second line within skippedEvery.
func TestAPlayersCommandGapRunsOnlyItsLastFrames(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 1})
	log := &linesLog{}
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision = stageLibrary(t, game)
		d.Log = log
	})
	p := a.join(1, "Gap", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroDoomfist)
	a.run(1)
	a.press(p, 0, 0, 10, 0, 0)
	if p.bodyScript == nil || p.controller == nil {
		t.Fatalf("no body script (%v) or controller script (%v)", p.bodyScript != nil, p.controller != nil)
	}
	inStep := func(frame uint32, when string) {
		t.Helper()
		if p.bodyScript.Frame != int(frame) || p.controller.Frame != int(frame) {
			t.Fatalf("%s: body at frame %d, controller at %d, the command at %d", when, p.bodyScript.Frame, p.controller.Frame, frame)
		}
	}
	jump := func() uint32 {
		frame := p.lastCommand.Frame + 100
		for range 99 { // the client's datagrams of 99 ticks lost
			a.step()
		}
		p.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}}) // Follows 0: a record's first
		a.step()
		return frame
	}
	const line = "a gap of 99 command frames, the last 64 run and 35 skipped"
	inStep(jump(), "after the jump")
	if n := log.count(line); n != 1 {
		t.Fatalf("%d lines of the gap (%q), want 1 for the body's and the controller's skip together", n, line)
	}
	a.press(p, 0, 0, 30, 0, 0)
	inStep(p.lastCommand.Frame, "30 commands after the jump")
	inStep(jump(), "a second jump within skippedEvery")
	if n := log.count(line); n != 1 {
		t.Fatalf("%d lines after a second gap 2 s later, want still 1", n)
	}
	a.press(p, 0, 0, skippedEvery, 0, 0)
	inStep(jump(), "a third jump past skippedEvery")
	if n := log.count(line); n != 2 {
		t.Fatalf("%d lines after a third gap %d ticks later, want 2", n, skippedEvery)
	}
	if n := log.count("(slot "); n != 2 {
		t.Fatalf("%d capped catch-up lines in all, want 2", n)
	}
}

// A late server builds one owner frame for a player's drained commands between two ticks, not one for each (flushBodyFrame,
// flushesPerTick). Catches: a frame built for every command a late server drained, so the frames made it later still (match
// 51FA, live 2026-12-03, 12 players: 280 of 625 ticks in 10 s, flushBodyFrame 9% of the CPU against 2.3%, and every client's
// round trip up by 100 to 200 ms at once).
func TestALateServerBuildsOneOwnerFrameForTheCommandsItDrains(t *testing.T) {
	t.Parallel()
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	l := newPacedLink(t, a, doom, 0)
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		l.step()
	}
	built := doom.bodyScript.ReportCount
	yaw := 0
	for _, n := range []int{1, 15, 1, 15} {
		frame, before := doom.lastCommand.Frame, built()
		for range n { // each its own datagram, as a late server drains them
			frame++
			yaw += 300
			doom.TakeCommands([]commands.Command{{Frame: frame, Buttons: doomUppercut, Yaw: yaw, Subframe: commands.NoSubframe}})
		}
		t.Logf("%d commands drained: %d owner frames built", n, built()-before)
		if got := built() - before; got > flushesPerTick {
			t.Errorf("%d commands drained between two ticks built %d owner frames, want at most %d", n, got, flushesPerTick)
		}
		a.run(0.016)
		l.step()
	}
	// A server that keeps up, sending every third tick: each tick's one command still has its owner frame, the cap counting
	// per tick and not per datagram (the middle command's state would otherwise never get a frame of its own).
	a.every = 3
	before := built()
	for range 9 {
		frame := doom.lastCommand.Frame + 1
		yaw += 300
		doom.TakeCommands([]commands.Command{{Frame: frame, Buttons: doomUppercut, Yaw: yaw, Subframe: commands.NoSubframe}})
		a.run(0.016)
		l.step()
	}
	t.Logf("sending every 3 ticks, 9 ticks of one command: %d owner frames built", built()-before)
	if got := built() - before; got < 8 { // 8 with no cap too: the ninth command's frame goes with the next datagram
		t.Errorf("sending every 3 ticks, 9 ticks of one command each built %d owner frames, want 8 as with no cap", got)
	}
}
