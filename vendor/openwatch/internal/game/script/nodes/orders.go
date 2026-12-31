// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"encoding/json"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The server-only actions whose whole effect is an order to the engine, after commit c6a7e5c6
// (nodes/orders.go: instanceEvent, order, engineNote, engineAction). The client has no code of its own for them (vm's reading:
// the factory builds the shared action class), so the graph says what the engine is to do and the engine keeps it: each hands
// its world an Order (the class, the entity whose graph ran it, its config fields evaluated) and follows m_outPlug. A world
// that takes no orders has the node noted once. MEASURED (d36 graph cache), none client-only:
//
// - STUStatescriptActionInstanceEvent, InstanceEvent: 32 nodes in 18 graphs (the mode graphs among them); an event the mode raises, with its
// identifier m_eventId (9 nodes name one), its entities, its named values m_eventValues (11) and the text it logs m_eventTypeString (a
// string, STUConfigVarString, or a format, STUConfigVarFormatStringUnlocalizable, with its arguments m_strings; the install's strings are not shipped).
// - STUStatescriptActionClearStatLifespan (4 nodes, after an InstanceEvent of the mode graphs; one enum m_lifespan, 2 in all), STUStatescriptActionAddAISpawningPvERulesetIdentifier (3,
// one identifier m_aiRulesetIdentifier a mode graph's ruleset test picks at its start), STUStatescriptActionResetAtoBEncounters and STUStatescriptActionResetScripts (one each, no
// field), STUStatescriptActionPerformPvESpawn (one, an animation alias and twelve variables).
// - STUStatescriptMakeAISound (3, the communication wheel's spray, emote and voice scripts: a position m_location and a plain kind
// m_soundType of 1 to 3) and STUStatescriptActionAIEnablePvESpawningSystems (one, no field).
// - STUStatescriptActionSetPetScore (15 in 13 graphs, given once at the start of the graphs of health-bearing entities: two numbers m_killScalar and
// m_assistScalar and a number m_playOfTheGameScalar), STUStatescriptActionReloadGame (one, two pairs of optional integers of the match-phase script 0xCBB),
// STUStatescriptActionDestroyAllPrimaryPossessables (2, no field, beginning the teardown of the victory-pose scripts 0x14D5 and 0x181D).
// - STUStatescriptActionUXTelemetryUnlockUseEvent (3, MEASURED d39: the emote's 0x23A n108, the spray's 0x2CF n39 and the voice line's 0x686 n70, each behind
// the client's usage notice and a wait): the use of an unlock, its player m_controllerEntity, its hero m_hero, the item m_unlock and
// its kind m_unlockType (2 an emote, 4 a spray, 5 a voice line); communication-wheel.md 5 reads it as the use counted
// for the player's records. STUStatescriptActionAIDisableStrategicSystems (3, MEASURED d39: the modes' player scripts 0xC8C n137, 0xD28 n133 and 0x100B n106,
// once at their start): seven booleans, all true, and an eighth (m_teamDamage) unset, read as the pawn's permissions. After
// commit c6a7e5c6 (nodes/unlocks.go unlockUsed, nodes/pawn_settings.go permissions), whose worlds
// of their own are the orders here.
// - The replay actions of the death and the end of the match, after commit 02f3128c
// (nodes/replay.go, whose worlds no match wired): STUStatescriptActionGenerateReplayReel (3, 0x1CB, 0xD94, 0xF9D: make a replay of m_desiredReelLength seconds
// from m_desiredStartTime for m_reelTeam, the id into m_out_reelID from a ReplayWorld's answer, replay.go, else the variable keeps its -1),
// STUStatescriptActionTransferReplayReel (3, the same graphs: send replay m_reelID of kind m_transferType with m_gameMessage and m_script) and
// STUStatescriptActionDumpPlaysOfTheGame (1, 0xD94 n6: keep m_reelLength = 12 s); kill-cam-and-highlights.md 4 and 10.
// - STUStatescriptActionSetKnockerback (11 nodes, the first action of the graphs of what an ability makes: a projectile's, a stun's, a
// hook's): m_target is given the owner m_knockerback and the loadout m_loadout, the credit of what it does (vm's
// nodes/source.go setSource, after the same commit; HYPOTHESIS for the purpose from the use).
//
// HYPOTHESIS (gap-engine-orders) for every meaning above but the fields': what the engine does with an
// order is not known; the match keeps the orders it is given.

