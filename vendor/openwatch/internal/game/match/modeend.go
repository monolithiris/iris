// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// The end of a match by its rules.
//
// A mode graph ends its match by itself. In its last stage it orders the game over with the winner (the action STUStatescriptActionSetWinningTeam with
// variable 0x1D65: 0xF4A pos 57, 0xEC2 pos 60, 0xF60 pos 71, 0xCE8 pos 112), gives the match's record (STUStatescriptActionRoundChangeEvent: pos 71, 67,
// 89 and 160) and holds message 0x695 up for everyone with the winner as its parameter 0x3A6 (0xF4A pos 32, 0xF60 pos 46);
// Control's graph also orders each round over (STUStatescriptActionEndMatchRound, pos 250). The free-for-all graph 0xF73
// gives the final controller order (pos 89) and records the decided match (pos 68).
//
// The mode entity plays the end itself, by its sequencer (nodes/endsequence.go), graph 0x180A, which the phase graph 0xCBB
// starts below the mode's graph. The entry state at pos 4 begins it on message 0x695: the world holds that signal, so every
// component of the mode's directory has it. Quick Play goes through five steps of 2.9, 5, 17, 15 and 15 s. Each step plays
// a list of scripts on the mode entity (0x27F, the banner with the result, in the first; 0x281, the winners' poses, in the
// second), and the screen fades after all of them but the fourth. That is about 56.25 s together (C++ session 19 measured
// 56.25 s from the stage of the end; 0x3AE4 says 56.5). STUStatescriptActionEndMatch at pos 22 closes it and calls
// nodes.MatchEnder.SequenceOver.
//
// The game over the graph orders is the end of the match: no player is let in after it. Once the end has been played the
// match reports itself finished (server.Finisher), and the game server sends its players' games back to the menu, as when
// the lobby takes a player out (20304). The match ends when the last of them has left, as every match does.

// There is no bound of the server's own on that wait: every mode of the install whose graphs order a game over reaches the
// sequence's end STUStatescriptActionEndMatch in the closing graph 0x180A (n22), which the results graph 0xCBB starts as a sub-graph, and the one
// mode whose graph reaches neither (0x0230000000000043, graph 0x19A3) orders no game over (MEASURED over the install's 25 mode
// records), so the players go home when the graph says so, after commit ef8ed04a (which took out its
// 60 s guard, match.end_sequence; this line's was endBound, 75 s).

// modeEnd is the end of the match as its mode graph ordered it.
type modeEnd struct {
	overAt    optional[float64] // when the graph ordered the game over
	winner    optional[int]     // the team the game over named, nodes.NoWinner for a draw; not set by a graph that names none
	ffaWinner uint32            // the first controller in the authored final standings
	// the mode entity has played the end (STUStatescriptActionEndMatch)
	played bool
	// recorded: the mode graph gave the match's record (STUStatescriptActionRoundChangeEvent). A match whose graph names no winner and gives no record
	// has no result (endByRules).
	recorded   bool
	cancelled  bool              // the game server cancelled the match (Cancel)
	emptySince optional[float64] // when the last player of a ranked team left it empty (endWithoutTeam)
}

var (
	_ server.Finisher              = (*Match)(nil)
	_ nodes.MatchEnder             = modeEnder{}
	_ nodes.MatchStandingsRecorder = modeEnder{}
)

// modeEnder takes the orders of the mode's graph that end a round or the match (modescript.Config.End).
type modeEnder struct{ m *Match }

// Finished implements server.Finisher: the end of the match has been played (STUStatescriptActionEndMatch).
func (m *Match) Finished() bool {
	return m.played || m.waves != nil && m.over() && m.now-m.overAt.Get() >= missionEndCap
}

// missionEndCap is how long a mission stays up for its end sequence (0x180A: the result banner, the steps after it and the
// summary, 56.5 s with its fades in Quick Play's list) when the sequence never reaches its end: the server's own number.
const missionEndCap = 90.0

// over reports whether the mode graph ended the match or the server cancelled it.
func (m *Match) over() bool { return m.overAt.IsSet() }

// The mode handles departures during loading. Ranked players can rejoin. A ranked match ends in endWithoutTeam.
func (m *Match) teamEmptied(leaver *Player) bool {
	if !m.worldSent || m.over() || m.card == 0 || m.IsCustom() || m.Ranked() ||
		m.maps.FreeForAll || len(m.maps.AI) != 0 || m.controller.Mission || leaver.spectator() {
		return false
	}
	opponents := false
	for _, p := range m.players {
		if p.gone || p.spectator() {
			continue
		}
		if p.team == leaver.team {
			return false // Includes handoffs and bots that still play.
		}
		if p.bot == nil {
			opponents = true
		}
	}
	return opponents
}

