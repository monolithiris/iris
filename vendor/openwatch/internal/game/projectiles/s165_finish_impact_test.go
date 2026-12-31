// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches (s165, user: Junkrat's Steel Trap has no place sound): a shot's finish at its hit carrying the state's bytes +2
// or +3 set. FlightState_ReleaseImpacts and the copy's own hit
// count a finished state's impacts as +88 plus one only when both are clear, and play the contact set's impact while that
// count exceeds the ones played: with them set, a copy that the finish reached before its own landing played no impact.
// The finish's bits after the +260 bit must be 0 0 for a plain landing, a rocket's and a struck body's.
func TestAFinishAtAHitIsNoExpiryAndPlaysItsImpact(t *testing.T) {
	t.Parallel()
	p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
	at := Vec{1, 2, 3}
	for _, c := range []struct {
		name    string
		shot    *Shot
		explode bool
	}{
		{"plain landing", &Shot{HasHit: true, Plain: true, Hit: at}, false},
		{"rocket at a wall", &Shot{HasHit: true, Hit: at}, true},
		{"server shot on a body", &Shot{Server: true, HasHit: true, Plain: true, Hit: at, Struck: 0x80000123}, false},
	} {
		w := p.finishing(c.shot, 50, c.explode)
		if w == nil {
			t.Fatalf("%s: no finish", c.name)
		}
		raw, _ := w.Bytes()
		r := bits.NewReader(raw)
		r.Bit()       // no events
		if !r.Bit() { // a projectile state
			t.Fatalf("%s: no state", c.name)
		}
		r.VarB()      // baseline
		r.VarB()      // frame
		if !r.Bit() { // +4 finished
			t.Fatalf("%s: not finished", c.name)
		}
		r.Bit() // +260
		if e, s := r.Bit(), r.Bit(); e || s {
			t.Errorf("%s: finish bytes +2 %v +3 %v, want both clear (a hit is no expiry: its impact plays)", c.name, e, s)
		}
	}
}
