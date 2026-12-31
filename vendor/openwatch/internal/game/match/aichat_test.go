// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/jamcodec"
)

// The hero AI's chat after a match (DATA, graph 0x456): its entry n52 takes the game message 0x45 with the winning team in
// parameter 0x8D (#7525), waits 1 to 6 s (n55) and, when that team is not its own (n53), draws #7531 = random_int(0, 4) (n61)
// for the switch n60, whose cases 0 to 3 say the texts 0x0DE0000000004130, 412F, 412E and 412D as the bot (n59 to n56,
// STUStatescriptActionAISayChat) and whose 4 says nothing. Asserts every Play vs AI filler, told the match is over, has its
// line sent to the player's client by 25804 within 7 s from its own entity with the text its draw names, and none when the
// draw is 4. Before the action was modelled no line was sent.
func TestAPlayVsAIBotsChatLineIsSentAfterTheMatch(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, serverOnly(nil))
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(3)
	winners, _ := a.m.teamOf(p.entity)
	var fillers []*Player
	for team := 0; team < 2; team++ {
		for _, b := range botsOf(a.m, team) {
			if b.bot.brain == nil || b.bot.brain.script == nil || b.bot.brain.script.Comp.Running(0x456) == nil {
				continue
			}
			fillers = append(fillers, b)
			params := &runtime.Params{ByID: map[int]expr.Value{0x8D: winners}}
			b.bot.brain.script.Comp.SendMessage(0x0240000000000045, params, GameModeEntity)
		}
	}
	if len(fillers) == 0 {
		t.Fatal("no filler runs the hero AI 0x456")
	}
	box := a.boxes[p]
	box.sent = nil
	a.run(7)
	said := map[uint32]uint64{}
	for _, s := range box.sent {
		if s.id == messages.ChatLineID {
			named, _ := s.value["+0x78"].(jamcodec.Message)
			said[uint32(jamcodec.UintAt(named, "+0x0"))] = jamcodec.UintAt(s.value, "+0x80")
		}
	}
	lines := 0
	for _, b := range fillers {
		draw := -1
		if v := b.bot.brain.script.Comp.Running(0x456).FindVar(expr.InstanceScope, 7531, false); v != nil {
			draw = expr.Int(v.Value())
		}
		text, ok := said[b.entity]
		switch {
		case draw >= 0 && draw <= 3:
			lines++
			if !ok || text != 0x0DE0000000004130-uint64(draw) {
				t.Errorf("filler %#x drew %d and said %#x (%v), want %#x", b.entity, draw, text, ok, 0x0DE0000000004130-uint64(draw))
			}
		case ok:
			t.Errorf("filler %#x drew %d and said %#x, want nothing", b.entity, draw, text)
		}
		delete(said, b.entity)
	}
	if len(said) > 0 {
		t.Errorf("lines from entities that are no filler: %v", said)
	}
	if lines == 0 {
		t.Error("no filler drew a line: the run proves nothing")
	}
	t.Logf("%d of %d fillers said a line", lines, len(fillers))
}