const instanceEventClass = "STUStatescriptActionInstanceEvent"

// The spawn payload scripts' two actions (0x113F n1 and n3, 0x13CE n1; the payloads 0DB:2C, 33, 34, 40, ... play them, 025:862
// starts them): STUStatescriptActionEncounterSpawnsComplete tells the spawn service its job m_jobID is done (the job the message's 0A4:483
// named), STUStatescriptActionActivatePvESpawner asks it to open a spawner m_spawnerHandle for its job m_forSpawnJob and team m_forTeam (with
// m_specificEntity and m_specificPerformanceID, unset in the data). Neither has client code: each has its STU registration and type
// info only, no runtime class on either build (absence, 94.8% of the PC code and 60.8% of the console executable searched;
// the PC references and return or switch over the type info), so both are orders to the service.
const (
	EncounterSpawnsCompleteClass = "STUStatescriptActionEncounterSpawnsComplete"
	ActivatePvESpawnerClass      = "STUStatescriptActionActivatePvESpawner"
)

// HackClass is STUStatescriptActionHack, a fieldless action (the Assassin's 0x13C3 n160, 0.1 s into the Wait n158; also 0x28 n85,
// 0x135 n98, 0xD70 n15): the entity whose graph runs it hacks. No client code either (STU registration, type info and the
// console's data create/construct only, no runtime record on either build: absence), so it is an order to the engine; what the
// engine does with it is not in the client or the data.
const HackClass = "STUStatescriptActionHack"

// orderClasses are the server-only actions that hand the engine an Order of their evaluated fields.
var orderClasses = []string{
	"STUStatescriptActionClearStatLifespan", "STUStatescriptActionAddAISpawningPvERulesetIdentifier", "STUStatescriptActionResetAtoBEncounters", "STUStatescriptActionResetScripts", "STUStatescriptActionPerformPvESpawn",
	"STUStatescriptMakeAISound", "STUStatescriptActionAIEnablePvESpawningSystems", "STUStatescriptActionSetPetScore", "STUStatescriptActionReloadGame", "STUStatescriptActionDestroyAllPrimaryPossessables",
	"STUStatescriptActionUXTelemetryUnlockUseEvent", "STUStatescriptActionAIDisableStrategicSystems",
	"STUStatescriptActionDumpPlaysOfTheGame",
	"STUStatescriptActionManuallyActivateBlackDoors",
	EncounterSpawnsCompleteClass, ActivatePvESpawnerClass, HackClass,
}

// displacedClass is STUStatescriptActionSetKnockerback, an order that also credits a push (credits.go displaced).
const displacedClass = "STUStatescriptActionSetKnockerback"

func registerOrders(r *runtime.Registry) {
	r.Handler(instanceEvent, instanceEventClass)
	r.Handler(order, orderClasses...)
	r.Handler(makeReplay, makeReplayClass) // replay.go: the order and the id into m_out_reelID
	r.Handler(transferReplay, stuname.STUStatescriptActionTransferReplayReel)
}

// Order is what a server-only action asks of the engine: the class, the entity whose graph ran it, each config field it
// carries evaluated by its name (a list of config vars as an expr.Array), for an InstanceEvent its event and for a ledger
// action its records (ledger.go).
type Order struct {
	Class  string
	Source uint32
	Fields map[string]expr.Value
	Params *runtime.Params
	Event  *InstanceEvent
	Ledger []LedgerEntry
}

