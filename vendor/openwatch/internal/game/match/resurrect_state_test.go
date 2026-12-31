// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a Resurrect that does not bring back the pawn that died in its resurrected state. 0xCA's Respawn (n376, in place) is
// followed at once by 0x67 and 0x6B to the same entity #536, and the body graph 0x1C7 n457 runs the resurrected state 0xCB on
// 0x6B (2.25 s of PrimaryAction held, the movement and aim locks, BeingRessed #12982, the PhaseOut n1 that keeps enemies'
// strikes off). A new body in the dead one's place (before reviveInPlace) took none of it: the messages went to the body it
// replaced, the player could act at once, and a new D.Va body's fresh pilot graph 0x26A called her a mech. The cast is 0xCA's
// CastTimeMax #10250 = 1.75 s.
func TestAResurrectionRevivesTheSamePawnInTheResurrectedState(t *testing.T) {
	t.Parallel()
	t.Run("Reinhardt", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		y.checkResurrectedState(t)
	})
	t.Run("DVaComesBackAsThePilot", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		y.a.m.SwitchHero(y.ally, heroNamed(t, "D.Va")) // the admin pick: out of the spawn room the screen's pick is refused
		y.press(3, nil)
		if _, driving := y.ally.Driving(); !driving {
			t.Fatal("D.Va does not drive her mech after her pick: the case is not the one this test is for")
		}
		for try := 0; try < 4 && !y.dead(y.ally); try++ { // the mech's death ejects her pilot, a later kill kills her
			y.a.m.combat.Kill(y.ally, y.foe)
			y.press(1, nil)
		}
		if !y.dead(y.ally) {
			t.Fatal("D.Va's pilot is not dead")
		}
		// Her own wreck is gone by the end of the cast: with it still there, 0x26A n50 made no mech even when told "spawned" (#763).
		body, at := y.ally.body, y.ally.mover.Position
		y.a.m.teleportOther(y.me.body, expr.Vec3{X: at[0], Y: at[1] + 0.2, Z: at[2] - 2})
		y.press(0.5, nil)
		y.resurrect(y.me)
		y.press(5, nil)
		if y.dead(y.ally) || y.ally.body != body {
			t.Fatalf("the pilot was not revived in place (dead %v, body %08X was %08X)", y.dead(y.ally), y.ally.body, body)
		}
		if _, driving := y.ally.Driving(); driving {
			t.Errorf("the resurrected D.Va drives a mech: she comes back as the pilot she died as")
		}
		if script := y.ally.bodyScript; ultCharge(script) < script.UltCost() {
			t.Errorf("the resurrected pilot has %.0f of the %.0f of Call Mech: 0x26A n54 fills it on Resurrect's 0x67", ultCharge(script), script.UltCost())
		}
	})
}

func (y *s75Scene) checkResurrectedState(t *testing.T) {
	t.Helper()
	if !y.a.m.combat.Kill(y.ally, y.foe) {
		t.Fatal("the teammate refused the kill")
	}
	y.press(1, nil)
	if !y.dead(y.ally) {
		t.Fatal("the teammate is not dead a second after the kill")
	}
	body := y.ally.body
	y.resurrect(y.me)
	cast := 0.05
	for ; y.dead(y.ally) && cast < 4; cast += 0.016 {
		y.press(0.016, nil)
	}
	t.Logf("revived %.2f s after E", cast)
	if y.dead(y.ally) {
		t.Fatal("the teammate is still dead 4 s after Resurrect")
	}
	if cast < 1.7 || cast > 2.1 {
		t.Errorf("the teammate came back %.2f s after E, want Resurrect's 1.75 s cast", cast)
	}
	if y.ally.body != body {
		t.Errorf("the resurrection replaced the body %08X by %08X: stock revives the pawn that died", body, y.ally.body)
	}
	y.press(0.1, nil)
	if instanceOf(y.ally, 0xCB) == nil {
		t.Fatal("the revived body runs no 0xCB (0x1C7 n457 on 0x6B): no resurrected state")
	}
	ressed := func() bool {
		v := y.ally.bodyScript.Comp.EntityVar(12982, false)
		return v != nil && expr.Truthy(v.Value())
	}
	if !ressed() {
		t.Error("BeingRessed #12982 is off right after the resurrection (0xCB n119)")
	}
	if on, _ := nodes.PhasedOut(y.ally.bodyScript.Comp, y.a.m.deps.Names); !on {
		t.Error("the revived body is not phased out (0xCB n1, PhaseOut for its 2.25 s): enemies can hurt it at once")
	}
	if v := y.ally.bodyScript.Comp.EntityVar(0x1DE, false); v == nil || expr.Truthy(v.Value()) {
		t.Errorf("the revived body's dead flag 0x1DE is %v", v)
	}
	y.press(2.5, nil)
	if ressed() {
		t.Error("BeingRessed #12982 is still on 2.6 s after the resurrection (0xCB n122 waits 2.25 s)")
	}
}
