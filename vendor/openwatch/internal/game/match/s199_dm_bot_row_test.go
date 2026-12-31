// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// s199: in Deathmatch a hero bot had no row on the scoreboard or the leader list (live, s194's Anubis runs). The rows are 0xF75 n42's
// sections (STUStatescriptStateForEachIndex, one a 0x2C2A index), and 0x2C2A is filled by 0x104B (0x873), which the player's controller 0xF74 launches;
// a bot ran no controller, so it was never listed and never scored (0x9C3 is the controller's). A hero bot now runs its team's
// controller graph and picks its hero there before its body is made (so the graph's StateHero holds the body and answers the
// mode's 0x687 after a death): it is in 0x2C2A once, the scoreboard makes its row section, its kill scores on its controller,
// and after its death the graphs bring it back.
func TestS199DeathmatchHeroBotIsListedAndScores(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 1, nil)
	if _, err := a.m.SpawnBot(ps[0], guidname.HeroSoldier76, gamehost.BotOptions{Passive: true}); err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	a.run(3)
	var b *Player
	for _, p := range a.m.heroBots() {
		b = p
	}
	if b == nil || b.controller == nil {
		t.Fatalf("the hero bot runs no controller graph")
	}
	list, _ := modeVar(a.m.modePlay.mode, 0x2C2A).(expr.Array)
	ids := map[uint32]int{}
	for _, v := range list {
		ids[expr.ToEntity(v)]++
	}
	if ids[b.entity] != 1 || ids[ps[0].entity] != 1 || len(ids) != 2 {
		t.Errorf("player list 0x2C2A %v, want the player %08X and the bot %08X once each", list, ps[0].entity, b.entity)
	}
	sections := 0
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index == 0xF75 && inst.Section != 0 {
			sections++
		}
	}
	if sections != 2 {
		t.Errorf("the server runs %d 0xF75 row sections, want 2 (the player and the bot)", sections)
	}
	a.m.combat.Kill(ps[0], b)
	a.run(2)
	if got := dmScore(b); got != 1 {
		t.Errorf("the bot's score after its kill is %d, want 1", got)
	}
	a.m.combat.Kill(b, ps[0])
	a.m.combat.Kill(ps[0], b)
	a.run(15)
	if !ps[0].hasBody || a.m.combat.IsDead(ps[0]) {
		t.Errorf("the player is not back 15 s after his death")
	}
	if !b.hasBody || a.m.combat.IsDead(b) {
		t.Errorf("the bot is not back 15 s after its death (body %v, dead %v)", b.hasBody, a.m.combat.IsDead(b))
	}
	if got := dmScore(ps[0]); got != 1 {
		t.Errorf("the player's score after his kill is %d, want 1", got)
	}
}
