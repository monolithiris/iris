// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A rewind gives back the health its body had within its 3 s: the body's history keeper (0x1A n5, health mode 3) keeps it
// while on and the rewinder (n1) restores it at its end, before the graph's n48 reads it. Hit for 100 a second before the
// rewind, the body ends it whole. After commit fcd879dc (its test of the rewind's health in
// kitmoves_test.go).
func TestARewindRestoresTheHealthOfItsSeconds(t *testing.T) {
	t.Parallel()
	const (
		rewindHero uint64 = guidname.HeroTracer // the body whose graph 0x1A holds the rewind
		btnRewind  int    = 0x10                // the ability button that begins it
	)
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Alpha", rewindHero, 0})
	p := s.order[0]
	health := func() float64 {
		subject, ok := s.a.m.combat.Resolve(p.body)
		if !ok {
			t.Fatalf("combat knows no body %08X", p.body)
		}
		return subject.Vitals.Total()
	}
	p.mover.Relocate([3]float64{49.157, 1, 21.535}) // out of the spawn room, which heals (the Practice Range, vm's 2026-10-15 21:25 session, frame 42140)
	s.drive(4, actor{p, steady(input{})})
	if s.a.m.inSpawnRoom(p) {
		t.Fatal("the body stands in the spawn room")
	}
	full := health()
	subject, _ := s.a.m.combat.Resolve(p.body)
	subject.Vitals.Damage(100)
	subject.Tell()
	s.drive(1, actor{p, steady(input{})})
	if hurt := health(); hurt != full-100 {
		t.Fatalf("health %v a second after a hit of 100 from %v", hurt, full)
	}
	s.drive(1.5, actor{p, steady(input{buttons: btnRewind})})
	if got := health(); got != full {
		t.Fatalf("health %v after the rewind, want %v (the health of its 3 s)", got, full)
	}
}
