// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"io"
	"math"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stats"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

func TestTabSendsMatchTotalsAndTheActiveHerosAccuracy(t *testing.T) {
	t.Parallel()
	const unscopedShots, unscopedHits, unscopedAccuracy = 0x086000000000040F, 0x0860000000000410, 0x0860000000000411
	store, err := graph.Parse([]byte(`{"stats": {
		"0x086000000000001F": {"event": 1, "update": 0, "frame": 3},
		"0x0860000000000025": {"event": 68, "derived": 1, "op": 0, "of": "0x086000000000001F"},
		"0x086000000000040F": {"event": 67, "update": 0, "frame": 3},
		"0x0860000000000410": {"event": 67, "update": 0, "frame": 3},
		"0x0860000000000411": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000410", "with": "0x086000000000040F"}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	box := &testBox{}
	p := &Player{entity: 0xDE000001, hasBody: true, stats: stats.NewRecordOf(stats.NewTable(store)), out: box}
	m := &Match{deps: &Deps{Stats: d, Graphs: store}, maps: catalogMap{ModeGUID: guidname.ModeAssault}, players: []*Player{p}}
	check := func(at float64, accuracyStat uint64, accuracy, eliminations float32) {
		t.Helper()
		box.entities = nil
		m.sendBoard(p, at)
		if len(box.entities) != 1 || box.entities[0].Entity != p.entity {
			t.Fatalf("time %v: got %d updates, want one for the player", at, len(box.entities))
		}
		record, err := box.entities[0].Build(0)
		if err != nil {
			t.Fatal(err)
		}
		fields := readRecord(t, record, false)[64]
		if got := fields[stats.OtherStat]; got != accuracyStat {
			t.Errorf("time %v: hero stat %v, want %X", at, got, accuracyStat)
		}
		if got := fields[stats.OtherValue]; got != uint64(math.Float32bits(accuracy)) {
			t.Errorf("time %v: accuracy field %v, want %v", at, got, accuracy)
		}
		if got := fields[stats.MedalStat]; got != uint64(guidname.StatEliminations) {
			t.Errorf("time %v: player stat %v, want eliminations", at, got)
		}
		if got := fields[stats.MedalValue]; got != uint64(math.Float32bits(eliminations)) {
			t.Errorf("time %v: eliminations field %v, want %v", at, got, eliminations)
		}
	}

	pick(m, p, 0, guidname.HeroAna)
	p.stats.Add(unscopedShots, 4)
	p.stats.Add(unscopedHits, 2)
	p.stats.Shot(true)
	p.stats.Shot(true)
	p.stats.Shot(true)
	p.stats.Shot(false)
	p.stats.Eliminate()
	check(0, unscopedAccuracy, 0.5, 1)

	pick(m, p, 1, guidname.HeroSoldier76)
	p.stats.Shot(true)
	p.stats.Shot(false)
	p.stats.Shot(false)
	p.stats.Shot(false)
	p.stats.Eliminate()
	check(1, guidname.StatWeaponAccuracy, 0.25, 2)

	pick(m, p, 2, guidname.HeroAna)
	check(2, unscopedAccuracy, 0.5, 2)
}

func TestInspireUptimeIncludesTheCurrentHeroTime(t *testing.T) {
	t.Parallel()
	const inspireTime, inspireUptime = 0x0860000000000611, 0x0860000000000612
	store, err := graph.Parse([]byte(`{"stats": {
		"0x0860000000000021": {"event": 14, "update": 0, "frame": 3},
		"0x0860000000000611": {"event": 67, "update": 0, "frame": 3},
		"0x0860000000000612": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000611", "with": "0x0860000000000021"}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	box := &testBox{}
	p := &Player{entity: 0xDE000001, hasBody: true, stats: stats.NewRecordOf(stats.NewTable(store)), out: box}
	m := &Match{deps: &Deps{Stats: d, Graphs: store, Log: logx.New(io.Discard)}, maps: catalogMap{ModeGUID: guidname.ModeAssault}, players: []*Player{p}}
	pick(m, p, 10, guidname.HeroBrigitte)
	p.stats.Add(inspireTime, 5)
	m.now = 20
	fields := m.board(p)
	var tabFound bool
	for slot := range stats.OtherSlots {
		if fields[stats.OtherStat+slot] == uint64(inspireUptime) {
			tabFound = true
			if got := fields[stats.OtherValue+slot]; got != float32(0.5) {
				t.Errorf("Tab Inspire Uptime = %v, want 0.5", got)
			}
		}
	}
	if !tabFound {
		t.Error("Tab has no Inspire Uptime slot")
	}

	m.now = 30
	m.overAt.Set(m.now)
	m.sendSummary()
	var summaryFound bool
	for _, sent := range box.sent {
		if sent.id != messages.HeroSummaryID {
			continue
		}
		for _, raw := range sent.value["+0x78"].(jamcodec.Message)["+0x0"].([]any) {
			entry := raw.(jamcodec.Message)
			if jamcodec.UintAt(entry, "+0x0") == inspireUptime {
				summaryFound = true
				if got := entry["+0x18"]; got != float32(0.25) {
					t.Errorf("summary Inspire Uptime = %v, want 0.25", got)
				}
			}
		}
	}
	if !summaryFound {
		t.Error("summary has no Inspire Uptime entry")
	}
	if got := p.stats.Value(guidname.StatTimePlayed); got != 0 {
		t.Errorf("reading the board and summary recorded %v time played, want 0", got)
	}
}

func TestSnowballOffensiveRanksPlayersByTheirDerivedAccuracy(t *testing.T) {
	t.Parallel()
	const snowballAccuracy, shotsMissed = 0x0860000000000064, 0x08600000000005F2
	store, err := graph.Parse([]byte(`{"stats": {
		"0x0860000000000031": {"event": 10, "update": 0, "frame": 3},
		"0x08600000000005F2": {"event": 63, "update": 0, "frame": 3},
		"0x08600000000005F3": {"event": 68, "derived": 1, "op": 3, "of": "0x0860000000000031", "with": "0x08600000000005F2"},
		"0x0860000000000064": {"event": 68, "derived": 1, "op": 1, "of": "0x0860000000000031", "with": "0x08600000000005F3"}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	table := stats.NewTable(store)
	p := &Player{stats: stats.NewRecordOf(table)}
	q := &Player{stats: stats.NewRecordOf(table)}
	m := &Match{deps: &Deps{Stats: d, Graphs: store}, maps: catalogMap{ModeGUID: guidname.ModeMeisSnowballOffensive}, players: []*Player{p, q}}
	p.stats.Add(guidname.StatShotsHit, 3)
	p.stats.Add(shotsMissed, 1)
	q.stats.Add(guidname.StatShotsHit, 4)
	q.stats.Add(shotsMissed, 4)

	for _, w := range []struct {
		player *Player
		value  float32
		medal  int
	}{{p, 0.75, stats.Gold}, {q, 0.5, stats.Silver}} {
		values := m.board(w.player)
		var found bool
		for i := range stats.MedalSlots {
			if values[stats.MedalStat+i] != uint64(snowballAccuracy) {
				continue
			}
			found = true
			if value, medal := values[stats.MedalValue+i], values[stats.Medal+i]; value != w.value || medal != w.medal {
				t.Errorf("Snowball Offensive accuracy %v, medal %v, want %v and %v", value, medal, w.value, w.medal)
			}
		}
		if !found {
			t.Error("Snowball Offensive Tab has no weapon accuracy")
		}
	}
}

// Catches: a kept board (Match.boardKeyOf) hiding a change: a number of the player's own, a teammate's that takes a medal, or
// the hero played. While nothing changes no board is built again.
func TestKeptBoardGoesAgainWhenANumberChanges(t *testing.T) {
	t.Parallel()
	d, err := stats.Load(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	box := &testBox{}
	p := &Player{entity: 0xDE000001, hasBody: true, stats: stats.NewRecord(), out: box}
	mate := &Player{entity: 0xDE000002, stats: stats.NewRecord(), out: &testBox{}}
	m := &Match{deps: &Deps{Stats: d}, maps: catalogMap{ModeGUID: guidname.ModeAssault}, players: []*Player{p, mate}}
	pick(m, p, 0, guidname.HeroAna)
	at := 0.0
	sends := func(what string, want int) {
		t.Helper()
		for range 3 {
			at += 10
			box.entities = nil
			m.sendBoard(p, at)
			if len(box.entities) != want {
				t.Fatalf("%s: %d boards sent, want %d", what, len(box.entities), want)
			}
			want = 0 // nothing changes after it
		}
		if !p.boardKept {
			t.Errorf("%s: the board is not kept", what)
		}
	}
	p.stats.Eliminate()
	sends("the first board", 1)
	p.stats.Eliminate()
	sends("an elimination", 1)
	mate.stats.Eliminate()
	mate.stats.Eliminate()
	mate.stats.Eliminate()
	sends("a teammate's eliminations, which take the gold medal", 1)
	pick(m, p, at, guidname.HeroSoldier76)
	p.stats.Eliminate()
	sends("another hero", 1)
}
