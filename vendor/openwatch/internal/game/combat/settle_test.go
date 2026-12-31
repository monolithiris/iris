// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// TestASlowFloorContactSettlesAndArmsAtTheBlocksFuse reads the real settle blocks (STUStatescriptWeaponProjectileSettle, volley m_projectileSettle: graph
// 0x22B n31 slow 8.5 delay 0.2 fuse 0.5; 0x187F n45 5, 0.3, 0.5; 0x1932 n58 5, 0.25, 1; each floor byte only) and hits a
// floor with a projectile: at most Slow settles it, armed at the fuse in ticks (0.5 s 31, 1 s
// 62, truncated) or at the hit's age when that is past; faster, a wall, a body, or a second contact leaves it. A late
// settle with Delay <= 0 finishes it at once. Fails without the settle block.
func TestASlowFloorContactSettlesAndArmsAtTheBlocksFuse(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	block := func(index, pos int) *Settle {
		for _, n := range store.Graph(index).Nodes {
			if b, ok := n.Field(stuname.M_projectileSettle).(data.Object); ok && b != nil && n.Pos == pos {
				return settleOf(b, constNum)
			}
		}
		t.Fatalf("graph 0x%X n%d has no settle block", index, pos)
		return nil
	}
	floor, wall, body := rocketHit{category: 2}, rocketHit{category: 1}, rocketHit{body: true}
	for _, c := range []struct {
		name       string
		index, pos int
		slow       float64
		fuse       int
	}{{"Junkrat 0x22B n31", 0x22B, 31, 8.5, 31}, {"0x187F n45", 0x187F, 45, 5, 31}, {"Sigma 0x1932 n58", 0x1932, 58, 5, 62}} {
		s := block(c.index, c.pos)
		if s.World != [3]bool{false, false, true} || s.Entity || s.Slow != c.slow || s.fuseTicks() != c.fuse {
			t.Fatalf("%s: read %+v (fuse %d ticks), want floor only, slow %v, fuse %d", c.name, s, s.fuseTicks(), c.slow, c.fuse)
		}
		at := func(age int, speed float64) *Rocket {
			return &Rocket{Flight: Flight{Settle: s}, age: age, Velocity: Vec{speed, 0, 0}}
		}
		if r := at(10, c.slow-0.01); r.settleOn(floor) || !r.settled || r.armed != c.fuse {
			t.Errorf("%s: slow early floor contact: settled %v armed %d, want armed at %d", c.name, r.settled, r.armed, c.fuse)
		} else if r.Velocity = (Vec{}); r.settleOn(floor) || r.armed != c.fuse {
			t.Errorf("%s: a second contact re-armed it at %d", c.name, r.armed)
		}
		if r := at(100, c.slow-0.01); r.settleOn(floor) || r.armed != 100 {
			t.Errorf("%s: late contact armed %d, want the hit's age 100 and no finish (delay %v > 0)", c.name, r.armed, s.Delay)
		}
		for name, h := range map[string]rocketHit{"wall": wall, "body": body} {
			if r := at(10, 0); r.settleOn(h) || r.settled {
				t.Errorf("%s: a %s contact settled it", c.name, name)
			}
		}
		if r := at(10, c.slow+0.01); r.settleOn(floor) || r.settled {
			t.Errorf("%s: a contact faster than %v settled it", c.name, c.slow)
		}
		now := *s
		now.Delay = 0
		if r := (&Rocket{Flight: Flight{Settle: &now}, age: 100}); !r.settleOn(floor) {
			t.Errorf("%s: late settle with no delay did not finish at once", c.name)
		}
	}
}
