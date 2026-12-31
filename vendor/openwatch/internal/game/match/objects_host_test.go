// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/runtime"
)

// hostBench is a match of Hybrid on King's Row, whose objects are of every kind: a cart, walls, pads, points.
func hostBench(t *testing.T, tune func(*Deps)) *bench {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "Hybrid", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row in the map list")
	}
	return newBenchWith(t, game, tune)
}

// Catches: a pad listed twice, by the table and by package packs, or without the kind bit an EMP finds it by.
func TestAMatchsObjectsAscendWithEachPadOnce(t *testing.T) {
	objects := hostBench(t, nil).m.mapObjects()
	pads := 0
	for i, o := range objects {
		if i > 0 && o.Placeable <= objects[i-1].Placeable {
			t.Errorf("placeable %d comes after %d", o.Placeable, objects[i-1].Placeable)
		}
		if packs.IsPad(o) {
			pads++
			if o.Kind != packs.Kind {
				t.Errorf("the pad %d has the kind %#x, want %#x", o.Placeable, o.Kind, packs.Kind)
			}
		}
	}
	if pads == 0 || pads == len(objects) {
		t.Errorf("%d pads of %d objects", pads, len(objects))
	}
}

// Catches: the tags of a search target in the order a Go map is walked in, where the match must run the same each time.
func TestWithoutAModeTheObjectsTagsAscend(t *testing.T) {
	a := hostBench(t, nil)
	m, h := a.m, objectHost{a.m}
	m.modePlay.mode = nil
	var tagged []*mapobjs.Runner
	for _, r := range m.objects.Runners {
		if len(r.Tags) > 0 && !r.Gone {
			tagged = append(tagged, r)
		}
	}
	if len(tagged) < 2 {
		t.Fatalf("%d objects have a tag", len(tagged))
	}
	gone, many := tagged[0], tagged[1]
	gone.Gone = true
	h.AddTags(nil, many.Entity(), []uint64{math.MaxUint64, 3, 1, 2})
	first := h.MapEntities()
	seen := map[uint32]bool{}
	for _, p := range first {
		seen[p.Entity] = true
		if len(p.Tags) == 0 || !slices.IsSorted(p.Tags) || p.Team != -1 {
			t.Errorf("entity %08X has the tags %X and the team %d; want ascending tags, no team", p.Entity, p.Tags, p.Team)
		}
	}
	for _, r := range m.objects.Runners {
		if want := len(r.Tags) > 0 && r != gone; seen[r.Entity()] != want {
			t.Errorf("object %08X (tags %X, gone %v) is found: %v", r.Entity(), r.Tags, r.Gone, !want)
		}
	}
	for range 100 {
		if again := h.MapEntities(); fmt.Sprint(again) != fmt.Sprint(first) {
			t.Fatal("the objects are not found the same each time")
		}
	}
}

// hears calls back at each message a component is sent.
func hears(comp *runtime.Component, heard func()) {
	mirror := comp.Mirror
	comp.Mirror = func(message uint64) *runtime.Component {
		heard()
		if mirror != nil {
			return mirror(message)
		}
		return nil
	}
}

// unknownMessage is a message no graph waits for.
const unknownMessage = 0x024000000000FFFE

func TestAPlayersControllerHearsAMessageBeforeTheBody(t *testing.T) {
	a := hostBench(t, nil)
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, chargeHero)
	for i := 0; i < 60*62 && (!p.hasBody || p.controller == nil || p.bodyScript == nil); i++ {
		a.step()
	}
	if !p.hasBody || p.controller == nil || p.bodyScript == nil {
		t.Fatal("the player has no controller and body after a minute")
	}
	var heard []string
	hears(p.controller.Comp, func() { heard = append(heard, "controller") })
	hears(p.bodyScript.Comp, func() { heard = append(heard, "body") })
	if taken := a.m.deliver(p.entity, unknownMessage, nil, 0); !taken || !slices.Equal(heard, []string{"controller", "body"}) {
		t.Errorf("taken %v, heard by %v; want the controller and then the body", taken, heard)
	}
}

// Catches: an object's message lost with the mode's graph that panicked on it. The object here is in the mode's run too, so that
// the run is asked first and fails.
func TestAMessageOutlivesAPanicOfTheModesGraph(t *testing.T) {
	a := hostBench(t, func(d *Deps) { d.Objects = nil }) // no hosted objects: the run has the map's
	m := a.m
	mode := m.modePlay.mode
	if mode == nil {
		t.Fatal("the mode's graph does not run")
	}
	target := uint32(0x80000000)
	for mode.Object(target) == nil {
		if target++; target > 0x80004000 {
			t.Fatal("the run has no object")
		}
	}
	hears(mode.Object(target), func() { panic("a fault made by the test") })
	r, err := mapobjs.Start(mapobjs.Object{Placeable: int(target &^ 0x80000000)}, mapobjs.Config{Graphs: m.deps.Graphs, Names: m.deps.Names, Host: objectHost{m}})
	if err != nil {
		t.Fatal(err)
	}
	r.Step(0)
	heard := 0
	hears(r.Comp, func() { heard++ })
	m.objects = mapobjs.NewSet(r)
	objectHost{m}.Send(r, target, unknownMessage, nil, 0)
	if m.modePlay.mode != nil || heard != 1 {
		t.Errorf("the mode's graph is gone: %v; the object heard the message %d times, want once", m.modePlay.mode == nil, heard)
	}
	a.step()
}

// stateLog keeps the lines of the state trace.
type stateLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *stateLog) Infof(format string, args ...any) {
	if strings.HasPrefix(format, "[script] [frame") {
		l.mu.Lock()
		l.lines = append(l.lines, fmt.Sprintf(format, args...))
		l.mu.Unlock()
	}
}

func (l *stateLog) Warnf(string, ...any) {}

// Catches: a map object's states missing from the state trace, or told once for each client that watches it.
func TestTheStateTraceHasAnObjectsChangeOnce(t *testing.T) {
	log := &stateLog{}
	a := hostBench(t, func(d *Deps) { d.Log, d.Settings.StateTrace = log, true })
	var ps []*Player
	for i, name := range []string{"blue", "red"} {
		ps = append(ps, a.join(uint64(i+1), name, i))
		a.spawn(ps[i])
	}
	acked := map[*Player]int{} // an object's frames go once the client has its create
	for range 62 * 3 {
		a.step()
		for _, p := range ps {
			for sent := a.boxes[p].entities; acked[p] < len(sent); acked[p]++ {
				if s, ok := sent[acked[p]].Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(sent[acked[p]].ChunkLast)
				}
			}
		}
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	seen, objects := map[string]bool{}, 0
	for _, line := range log.lines {
		for entity := range a.m.byID {
			if strings.Contains(line, fmt.Sprintf("entity 0x%X ", entity)) {
				objects++
				if seen[line] {
					t.Errorf("told twice: %s", line)
				}
				seen[line] = true
			}
		}
	}
	if objects == 0 {
		t.Errorf("no line of a map object among %d", len(log.lines))
	}
}
