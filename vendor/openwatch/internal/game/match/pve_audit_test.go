// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// auditLog keeps the [audit] lines a match writes.
type auditLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *auditLog) Infof(format string, args ...any) {
	if line := fmt.Sprintf(format, args...); strings.HasPrefix(line, "[audit]") {
		l.mu.Lock()
		l.lines = append(l.lines, line)
		l.mu.Unlock()
	}
}

func (l *auditLog) Warnf(string, ...any) {}

// auditField reads a line as the mission audit does (its read_log: every word=value pair).
var auditField = regexp.MustCompile(`(\w+)=(\S+)`)

func (l *auditLog) find(kind string, want map[string]string) []map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]string
	for _, line := range l.lines {
		if !strings.Contains(line, " "+kind+" ") {
			continue
		}
		fields := map[string]string{}
		for _, m := range auditField.FindAllStringSubmatch(line, -1) {
			fields[m[1]] = m[2]
		}
		if !slices.ContainsFunc(keysOf(want), func(k string) bool { return fields[k] != want[k] }) {
			out = append(out, fields)
		}
	}
	return out
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// With the state trace on, the spawn service writes the audit's lines: each spawn request the street encounter 0x1B31
// begins, each unit it makes with the request's graph and node, and each unit a black door's performance makes with the
// door's placeable and performance (DATA: 0x1B54 n16 opens the skylight 1148 by tag 0x705; its harness plays 0x482A, whose
// two actors of delay 0 come at once). The door is opened by the test (assisted: the survival card is not played to).
func TestTheSpawnServiceWritesTheAuditLines(t *testing.T) {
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
	a.stormWaitFor(60, "a unit of 0x1B31's requests", func() bool {
		return len(log.find("spawn", map[string]string{"graph": "1B31", "method": "naked"})) > 0
	})
	made := log.find("spawn", map[string]string{"graph": "1B31", "method": "naked"})[0]
	if len(log.find("enter", map[string]string{"graph": "1B31", "node": made["node"]})) == 0 {
		t.Errorf("a unit of 0x1B31 n%s was logged, its request's begin was not: %v", made["node"], log.lines)
	}
	if made["made"] == "" || made["entity"] == "" {
		t.Errorf("the unit's line lacks its definition or entity: %v", made)
	}

	first, _ := a.m.deps.Graphs.FirstEntity(a.m.maps.MapGUID)
	for _, point := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
		if point.Index == 1148 {
			a.m.spawnFromDoor(a.m.waves, a.m.waves.spawning.ecology(a.m.deps.Graphs), spawnDoor{target: 0x80000000 | uint32(first+point.Index)})
		}
	}
	a.run(0.25)
	doors := log.find("spawn", map[string]string{"method": "door", "door": "1148", "performance": "0x0D8000000000482A"})
	if len(doors) != 2 {
		t.Fatalf("the skylight's two actors of delay 0 logged %d times: %v", len(doors), log.lines)
	}
}

// Each unit an Uprising wave makes (0xD1C n13's CreateEntity of the hero 0xD48 names, through the mode's maker) is written as
// an audit "spawn" line with its definition and entity, so the audit can see a wave's bodies made.
func TestAWavesUnitsAreWrittenAsAuditLines(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	log := &auditLog{}
	deps := *testDeps(t)
	deps.Log = log
	deps.Settings.StateTrace = true
	deps.Rand = expr.NewRand(1)
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, game, guidname.CardUprisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	for _, u := range a.uprisingFirstUnits([]*Player{p}) {
		want := map[string]string{"entity": fmt.Sprintf("0x%08X", u.ID), "made": fmt.Sprintf("0x%016X", u.Definition), "method": "naked"}
		if len(log.find("spawn", want)) != 1 {
			t.Errorf("unit %08X of the wave: no audit line %v in %v", u.ID, want, log.lines)
		}
	}
}

// An Uprising wave's launch is written as an audit "enter" line for the node the audit lists as the wave: the mode's 0xD48
// n64 PlayScript of 0xE06 naming the hero 0x179 (DATA), which runs on the mode entity, so the audit can see the wave launched.
func TestAWavesLaunchIsWrittenAsAnAuditLine(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	log := &auditLog{}
	deps := *testDeps(t)
	deps.Log = log
	deps.Settings.StateTrace = true
	deps.Rand = expr.NewRand(1)
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, game, guidname.CardUprisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.uprisingFirstUnits([]*Player{p})
	want := map[string]string{"graph": "D48", "node": "64", "owner": fmt.Sprintf("0x%08X", GameModeEntity)}
	if len(log.find("enter", want)) == 0 {
		t.Errorf("the first wave's launch: no audit line %v in %v", want, log.lines)
	}
}
