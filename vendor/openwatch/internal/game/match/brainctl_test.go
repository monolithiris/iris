// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
)

// Catches: a training bot's body answering no controller (controlOf knew only possessions), so a graph reading the bot's
// controller (made entity ControllerOf, aiFire) saw the body as its own controller instead of its AI brain.
func TestABotBodysControllerIsItsBrain(t *testing.T) {
	t.Parallel()
	m := &Match{brains: map[uint32]*botBrain{}}
	// three bots (three heroes' bodies), each with its own controller entity
	bodies := []struct{ body, controller uint32 }{{0xA0000010, 0xB0000001}, {0xA0000020, 0xB0000002}, {0xA0000030, 0xB0000003}}
	for _, b := range bodies {
		m.brains[b.controller] = &botBrain{pawn: &bots.Bot{Entity: b.body, NoticeEntity: b.controller}}
	}
	for _, b := range bodies {
		if got, known := m.controlOf(b.body); !known || got != b.controller {
			t.Errorf("controlOf(bot body %#x) = %#x, %v; want %#x, true", b.body, got, known, b.controller)
		}
	}
	// a respawned bot: the brain's pawn is the new body, the old one answers nothing
	m.brains[0xB0000001].pawn = &bots.Bot{Entity: 0xA0000011, NoticeEntity: 0xB0000001}
	if got, known := m.controlOf(0xA0000011); !known || got != 0xB0000001 {
		t.Errorf("controlOf(respawned body) = %#x, %v", got, known)
	}
	if _, known := m.controlOf(0xA0000010); known {
		t.Error("the bot's old body still answers a controller")
	}
	if _, known := m.controlOf(0xC0000001); known {
		t.Error("an unrelated entity answers a controller")
	}
}

// Catches: a hero bot's body (a server-played player) answering no controller, as the training bots' did before controlOf knew
// the brains; three heroes' bots, a human player's body, and a bot that has left.
func TestAHeroBotsBodyControllerIsItsPlayerEntity(t *testing.T) {
	t.Parallel()
	m := &Match{}
	for i := uint32(1); i <= 3; i++ {
		m.players = append(m.players, &Player{entity: 0xB0000000 + i, body: 0xA0000000 + i, hasBody: true, bot: &heroBot{}})
	}
	m.players = append(m.players, &Player{entity: 0xB0000009, body: 0xA0000009, hasBody: true})
	for i := uint32(1); i <= 3; i++ {
		if got, known := m.controlOf(0xA0000000 + i); !known || got != 0xB0000000+i {
			t.Errorf("controlOf(hero bot %d body) = %#x, %v", i, got, known)
		}
	}
	// stock answers a body's controller through component 43 alike for every player (view
	// -> entity +0xb0), so a human player's body has its player entity too
	if got, known := m.controlOf(0xA0000009); !known || got != 0xB0000009 {
		t.Errorf("controlOf(human player body) = %#x, %v; want 0xb0000009, true", got, known)
	}
	m.players[0].gone = true
	if _, known := m.controlOf(0xA0000001); known {
		t.Error("a bot that left still answers a controller")
	}
}

// Catches: a training bot's body answering no controller before (or without) its AI script (brainOf makes it on first ask,
// and never for a spawner with no graph), so its body graph 0x0C17 read F7262B36(self) unanswered (census cv1: 466 reads at
// 0xC0001000). Stock gives the body its controller (component 43) from creation; three bots, an unrelated entity.
func TestABrainlessBotBodysControllerIsItsControllerEntity(t *testing.T) {
	t.Parallel()
	m := &Match{}
	for i := uint32(0); i < 3; i++ {
		m.bots = append(m.bots, &bots.Bot{Entity: bots.Entity + i, NoticeEntity: 0xC0100000 + i})
	}
	m.bots = append(m.bots, &bots.Bot{Entity: bots.Entity + 3}) // no controller entity: says nothing
	for i := uint32(0); i < 3; i++ {
		if got, known := m.controlOf(bots.Entity + i); !known || got != 0xC0100000+i {
			t.Errorf("controlOf(bot %d body) = %#x, %v; want %#x, true", i, got, known, 0xC0100000+i)
		}
	}
	if _, known := m.controlOf(bots.Entity + 3); known {
		t.Error("a bot with no controller entity answers one")
	}
	if _, known := m.controlOf(0xC0100000); known {
		t.Error("a controller entity answers a controller of its own")
	}
}
