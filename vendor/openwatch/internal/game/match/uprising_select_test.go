// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Catches: a source of the forced story skin at the hero select that the server gets wrong. The client's
// GetOverriddenSkinThemeForHero finds the skin when (a) the first
// entity with component 114 exists, (b) the ruleset it names is resident, (c) the local player's entity carries the ruleset
// team's bit and (d) the select's hero variable holds the hero; the ruleset is component 114 field 2 when it is not 0 (:
// no fallback if that lookup fails), else the game setup's +0xA8 (20301 +0x78), which the game struct getter replaces by field 2
// when the two differ. Each of these the server sends must hold once the opening movie is
// over and the select is up, before any pick: the mode entity created with field 1 the mode 0x0F and field 2 the setup's
// ruleset, the setup's +0xA8 the story ruleset 0x61 (whose m_teams[0] is TeamSpecific m_team 0 with the m_forcedSkins), and the
// player's own entity with filter bit 23 (team 0) and no other team bit.
func TestUprisingsHeroSelectSendsEverySourceOfTheStorySkin(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	p := players[0]
	for waited := 0.0; a.m.mode.Comp.Running(0x13A6) != nil || a.m.stage() < 1; waited += 0.5 {
		if waited > 120 {
			t.Fatalf("the opening movie still plays 120 s in (stage %d)", a.m.stage())
		}
		a.run(0.5)
	}
	a.run(1)
	if p.hasBody || p.picked.IsSet() || a.m.stage() >= a.m.playStage() {
		t.Fatalf("not at the hero select: body %v, picked %v, stage %d", p.hasBody, p.picked.IsSet(), a.m.stage())
	}
	box := a.boxes[p]

	var setups int
	for _, s := range box.sent {
		if s.id != messages.GameStructID {
			continue
		}
		setups++
		setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(s.value, "+0x78"), "+0x0"), "+0x0")
		if got := jamcodec.UintAt(setup, "+0xA8"); got != guidname.RulesetUprisingStory {
			t.Errorf("the game setup's +0xA8 is %#x, want the story ruleset %#x", got, uint64(guidname.RulesetUprisingStory))
		}
		if got := jamcodec.UintAt(setup, "+0xB0"); got != guidname.ModeUprising {
			t.Errorf("the game setup's +0xB0 is %#x, want the mode %#x", got, uint64(guidname.ModeUprising))
		}
	}
	if setups == 0 {
		t.Error("no game struct (20301) reached the player before the select")
	}

	var mode, own bool
	for _, u := range box.entities {
		if u.Build == nil || (u.Op != world.OpCreate && u.Op != world.OpUpdate) || (u.Entity != GameModeEntity && u.Entity != p.entity) {
			continue
		}
		record, err := u.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := record.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		components := servertest.Components{}
		if u.Op == world.OpCreate {
			c, err := servertest.ReadCreate(raw)
			if err != nil {
				t.Fatalf("entity %08X: %v", u.Entity, err)
			}
			components = c.Components
		}
		switch {
		case u.Entity == GameModeEntity && u.Op == world.OpCreate:
			mode = true
			field := components[114]
			if field == nil || field[1] != uint64(guidname.ModeUprising) {
				t.Errorf("the mode entity's component 114 is %v, want field 1 the mode %#x", field, uint64(guidname.ModeUprising))
			}
			if ruleset, _ := field[2].(uint64); ruleset != guidname.RulesetUprisingStory {
				t.Errorf("component 114 field 2 is %#x, want the setup's story ruleset %#x: the client would replace +0xA8 by it", ruleset, uint64(guidname.RulesetUprisingStory))
			}
		case u.Entity == p.entity && u.Op == world.OpCreate:
			own = true
			word, _ := components[26][0].(uint64)
			if word&teamBitsMask != 0x800000 {
				t.Errorf("the player's own entity's filter word %#x has team bits %#x, want bit 23 alone (team 0)", word, word&teamBitsMask)
			}
		case slices.Contains(record.Declared, 26) || slices.Contains(record.Declared, 114):
			// no update after the creates changes the team word or the mode component before the pick
			t.Errorf("entity %08X is updated with components %v before the pick", u.Entity, record.Declared)
		}
	}
	if !mode || !own {
		t.Errorf("before the select: the mode entity created %v, the player's own entity created %v", mode, own)
	}
}

// teamBitsMask is bits 23 to 27 of a filter word, which reads as the entity's team (0 to 4).
const teamBitsMask = 0x1F << 23
