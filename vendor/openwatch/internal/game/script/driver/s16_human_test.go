// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// STUConfigVarIsEntityPlayerControlled: true for an entity whose player record (the controlling player entity) carries component 75 and
// not 92: a human player's body and his entity; a training bot's body (its controller is an AI's) and a made entity (no
// controller) are false, as is the null entity.
// Catches: the class unanswered (null), so the PvE enemies' graphs (102E n176) never tell a human's body from a bot's.
func TestHumanControlledAsksTheControllersAIComponent(t *testing.T) {
	t.Parallel()
	facts := func(e uint32) (EntityFacts, bool) {
		switch e {
		case 0xA0000100: // a player's entity
			return EntityFacts{Player: true, Controller: 0xA0000100}, true
		case 0xA0000101: // his body
			return EntityFacts{Controller: 0xA0000100}, true
		case 0x80000200: // a bot's controller
			return EntityFacts{Controller: 0x80000200, Bot: true}, true
		case 0x80000201: // its body
			return EntityFacts{Controller: 0x80000200}, true
		case 0x80000300: // a made entity
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}
	w := &BodyWorld{body: 0x80000201, FilterFacts: facts}
	for _, c := range []struct {
		entity uint32
		want   any
	}{{0xA0000100, true}, {0xA0000101, true}, {0x80000200, false}, {0x80000201, false}, {0x80000300, false}, {0, false}} {
		if v, ok := w.Fact(expr.HumanControlledClass, c.entity, nil, nil); !ok || v != c.want {
			t.Errorf("entity %08X: %v %v, want %v", c.entity, v, ok, c.want)
		}
	}
	player := &BodyWorld{body: 0xA0000101, Controller: 0xA0000100}
	if v, ok := player.Fact(expr.HumanControlledClass, 0xA0000101, nil, nil); !ok || v != true {
		t.Errorf("a player's own body without the match's facts: %v %v, want true", v, ok)
	}
	if v, _ := expr.NoEntityAnswer(expr.HumanControlledClass); v != false {
		t.Errorf("the null entity answers %v, want false", v)
	}
}
