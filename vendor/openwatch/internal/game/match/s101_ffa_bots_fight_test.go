// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches (s101, player report "Bots in FFA don't fight each other"): the bots' foe list (madeHost.Foes) and every foe/ally
// test of the bot AI compared seat numbers (p.team), and a free-for-all custom game seats its AI players on the room's teams 0
// and 1 (matchmaker.RoomAI), so the bots of one seat took none of the others, nor the player of their seat, as foes. Asserts: in
// a custom Deathmatch with one idle player and four Soldier: 76 AI players, all on the player's seat 0 (any split the room allows), each bot takes another bot as its
// target, the bots hurt each other (the player never fires, so every hurt bot was hurt by a bot) and kill each other, and the
// player is a target too (Player.hostileTo, the client's Entity_IsHostile on the free-for-all team).
func TestS101FreeForAllBotsFightEachOther(t *testing.T) {
	t.Parallel()
	const soldier uint64 = guidname.HeroSoldier76
	var ai []gamehost.AISpec
	for i := range 4 {
		ai = append(ai, gamehost.AISpec{ID: 0x7A00000000000001 + uint64(i), Hero: soldier, Team: 0, Difficulty: 3})
	}
	a, ps := deathmatchBench(t, 1, nil)
	p := ps[0]
	a.m.custom.On = true // the room's AI players reach a custom game's match alone (SetAI)
	a.m.SetAI(ai)
	for k := 0; k < 5*62 && len(a.m.heroBots()) < 4; k++ {
		a.step()
	}
	a.run(3) // the AI controllers are made at the bots' first steps; they drop in
	var bots []*Player
	isBot := map[uint32]*Player{}
	for _, b := range a.m.heroBots() {
		if b.bot.customAI != 0 {
			bots = append(bots, b)
		}
	}
	if len(bots) != 4 {
		t.Fatalf("%d room AI bots, want 4", len(bots))
	}
	botTargets, playerTargeted := map[*Player]bool{}, false
	hurt, dead, deaths := map[*Player]bool{}, map[*Player]bool{}, 0
	last := map[*Player]float64{}
	for i := 0; i < 40*62; i++ {
		a.step()
		for _, b := range bots {
			if b.hasBody {
				isBot[b.body] = b
			}
		}
		for _, b := range bots {
			if br := b.bot.brain; br != nil && br.target != 0 {
				if o := isBot[br.target]; o != nil && o != b {
					botTargets[b] = true
				} else if br.target == p.body {
					playerTargeted = true
				}
			}
			if !b.hasBody {
				continue
			}
			if a.m.combat.IsDead(b) {
				if !dead[b] {
					dead[b], deaths = true, deaths+1
				}
				continue
			}
			h := healthNow(a, b)
			if dead[b] {
				dead[b], last[b] = false, h
				continue
			}
			if v, seen := last[b]; seen && h < v {
				hurt[b] = true
			}
			last[b] = h
		}
	}
	t.Logf("bots that took a bot as target %d/4, hurt %d/4, bot deaths %d, player targeted %v, player hp %.0f", len(botTargets), len(hurt), deaths, playerTargeted, healthNow(a, p))
	if len(botTargets) < 4 {
		t.Errorf("%d of the 4 bots took another bot as target in 40 s, want all", len(botTargets))
	}
	if len(hurt) < 2 {
		t.Errorf("%d bots were hurt by the other bots in 40 s, want at least 2", len(hurt))
	}
	if deaths < 1 {
		t.Errorf("no bot killed another in 40 s")
	}
	if !playerTargeted {
		t.Errorf("no bot took the player as target")
	}
}

// In a free-for-all no other player is an ally (madeHost.Allies: the client's Entity_TeamsFriendly on the parties, as
// Foes reads Entity_IsHostile), and each player's own body is its own. Before, Allies compared seats: every seat-0 player was an
// ally of the others, and a bot whose AI perceives allies listed each foe a second time as an ally (botengage).
func TestAFreeForAllHasNoAlliesButOneself(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	host := madeHost{a.m}
	for i, p := range ps {
		other := ps[1-i]
		allies, foes := host.Allies(p.entity), host.Foes(p.entity)
		if slices.Contains(allies, other.body) || !slices.Contains(foes, other.body) {
			t.Errorf("%s: allies %v, foes %v; want %08X among the foes only", p.name, allies, foes, other.body)
		}
	}
}
