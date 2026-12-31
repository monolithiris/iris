// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// Catches: a one-shot performance played twice by its spawner. The skylights' performance 0x482A has m_oneShotPerformance 1, and
// under the All Heroes rule 0x1B54 opens skylight 1233 twice (n92 tag 0x724, then n149 tag 0x807): the second opening makes
// no actor. ASSISTED: the test opens the skylight 1148 twice itself, as the graph's ManuallyActivateBlackDoors would.
func TestAOneShotPerformanceIsPlayedOnceBySpawner(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapHavanaStormRising, guidname.ModeStormRising, "Storm Rising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Storm Rising")
	}
	log := &auditLog{}
	deps := *testDeps(t)
	deps.Log = log
	deps.Settings.StateTrace = true
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, game, stormStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.stormToCard([]*Player{p}, 1)
	first, _ := a.m.deps.Graphs.FirstEntity(a.m.maps.MapGUID)
	open := func() {
		for _, point := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
			if point.Index == 1148 {
				a.m.spawnFromDoor(a.m.waves, a.m.waves.spawning.ecology(a.m.deps.Graphs), spawnDoor{target: 0x80000000 | uint32(first+point.Index)})
			}
		}
		a.run(2)
	}
	actors := func() int {
		return len(log.find("spawn", map[string]string{"method": "door", "door": "1148", "performance": "0x0D8000000000482A"}))
	}
	open()
	once := actors()
	if once != 3 {
		t.Fatalf("the first opening made %d actors, want 0x482A's three", once)
	}
	open()
	if got := actors(); got != once {
		t.Errorf("the second opening made %d more actors, want none (m_oneShotPerformance)", got-once)
	}
}

// A performance that is not one-shot waits m_delayBeforeReuse after it last played on a spawner, and each spawner keeps its own.
func TestAPerformanceWaitsItsDelayBeforeReuse(t *testing.T) {
	var s pveSpawning
	perf := map[string]any{"m_uniquePerformanceID": "0x0D80000000004929", "m_delayBeforeReuse": 8.0, "m_oneShotPerformance": 0}
	if !s.performanceReady(763, perf, 10) {
		t.Fatal("the first play was refused")
	}
	if s.performanceReady(763, perf, 17) {
		t.Error("played again 7 s later, within the delay of 8")
	}
	if !s.performanceReady(862, perf, 17) {
		t.Error("another spawner was held by the first one's play")
	}
	if !s.performanceReady(763, perf, 18) {
		t.Error("refused once the delay was over")
	}
}
