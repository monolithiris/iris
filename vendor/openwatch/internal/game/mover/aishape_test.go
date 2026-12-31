// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu/stuname"
)

// A training bot's definition has component 0x56 (STUAIMovementComponent) and the mover byte m_constrainMoverCapsuleSizeForAI at its schema default 1, so the
// client's recompute caps its live capsule at 2 m high and 0.5 m wide from its base; a hero's
// body has no 0x56 and keeps its values. A body bigger than the cap is held to it whatever its own data says.
func TestAnAIHostsCapsuleIsCappedFromItsBase(t *testing.T) {
	t.Parallel()
	ms := NewMovers(gamedatatest.Graphs(t), Config{Constants: clientconst.Default(), Roles: roles.Default()})
	const trainingBot = guidname.EntityTrainingBot16E
	bot, err := ms.Data(trainingBot)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("training bot base %v/%v crouched %v/%v", bot.StandHeight, bot.StandRadius, bot.CrouchHeight, bot.CrouchRadius)
	if !bot.AIHost || bot.AIShapeCap != 1 {
		t.Fatalf("training bot: AI host %v, cap byte %d; want component 0x56 and the schema default 1", bot.AIHost, bot.AIShapeCap)
	}
	heroes := 0
	for guid, body := range ms.store.Bodies() {
		if body.Mover == nil || (body.Name != "Genji" && body.Name != "Tracer" && body.Name != "Winston") {
			continue
		}
		d, err := ms.Data(guid)
		if err != nil {
			t.Fatal(err)
		}
		if d.AIHost {
			t.Fatalf("hero body %#x (%s) has the AI mover component 0x56", guid, body.Name)
		}
		heroes++
	}
	if heroes < 3 {
		t.Fatalf("only %d hero bodies checked", heroes)
	}

	big := bot
	big.StandHeight, big.StandRadius, big.CrouchHeight, big.CrouchRadius = 3, 0.75, 2.5, 0.7
	m := ms.New([3]float64{}, 0, nil, big, 0)
	m.beginTick(commands.Command{}, 1.0/60, 1)
	v := m.Values()
	if v.StandHeight != 2 || v.StandRadius != 0.5 || v.CrouchHeight != 2 || v.CrouchRadius != f32(0.5) {
		t.Fatalf("AI host's live capsule %v/%v crouched %v/%v; want 2/0.5 and 2/0.5", v.StandHeight, v.StandRadius, v.CrouchHeight, v.CrouchRadius)
	}
	big.AIShapeCap = 0
	if v := ms.New([3]float64{}, 0, nil, big, 0).Values(); v.StandRadius != 0.75 {
		t.Fatalf("with "+stuname.M_constrainMoverCapsuleSizeForAI+" = 0 the radius %v, want its own 0.75", v.StandRadius)
	}
	big.AIShapeCap, big.AIHost = 1, false
	if v := ms.New([3]float64{}, 0, nil, big, 0).Values(); v.StandRadius != 0.75 {
		t.Fatalf("without component 0x56 the radius %v, want its own 0.75", v.StandRadius)
	}
}
