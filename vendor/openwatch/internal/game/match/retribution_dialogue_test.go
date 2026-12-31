// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/logx"
)

// pilotSpeaker is the pilot's speaker object (placeable 1500, definition 0x24BF, voice set 0x1A7, tag 0x554).
const pilotSpeaker uint32 = 0x80000000 | 1500

// Catches (round 21): the objective graph's story lines (its 19 VoiceLine states over the speaker pool #14247: the bodies and
// the pilot's speaker) asked of the mode entity, which holds none of them (round 20: "announcer has no line"); the pool missing
// the pilot (settings.#14756 not read as the mode's own variable, STUConfigVarFindEntity not answered, flag 0x80000 on no entity); a
// line said with a key its speaker's set does not hold; the pilot's speaker not made (0xE61 not shown); the story's Reyes
// speaking from his skin's set instead of 0xF45's 0x19F.
func TestARetributionStoryConversationsAreSaidByTheirSpeakers(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	var log strings.Builder
	a.m.deps.Log = logx.New(&log)
	a.runToPlay()
	a.live(2, p)
	if _, ok := a.m.byID[pilotSpeaker]; !ok {
		t.Fatal("the pilot's speaker (placeable 1500, graph 0xE61) is not made")
	}
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	p.mover.Position = [3]float64{-91, 3.15, -100.5}
	a.live(2, p)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(20, p)
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(20, p)
	p.mover.Position = [3]float64{174.9, -1.2, -20.6}
	a.live(20, p)
	p.mover.Position = archives.Extraction
	a.live(20, p)

	holds := func(speaker uint32, key uint64) bool {
		v, _ := a.m.voicedOf(speaker)
		for _, l := range a.m.deps.Comms.Sets[v.Set] {
			if l.Key == key {
				return true
			}
		}
		return false
	}
	said := map[uint32]int{}
	for _, line := range strings.Split(log.String(), "\n") {
		if !strings.Contains(line, " says line ") {
			continue
		}
		var speaker uint32
		var key, stimulus uint64
		text := line[strings.LastIndex(line, ": ")+2:]
		if n, _ := fmt.Sscanf(text, "%X says line %X of stimulus %X", &speaker, &key, &stimulus); n != 3 {
			continue
		}
		if speaker != pilotSpeaker && speaker&^0xFF != p.entity&^0xFF { // the player's body of the time

			continue
		}
		if speaker != pilotSpeaker {
			speaker = p.body
		}
		said[speaker]++
		if !holds(speaker, key) && speaker == pilotSpeaker {
			t.Errorf("%08X says %X (stimulus %X), which its set does not hold", speaker, key, stimulus)
		}
	}
	if said[pilotSpeaker] == 0 || said[p.body] == 0 {
		t.Fatalf("lines: the pilot %d, the player %d\n%s", said[pilotSpeaker], said[p.body], log.String())
	}
	if v, _ := a.m.voicedOf(p.body); p.hero.GUID == guidname.HeroReaper && v.Set != guidname.VoiceSetReyes {
		t.Errorf("the story's Reyes speaks with %X", v.Set)
	}
}
