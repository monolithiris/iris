// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Guards (live 2026-11-21 round 18b, "Whip Shot is E and does nothing"): Brigitte's Whip Shot is her first ability (Shift,
// command button 0x08): it hurts a bot 5 m ahead its 70 and throws it back. Her second ability (E, 0x10) is Repair Pack, which
// an enemy never takes, so a press of E at an enemy makes no whip, no hit and no kill.
func TestBrigittesWhipShotIsHerShiftAndEDoesNotWhip(t *testing.T) {
	t.Parallel()
	travelled, lost, _ := knockBot(t, "Brigitte", 5, btnShift, 1, 90)
	if lost < 69 || travelled < 3 {
		t.Errorf("Shift at a bot 5 m ahead: %.0f lost, thrown %.2f m; want Whip Shot's 70 and a push", lost, travelled)
	}
	travelled, lost, _ = knockBot(t, "Brigitte", 5, btnAbility2, 1, 90)
	if lost != 0 || travelled > 0.1 {
		t.Errorf("E at a bot 5 m ahead: %.0f lost, thrown %.2f m; want nothing (Repair Pack)", lost, travelled)
	}
}
