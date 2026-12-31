// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// s84 (user live test on 0ff59499: "Echo ult used to duplicate Tracer, then does not allow Echo to use blinks, she gets
// corrected back"): the copy's dashes and rewinds must move the copy, the body Echo drives, as the plain hero's move her own
// body. The client predicts the copy's dash on the copy's mover; a server that walks it on another mover (Echo's own parked
// body) leaves the copy in place and its next record pulls the client back.

// s84Press is one press of the case and the walk after it.
type s84Press struct {
	buttons, turn, forward int
}

// s84Moves plays the presses and returns the steered body's horizontal displacement over each press and its walk.
func s84Moves(x *s73Scene, presses []s84Press) []float64 {
	yaw, pitch := x.aim(x.foe)
	var moved []float64
	for _, p := range presses {
		mv, _ := x.me.steered()
		before := mv.Position
		x.play(0.05, input{buttons: p.buttons, yaw: yaw + p.turn, pitch: pitch, forward: p.forward})
		x.play(1.4, input{yaw: yaw + p.turn, pitch: pitch, forward: p.forward})
		mv, _ = x.me.steered()
		moved = append(moved, math.Hypot(mv.Position[0]-before[0], mv.Position[2]-before[2]))
	}
	return moved
}

// Catches: a duplicated hero whose dash or rewind (Tracer's Blink, all three charges, and Recall; Genji's Swift Strike) walks
// Echo's own parked body's mover instead of the copy's (wireKitMoves on a body pet's script), so the copy stays where it was
// and Echo's client, which predicted the dash, is corrected back (s84).
func TestS84EchoCopyBlink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero    string
		presses []s84Press
	}{
		{"Tracer", []s84Press{{btnShift, 16384, 0}, {btnShift, -16384, 127}, {btnShift, 32768, 0}, {btnAbility2, 0, 0}}},
		{"Genji", []s84Press{{btnShift, 16384, 0}}},
	} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			want := s84Moves(s73New(t, c.hero, false), c.presses)
			for i, d := range want {
				if d < 4 {
					t.Fatalf("plain %s: press %d moved her %.2f m", c.hero, i, d)
				}
			}
			x := s76New(t, c.hero)
			s76Ult(x)
			s76Copy(t, x, c.hero)
			// the copy's intro (0x1544 n8's stage and n20's movement change) holds its abilities about 0.25 s more, on the
			// client too (the same graph runs there)
			x.idle(0.4)
			got := s84Moves(x, c.presses)
			if x.me.driven() == nil {
				t.Fatal("Echo no longer drives the copy after the presses")
			}
			for i := range want {
				if math.Abs(got[i]-want[i]) > 0.5 {
					t.Errorf("press %d: the copy moved %.2f m, a plain %s %.2f m", i, got[i], c.hero, want[i])
				}
			}
		})
	}
}
