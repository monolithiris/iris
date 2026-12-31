// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The Workshop's dummy bots: STUStatescriptActionRequestDummy "Create Dummy Bot" (scriptedit "Spawn a bot": {m_heroGUID} in slot {m_slot}) and
// STUStatescriptActionRemoveDummy "Destroy Dummy Bot" (scriptedit "Put in a slot": team m_teamIndex, slot m_slot). The client has no impl record of
// either (both run as the base action DD856C32 there: the stock catalogue, w41-client plain.rs), so what they do is the
// server's: a hero bot of the team in the team's slot, made and taken away. Users: the Workshop's action graphs 0x203A /
// 0x2080 / 0x2115 and the Practice Range's training partner computer 0x265F (n34/n35, n7/n4:
// training-partner.md 3). Field offsets from the stock STU tables (dossier FC3921B1/C1561031): +0x90 hero, +0x98 team,
// +0xa0 slot, +0xa8 position, +0xb0 facing, +0xb8 the output variable (the made bot).

// DummyBotWorld is a world that makes and takes away dummy bots. Without one both actions only go on.
type DummyBotWorld interface {
	// CreateDummyBot makes a bot playing hero in the team's slot at position facing the direction, for the entity whose
	// graph asked, after taking away the bot that held that slot; it returns the bot's entity, false for none made.
	CreateDummyBot(owner uint32, bot DummyBot) (uint32, bool)
	// DestroyDummyBot takes away the bot in the team's slot, if there is one.
	DestroyDummyBot(owner uint32, team, slot int)
}

// DummyBot is what a Create Dummy Bot asks for.
type DummyBot struct {
	Hero       uint64 // the hero asset's GUID (075)
	Team, Slot int    // the client's team index (0 to 4, the team evaluator's STUConfigVarGetTeam numbers) and the slot in it
	Position   expr.Vec3
	Facing     expr.Vec3 // a direction; zero: the world's default
}

func registerDummyBots(r *runtime.Registry) {
	r.Handler(createDummyBot, stuname.STUStatescriptActionRequestDummy)
	r.Handler(destroyDummyBot, stuname.STUStatescriptActionRemoveDummy)
}

func createDummyBot(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(DummyBotWorld); ok {
		hero, isHero := inst.Evaluate(node.Fields["m_heroGUID"], nil).(expr.Asset)
		if isHero && hero.GUID != 0 {
			bot := DummyBot{
				Hero: hero.GUID,
				Team: dummyInt(inst, node, caller, stuname.M_teamIndex),
				Slot: dummyInt(inst, node, caller, "m_slot"),
			}
			bot.Position, _ = inst.Evaluate(node.Fields[stuname.M_location], nil).(expr.Vec3)
			bot.Facing, _ = inst.Evaluate(node.Fields[stuname.M_facing], nil).(expr.Vec3)
			if id, made := world.CreateDummyBot(inst.Comp.Entity, bot); made {
				if target, has := expr.Lvalue(node.Fields[stuname.M_out_Entities]); has {
					inst.Write(target, true, expr.Entity{ID: id})
				}
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

func destroyDummyBot(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(DummyBotWorld); ok {
		world.DestroyDummyBot(inst.Comp.Entity, dummyInt(inst, node, caller, stuname.M_teamIndex), dummyInt(inst, node, caller, "m_slot"))
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// dummyInt is an int field of a dummy bot action; -1 when it gives nothing (no entity's team).
func dummyInt(inst *runtime.Instance, node *graph.Node, caller *runtime.State, field string) int {
	value := inst.Evaluate(node.Fields[field], nil)
	if value == nil {
		return -1
	}
	return expr.Int(value)
}
