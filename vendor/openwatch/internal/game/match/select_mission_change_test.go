// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// Catches: a mission's player offered the hero select again once the team has spawned (the H key reopening it in Uprising). A
// mission's team has no spawn room, and the byte its client reads for the button (component 74 field 6, the participant's
// m_heroSelectCanSelectHero, client; 0x288B n26 n174 n180) was answered 1 for every team without a room. By the
// data the missions' controllers allow the select only while the owner has no pawn (0x0D2A, 0x0F44, 0x194E n0 -> n1 hold 0x68A,
// 0xC90 n9 sets #8419, the m_allowHeroSelect of its hero select state n6): before the first body the byte is 1 and the line-up
// takes the pick; once the body is in play it is 0 on the player's own wire, and on a hand-written controller an opening of
// the screen is refused. Uprising runs its controller from its graph, where the state's own answer is read; Storm Rising and
// Retribution keep the hand frame.
func TestAMissionsHeroSelectStaysShutOnceTheTeamHasSpawned(t *testing.T) {
	t.Run("Uprising", func(t *testing.T) {
		a, ps := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
		p := ps[0]
		if p.controller == nil {
			t.Fatal("Uprising's controller does not run from its graph")
		}
		a.run(1)
		if p.hasBody || !controllerAllowsSelect(p) || !a.m.inSpawnRoom(p) {
			t.Fatalf("before the first body: body %v, the controller's hero select allows %v, byte %v; want no body, allowed, 1",
				p.hasBody, controllerAllowsSelect(p), a.m.inSpawnRoom(p))
		}
		a.uprisingToPlay(ps)
		a.run(3)
		checkShutAfterSpawn(t, a, p)
		if controllerAllowsSelect(p) {
			t.Error("with a pawn the controller's hero select state (0xC90 n6, #8419) still allows the select")
		}
	})
	t.Run("Storm Rising", func(t *testing.T) {
		a, ps := stormBench(t, stormStoryNormal, 1, false)
		a.stormToPlay(ps)
		a.run(3)
		checkShutAfterSpawn(t, a, ps[0])
		checkOpenRefused(t, a, ps[0])
	})
	t.Run("Retribution", func(t *testing.T) {
		a, p := retributionBench(t, guidname.CardRetributionStoryLegendary)
		a.runToPlay()
		a.run(3)
		checkShutAfterSpawn(t, a, p)
		checkOpenRefused(t, a, p)
	})
}

// checkShutAfterSpawn: the player plays a body and its own client was last sent component 74 with field 6 at 0.
func checkShutAfterSpawn(t *testing.T, a *bench, p *Player) {
	t.Helper()
	if !p.hasBody || a.m.combat.IsDead(p) {
		t.Fatalf("no living body in play (body %v)", p.hasBody)
	}
	if got := a.m.participant(p)[6]; got != 0 || p.roomSent {
		t.Errorf("in play: component 74 field 6 = %v, last sent %v; want 0 and 0", got, p.roomSent)
	}
}

// checkOpenRefused: on a hand-written controller the client's {1442: open} is refused, as its hero select refuses it on the
// byte, and the screen stays shut.
func checkOpenRefused(t *testing.T, a *bench, p *Player) {
	t.Helper()
	if p.controller != nil {
		t.Fatal("the controller runs from its graph")
	}
	p.selectOpen = false
	entity := jamcodec.Message{"+0x0": uint32(p.entity)}
	a.m.GameMessage(p, jamcodec.Message{"+0x78": entity, "+0x80": openBag(true), "+0xA8": uint64(guidname.MessageOpenOrClose), "+0xB0": screenInstance(p)}, a.now)
	a.run(1)
	if p.selectOpen {
		t.Error("the hero select opened for a player in play")
	}
}
