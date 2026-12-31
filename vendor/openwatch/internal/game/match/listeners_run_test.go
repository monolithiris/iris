// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/workshop"
)

// listenerMode is one mode the listener inventory (cmd/listeners) runs headless: the map and mode, the players per team, and
// whether a Workshop rule set (workshop/testdata/synthetic_arena.txt) drives it.
type listenerMode struct {
	name          string
	mapGUID, mode uint64
	modeName      string
	ffa           bool
	teams         []int
	workshop      bool
	tutorial      bool
}

var listenerModes = []listenerMode{
	{name: "control", mapGUID: guidname.MapIlios, mode: guidname.ModeControl, modeName: "Control", teams: []int{1, 1}},
	{name: "escort", mapGUID: guidname.MapWatchpointGibraltar, mode: guidname.ModeEscort, modeName: "Escort", teams: []int{1, 1}},
	{name: "hybrid", mapGUID: guidname.MapKingsRow, mode: guidname.ModeHybrid, modeName: "Hybrid", teams: []int{1, 1}},
	{name: "assault", mapGUID: guidname.MapHanamura, mode: guidname.ModeAssault, modeName: "Assault", teams: []int{1, 1}},
	{name: "practice_range", mapGUID: guidname.MapPracticeRange, mode: guidname.ModePracticeRange, modeName: "Practice Range", teams: []int{1}},
	{name: "deathmatch", mapGUID: guidname.MapKingsRow, mode: guidname.ModeDeathmatch, modeName: "Deathmatch", ffa: true, teams: []int{8}},
	{name: "workshop", mapGUID: guidname.MapEcopointAntarctica, mode: guidname.ModeElimination, teams: []int{1, 1}, workshop: true},
	{name: "junkenstein", mapGUID: guidname.MapJunkensteinsRevenge, mode: guidname.ModeJunkensteinsRevenge, modeName: "Junkenstein's Revenge", teams: []int{4}},
	{name: "tutorial", mapGUID: guidname.MapTutorial, mode: guidname.ModeTutorial, modeName: "Tutorial", teams: []int{0, 1}, tutorial: true},
}

// TestTheListenerInventorysHeadlessRun is the run half of cmd/listeners: with OW_LISTENERS_OUT naming a folder it plays each
// mode of OW_LISTENERS_MODES (comma list of listenerModes names; empty: all) headless for OW_LISTENERS_SECONDS (default 150)
// with one player per team side (Genji), each countdown before play cut to a second (the playing round's timer in the second
// half of the run only), and writes fired_<mode>.tsv: every graph an
// instance of which ran ("graph" lines) and every node that ran, took a message or began (graph hex, pos, count). Skipped
// without OW_LISTENERS_OUT: it is a tool, not a check.
func TestTheListenerInventorysHeadlessRun(t *testing.T) {
	out := os.Getenv("OW_LISTENERS_OUT")
	if out == "" {
		t.Skip("OW_LISTENERS_OUT names no folder")
	}
	want := map[string]bool{}
	for _, m := range strings.Split(os.Getenv("OW_LISTENERS_MODES"), ",") {
		if m = strings.TrimSpace(m); m != "" {
			want[m] = true
		}
	}
	seconds := 150.0
	if s := os.Getenv("OW_LISTENERS_SECONDS"); s != "" {
		fmt.Sscan(s, &seconds)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, lm := range listenerModes {
		if len(want) > 0 && !want[lm.name] {
			continue
		}
		t.Run(lm.name, func(t *testing.T) { runListenerMode(t, lm, seconds, out) })
	}
}

func runListenerMode(t *testing.T, lm listenerMode, seconds float64, out string) {
	type key struct{ graph, pos int }
	var mu sync.Mutex
	fired := map[key]int{}
	graphs := map[int]bool{}
	runtime.RanHook = func(inst *runtime.Instance, node *graph.Node) {
		if inst == nil || inst.Graph == nil || node == nil {
			return
		}
		mu.Lock()
		fired[key{inst.Graph.Index, node.Pos}]++
		graphs[inst.Graph.Index] = true
		mu.Unlock()
	}
	defer func() { runtime.RanHook = nil }()

	deps := testDeps(t)
	game, ok := deps.Maps.Find(lm.mapGUID, lm.mode, lm.modeName, lm.ffa, lm.teams)
	if !ok {
		t.Skipf("the data hosts no %s", lm.name)
	}
	a := newBenchWith(t, game, serverOnly(nil))
	if lm.workshop {
		raw, err := os.ReadFile(filepath.Join("..", "workshop", "testdata", "synthetic_arena.txt"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := workshop.ParseText(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		cat, err := workshop.LoadCatalogue(deps.Graphs)
		if err != nil {
			t.Fatal(err)
		}
		names, err := cat.LoadNames(gamedatatest.Source(t))
		if err != nil {
			t.Fatal(err)
		}
		x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
		if err != nil {
			t.Fatal(err)
		}
		a.m.RunWorkshop(x, names)
	}
	var ps []*Player
	if lm.tutorial {
		ps = append(ps, a.join(1, "A", 1))
		a.m.MapLoaded(ps[0], a.now)
	} else {
		players := 0
		for team, n := range lm.teams {
			for i := 0; i < n && players < 2; i++ {
				players++
				ps = append(ps, a.join(uint64(players), fmt.Sprintf("P%d", players), team))
			}
		}
		for _, p := range ps {
			a.spawn(p)
			a.pick(p, strikeHero)
		}
	}
	for elapsed := 0.0; elapsed < seconds && !a.m.over(); elapsed += 1 {
		a.run(1)
		// The countdowns before play (assemble, setup) are cut at once; the playing round's own timer only in the run's second
		// half, so a mode whose round ends on its timer (Escort, Hybrid, Assault: the attackers fail) plays its round first.
		if r := a.m.modePlay.mode; r != nil && len(ps) > 0 && !lm.tutorial && (!r.Raised(guidname.MessagePlaying) || elapsed >= seconds/2) {
			if left, ok := r.Seconds(); ok && left > 1 {
				a.m.SetRemainingTime(ps[0], 1)
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	f, err := os.Create(filepath.Join(out, "fired_"+lm.name+".tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	gs := make([]int, 0, len(graphs))
	for g := range graphs {
		gs = append(gs, g)
	}
	sort.Ints(gs)
	for _, g := range gs {
		fmt.Fprintf(w, "graph\t%X\n", g)
	}
	ks := make([]key, 0, len(fired))
	for k := range fired {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		return ks[i].graph < ks[j].graph || ks[i].graph == ks[j].graph && ks[i].pos < ks[j].pos
	})
	for _, k := range ks {
		fmt.Fprintf(w, "%X\t%d\t%d\n", k.graph, k.pos, fired[k])
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d graphs, %d nodes ran in %.0f s (over %v)", lm.name, len(gs), len(ks), a.now-1000, a.m.over())
}
