// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
)

// Control's round end slows the game: 0xEC2 n149 (state 59, STUStatescriptStateScaleTime: delay 15, ramp in 15, speed the synced #8956) runs
// while the round's end (stage 4) does. The mode entity's frame sends it (not withheld: the client keeps the mirrored tick,
// ) with its begin in the clients' clock, the server's tick (the mode graph's frames count from the match's
// making), and the speed is 1 again once it ends.
func TestControlsRoundEndSendsItsSlowMotionInTheClientsClock(t *testing.T) {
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
	a.onTick = func() {
		if stand != nil && ps[0].hasBody {
			at, _, _ := stand.Pose()
			ps[0].mover.Relocate(at)
		}
	}
	const speedState = 59
	cut, seen, ended := false, false, false
	var onTick int
	for i := 0; i < 62*400 && !ended && !a.m.Finished(); i++ {
		if modeStage(a) < stageRound {
			a.skipIdle(ps[0], 1, stageSetup)
		}
		a.step()
		st := modeStage(a)
		stand = nil
		if st == stageRound {
			stand = activePoint(a)
			if !cut && stand != nil && modeNum(a, controlOwner) == 0 {
				cut = true
				if modeNum(a, controlMeter0) < 95 {
					a.m.modePlay.mode.Comp.Set(controlMeter0, float64(95))
				}
			}
		}
		mode := a.m.modePlay.mode
		s := mode.Inst.MadeState(speedState)
		if s == nil || s.Node == nil {
			continue
		}
		if s.Active && !seen {
			seen, onTick = true, a.m.tick
			if st != stageBetween {
				t.Errorf("the slow motion began in stage %d, want the round's end (4)", st)
			}
			p := s.H.Payload()
			if p["which"] != true || p["value"] != onTick+15 {
				t.Errorf("its payload %v, want on from the server's tick %d + the delay 15", p, onTick)
			}
			snap := a.m.modePlay.replica.Snapshot(driver.Source{Comp: mode.Comp, Frame: a.m.modePlay.frame}, false)
			sent := false
			for _, e := range snap.States.Flat() {
				if e.Key == (driver.StateKey{mode.Inst.ID, speedState}) && e.Value.Active && e.Value.Class == "STUStatescriptStateScaleTime" {
					sent = true
				}
			}
			if !sent {
				t.Errorf("the mode entity's snapshot does not carry the slow motion")
			}
			if sp := nodes.Speed(mode.Comp, a.m.tick+40); sp >= 1 || sp <= 0 {
				t.Errorf("speed 40 ticks in %.3f, want the data's slow motion below 1", sp)
			}
			if r := a.m.TickRate(); r != 1 {
				t.Errorf("the match's tick rate at the state's begin %.3f, want 1 until its delay", r)
			}
		}
		if seen && s.Active && a.m.tick == onTick+40 {
			if r := a.m.TickRate(); r >= 1 || r <= 0 {
				t.Errorf("the match's tick rate 40 ticks in %.3f, want the slow motion", r)
			} else {
				t.Logf("tick rate 40 ticks in: %.4f", r)
			}
		}
		if seen && !s.Active {
			ended = true
			p := s.H.Payload()
			if p["which"] != false || p["value"] != a.m.tick+15 {
				t.Errorf("its end payload %v, want off from the server's tick %d + 15", p, a.m.tick)
			}
			if sp := nodes.Speed(mode.Comp, a.m.tick+14); sp >= 1 {
				t.Errorf("speed 14 ticks after the end %.3f, want still slow (the end's delay 15)", sp)
			}
			if sp := nodes.Speed(mode.Comp, a.m.tick+15); sp != 1 {
				t.Errorf("speed after the end %.3f, want 1", sp)
			}
			t.Logf("slow motion on at tick %d for %.1f s (stage %d at its end)", onTick, float64(a.m.tick-onTick)/62.5, st)
		}
	}
	if !seen || !ended {
		t.Fatalf("the round's end slow motion: on %v, ended %v", seen, ended)
	}
}
