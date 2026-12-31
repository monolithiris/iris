// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: a lead state's inputs not read from its node. Torbjorn's turret controller 0x0070 runs n5
// (STUStatescriptStateAimLead) from its entry: m_weaponGraph 0x00BB, m_projectileSpeedIdentifier 0x0D8000000000024F (its low
// 16 bits name 0x00BB's local #591, which the volley n1 flies at), m_leadTargetMultiplier and m_ignoreTargetVerticalVelocity
// unset.
func TestTheTurretsLeadReadsItsWeaponGraphsSpeedVariable(t *testing.T) {
	engine, _ := stagedUnit(t, nil, 0x0070)
	lead, ok := engine.AimLead(0)
	if !ok {
		t.Fatal("no AimLead state is the latest engage state of 0x0070 after a second")
	}
	if want := (driver.AimLead{WeaponGraph: 0x05800000000000BB, SpeedVar: 591, Multiplier: 1}); lead != want {
		t.Fatalf("the turret's lead is %+v, want %+v", lead, want)
	}
}
