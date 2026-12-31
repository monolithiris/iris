// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Catches: a capture that puts a variable as the last capture put it (the variable memos) while the variable changed, or puts a
// state's class or payload from an older capture. Every frame's capture must equal one that keeps nothing.
func TestACaptureThatKeepsPutsWhatAFreshOneDoes(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroTracer, guidname.HeroReinhardt} {
		b := f.body(t, hero, entityID, start)
		position, view := [3]float64{0, 0, 0}, driver.View{}
		frame := start
		for bit := 0; bit < 8; bit++ {
			for step := 0; step < 6; step++ {
				frame++
				buttons := 0
				if step < 3 {
					buttons = 1 << bit
				}
				b.Run(driver.Command{Frame: frame, Buttons: buttons, View: &view, Position: &position, Collision: openCollision{}})
				if step == 1 { // a write of one variable each: the entity's changed, the others' puts are kept
					for _, v := range b.Comp.EntityVarsByID() {
						if _, ok := v.Value().(float64); ok && len(v.Links) == 0 {
							v.SetBase(float64(frame))
							break
						}
					}
				}
				kept, fresh := b.Capture(), b.FreshCapture()
				if !sameCapture(kept, fresh) {
					t.Fatalf("hero %#x frame %d: the capture puts\n%v\n%v\na fresh one puts\n%v\n%v", hero, frame, kept.Vars, kept.States, fresh.Vars, fresh.States)
				}
			}
		}
	}
}

func sameCapture(a, b *driver.Snapshot) bool {
	if a.Vars.Len() != b.Vars.Len() || a.States.Len() != b.States.Len() {
		return false
	}
	av, bv := a.Vars.Flat(), b.Vars.Flat()
	for i := range av {
		x, y := av[i], bv[i]
		if x.Key != y.Key || !expr.Same(x.Value.Value, y.Value.Value) || !reflect.DeepEqual(x.Value.Bindings, y.Value.Bindings) {
			return false
		}
	}
	return reflect.DeepEqual(a.States.Flat(), b.States.Flat())
}

// Catches: a capture that goes on sending a polled switch after it read a native the client answers otherwise: no state went on or off, so
// only the kept list of polled switches (stateSegment.polled) has the capture look at it again.
func TestACaptureLooksAgainAtAPolledSwitchThatReadANewNative(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	checked := 0
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroTracer, guidname.HeroReinhardt} {
		b := f.body(t, hero, entityID, start)
		position, view := [3]float64{0, 0, 0}, driver.View{}
		for frame := start + 1; frame < start+4; frame++ {
			b.Run(driver.Command{Frame: frame, View: &view, Position: &position, Collision: openCollision{}})
		}
		for _, inst := range b.Comp.Instances() {
			for _, s := range inst.States() {
				if !driver.PolledSwitch(s.Node.Class) || len(s.Natives) != s.TrustedNatives {
					continue
				}
				before := b.Capture()
				if s.Natives == nil {
					s.Natives = map[string]bool{}
				}
				s.Natives["a native no client answers"] = true
				kept, fresh := b.Capture(), b.FreshCapture()
				if !sameCapture(kept, fresh) {
					t.Fatalf("hero %#x graph %04X: the capture still sends a %s that read an untrusted native", hero, inst.Graph.Index, s.Node.Class)
				}
				if fresh.States.Len() < before.States.Len() {
					checked++
				}
				delete(s.Natives, "a native no client answers")
				b.FreshCapture()
			}
		}
	}
	if checked == 0 {
		t.Fatal("no hero has a polled switch that is sent")
	}
}
