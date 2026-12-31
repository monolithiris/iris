// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// lockOn reports whether the node at pos of the body's instance of graph is a state that is on.
func lockOn(p *Player, graph, pos int) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != graph {
			continue
		}
		for _, st := range inst.States() {
			if st.Active && st.Node.Pos == pos {
				return true
			}
		}
	}
	return false
}

// viewTick is the body's yaw, pitch and flags after a tick, the command's aim, and whether the watched lock state was on
// after it.
type viewTick struct {
	yaw, pitch, cmdYaw, cmdPitch, flags int
	lock                                bool
}

func watchView(s *scene, p *Player, graph, pos int, aim func(i int) (int, int)) *[]viewTick {
	var out []viewTick
	s.a.onTick = func() {
		h := p.mover.History()
		last := h[len(h)-1]
		y, pt := aim(len(out))
		out = append(out, viewTick{yaw: last.Yaw, pitch: last.Pitch, cmdYaw: y, cmdPitch: pt, flags: last.Flags, lock: lockOn(p, graph, pos)})
	}
	return &out
}

// The view locks of the heroes' graphs (STUStatescriptStateLimitAim, all four bounds 0) hold the yaw and the pitch where the lock puts
// them from the tick after the one that turned it on, while the mouse turns, and mark nothing (the client holds the
// command to them before its step); the pitch is the body's at the lock's begin, or 0 where the lock's pitch is the
// literal 0. A lock no input of the bench reaches is begun at its graph's own node before it. Without the view's
// controllers the body follows the mouse.
//
// Catches: the server turning a body that the client holds still, which feels like being pulled back in Charge, Swift
// Strike and Cryo-Freeze.
// Oracle: client 0xcac810 (SsStateImpl_9935FBC8_Apply) and 0xc3c6a0 (Mover_ApplyViewLimits), found.
func TestTheViewLocksHoldTheYawAndThePitch(t *testing.T) {
	t.Parallel()
	const turnHeld = 0x200000
	cases := []struct {
		name       string
		hero       uint64
		graph, pos int
		press      int // the button that turns the lock on; 0: begun at node from
		from       int
		level      bool // the lock's pitch is 0
		setup      func(t *testing.T, s *scene, p *Player)
	}{
		{name: "Charge", hero: chargeHero, graph: 0x7D, pos: 97, press: btnShift, level: true},
		{name: "Swift Strike", hero: strikeHero, graph: 0x1DB, pos: 63, press: btnShift},
		{name: "Cryo-Freeze", hero: guidname.HeroMei, graph: 0x5FE, pos: 4, press: btnShift},
		{name: "graph 0xF2 pos 86", hero: guidname.HeroReaper, graph: 0xF2, pos: 86, from: 86},
		{name: "graph 0xB27 pos 81", hero: guidname.HeroDoomfist, graph: 0xB27, pos: 81, from: 82},
		{name: "graph 0xEE3 pos 19", hero: guidname.HeroBrigitte, graph: 0xEE3, pos: 19, from: 18, level: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, off := range []bool{false, true} {
				s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Settings.NoSteering = off }, sceneHero{"Alpha", c.hero, 0})
				p := s.order[0]
				if c.setup != nil {
					c.setup(t, s, p)
				}
				s.drive(0.2, actor{p, steady(input{yaw: 1000, pitch: 1000})})
				if c.press == 0 {
					for _, inst := range p.bodyScript.Comp.Instances() {
						if node := inst.Graph.Node(c.from); inst.Graph.Index == c.graph && node.IsState() {
							inst.NodeState(node).Begin(0)
						} else if inst.Graph.Index == c.graph {
							inst.RunNode(node, nil)
						}
					}
				}
				aim := func(i int) (int, int) { return 1000 + i*200, 1000 + i*40 }
				ticks := watchView(s, p, c.graph, c.pos, aim)
				s.drive(1, actor{p, func(i int) input {
					y, pt := aim(i)
					return input{buttons: c.press, yaw: y, pitch: pt}
				}})
				begun, held := -1, 0
				for i, tk := range *ticks {
					if off {
						if tk.yaw != tk.cmdYaw || tk.pitch != tk.cmdPitch || tk.flags&turnHeld != 0 {
							t.Fatalf("without steering, tick %d: yaw %d pitch %d flags %X, the command's %d %d", i, tk.yaw, tk.pitch, tk.flags, tk.cmdYaw, tk.cmdPitch)
						}
						continue
					}
					if begun < 0 && tk.lock {
						begun = i
					}
					if i == 0 || !(*ticks)[i-1].lock {
						continue
					}
					at := (*ticks)[begun]
					pitch := at.pitch
					if c.level {
						pitch = 0
					}
					held++
					if tk.yaw != at.yaw || tk.pitch != pitch || tk.yaw == tk.cmdYaw || tk.flags&turnHeld != 0 {
						t.Fatalf("tick %d of the lock: yaw %d pitch %d flags %X (the command's %d %d), want %d %d held and unmarked", i, tk.yaw, tk.pitch, tk.flags, tk.cmdYaw, tk.cmdPitch, at.yaw, pitch)
					}
				}
				if !off && held < 8 {
					t.Fatalf("the lock held %d ticks", held)
				}
			}
		})
	}
}
