// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// Catches: a healing shot (Ana's dart, Moira's spray: reachAlly) that reaches an ally's body pet (D.Va's mech) healing
// nothing and telling the healer nothing, where on a hero's body it heals and tells the healer "healing given", which
// charges the healer's ultimate (0x0B8B n31, which has no test of whether the healed is a hero's own body).
func TestAHealingShotHealsAnAllysDrivenPetAndTellsTheHealer(t *testing.T) {
	t.Parallel()
	const pilotID, mechID, healerID = uint32(0x101), uint32(0xA0040004), uint32(0x201)
	pilot := drivingPackPlayer{
		phasePackagePlayer: phasePackagePlayer{newTold(0, pilotID), 0},
		drive:              Drive{Entity: mechID, Body: 0x0400000000000022},
	}
	healer := phasePackagePlayer{newTold(1, healerID), 0}
	v := NewVitals(mechID, 600, 0, 0)
	v.Damage(100)
	before := v.Total()
	c := &Combat{cfg: Config{Arena: phasePackageArena{players: []Combatant{pilot, healer}}, NoMods: true},
		vitals: map[uint32]*Vitals{mechID: v}}
	mechScript := newTold(0, mechID).script // the mech's own statescript, told its health
	mechScript.World = driver.NewBodyWorld(0, 0, mechID, nil)
	mech := Target{Entity: mechID, Team: 0, Player: pilot, Pet: true, PetScript: func() *driver.BodyScript { return mechScript }}
	c.reachAlly(healer, mech, 30, Package{Healing: true})
	if got := v.Total() - before; got != 30 {
		t.Errorf("the healing shot gave the mech %v, want 30", got)
	}
	if !slices.Contains(healer.messages, guidname.MessageHealingGiven) {
		t.Errorf("the healer was sent %#x, want healing given (0x44)", healer.messages)
	}
}
