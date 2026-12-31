// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Catches: a list variable whose element changes type but not number left out of the frames. Doomfist's n62 Previous #7457
// goes from [1] (an integer shell count) to [1.0] (a regrown float) within one frame; the frames' compare took the two for the
// same list (Python's tuple ==), so the client that predicted [1.0] was confirmed [1] (run 20261103-200714, frames 3239/3629:
// client L1:3F800000:B8FB, server L1:1:D5D2). The wire tells the element types apart.
func TestAListWhoseElementTurnsFloatIsSent(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	c := f.client(t, guidname.HeroSoldier76)
	trees, _ := b.SpawnFrames()
	for _, u := range trees {
		c.apply(u)
		b.Stream.Arrived(u.ChunkLast)
	}
	const id = 7457
	frame := start
	step := func(value expr.Value) expr.Value {
		b.Comp.Set(id, value)
		var got expr.Value
		for n := 0; n < driver.SettleFrames+3; n++ {
			frame++
			command(b, frame, 0)
			for _, u := range frames(t, b) {
				if fr := c.apply(u); fr != nil {
					if v, ok := fr.EntityVars[id]; ok {
						got = v.Value
					}
				}
				b.Stream.Arrived(u.ChunkLast)
			}
		}
		return got
	}
	if first := step(expr.Array{1}); first == nil {
		t.Fatalf("the frame after #%d := [1] does not carry it", id)
	}
	got := step(expr.Array{1.0})
	list, ok := got.(expr.Array)
	if !ok || len(list) != 1 {
		t.Fatalf("the frame after [1] -> [1.0] carries #%d = %#v; want the list [1.0]", id, got)
	}
	if _, isFloat := list[0].(float64); !isFloat {
		t.Fatalf("the frame carries #%d = %#v (%T); want the float", id, list, list[0])
	}
}
