// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// Catches: a mission player's portrait on the left of the screen losing an input the server owns. The portrait is the team
// body script's STUStatescriptStateUXMatchPlayer (Uprising's 0x0D29 n104, Storm Rising's 0x194F, Retribution's 0x0F45; DATA),
// a client-only state of the graph the body runs: its entity #3179 is the body's primary possessor (n106), its property 0x4447
// is GetHeroIcon(GetEntityHero(GetPrimaryPossessedEntity(#3179))) and the native per-item fill takes the hero
// from the possessor's component 75 field 0 (+0xD0) when the graph names none; m_portraitOverrideIcon (#7423 of the body)
// replaces the picture when set. GetEntityHero reads +0xD0 of the
// entity's component 75, else of its 123. GetHeroIcon asks the hero-info list of service 104 first (filled
// only by STUStatescriptStateUXOverrideHeroInfo, console: Retribution's 0x1272 alone in the data), then the hero's
// m_portraits by id 0x40C9. So the client must hold 0x0D29 on the body, the controller as its possessor, the hero in the
// controller's 75 and the body's 123, and no #7423.
func TestAMissionPlayersPortraitHasEveryInputHisClientIsSent(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	p := players[0]
	c := viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	a.uprisingToPlay(players)
	a.live(2, p)
	if !p.hasBody || p.hero.NPC {
		t.Fatalf("%s has no story hero's body", p.name)
	}
	const teamBody = 0xD29
	if c.Instance(p.body, teamBody) == 0 {
		t.Errorf("the client holds no team body script 0x%X on the body %08X", teamBody, p.body)
	}
	if link, ok := clientPossessors(t, a.boxes[p])[p.body]; !ok || link.controller != p.entity {
		t.Errorf("the client's possessor of the body %08X is %08X (filed %t), want the player's entity %08X", p.body, link.controller, ok, p.entity)
	}
	box := a.boxes[p]
	var hero75, hero123 any
	for _, u := range box.entities {
		raw := box.records[u]
		if raw == nil || (u.Entity != p.entity && u.Entity != p.body) {
			continue
		}
		var comps servertest.Components
		if u.Op == world.OpCreate {
			cr, err := servertest.ReadCreate(raw)
			if err != nil {
				t.Fatal(err)
			}
			comps = cr.Components
		} else if u.Op == world.OpUpdate {
			up, err := servertest.ReadUpdate(raw)
			if err != nil {
				t.Fatal(err)
			}
			comps = up
		}
		if v, ok := comps[75][0]; ok && u.Entity == p.entity {
			hero75 = v
		}
		if v, ok := comps[123][0]; ok && u.Entity == p.body {
			hero123 = v
		}
	}
	if hero75 != p.hero.GUID {
		t.Errorf("the player's entity's 75 field 0 is %v, want the hero %#x", hero75, p.hero.GUID)
	}
	if hero123 != p.hero.GUID {
		t.Errorf("the body's 123 field 0 is %v, want the hero %#x", hero123, p.hero.GUID)
	}
	if v := p.bodyScript.Comp.EntityVar(7423, false); v != nil && v.Value() != nil {
		t.Errorf("the body's #7423 holds %v: it would replace the portrait", v.Value())
	}
}
