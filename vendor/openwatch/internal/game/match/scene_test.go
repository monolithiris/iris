// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// scene is a play written out for a test: some players in a match on the Practice Range who join, spawn and pick, and are
// then given commands tick by tick.
type scene struct {
	t      *testing.T
	a      *bench
	order  []*Player
	frames map[*Player]uint32
	acked  map[*Player]int // non-nil: each driven player's client acknowledges every create and frame it was sent, as a
	// client does; a pet's controls reach it only once its create arrived (settlePossessions), so D.Va's mech needs it
}

// ack has the player's client acknowledge every create and frame it was sent since the last ack.
func (s *scene) ack(p *Player) {
	box := s.a.boxes[p]
	for ; s.acked[p] < len(box.entities); s.acked[p]++ {
		if u := box.entities[s.acked[p]]; u.Stream != nil {
			if sent, ok := u.Stream.(interface{ SentIn(int, int) }); ok && u.Chunk != nil {
				sent.SentIn(u.ChunkLast, s.a.tick) // it went in this tick's datagram
			}
			if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
				a.Arrived(u.ChunkLast)
			}
		}
	}
	p.ackedFrame = max(p.ackedFrame, s.a.tick) // its next commands run with every frame sent so far in hand (Match.FrameArrived)
}

// handingOver reports whether a control state named a pet whose controls have not reached the player yet: still pending
// (settlePossessions), or handed over and waiting for the client's apply of the slots (handover).
func (p *Player) handingOver() bool { return p.pending != nil || p.handover != nil }

// The buttons, as bits of a command.
const (
	btnShift = 0x08
)

// The heroes the scenes name, by the ability the scenes press.
const (
	chargeHero uint64 = guidname.HeroReinhardt // the Charge, graph 0x7D
	strikeHero uint64 = guidname.HeroGenji     // the Swift Strike, graph 0x1DB
)

// sceneHero is a player of a scene.
type sceneHero struct {
	name string
	hero uint64
	team int
}

// newSceneTuned puts the players in a Practice Range with teams of these sizes, spawned and with their hero picked; extra,
// when not nil, changes the deps first.
func newSceneTuned(t *testing.T, sizes [2]int, extra func(*Deps), who ...sceneHero) *scene {
	t.Helper()
	tune := func(d *Deps) {
		d.Bots = &bots.Table{} // the scene has its players and no one else
		if extra != nil {
			extra(d)
		}
	}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), tune), frames: map[*Player]uint32{}}
	for i, h := range who {
		s.order = append(s.order, s.a.join(uint64(i+1), h.name, h.team))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	return s
}

// input is a player's command for tick i of a drive; buttons are on the first tick only unless held is set.
type input struct {
	buttons       int
	held          bool
	forward, side int
	yaw, pitch    int
	action        int // an action byte (a weapon slot, the wheel), on the first tick only, as the buttons
	delay         int // the view delay, ms (Command.Extra)
	// click sends a click on the first tick, as the buttons: the sub-frame button with its sub-frame and the aim at the click
	click                          bool
	subframe, clickYaw, clickPitch int
}

// actor is one player's commands in a drive.
type actor struct {
	p  *Player
	in func(i int) input
}

// heldView is in every tick with a view delay that puts the command's view at the newest frame the player's client acknowledged
// (Player.ackedFrame), no later: a client views no frame it does not have.
func heldView(s *scene, p *Player, in input) func(int) input {
	return func(int) input {
		in.delay = (int(s.frames[p]) + 1 - p.ackedFrame) * 16 // the next command's frame, 16 ms a tick
		return in
	}
}

// steady is the same input every tick (buttons on the first only unless held).
func steady(in input) func(int) input { return func(int) input { return in } }

// drive plays seconds of ticks, each driven player sending one command per tick.
func (s *scene) drive(seconds float64, actors ...actor) {
	s.t.Helper()
	for i := 0; i < int(seconds/0.016); i++ {
		for _, d := range actors {
			in := d.in(i)
			buttons, action := in.buttons, in.action
			if !in.held && i > 0 {
				buttons = 0
			}
			if i > 0 {
				action = 0
			}
			if s.frames[d.p] == 0 {
				s.frames[d.p] = uint32(s.a.tick) // the command frames are in the tick's domain, as a client's are
				if d.p.lastCommand != nil {
					s.frames[d.p] = d.p.lastCommand.Frame
				}
			}
			if d.p.lastCommand != nil && d.p.lastCommand.Frame > s.frames[d.p] {
				// the bench's own commands (bench.step: one a tick for a player whose controller runs) went on while the scene was
				// not driving (a run, an idle of the bench): the client's frames continue from the last one the server took
				s.frames[d.p] = d.p.lastCommand.Frame
			}
			s.frames[d.p]++
			command := commands.Command{
				Frame: s.frames[d.p], Buttons: buttons, Action: action, Forward: in.forward, Right: in.side, Yaw: in.yaw, Pitch: in.pitch,
				Extra: in.delay, Subframe: commands.NoSubframe,
			}
			if in.click && i == 0 {
				command.Buttons |= 0x10000 // the sub-frame button, which the client sets on a command that carries a click
				command.Subframe, command.HasClick, command.ClickYaw, command.ClickPitch = in.subframe, true, in.clickYaw, in.clickPitch
			}
			d.p.TakeCommands([]commands.Command{command})
		}
		s.a.run(0.016)
		if s.acked != nil {
			for _, d := range actors {
				s.ack(d.p)
			}
		}
	}
}
