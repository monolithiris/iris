// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// Control's overtime, judged on Ilios with one hero a team: team 0's hero
// takes the round point alone, and the point's capturing side 0x62 then stays the owner's (0xE8E n100 after n32; ct3 traced the
// old -1 to Condition_Bool n102 making BooleanSwitch n9 watch 0x63, which the stock condition actions never do).
// Team 1's hero joins at 95 %: the point's contest flags 0x2690 / 0x2694 rise (Stacks n34 / n39), the meter (ChaseVar n111, run
// while team 0 holds the point, contested or not) passes 99, the mode's overtime 0xD40 holds (n186: fuse 0x1B3B > 0 && 0x1B3E || 0x1B3F) and no round is won while contested. Team 1's hero
// leaves: the fuse burns out (n196) and team 0 wins the round.
func TestControlOvertimeHoldsWhileThePointIsContested(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	var stand *mapobjs.Runner
	var home [3]float64
	contest := false
	a.onTick = func() {
		if stand == nil {
			return
		}
		at, _, _ := stand.Pose()
		if ps[0].hasBody {
			ps[0].mover.Relocate(at)
		}
		if contest && ps[1].hasBody {
			ps[1].mover.Relocate(at)
		}
	}
	const tick = 1.0 / 62
	now, lastKey := 0.0, ""
	var ownAt, contestAt, flagsAt, overtimeAt, leaveAt, wonAt float64
	for now < 400 && !a.m.Finished() && wonAt == 0 {
		a.skipIdle(ps[0], 1, stageSetup) // tf3: the assemble and the setup are not judged here
		a.step()
		now += tick
		st := modeStage(a)
		if st == stageBetween {
			wonAt = now
			break
		}
		if st != stageRound {
			continue
		}
		stand = activePoint(a)
		if stand == nil {
			continue
		}
		key := fmt.Sprint(compVar(stand.Comp, 0x62), compVar(stand.Comp, 0x63), compVar(stand.Comp, 0x2690), compVar(stand.Comp, 0x2694),
			compVar(a.m.modePlay.mode.Comp, 0xD40), contest)
		if key != lastKey {
			lastKey = key
			t.Logf("%.1f s m0=%.1f fuse=%.2f 62/63/2690/2694/D40/contest=%s", now, modeNum(a, controlMeter0), modeNum(a, 0x1B3B), key)
		}
		if ownAt == 0 && modeNum(a, controlOwner) == 0 {
			ownAt = now
		}
		if ownAt > 0 && now-ownAt > 2 && contestAt == 0 {
			if v := expr.ToInt(compVar(stand.Comp, 0x62), -1); v == -1 {
				t.Fatalf("%.1f s: the point is team 0's but its capturing side 0x62 is %v (0x63 %v)", now, compVar(stand.Comp, 0x62), compVar(stand.Comp, 0x63))
			}
		}
		if contestAt == 0 && modeNum(a, controlMeter0) >= 95 {
			contestAt, contest, home = now, true, ps[1].mover.Position
		}
		if contest && flagsAt == 0 && (expr.Truthy(compVar(stand.Comp, 0x2690)) || expr.Truthy(compVar(stand.Comp, 0x2694))) {
			flagsAt = now
		}
		if contest && overtimeAt == 0 && expr.Truthy(compVar(a.m.modePlay.mode.Comp, 0xD40)) {
			overtimeAt = now
		}
		if contest && overtimeAt > 0 && now-overtimeAt > 10 {
			contest, leaveAt = false, now
			ps[1].mover.Relocate(home)
		}
	}
	switch {
	case ownAt == 0:
		t.Fatalf("team 0 never took the point")
	case contestAt == 0:
		t.Fatalf("team 0's meter never reached 95 %%")
	case flagsAt == 0:
		t.Fatalf("both teams on the point from %.1f s: the contest flags 0x2690 / 0x2694 never rose", contestAt)
	case overtimeAt == 0:
		t.Fatalf("contested from %.1f s: overtime 0xD40 never held (won at %.1f s)", contestAt, wonAt)
	case leaveAt == 0:
		t.Fatalf("overtime from %.1f s but the round ended at %.1f s while still contested", overtimeAt, wonAt)
	case wonAt == 0:
		t.Fatalf("team 1 left the point at %.1f s and the round was never won", leaveAt)
	}
	if got := modeNum(a, controlScore0); got != 1 {
		t.Errorf("round won at %.1f s with team 0's score %v, want 1", wonAt, got)
	}
	if d := wonAt - leaveAt; d > 10 {
		t.Errorf("the round was won %.1f s after the point was left, want the fuse (<= 5 s) to burn out first", d)
	}
}
