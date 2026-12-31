// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/jamcodec"
)

const (
	defendModeGraph = 0xC8C
	narratorSet     = 0x07A000000000013B // C8C n240 gives it to the mode entity
	lineDoorHit     = 0x0EE00000000006C7 // CA7 n50
	lineWon         = 0x0EE0000000000CB7 // C8C n221
	lineTeamDead    = 0x0EE0000000000924 // C8C n241
	lineLost        = 0x0EE0000000000CB8 // C8C n271
)

// narrated are the keys of the narrator's lines of a stimulus that the player's client was sent.
func narrated(a *bench, p *Player, stimulus uint64) []uint64 {
	var keys []uint64
	for _, m := range a.boxes[p].sent {
		if m.id != messages.VoiceLineID || jamcodec.UintAt(m.value, "+0x88") != stimulus ||
			uint32(jamcodec.UintAt(jamcodec.MessageAt(m.value, "+0x78"), "+0x0")) != GameModeEntity {
			continue
		}
		key := jamcodec.UintAt(m.value, "+0x90")
		if !slices.ContainsFunc(a.m.deps.Comms.Sets[narratorSet], func(l comms.Line) bool { return l.Key == key && l.Stimulus == stimulus }) {
			a.t.Errorf("line %X of stimulus %X is not in the narrator's set", key, stimulus)
		}
		keys = append(keys, key)
	}
	return keys
}

// defenders is a Standard match on Normal with players who have entered the world and picked nothing.
func defenders(t *testing.T, tune func(*Deps), names ...string) (*bench, []*Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("match unavailable")
	}
	a := newBenchCard(t, game, guidname.TypeCard|0x3C, tune)
	var players []*Player
	for i, name := range names {
		players = append(players, a.join(uint64(i+1), name, 0))
	}
	return a, players
}

// The mode's first stage is the hero select (C8C n3, n11): its countdown sends the narrator's opening (n77) to the client's own
// graph CC8. In play his lines come from the voice set that n240 puts on the mode entity.
func TestJunkensteinsNarratorSpeaks(t *testing.T) {
	a, ps := defenders(t, nil, "One", "Two")
	view := viewOf(t, a, ps[0])
	for _, p := range ps {
		a.spawn(p)
	}
	a.pick(ps[0], guidname.HeroSoldier76)
	a.run(3)
	if !a.m.modePlay.mode.Raised(guidname.MessageAssembling) || a.m.stage() > 0 {
		t.Fatalf("stage %d began with a defender still in the hero select", a.m.stage())
	}
	a.pick(ps[1], guidname.HeroCassidy)
	for waited := 0.0; a.m.stage() < 2 && waited < 30; waited += 0.5 {
		liveAcked(a, 0.5, ps...)
	}
	if a.m.stage() != 2 || !ps[0].hasBody || !ps[1].hasBody {
		t.Fatalf("stage %d, bodies %v %v after both picks", a.m.stage(), ps[0].hasBody, ps[1].hasBody)
	}
	if n := len(view.Ran(GameModeEntity, defendModeGraph, 77)); n != 1 {
		t.Errorf("the client ran the opening narration's message %d times, want once", n)
	}
	if !view.State(GameModeEntity, defendModeGraph, 79) {
		t.Error("the client's mode entity has no narrator's voice set (state 79)")
	}
	doors, _ := a.m.modePlay.mode.EntityVar(GameModeEntity, 8439).(expr.Array)
	if len(doors) == 0 {
		t.Fatal("the mode found no door")
	}
	a.m.deliver(expr.ToEntity(doors[0]), 0x02400000000006B2, &runtime.Params{ByID: map[int]expr.Value{0x3AC: 10, 0x12: expr.Entity{ID: ps[0].body}}}, ps[0].body)
	a.run(0.5)
	if len(narrated(a, ps[0], lineDoorHit)) == 0 {
		t.Error("the narrator said nothing of the door's first hit")
	}
}

// A full team's controllers remove the defender who does not pick: 0xCA2 n6 with four players, n9 50 s, n10 10 s with a warning, n7. The
// match then starts with the others. Catches: one idle player holding the hero select for good.
func TestJunkensteinsHeroSelectRemovesTheDefenderWhoDoesNotPick(t *testing.T) {
	a, ps := defenders(t, serverOnly(func(d *Deps) { d.Settings.NoAFK = false }), "One", "Two", "Three", "Four")
	for _, p := range ps {
		a.spawn(p)
	}
	for i, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroCassidy, guidname.HeroHanzo} {
		a.pick(ps[i], hero)
	}
	a.run(55)
	if len(a.left) != 0 || a.m.stage() > 0 {
		t.Fatalf("after 55 s %d players are out and the stage is %d", len(a.left), a.m.stage())
	}
	a.run(20)
	if ps[0].gone || !ps[3].gone && !ps[3].afk.booted || a.m.stage() < 1 {
		t.Fatalf("after 75 s the idle player is out: %v, booted %v; stage %d", ps[3].gone, ps[3].afk.booted, a.m.stage())
	}
}

// C8C n21 ends the match when no defender lives (#8618, n231), and the narrator tells it: n241 of the last one who fell, n271 the end.
func TestJunkensteinsDefendersLoseOnceAllAreDead(t *testing.T) {
	a, ps := defenders(t, serverOnly(nil), "One", "Two")
	for _, p := range ps {
		a.spawn(p)
	}
	a.pick(ps[0], guidname.HeroSoldier76)
	a.pick(ps[1], guidname.HeroCassidy)
	for waited := 0.0; a.m.stage() < 2 && waited < 60; waited += 0.5 {
		a.run(0.5)
	}
	a.run(1)
	a.m.combat.ScriptHealth(ps[0].body, -5000)
	a.run(1)
	if a.m.stage() != 2 {
		t.Fatalf("stage %d with a defender alive", a.m.stage())
	}
	a.m.combat.ScriptHealth(ps[1].body, -5000)
	for waited := 0.0; !a.m.over() && waited < 15; waited += 0.5 {
		a.run(0.5)
	}
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != 1 {
		t.Fatalf("stage %d, over %v, winner %d %v with every defender dead", a.m.stage(), a.m.over(), team, named)
	}
	a.run(1)
	if len(narrated(a, ps[0], lineTeamDead)) == 0 || len(narrated(a, ps[0], lineLost)) == 0 {
		t.Error("the narrator did not tell the defenders' end")
	}
}
