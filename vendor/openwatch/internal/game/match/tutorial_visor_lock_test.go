// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// The Tactical Visor locks one bot at a time: its search (0x259 n11) ranks by how far off the view a bot stands (STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen,
// 0..1, weight 1) and then by its distance (STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos, 0..15 m, weight 0.01), and the rifle fires at GunTargets[0] (#2337).
// With the crosshair held on one strafing bot that bot stays first; the lock moves only when the view moves to another bot.
// Catches: the lock jumping between bots with the crosshair still (the user's report).
func TestTheVisorKeepsItsLockOnTheBotTheCrosshairFollows(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	for !w.m.over() && w.phase() < 4 {
		switch w.phase() {
		case 1:
			w.stepOne()
		case 2:
			w.stepTwo()
		case 3:
			w.stepThree()
		}
	}
	for start := w.now; w.phase() == 4 && !w.on(0x0B58, 14, 192, 193, 194); {
		if w.now-start > 300 {
			w.stuck("the ability step before its Visor phase", 300)
		}
		w.abilityStepOnce()
	}
	var live []*bots.Bot
	for _, b := range w.m.bots {
		if !b.Dead {
			live = append(live, b)
		}
	}
	if len(live) < 2 {
		t.Fatalf("the Visor phase has %d bots", len(live))
	}
	w.fightBot(live[0], 4, btnUltimate, 1)
	w.fightBot(live[0], 4, 0, 30)
	if !w.bodyVar(842) {
		t.Fatalf("the Visor is not on: charge %.0f of %.0f", ultCharge(w.p.bodyScript), w.p.bodyScript.UltCost())
	}
	first := func() uint32 {
		if v := w.p.bodyScript.Comp.EntityVar(2337, false); v != nil {
			if items, ok := v.Value().(expr.Array); ok && len(items) > 0 {
				if e, ok := items[0].(expr.Entity); ok {
					return e.ID
				}
			}
		}
		return 0
	}
	// across is whether the other bot stands on the line from the eye to the followed one, nearer: both are off the view by 0,
	// so the nearer ranks first (the distance's weight).
	across := func(b, o *bots.Bot) bool {
		eye, to, at := w.p.mover.Position, b.Position, o.Position
		dx, dz := to[0]-eye[0], to[2]-eye[2]
		long := math.Hypot(dx, dz)
		along := ((at[0]-eye[0])*dx + (at[2]-eye[2])*dz) / long
		side := math.Abs((at[0]-eye[0])*dz-(at[2]-eye[2])*dx) / long
		return along > 0 && along < long && side < 1
	}
	for k, b := range live[:2] {
		o := live[1-k]
		w.fightBot(b, 4, 0, 30) // the view settles on it
		var off []string
		held := false
		for range 180 { // 3 s
			if !w.bodyVar(842) {
				break
			}
			w.fightBot(b, 4, 0, 1)
			got := first()
			if testing.Verbose() {
				t.Logf("frame %d first %08X followed %.2f,%.2f other %.2f,%.2f", w.tick, got, b.Position[0], b.Position[2], o.Position[0], o.Position[2])
			}
			switch {
			case got == b.Entity:
				held = true
			case got == 0 && (!held || !w.bodyVar(842)): // not yet in sight, or the Visor's end
			case got == o.Entity && across(b, o):
			default:
				off = append(off, fmt.Sprintf("%d:%08X", w.tick, got))
			}
		}
		if !held || len(off) > 0 {
			t.Errorf("with the crosshair on bot %08X (held %v) the lock went elsewhere %d times: %v", b.Entity, held, len(off), off[:min(len(off), 12)])
		}
	}
}
