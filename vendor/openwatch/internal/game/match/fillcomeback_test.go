// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// A living Play vs AI filler told the mode's 0x5D1 (Control's round change, 0xEC2 n134 / n135 / n126 to every body of its player
// list STUConfigVarGameParticipantsBodyList) comes back at a point of its team's live candidate list, and its body is in that list. ai9's cm9 Control runs
// stuck in round 3 with every filler 350-550 m from the point: only the fillers that died between rounds moved to the new
// round's rooms (fillerRespawnPoint), the living ones were never told (the list held no bot) and had no controller to ask (0x685).
func TestALivingFillerToldToComeBackStandsAtALiveCandidate(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{6, 6})
	if !ok {
		t.Skip("no Ilios")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 300*62 && modeStage(a) != stageRound; i++ {
		a.skipIdle(p, 1, stageSetup) // the assemble and setup countdowns: the round's candidates are judged
		a.step()
	}
	if modeStage(a) != stageRound {
		t.Fatal("no round within 300 s")
	}
	for team := 0; team < 2; team++ {
		points := a.m.liveCandidates(team)
		if len(points) == 0 {
			t.Fatalf("team %d: no live candidates", team)
		}
		var b *Player
		for _, c := range botsOf(a.m, team) {
			if c.hasBody && c.mover != nil && !a.m.combat.IsDead(c) {
				b = c
				break
			}
		}
		if b == nil {
			t.Fatalf("team %d: no living filler", team)
		}
		listed := false
		for _, e := range (modeFacts{a.m}).PlayerBodies(true) {
			listed = listed || e == b.body
		}
		if !listed {
			t.Errorf("team %d: filler %s's body is not in the mode's player bodies", team, b.name)
		}
		far := b.mover.Position
		far[0] += 600
		b.mover.Relocate(far)
		if team == 0 {
			a.m.deliverFromMode(b.body, guidname.MessageComeBack, nil, GameModeEntity)
		} else { // a map's setup guard (0xC5A) sends it as an object does
			a.m.deliver(b.body, guidname.MessageComeBack, nil, 0x80000001)
		}
		best := 1e9
		for _, sp := range points {
			best = min(best, flat(b.mover.Position, sp.position))
		}
		t.Logf("team %d: %s at %v, %.1f m from the nearest of %d candidates", team, b.name, b.mover.Position, best, len(points))
		if best > 1 {
			t.Errorf("team %d: filler %s stands %.1f m from its team's live candidates after 0x5D1", team, b.name, best)
		}
	}
}
