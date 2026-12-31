// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"errors"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a frame with a missing state payload causing bit misalignment that hits an unresolved variable's own-instance binding.
func TestTheClientModelCrashesWhereTheClientDid(t *testing.T) {
	// Without the WaitForCommandFrames payload on 01CF st120, the decoder misreads subsequent bits so instance 14's (02C5)
	// variable mask selects an id-less m_syncVars entry whose own-instance binding fails with binding_unresolved_var.
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, 9198, func(c *driver.Config) {
		c.Registry = plainRegistry(stuname.STUStatescriptStateWaitForCommandFrames)
		c.Encoder = f.withoutPayloads(stuname.STUStatescriptStateWaitForCommandFrames)
		c.NoAsked = true // the server as it was then: its frame had no asked classes' values
	})
	c := f.client(t, guidname.HeroSoldier76)
	trees, _ := b.SpawnFrames()
	c.apply(trees[0])
	b.Stream.Arrived(trees[0].ChunkLast)
	base := b.Stream.Base() // the server as it was then: the full frame held the values, so the first owner frame did not
	for _, entry := range b.Snapshot().Vars.Flat() {
		base.Vars.Set(entry.Key, driver.SnapVar{Value: entry.Value.Value})
	}
	command(b, 9199, 0)
	oldFill(b)
	first := frames(t, b)[0]
	_, err := c.tryApply(first)
	var crash *decode.ClientCrash
	if !errors.As(err, &crash) {
		t.Fatalf("the client read it: %v", err)
	}
	if crash.Where != "binding_unresolved_var" || !strings.Contains(crash.What, "id-less variable of instance 14") {
		t.Errorf("crash at %d (%s): %s", crash.Pos, crash.Where, crash.What)
	}
}

// Catches: an unfilled variable whose value the client reads the same at none (a zero number, a false) is carried on every
// correction after a hand-over, costing bytes for nothing; one with any other value, or bound, is left out.
func TestOnlyANoneReadingValueStaysOffTheUnfilledCarry(t *testing.T) {
	for _, c := range []struct {
		v    driver.SnapVar
		none bool
	}{
		{driver.SnapVar{Value: 0.0}, true}, {driver.SnapVar{Value: 0}, true}, {driver.SnapVar{Value: false}, true},
		{driver.SnapVar{Value: 0.5}, false}, {driver.SnapVar{Value: 3}, false}, {driver.SnapVar{Value: true}, false},
		{driver.SnapVar{Value: expr.Asset{}}, false}, {driver.SnapVar{Value: 0.0, Bindings: make([]statescript.Binding, 1)}, false},
	} {
		if got := driver.ReadsAsNone(c.v); got != c.none {
			t.Errorf("%#v: reads as none %v, want %v", c.v, got, c.none)
		}
	}
}
