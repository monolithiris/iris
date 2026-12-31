// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/jamcodec"
)

func TestPracticeRangeBotAnswersHelloThroughItsBodyGraph(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.join(1, "Player", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == p.team && len(b.Graphs()) == 0 {
			bot = b
			break
		}
	}
	if bot == nil || p.mover == nil {
		t.Fatal("no stationary friendly bot or player body")
	}
	at := p.feet()
	at[2] += 6
	bot.Position = at
	s := &scene{t: t, a: a, order: []*Player{p}, frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	s.drive(0.5, actor{p, steady(input{})})
	if !a.m.combat.Observers().Has(p, bot.Entity) {
		t.Fatal("the player's client did not acknowledge the bot")
	}
	g := a.m.gunOf(bot)
	if g == nil {
		t.Fatal("the bot has no body script")
	}
	var tookHello, askedVoice bool
	g.script.Comp.Ran = func(inst *runtime.Instance, n *graph.Node) {
		switch {
		case inst.Graph.Index == 0x174F && n.Pos == 2:
			tookHello = true
		case inst.Graph.Index == 0x686 && n.Pos == 24:
			askedVoice = true
		}
	}
	box := a.boxes[p]
	sent := len(box.sent)
	const hello, helloStimulus uint64 = 0x0A9000000000016B, 0x0EE00000000001CF
	press(s, p, hello, true, 2.2)
	if !tookHello {
		t.Fatal("the stock Hello search did not reach the bot's reply graph")
	}
	if !askedVoice {
		t.Fatal("the bot's reply graph did not reach the Hello voice criterion")
	}
	for _, message := range box.sent[sent:] {
		speaker := jamcodec.UintAt(jamcodec.MessageAt(message.value, "+0x78"), "+0x0")
		if message.id == messages.VoiceLineID && speaker == uint64(bot.Entity) && jamcodec.UintAt(message.value, "+0x88") == helloStimulus {
			return
		}
	}
	t.Fatal("the client received no Hello voice line from the bot")
}
