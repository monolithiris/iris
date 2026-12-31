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

// The engine's end-of-match actions of the mode graphs. The client registers all three types with no evaluator of their own
// (server-only), so the graph says what the engine is to do and the engine does it: the match
// ends with a winner, the match's record is written, a round is over. What each does after that (the platform's result, the
// countdown to leaving) is the host's.

// Winner values the graph gives: a team's number, NoWinner for a draw.
const NoWinner = -1

// MatchEnder is a world that takes the mode graph's orders to end the match or a round. A world that is none leaves them
// unobserved and the actions only follow m_outPlug.
type MatchEnder interface {
	// GameOver is STUStatescriptActionSetWinningTeam: the match is over and the team winner won it (NoWinner: a draw).
	GameOver(winner int)
	// RoundOver is STUStatescriptActionEndMatchRound: a round is over and the team winner won it (NoWinner: a draw). The two booleans the action
	// carries (m_isMatchDecided, m_switchTeams) are given as they evaluate; what they select is not known.
	RoundOver(winner int, flags [2]bool)
	// MatchRecord is STUStatescriptActionRoundChangeEvent: the values the mode graph gives the match's record (round counter, attacking team, scores,
	// banks...) by the field they sit in. The fields' meanings are not read; the host keeps them whole.
	MatchRecord(fields map[string]expr.Value)
	// SequenceOver is STUStatescriptActionEndMatch, which has no fields: the end of the match was played (0x180A pos 22, after its
	// last step) and the players may leave.
	SequenceOver()
}

// MatchStandingsRecorder receives the mode graph's final controller order.
type MatchStandingsRecorder interface {
	RecordMatchStandings(controllers []uint32)
}

func registerMatchEnd(r *runtime.Registry) {
	r.Handler(gameOver, stuname.STUStatescriptActionSetWinningTeam)
	r.Handler(roundOver, stuname.STUStatescriptActionEndMatchRound)
	r.Handler(matchRecord, stuname.STUStatescriptActionRoundChangeEvent)
	r.Handler(sequenceOver, stuname.STUStatescriptActionEndMatch)
	r.Handler(matchStandings, stuname.STUStatescriptActionSetEndOfMatchSortedControllers)
}

// Deathmatch's 0F73 n89 passes the order that 105D n12 already sorted.
func matchStandings(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if recorder, ok := inst.Comp.World.(MatchStandingsRecorder); ok {
		value := inst.EvalFieldOf(node.Class, node.Fields, stuname.M_controllers, nil, true)
		recorder.RecordMatchStandings(expr.Entities(value))
	}
	return noOp(inst, node, caller)
}

// sequenceOver tells the world that the match's end was played and players may leave, then follows m_outPlug. HYPOTHESIS that this
// is what sends them back: in C++ session 14 the menu came back about 56 s after the end, the length of the sequence; refuted if
// the menu comes back without this action, or if it runs and nobody leaves.
func sequenceOver(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if ender, ok := inst.Comp.World.(MatchEnder); ok {
		ender.SequenceOver()
	}
	return noOp(inst, node, caller)
}

// winnerOf evaluates a winner field: a team number; a value that gives nothing is a draw.
func winnerOf(inst *runtime.Instance, cfg any) int {
	v := inst.Evaluate(cfg, nil)
	if v == nil {
		return NoWinner
	}
	return expr.Int(v)
}

// gameOver is STUStatescriptActionSetWinningTeam: the winner is m_winningTeam (the mode's winner variable: 0, 1, or -1 for a draw); then m_outPlug.
func gameOver(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if ender, ok := inst.Comp.World.(MatchEnder); ok {
		ender.GameOver(winnerOf(inst, node.Fields[stuname.M_winningTeam]))
	}
	return noOp(inst, node, caller)
}

// roundOver is STUStatescriptActionEndMatchRound: the round's winner is m_winningTeam, with the two booleans m_isMatchDecided and m_switchTeams; then m_outPlug.
func roundOver(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if ender, ok := inst.Comp.World.(MatchEnder); ok {
		flags := [2]bool{
			expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_isMatchDecided, nil, false)),
			expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_switchTeams, nil, false)),
		}
		ender.RoundOver(winnerOf(inst, node.Fields[stuname.M_winningTeam]), flags)
	}
	return noOp(inst, node, caller)
}

// matchRecordPlugs are the fields of STUStatescriptActionRoundChangeEvent that are no values (its plugs and the node flags): every other field the node
// holds is evaluated and handed over by its name.
var matchRecordPlugs = map[string]bool{
	"m_inPlug": true, "m_outPlug": true, stuname.M_isState: true, stuname.M_assertIf: true, stuname.M_isAction: true, stuname.M_clientScope: true,
	stuname.M_remoteSyncVars_Dynamic: true, stuname.M_remoteSyncVars_Prereqs: true,
}

// matchRecord is STUStatescriptActionRoundChangeEvent: each field the graph filled (a variable or an expression) is evaluated here and given to the
// world by its name; then m_outPlug.
func matchRecord(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if ender, ok := inst.Comp.World.(MatchEnder); ok {
		fields := map[string]expr.Value{}
		for name, cfg := range node.Fields {
			if cfg == nil || matchRecordPlugs[name] || data.Obj(cfg) == nil {
				continue
			}
			if v := inst.Evaluate(cfg, nil); v != nil {
				fields[name] = v
			}
		}
		ender.MatchRecord(fields)
	}
	return noOp(inst, node, caller)
}
