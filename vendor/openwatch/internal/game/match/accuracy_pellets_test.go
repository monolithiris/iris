// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// shotsOf fires one primary shot of hero at a target 3 m ahead and returns the shooter's shots fired and hit from it.
func shotsOf(t *testing.T, hero uint64, pitch int) (fired, hit, crits float64) {
	return shotsAt(t, hero, guidname.HeroReinhardt, pitch, 3)
}

// shotsAt is shotsOf with the target ahead m metres.
func shotsAt(t *testing.T, hero, victim uint64, pitch int, ahead float64) (fired, hit, crits float64) {
	t.Helper()
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game) })
	shooter := a.join(1, "Shooter", 0)
	target := a.join(2, "Target", 1)
	a.spawn(shooter)
	a.spawn(target)
	a.pick(shooter, hero)
	a.pick(target, victim)
	a.run(1)
	outOfSpawnRoom(shooter)
	here := shooter.mover.Position
	target.mover.Relocate([3]float64{here[0], here[1], here[2] + ahead})
	a.run(0.2)
	r := shooter.Stats()
	before, beforeHit, beforeCrit := r.Value(guidname.StatShotsFired), r.Value(guidname.StatShotsHit), r.Value(guidname.StatCriticalHits)
	a.press(shooter, doomHandCanon, 1, 30, 0, pitch)
	return r.Value(guidname.StatShotsFired) - before, r.Value(guidname.StatShotsHit) - beforeHit, r.Value(guidname.StatCriticalHits) - beforeCrit
}

// Retail counts each pellet or projectile as a shot of its own: OW1 careers read about 24% weapon accuracy on Reaper and
// Roadhog, and Reaper's critical hits per hour over his critical hit accuracy (critical hits over shots hit, the install's
// 0x...3E2) give some 13 shots a second at 2 trigger pulls a second. One trigger pull of Reaper's Hellfire Shotguns (hitscan
// pellets) and of Doomfist's Hand Cannon (projectile pellets) is then many shots, and a hit for each pellet that reaches the
// target. Fails while a trigger pull counts one shot.
func TestAShotgunCountsEachPelletAsAShot(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		hero uint64
	}{{"Reaper", guidname.HeroReaper}, {"Doomfist", guidname.HeroDoomfist}} {
		fired, hit, _ := shotsOf(t, c.hero, 0)
		t.Logf("%s: %v pellets fired, %v hit", c.name, fired, hit)
		if fired < 2 {
			t.Errorf("%s: one trigger pull counted %v shots, want one per pellet", c.name, fired)
		}
		if hit < 1 || hit > fired {
			t.Errorf("%s: %v of %v pellets hit a target 3 m ahead", c.name, hit, fired)
		}
	}
}

// Each pellet at the head is a critical hit (the install's Critical Hit Accuracy 0x...3E2 is critical hits over shots hit, so
// both count pellets): Reaper's shot at Zarya's head 2 m ahead lands several pellets there and counts each. Fails while a
// shot counts one critical hit per target.
func TestEachPelletAtTheHeadIsACriticalHit(t *testing.T) {
	t.Parallel()
	_, hit, crits := shotsAt(t, guidname.HeroReaper, guidname.HeroZarya, -1400, 2)
	if crits < 2 || crits > hit {
		t.Errorf("%v critical hits of %v pellets hit at the head, want one per head pellet", crits, hit)
	}
}
