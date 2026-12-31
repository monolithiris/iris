// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// aimBot is a bot whose fire control lists the points; plain is a shooter that is no bot.
type aimBot struct {
	Combatant
	points []uint64
}

func (b aimBot) FireControlPoint(i int) uint64 {
	if i < len(b.points) {
		return b.points[i]
	}
	return 0
}

type plain struct{ Combatant }

// Catches: a bot's shot leaving from the volley's muzzle or the eye when the volley's m_aimID names another fire-control entry.
// The client reads m_aimID only for a bot and takes the shot's origin from the aim record of that id
// , whose origin is that entry's hard point. Ana's volley 0xB97 n1 says 2, and her AI
// definition's entry 2 is hard point 0x0DC..06. Fails without combat.gunPoint.
func TestABotsVolleyLeavesFromTheFireControlEntryItsAimIDNames(t *testing.T) {
	graphs := scripttest.Graphs(t)
	g := graphs.Graph(0xB97)
	if g == nil {
		t.Fatal("no graph B97")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(1))
	aimID := int(field(state, aimIDField, 0))
	var points []uint64
	for _, body := range graphs.Bodies() {
		if body.Hero == guidname.HeroAna { // Ana
			points = entities.FireControlPoints(graphs.Entities()[body.AI])
		}
	}
	if len(points) != 5 || points[2] != guidname.HardPointBarrel {
		t.Fatalf("Ana's AI fire control %#x: the data changed", points)
	}
	points = append([]uint64(nil), points...)
	points[0], points[2] = guidname.HardPointLucioWeapon, 0x0DC0000000000099 // tell entry 2 from the others
	if got := gunPoint(aimBot{points: points}, state, aimID); got != points[2] {
		t.Errorf("a bot's aim id 2 fired from %#x, want entry 2's %#x", got, points[2])
	}
	if got := gunPoint(plain{}, state, aimID); got != MuzzleHardPoint(state) {
		t.Errorf("a player fired from %#x, want the muzzle's %#x: m_aimID is the bots' alone", got, MuzzleHardPoint(state))
	}
	if got, want := gunPoint(aimBot{points: []uint64{1, 2}}, state, aimID), MuzzleHardPoint(state); got != want {
		t.Errorf("no entry 2 fired from %#x, want the muzzle's %#x", got, want)
	}
}