// emptyTeamWait is how long a ranked team stands empty before the other one wins (endWithoutTeam): the time a player whose game
// dropped, or who was sent home for inactivity, has to rejoin. INFERRED: players of retail report 10 to 15 s for a match that
// lacks several players, none measured it.
const emptyTeamWait = 15.0

// endWithoutTeam ends a ranked match one of whose teams every player has left, once emptyTeamWait passed with no rejoin: the
// other team wins and goes home at once. An unranked match is cancelled at the leave (teamEmptied). SOURCE: players' reports of
// retail (#679), which disagree on the win. A team nobody ever joined was not left.
func (m *Match) endWithoutTeam() {
	if m.card == 0 || m.IsCustom() || m.maps.FreeForAll || m.over() || !m.Ranked() {
		return
	}
	var in, left [2]int
	for _, p := range m.players {
		switch {
		case p.team != 0 && p.team != 1 || p.bot != nil: // a map's training dummy plays for no team, and ranked has no other bots
		case !p.gone:
			in[p.team]++
		default:
			left[p.team]++
		}
	}
	empty := 0
	if in[0] > 0 {
		empty = 1
	}
	if in[empty] > 0 || left[empty] == 0 || in[1-empty] == 0 {
		m.emptySince.Clear()
		return
	}
	if !m.emptySince.IsSet() {
		m.emptySince.Set(m.now)
		return
	}
	if m.now-m.emptySince.Get() < emptyTeamWait {
		return
	}
	m.logf("every player of team %d has left: team %d wins", empty+1, 2-empty)
	modeEnder{m}.GameOver(1 - empty)
	m.played = true // no graph plays the end of a match it did not end
}

// Cancel implements server.Canceller: the game server cancelled the match, so no result is filed for the players still in it,
// whom it sends home (leaverResult, finalDrops). The player whose leave or drop caused the cancel is gone already and keeps its
// leaver's result, the same by either way of leaving. With cheat the players whose games dropped get none either, and the
// recording of the match goes.
func (m *Match) Cancel(cheat bool) {
	if m.over() {
		return
	}
	m.overAt.Set(m.now)
	m.played = true // A cancellation has no end sequence.
	m.logf("the match is cancelled: no result is filed for the players still in it")
	m.cancelled = true
	for _, p := range m.players {
		if !p.gone || cheat && p.dropped {
			p.spared = true
		}
	}
	m.finalDrops()
	if cheat {
		m.discardReplay()
	}
}

// HasResult implements server.Canceller.
func (m *Match) HasResult() bool {
	return !m.controller.IsPractice() && m.maps.ModeGUID != guidname.ModeTutorial
}

// PlayedFor implements server.Canceller: the seconds since the match began, 0 before.
func (m *Match) PlayedFor() float64 {
	if !m.begunAt.IsSet() {
		return 0
	}
	return m.now - m.begunAt.Get()
}

// GameOver reports when the match stops taking players.
func (m *Match) GameOver() bool { return m.over() }

// wonBy is the team the mode graph's game over named: 0 or 1, nodes.NoWinner for a draw. False while the match is not over, and
// in a match whose graph names no team (the free-for-all modes').
func (m *Match) wonBy() (team int, named bool) { return m.winner.Get(), m.winner.IsSet() }

// GameOver implements nodes.MatchEnder: the mode graph ordered the game over (STUStatescriptActionSetWinningTeam) and named the winner. The match is
// over from this tick; the first order stands.
func (h modeEnder) GameOver(winner int) {
	if h.m.over() {
		return
	}
	h.m.winner.Set(winner)
	h.m.endByRules(h.m.now)
}

// RoundOver implements nodes.MatchEnder: the mode graph ordered a round over (STUStatescriptActionEndMatchRound: Control's). The rounds are the
// graph's to count and the announcer 0x3F2 speaks the result (modeSpeak), so all there is to do here is to log it.
func (h modeEnder) RoundOver(winner int, flags [2]bool) {
	h.m.afkRoundOver()
	h.m.logf("the mode graph ended a round: %s", teamOrDraw(winner))
}

// RecordMatchStandings keeps the controller the graph placed first.
func (h modeEnder) RecordMatchStandings(controllers []uint32) {
	if h.m.maps.FreeForAll && !h.m.over() && len(controllers) > 0 {
		h.m.ffaWinner = controllers[0]
	}
}

// MatchRecord implements nodes.MatchEnder. In FFA the final record ends the match after the graph gives its standings.
func (h modeEnder) MatchRecord(fields map[string]expr.Value) {
	h.m.recorded = true
	h.m.logf("the mode graph gave the match's record: %d values", len(fields))
	if h.m.ffaWinner != 0 && !h.m.over() && expr.Truthy(fields["m_matchDecided"]) {
		h.m.endByRules(h.m.now)
	}
}

