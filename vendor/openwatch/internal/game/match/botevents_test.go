// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// A filler takes an event only once its level has had time to react, only an enemy's, and not after the event's memory.
func TestBotEventsReactAndForget(t *testing.T) {
	m := &Match{}
	s := &botSkills[2] // reaction 0.16 s: 10 ticks
	bot := &Player{m: m, entity: 1, team: 0}
	m.tick = 100
	m.events.push(combatEvent{tick: 100, actor: 2, word: teamBit << 1, kind: eventUlt, hero: "Reinhardt"})
	m.events.push(combatEvent{tick: 100, actor: 3, word: teamBit, kind: eventUlt, hero: "Zarya"}) // its own team's
	count := func() int {
		n := 0
		m.recent(bot, s, eventUlt, ultMemory, func(*combatEvent) bool { n++; return true })
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("took %d events before its reaction", n)
	}
	m.tick = 100 + int(s.reaction/0.016) + 1
	if n := count(); n != 1 {
		t.Fatalf("took %d events after its reaction, want the enemy's one", n)
	}
	m.tick = 100 + int((ultMemory+s.reaction)/0.016) + 2
	if n := count(); n != 0 {
		t.Fatalf("still acts on %d events after their memory", n)
	}
	for i := range eventRingSize + 4 { // the ring wraps: the newest stay
		m.events.push(combatEvent{tick: m.tick, actor: 2, word: teamBit << 1, kind: eventShot, at: [3]float64{float64(i), 0, 0}})
	}
	m.tick += 20
	newest := -1.0
	m.recent(bot, s, eventShot, eventMemory, func(e *combatEvent) bool { newest = e.at[0]; return false })
	if newest != eventRingSize+3 {
		t.Fatalf("the newest shot read first is %v, want %d", newest, eventRingSize+3)
	}
}
