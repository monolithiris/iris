// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// s69 (user, playtest 20261108-0926 on integration a1992faf2, Practice Range vs a Zenyatta bot): "Zen orbs show explosions on landing",
// which 4384e936 did not show. Bisected to the main sync 2f30fedec (#113 52b1526be): chaseVar.RemotePayload told every chase with no
// bone once, the rate chases with no duration too, and the observers sent the chased variable bound to the client's copy with the
// value under the chase (0) instead of the value as it moves. Zenyatta's 0x0164 n29 (s13) and n48 (s25) chase #350 and #351 to 100 by
// rate after each orb (data flows 0x048:48 and 0x048:612 read them); another client held both at 0: told with no last time, its copy
// of a timed chase stood at its start. The chases were then sent as their values every tick; they are now told once with their
// begin as the last time (#487), from which the copy moves. Catches: the other client's copy of the rate chase not at the server's
// value.
func TestARateChaseGoesToTheOtherClientsAsItsValue(t *testing.T) {
	t.Parallel()
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = lib }, sceneHero{"Alpha", tankHero, 0})
	a := s.order[0]
	s.acked = map[*Player]int{}
	lib.Wait()
	a.mover.Relocate([3]float64{54.48, 1.0244, 26.3}) // the walkway, room for a bot in front (TestABotPressedToFireAtADrivingPlayerAimsAtTheDrivenBody)
	still := input{yaw: 32768}
	s.drive(0.5, actor{a, steady(still)})
	zenyatta := heroNamed(t, "Zenyatta")
	b := spawnBotOf(t, s, a, zenyatta, gamehost.BotOptions{Passive: true})
	s.drive(1, actor{a, steady(still)})
	a.seen.add(b.body, true)
	const graphIndex, chaseState, chased = 0x0164, 13, 350
	node := s.a.m.deps.Graphs.Graph(graphIndex).State(chaseState)
	if target, ok := expr.Lvalue(node.Fields["m_out_Var"]); node.Class != "STUStatescriptStateChaseVar" || !ok || target.ID != chased {
		t.Fatalf("%04X s%d is not the chase of #%d", graphIndex, chaseState, chased)
	}
	view := newRemoteView(t, s.a, a, b.body, zenyatta)
	var told *timedCopy
	view.frame = func(tick int, f *decode.Frame) {
		for number, inst := range f.Instances {
			if st, ok := inst.States[chaseState]; ok && st.Active && view.client.Instances[number] == graphIndex {
				told = newTimedCopy(t, node, st.Payload, 16*(b.bodyScript.Frame+1))
			}
		}
	}
	s.a.onTick = func() { view.take(s.a.tick) }
	s.drive(0.2, actor{a, steady(still)})
	away := 180.0
	if _, err := s.a.m.PressWithBot(a, gamehost.BotPress{Buttons: btnPrimary, Ticks: 30, Keep: true, Yaw: &away}); err != nil {
		t.Fatal(err)
	}
	s.drive(2, actor{a, steady(still)})
	server := expr.Float(foeVar(t, b, graphIndex, chased))
	if server <= 0 {
		t.Fatalf("the server's #%d is %v after the orbs: the rate chase never moved it", chased, server)
	}
	if told == nil {
		t.Fatalf("the other client was never told s%d of %04X, which chases #%d to %v", chaseState, graphIndex, chased, server)
	}
	if got := told.at(b.bodyScript.Comp.Now); math.Abs(got-server) > 1e-3 {
		t.Errorf("another client's copy of s%d has #%d at %v while the server's chase has it at %v", chaseState, chased, got, server)
	}
}
