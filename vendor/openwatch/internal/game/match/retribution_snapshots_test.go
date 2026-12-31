// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
)

// retributionTape is Retribution for the snapshots: the objective graph's phase (archives.PhaseVar), and the Assassin as its
// special unit.
var retributionTape = tapeMission{
	name:    "retribution",
	phase:   func(a *bench) int { return a.m.objectivePhase(a.m.waves) },
	special: func(hero uint64) bool { return hero == guidname.HeroAssassin },
}

// retributionDrivenTo is the first director the snapshot run does not play by the hands alone: from about 221 s the joined
// branch's driven run parts from the one that wins, and the hands are thrown into the canal by this director at about 574 s
// (TestARetributionIsWonByOrdinaryCommands fails there; the board's open point).
const retributionDrivenTo = 461

// retributionPlacedUnit is how long the placed part of the run leaves a unit before the test takes it (combat.Kill by the first
// player, so that the kill is his).
const retributionPlacedUnit = 30.0

// TestRetributionSnapshotsOfTheMission takes the snapshots of Retribution (docs/ARCHIVES-SNAPSHOTS.md): the command-driven run of
// TestARetributionIsWonByOrdinaryCommands from the hero select through the breach and the route's directors before
// retributionDrivenTo, every moment of that part by ordinary commands alone; from there on the cheapest honest drive the bench
// allows: the hands go on with their commands, and every half second they are also put at the mission's place, their health
// topped up, and a unit older than retributionPlacedUnit seconds is taken. A moment the run does not reach is written in the
// index as not reached.
func TestRetributionSnapshotsOfTheMission(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the mission")
	}
	var tp *tape
	r := newWatchedDrivenRun(t, guidname.CardRetributionStoryNormal, func(a *bench, p *Player) { tp = newTape(t, a, p, retributionTape) })
	a := r.a
	r.selectHeroes()
	place := breachPrompt
	r.goalOf = func(h *hand, slot int) [3]float64 {
		for _, o := range r.hands {
			if o != h && o.p.hasBody && a.m.combat.IsDead(o.p) && a.m.safeGround(o.p.feet()) {
				return o.p.feet()
			}
		}
		at := place
		if a.m.objectivePhase(a.m.waves) != archives.PhaseBreach {
			at[0] += float64(slot%2) * 1.5
			at[2] += float64(slot/2) * 1.5
		}
		return at
	}
	r.until("the breach is placed", 180, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseArming })
	r.until("the breach goes off", 300, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseRendezvous })
	var unreached []string
	placed := false
	born := map[uint32]float64{}
	stage := func(what string, seconds float64, at [3]float64, done func() bool) {
		place = at
		if len(unreached) > 0 {
			unreached = append(unreached, what+" (an earlier step was not reached)")
			return
		}
		if !placed {
			r.until(what, seconds, done)
			return
		}
		for end := a.now + seconds; !done(); {
			if a.now > end || r.lost() {
				unreached = append(unreached, fmt.Sprintf("%s (not within %.0f s, lost %v)", what, seconds, r.lost()))
				return
			}
			if r.tick%31 == 0 {
				r.placeHands(born)
			}
			r.step()
		}
	}
	for _, index := range routeDirectors {
		start, done := routeStop(t, a.m, index)
		placed = placed || index == retributionDrivenTo
		stage(fmt.Sprintf("director %d ends", index), 300, walkableIn(t, a.m, start), done)
	}
	stage("the rendezvous is reached", 180, archives.Rendezvous, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseHold })
	hold, _ := routeStop(t, a.m, holdDirector)
	stage("the hold is survived", 600, walkableIn(t, a.m, hold),
		func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship })
	stage("the players board", 180, aboard, func() bool { return a.m.over() }) // the boarding box, not the marker beside it (aboard)
	stage("the end board", 120, aboard, func() bool { return a.m.played })
	tp.finish(unreached...)
}

// placeHands is the placed drive's half second: the living hands at their goals (a downed teammate's side, else the place),
// their health topped up, and the units (the made bodies of the other team) that have lived retributionPlacedUnit seconds taken
// as a script's damage takes them.
func (r *drivenRun) placeHands(born map[uint32]float64) {
	a := r.a
	for slot, h := range r.hands {
		if !h.p.hasBody || a.m.combat.IsDead(h.p) {
			continue
		}
		at := r.goalOf(h, slot)
		h.p.mover.Relocate([3]float64{at[0], at[1] + 0.3, at[2]})
		h.way, h.planned = nil, false
		a.combatHeal(h.p)
	}
	if a.m.made == nil {
		return
	}
	for e := range a.m.made.Each() {
		if !e.Body || e.Died() || a.m.madeTeam(e) == r.hands[0].p.team {
			continue
		}
		if _, seen := born[e.ID]; !seen {
			born[e.ID] = a.now
		}
		if a.now-born[e.ID] > retributionPlacedUnit {
			a.m.scriptHealth(e.ID, -1e6)
		}
	}
}

// TestRetributionSnapshotsOfADefeat takes the defeat's snapshots: the four players are killed five seconds into play, nobody
// raises anybody, the down countdown 0x125E runs out and the mission is lost (0x709, 0x100B n24), and the match runs on to its
// end board.
func TestRetributionSnapshotsOfADefeat(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the mission")
	}
	var tp *tape
	r := newWatchedDrivenRun(t, guidname.CardRetributionStoryNormal, func(a *bench, p *Player) {
		tp = newTape(t, a, p, tapeDefeat(retributionTape))
	})
	r.selectHeroes()
	var players []*Player
	for _, h := range r.hands {
		players = append(players, h.p)
	}
	snapshotDefeat(t, r.a, players)
	tp.finish()
}