// SequenceOver marks the end sequence complete. It also ends a graph that gave no earlier game-over order.
func (h modeEnder) SequenceOver() {
	if h.m.played {
		return
	}
	if !h.m.over() {
		h.m.endByRules(h.m.now)
	}
	h.m.played = true
	h.m.logf("the end of the match has been played, %.2f s after the game over: the players return to the menu", h.m.now-h.m.overAt.Get())
}

// endByRules notes that the mode graph ended the match. A match has a result (the cards 25800, the summary 25801/25802 and the
// lobby's result: experience, the match in the leave history) when its graph named the winner (STUStatescriptActionSetWinningTeam) or gave the
// match's record (STUStatescriptActionRoundChangeEvent): every game over of the install's modes comes with a record (0xF4A pos 57/71, 0xEC2 60/67, 0xF60
// 71/89, 0xCE8 112/160) and the free-for-all graph 0xF73 gives one (pos 68) without a game over. The Tutorial's graphs do neither:
// its last step 0xB59 goes from its own "COMPLETE!" screen to the end STUStatescriptActionEndMatch (n0) with no game over, no record and no end
// sequence 0x180A (MEASURED: classdump STUStatescriptActionSetWinningTeam / STUStatescriptActionRoundChangeEvent name no Tutorial graph 0x13A3, 0xB41, 0xB55-0xB59). So it
// ends with no result: its player is told only that the Tutorial is done (noteResults; user decision 2026-11-03: no experience,
// no cards, no summary, no match record).
func (m *Match) endByRules(now float64) {
	if m.cancelled { // its graph still runs while the games leave
		return
	}
	m.overAt.Set(now)
	for _, p := range m.players {
		m.finishPlayerTimedStats(p)
	}
	m.finishMadeTimedStats(nil)
	m.nameMissionWinner()
	m.logBledOut()
	result := "no team named the winner"
	team, named := m.wonBy()
	if named {
		result = teamOrDraw(team)
	} else if m.ffaWinner != 0 {
		result = fmt.Sprintf("controller %08X wins", m.ffaWinner)
	}
	scored := named || m.recorded
	stage, graph := 0, 0
	if r := m.modePlay.mode; r != nil {
		stage, _ = r.Stage()
		graph = r.Graph
	}
	m.logf("the match is over (stage %d of graph %04X): %s; its players go back to the menu when its end has been played; %d script failures",
		stage, graph, result, m.crashes)
	if !scored {
		m.logf("the match's graph named no winner and gave no record: no cards, summary or result")
	} else if m.waves == nil { // a mission's list has no cards step, and its end board reads the board stats (round 29)
		m.dealCards()
		m.sendSummary()
	}
	m.noteResults(scored)
	m.replayGameOver()
	m.preloadHeroes() // the cosmetics the Play of the Game and the highlights play (highlight.go)
}

func (m *Match) finishPlayerTimedStats(p *Player) {
	nodes.FinishTimedStats(compOf(p.bodyScript))
	nodes.FinishTimedStats(compOf(p.controller))
}

func (m *Match) finishMadeTimedStats(owner *Player) {
	if m.made == nil {
		return
	}
	for _, entity := range m.made.Entities() {
		if owner == nil || entity.Master == owner.entity {
			nodes.FinishTimedStats(compOf(entity.Script()))
		}
	}
}

// teamOrDraw names a winner the graph gave, for the log.
func teamOrDraw(winner int) string {
	if winner == 0 || winner == 1 {
		return fmt.Sprintf("team %d wins", winner+1)
	}
	return "a draw"
}

// TutorialDone is whether the match is the tutorial and its mode graph has ended it (the end of its last step): its players have
// done it (noteResults, gamehost.Result.Tutorial).
func (m *Match) TutorialDone() bool { return m.maps.ModeGUID == guidname.ModeTutorial && m.over() }

// trained answers the mode graph's training gate.
func (m *Match) trained() bool {
	if !m.controllerFromGraph() {
		return true
	}
	for _, p := range m.players {
		if p.bot == nil && !p.gone && !m.controllerTrained(p) {
			return false
		}
	}
	return true
}

func (m *Match) controllerTrained(p *Player) bool {
	// The Range guide tracks one body (0x13C0 n21); leave group sessions open for everyone.
	return !p.untrained || m.controller.IsPractice() && !m.soloPracticeRange()
}

func (m *Match) soloPracticeRange() bool {
	return m.controller.IsPractice() && !m.IsCustom() && m.maps.TeamSizes == [2]int{1, 0}
}

func (m *Match) completeHeroSwitchTraining() {
	if !m.soloPracticeRange() {
		return
	}
	for _, p := range m.players {
		if p.untrained && !p.gone && p.bot == nil && !p.spectator() && p.account != 0 {
			p.untrained = false
			m.progress = append(m.progress, gamehost.Progress{Account: p.account, Match: m.id, HeroSwitchTrainingDone: true})
			return
		}
	}
}
