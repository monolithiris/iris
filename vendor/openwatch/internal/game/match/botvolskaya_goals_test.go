// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

func TestVolskayaAssaultFillersUseThePointWhenItsLiftMoves(t *testing.T) {
	t.Setenv("OW174_SEED", "5928447201097713472")
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapVolskayaIndustries, guidname.ModeAssault, "", false, []int{6, 6})
	if !ok {
		t.Fatal("Volskaya Industries Assault is missing")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	library, err := collision.NewLibrary(testutil.DataDir(t), os.Getenv("OW_COLLISION_CACHE"), "", deps.Graphs, parentRuleLog{t})
	if err != nil {
		t.Fatal(err)
	}
	base := library.WorldFor(game.MapGUID, game.Name, false, &game.ModeGUID)
	grid := library.NavigationNow(game.MapGUID)
	t.Logf("Volskaya collision cache loaded %v, navigation cache loaded %v", base != nil, grid != nil)
	a := newBenchCard(t, game, 0x70, serverOnly(func(d *Deps) { d.Collision = library }))
	m := a.m
	human := a.join(1, "human defender 1", 0)
	other := a.join(2, "human defender 2", 0)
	for i := 0; i < 30 && len(botsOf(m, 0)) == 0; i++ {
		a.step()
	}
	defend, defended := m.sideTeam(gamehost.SideDefend)
	bots := botsOf(m, defend)
	if !defended || defend != 0 || len(bots) != 4 {
		t.Fatalf("defender team = %d, valid %v, fillers = %d", defend, defended, len(bots))
	}
	first := make([]spawnPoint, len(bots))
	for i, bot := range bots {
		first[i] = bot.spawn
	}
	for _, p := range []*Player{human, other} {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	untilControl(t, a, human)
	for i, bot := range bots {
		t.Logf("%s placed at %v (served room %v), at control %v", bot.hero.Name, first[i].position, m.inServedRoom(defend, first[i].position), bot.mover.Position)
	}
	lift := m.objects.Runner(0x8000078B)
	want := m.objects.Runner(0x800004B9)
	if lift == nil || !lift.Routed() || lift.Instance(0x2ABA) == nil || want == nil || len(want.Area) == 0 {
		t.Fatal("Volskaya did not load its routed lift and Point A")
	}
	inst := lift.Instance(0x2ABA)
	move := inst.NodeState(inst.Graph.Node(31))
	if !move.Active {
		move.Begin(0)
	}
	if !lift.Following() {
		t.Fatal("the lift's authored movement did not start")
	}
	at, _, _ := lift.Pose()
	wantAt := pointGoal(want)
	for _, bot := range bots {
		goal, _, known := m.driveGoal(bot)
		if !known || goal != wantAt {
			t.Fatalf("%s aims to walk to %v, want Point A at %v, moving lift at %v", bot.hero.Name, goal, wantAt, at)
		}
	}
}
