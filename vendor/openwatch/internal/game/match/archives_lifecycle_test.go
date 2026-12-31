// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// The team roster transmitted in game setup and enforced at a pick must agree
// with the installed mode's restriction, including an explicitly empty roster.
func TestAnArchivesStoryUsesItsAuthoredTeamRoster(t *testing.T) {
	m := syntheticArchivesMatch(t)
	if !m.heroAllowed(0, 7) || m.heroAllowed(0, 42) {
		t.Fatal("story picks did not use the mode team's authored roster")
	}
	if !m.heroAllowed(1, 42) {
		t.Fatal("the story roster restricted the enemy team")
	}
}

// A mission with an authored spawn manager can use the same controller graph
// execution as other modes. Blanket disabling PvE bypasses its original UI.
func TestAnArchivesControllerUsesTheSharedGraphPath(t *testing.T) {
	m := syntheticArchivesMatch(t)
	m.controller = heroselect.Mission()
	m.modePlay.replica = &observers.Replica{}
	m.modePlay.spawnAnswered = true
	if !m.controllerFromGraph() {
		t.Fatal("the mission's authored controller was disabled")
	}
	m.modePlay.spawnAnswered = false
	if m.controllerFromGraph() {
		t.Fatal("a controller without an authored spawn answer was enabled")
	}
}

// Controller graphs listen to the same command buttons as body graphs. Passing
// only their frame number makes the authored movie skip listener unreachable.
func TestAControllerReceivesItsCommandInputs(t *testing.T) {
	m := syntheticArchivesMatch(t)
	script, err := driver.New(driver.Config{Entity: 7, Initial: []int{100}, Graphs: m.deps.Graphs,
		Names: scripttest.Names(), NoOwner: true})
	if err != nil {
		t.Fatal(err)
	}
	p := &Player{controller: script}
	m.controllerCommand(p, commands.Command{Frame: 1, Buttons: 64, Action: 2, Forward: 127, Right: -127})
	if got := script.World.CommandButtons; got != 64 {
		t.Fatalf("controller input buttons = %d, want 64", got)
	}
}

func TestAnAuthoredTeamBodyDoesNotInjectRetributionHelpers(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{"index":4702,"nodes":[],"entries":[],"states":[]},
		{"index":3909,"nodes":[{"pos":109,"class":"STUStatescriptEntry","fields":{}}],"entries":[109],"states":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	m := syntheticArchivesMatch(t)
	m.deps.Graphs, m.deps.Log = store, quiet{}
	c := runtime.NewComponent(runtime.Config{Entity: 7, Graphs: store, Names: scripttest.Names(),
		Registry: nodes.New(), World: &runtime.BaseWorld{}})
	script := &driver.BodyScript{Comp: c, World: driver.NewBodyWorld(0, archives.UprisingMode, 7, &expr.Warner{})}
	p := &Player{body: 7, modeBody: true}
	m.startDowned(p, script)
	m.startMissionCamera(p, script)
	if len(c.Instances()) != 0 {
		t.Fatal("an authored team body acquired a manual Retribution graph")
	}
}

func syntheticArchivesMatch(t *testing.T) *Match {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs":[
		{"index":100,"nodes":[],"entries":[],"states":[]},
		{"index":101,"nodes":[],"entries":[],"states":[]}],
		"modes":{"0x023000000000000F":{"graph":100,"type":3,"teams":[
		{"team":0,"controller":-1,"body":-1,"heroes":{"class":"STUGameModeAvailableHeroesSpecific","list":["0x0000000000000007"]}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: GameModeEntity, Graphs: store, Names: scripttest.Names(),
		World: &runtime.BaseWorld{}, Registry: nodes.New()})
	root, err := c.Create(store.Graph(100), runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create(store.Graph(101), runtime.NoID, nil, -1, nil, false); err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{Graphs: store}, maps: catalog.GameMap{ModeGUID: archives.UprisingMode}}
	m.mode = &modescript.Runner{Comp: c, Inst: root, Graph: 100}
	m.waves = &waveRun{host: archives.Host{PlayStage: 3, Heroes: []uint64{42}}}
	return m
}
