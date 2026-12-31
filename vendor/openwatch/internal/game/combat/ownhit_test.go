// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// hitLink is a combatant that notes the reliable messages it is sent.
type hitLink struct {
	*told
	ids []uint32
}

func (h *hitLink) QueueReliable(id uint32, _ jamcodec.Message) { h.ids = append(h.ids, id) }

// A hit whose target is one of the shooter's own bodies (the one they act through, or the one a pick has just replaced and
// their client no longer holds) sends them no 25001: the stock handler files no hit on its own body. A hit on another
// player's body still does.
func TestAHitOnTheShootersOwnBodySendsNoHitMade(t *testing.T) {
	t.Parallel()
	shooter := &hitLink{told: newTold(1, 0xA0000203)}
	other := newTold(0, 0xA0000103)
	c := &Combat{}
	c.tellHit(shooter, Target{Entity: 0xA0000202, Player: shooter}, 10, 0, 0, nil, nil) // the replaced body
	c.tellHit(shooter, Target{Entity: 0xA0000203, Player: shooter}, 10, 0, 0, nil, nil) // the body itself
	if len(shooter.ids) != 0 {
		t.Fatalf("own bodies' hits sent %v, want nothing", shooter.ids)
	}
	c.tellHit(shooter, Target{Entity: 0xA0000103, Player: other}, 10, 0, 0, nil, nil)
	if len(shooter.ids) != 1 || shooter.ids[0] != HitMessage {
		t.Fatalf("a hit on another player sent %v, want one 25001", shooter.ids)
	}
}

// The damage a player does to itself (its own body, or a body pet of its own) is done to no one: Hero Damage Done stays,
// as OW1's board counts only damage dealt to others; the damage to another player and to a training bot counts.
func TestSelfDamageIsNoDamageDone(t *testing.T) {
	t.Parallel()
	shooter, other := newTold(1, 0xA0000203), newTold(0, 0xA0000103)
	dealtStats(shooter, Target{Entity: 0xA0000203, Player: shooter}, 40)
	dealtStats(shooter, Target{Entity: 0xA0000300, Player: shooter, Pet: true}, 15)
	if got := shooter.Stats().Value(guidname.StatHeroDamage); got != 0 {
		t.Fatalf("self damage counted %v as hero damage", got)
	}
	dealtStats(shooter, Target{Entity: 0xA0000103, Player: other}, 30)
	dealtStats(shooter, Target{Entity: 0xA0000400}, 20) // a training bot: no player
	if got := shooter.Stats().Value(guidname.StatHeroDamage); got != 50 {
		t.Fatalf("hero damage %v, want 50", got)
	}
}