// InstanceEvent is the record an InstanceEvent action raises: its identifier (m_eventId, 0 for none), the entities it is
// about (m_targets, the graph's own entity when it names none), its values and their names (m_eventValues: each a value
// m_eventValue and a name m_eventKey, nil for none) and the text it logs with its arguments, as evaluated.
type InstanceEvent struct {
	Identifier uint64
	Targets    []uint32
	Values     []expr.Value
	Names      []expr.Value
	Text       expr.Value
	Args       []expr.Value
}

// OrderWorld is a world that takes the orders of the server-only actions; false when it takes none.
type OrderWorld interface {
	Order(o Order) bool
}

// order hands the class and its evaluated fields to the world, then follows m_outPlug.
func order(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	giveOrder(inst, Order{Class: node.Class, Source: inst.Comp.Entity, Fields: fieldValues(inst, node)})
	return noOp(inst, node, caller)
}

// instanceEvent hands the world the event the action raises, then follows m_outPlug.
func instanceEvent(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	ev := &InstanceEvent{Identifier: data.GUID(node.Fields["m_eventId"]), Targets: ownOrTargets(inst, node.Fields["m_targets"])}
	for _, item := range data.Lst(node.Fields["m_eventValues"]) {
		if o, ok := item.(data.Object); ok {
			ev.Values = append(ev.Values, evaluatedOrNil(inst, o["m_eventValue"]))
			ev.Names = append(ev.Names, evaluatedOrNil(inst, o["m_eventKey"]))
		}
	}
	if text := data.Obj(node.Fields["m_eventTypeString"]); text != nil {
		if text["$"] == formatClass {
			ev.Text = evaluatedOrNil(inst, text["m_formatSpecifier"])
			for _, arg := range data.Lst(text["m_strings"]) {
				ev.Args = append(ev.Args, evaluatedOrNil(inst, arg))
			}
		} else {
			ev.Text = inst.Evaluate(text, nil)
		}
	}
	giveOrder(inst, Order{Class: node.Class, Source: inst.Comp.Entity, Event: ev})
	return noOp(inst, node, caller)
}

// formatClass is a format string config var (STUConfigVarFormatStringUnlocalizable: the string m_formatSpecifier and its arguments m_strings).
const formatClass = "STUConfigVarFormatStringUnlocalizable"

func giveOrder(inst *runtime.Instance, o Order) {
	if w, ok := inst.Comp.World.(OrderWorld); ok && w.Order(o) {
		return
	}
	inst.Comp.Warn().Once("order/"+o.Class, "node class %s: the world takes no engine order, the action only follows its plug", o.Class)
}

func evaluatedOrNil(inst *runtime.Instance, cfg any) expr.Value {
	if cfg == nil {
		return nil
	}
	return inst.Evaluate(cfg, nil)
}

// fieldValues evaluates every config var field of a node by its name; a list of config vars is an expr.Array and a plain
// number of the class's own (an enum: m_soundType's kind) its int. Plugs, the node flags (matchRecordPlugs) and fields that hold
// nothing are left out.
func fieldValues(inst *runtime.Instance, node *graph.Node) map[string]expr.Value {
	fields := map[string]expr.Value{}
	for name, cfg := range node.Fields {
		switch x := cfg.(type) {
		case json.Number:
			if !matchRecordPlugs[name] {
				fields[name] = data.Int(x)
			}
		case data.Object:
			if graph.IsPlug(x) || x["$"] == nil {
				continue
			}
			fields[name] = inst.Evaluate(x, nil)
		case data.List:
			var items expr.Array
			for _, item := range x {
				// a message parameter (STUParamOut {m_def, m_value}: TransferReplayReel's m_params in 0x1CB n3) is no config var: evaluated
				// whole it read null with a warning at every death (921 a night, 2026-11-28), and no order's reader takes it
				if o, ok := item.(data.Object); ok && !graph.IsPlug(o) && o["$"] != nil && o["$"] != "STUParamOut" {
					items = append(items, inst.Evaluate(o, nil))
				}
			}
			if len(items) > 0 {
				fields[name] = items
			}
		}
	}
	return fields
}
