// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// lineLog keeps the info lines a test's combat logs.
type lineLog struct{ lines []string }

func (l *lineLog) Infof(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}
func (l *lineLog) Warnf(string, ...any) {}

// labelArena is a creditArena with a label, for the lines combat logs.
type labelArena struct{ creditArena }

func (labelArena) Label() string { return "test" }

// A hit that the adaptive shield (pool 0x3EBB, a temporary part; Overload's armour 0x42C6 is one too) takes part of logs what the pool took, the hit and its shooter:
// Armor Up! (0x1721 n56, 500) and Adaptation (0x1566 n52, 1500) sum what their pools took, and the tester has no other way to see
// it (eventlog.Damaged logs only the total, and only with OW_MATRIX_LOG). A hit no temporary pool takes logs no such line.
// Catches: the tuning line left out, or printed for hits that only took health.
func TestAHitATemporaryPoolTakesLogsWhatThePoolTook(t *testing.T) {
	t.Parallel()
	const target, foe = 0x202, 0x203
	for _, tc := range []struct {
		name string
		pool bool
		want string
	}{{"shielded", true, "player 1's temporary pools took 100.0 of pool 0D80000000003EBB of a 150.0 hit from player 2"}, {"bare", false, ""}} {
		v := NewVitals(target, 200, 0, 0)
		if tc.pool {
			v.AddPart("state", world.ShieldsPool, 0x0D80000000003EBB, 100, true) // the adaptive shield (0x1566 n55)
		}
		log := &lineLog{}
		c := &Combat{cfg: Config{Names: scripttest.Names(), NoMods: true, Log: log, Arena: labelArena{}}, vitals: map[uint32]*Vitals{target: v}}
		shooter, hurt := newTold(2, foe), newTold(1, target)
		shooter.script.World, hurt.script.World = driver.NewBodyWorld(2, 0, foe, nil), driver.NewBodyWorld(1, 0, target, nil)
		c.damage(standing{shooter}, Target{Entity: target, Player: hurt}, 150, false, Package{}, 0, false)
		var got string
		for _, l := range log.lines {
			if strings.Contains(l, "temporary pools") {
				got = l
			}
		}
		switch {
		case tc.want == "" && got != "":
			t.Errorf("%s: logged %q for a hit no temporary pool took", tc.name, got)
		case tc.want != "" && !strings.HasSuffix(got, tc.want):
			t.Errorf("%s: logged %q, want it to end %q (all lines %q)", tc.name, got, tc.want, log.lines)
		}
	}
}
