// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The ledger actions, after commit c6a7e5c6 (nodes/ledger.go): server-only actions (no client code of
// their own, vm's reading) whose effect is a record of the players' (points, the Play of the Game's scores, the replay window,
// an acknowledged callout) rather than the game state. Each hands its world an Order that carries a LedgerEntry per target
// (OrderWorld), then follows m_outPlug; what a record is worth is the engine's, which keeps them. The scored event
// STUStatescriptActionGainedScore, which vm read as a progress record, is score.go's (its points on the On Fire meter and the ultimate's charge). MEASURED (d36 graph
// cache), none client-only: STUStatescriptActionAIFabricateDPSDamageEvent 25 nodes in 23 graphs, STUStatescriptActionScorePOTG 37 in 15, STUStatescriptActionDistributePersonalHighlightReels 2 (0xD94 and 0x100B, 12 and
// 0 in both), STUStatescriptActionCallOutInWorldTarget one (0x5AD n165).

// Ledger kinds.
const (
	LedgerPoints       = "points"
	LedgerPOTG         = "potg"
	LedgerReplayWindow = "replay-window"
	LedgerAcknowledge  = "acknowledge"
)

// LedgerEntry is one record a ledger action gave for one entity.
type LedgerEntry struct {
	Kind string
	// Target is the entity the record is for; Instigator a points record's m_instigator (0: none).
	Target, Instigator uint32
	// Key is a Play of the Game score's category (m_playOfTheGame); Amount its value, a points record's m_damage, a replay
	// window's seconds m_reelLength (Scale its m_minimumScore).
	Key    uint64
	Amount float64
	Scale  float64
	// ID, Description and Flag are a Play of the Game score's m_id evaluated, the text asset m_description names and m_operation.
	ID          expr.Value
	Description uint64
	Flag        bool
}

func registerLedger(r *runtime.Registry) {
	r.Handler(points, stuname.STUStatescriptActionAIFabricateDPSDamageEvent)
	r.Handler(scorePOTG, stuname.STUStatescriptActionScorePOTG)
	r.Handler(replayWindow, stuname.STUStatescriptActionDistributePersonalHighlightReels)
	r.Handler(acknowledge, stuname.STUStatescriptActionCallOutInWorldTarget)
}

// giveLedger hands the world the entries of one ledger action, as one Order.
func giveLedger(inst *runtime.Instance, node *graph.Node, entries []LedgerEntry) {
	if len(entries) > 0 {
		giveOrder(inst, Order{Class: node.Class, Source: inst.Comp.Entity, Ledger: entries})
	}
}

func evaluatedNumber(inst *runtime.Instance, cfg any) float64 {
	if cfg == nil {
		return 0
	}
	return expr.Float(inst.Evaluate(cfg, nil))
}

// points is STUStatescriptActionAIFabricateDPSDamageEvent: the integer m_damage for m_target (the graph's own entity when it names none) by
// m_instigator.
func points(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	entry := LedgerEntry{Kind: LedgerPoints, Target: inst.Comp.Entity, Amount: evaluatedNumber(inst, node.Fields[stuname.M_damage])}
	if cfg := node.Fields["m_target"]; cfg != nil {
		entry.Target = expr.ToEntity(inst.Evaluate(cfg, nil))
	}
	if cfg := node.Fields["m_instigator"]; cfg != nil {
		if by := expr.ToEntity(inst.Evaluate(cfg, nil)); expr.ValidEntity(by) {
			entry.Instigator = by
		}
	}
	if expr.ValidEntity(entry.Target) {
		giveLedger(inst, node, []LedgerEntry{entry})
	}
	return noOp(inst, node, caller)
}

// scorePOTG is STUStatescriptActionScorePOTG: a Play of the Game score, m_POTGData {category m_playOfTheGame, id m_id, value m_value, targets
// m_targets, description m_description's text, flag m_operation}, one entry per target. Which play wins is the match end's.
func scorePOTG(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	d := data.Obj(node.Fields["m_potgData"])
	entry := LedgerEntry{Kind: LedgerPOTG, Key: data.GUID(d[stuname.M_playOfTheGame]), Flag: data.Int(d[stuname.M_operation]) != 0,
		Description: data.GUID(data.Obj(d["m_description"])["m_displayText"]), Amount: evaluatedNumber(inst, d["m_value"]),
		ID: evaluatedOrNil(inst, d["m_id"])}
	var entries []LedgerEntry
	for _, target := range ownOrTargets(inst, d["m_targets"]) {
		entry.Target = target
		entries = append(entries, entry)
	}
	giveLedger(inst, node, entries)
	return noOp(inst, node, caller)
}

// replayWindow is STUStatescriptActionDistributePersonalHighlightReels, which the Play of the Game's choosing graph 0xD94 runs four frames in and 0x100B n321 after a
// broadcast: an integer 12 and a float 0. HYPOTHESIS (gap-engine-orders; kill-cam-and-highlights.md reads it with STUStatescriptActionDumpPlaysOfTheGame as the
// bounds of the replay recorder's keep-time).
func replayWindow(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	giveLedger(inst, node, []LedgerEntry{{Kind: LedgerReplayWindow, Target: inst.Comp.Entity,
		Amount: evaluatedNumber(inst, node.Fields[stuname.M_reelLength]), Scale: evaluatedNumber(inst, node.Fields[stuname.M_minimumScore])}})
	return noOp(inst, node, caller)
}

// acknowledge is STUStatescriptActionCallOutInWorldTarget, "call out a target": the communication wheel's ACKNOWLEDGE option (0A9:170) runs it with the
// entity its 21608 names (0x5AD n163 n164 If the entity n165). It keeps the acknowledgement for the engine (
// communication-wheel.md 4: HYPOTHESIS, gap-engine-orders) and sends the named entity the game message message.called_out
// (0xC08), from the caller's entity with the instance's instigator, as a SendGameMessage of that message would: an objective's
// graph takes it (0xE8E n163: the caller's voice criteria 0x107B/0x107C on the sender #40, the text 07C:5F9B/5F9C "<#41> wants to
// attack / defend the objective", and its pulse n165 whose client-only n164 shows the UX 0x5912). The class has no client code
// and no graph or other asset sends 0xC08, so the action is taken as its sender (HYPOTHESIS: a game run with ACKNOWLEDGE aimed
// at a Control point shows the text and the icon).
func acknowledge(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if cfg := node.Fields[stuname.M_targetEntity]; cfg != nil {
		if target := expr.ToEntity(inst.Evaluate(cfg, nil)); expr.ValidEntity(target) {
			giveLedger(inst, node, []LedgerEntry{{Kind: LedgerAcknowledge, Target: target}})
			calloutMessage(inst, target)
		}
	}
	return noOp(inst, node, caller)
}

// calloutMessage sends message.called_out to the entity a callout names (acknowledge); nothing without the identifier table.
func calloutMessage(inst *runtime.Instance, target uint32) {
	names := inst.Comp.Names()
	if names == nil || names.CalledOut() == 0 {
		return
	}
	params := &runtime.Params{Instigator: inst.Instigator, HasInstigator: true}
	if target == inst.Comp.Entity {
		inst.Comp.SendMessage(names.CalledOut(), params, inst.Comp.Entity)
		return
	}
	inst.Comp.World.SendMessage(target, names.CalledOut(), params, inst.Comp.Entity)
}
