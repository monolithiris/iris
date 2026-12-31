// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Storm Rising on Normal with Tracer, Mercy, Winston and Genji. The opening covers hero selection through securing the
// distillery using ordinary commands. The later tests are independent card checkpoints, ASSISTED up to the card by
// bench.stormToCard and driven by ordinary commands thereafter. This keeps each run within a bounded stretch of play.

// TestStormRisingsStreetIsPlayedByOrdinaryCommands plays Storm Rising on Normal by the hands alone from the hero select to the end
// of its third card (the garage, the street, the distillery's securing).
func TestStormRisingsStreetIsPlayedByOrdinaryCommands(t *testing.T) {
	r := newOrdinaryRun(t, ordinaryStorm)
	r.toPlay()
	if end := r.play(600, 2); end.stage < 3 {
		t.Fatalf("the third card did not end: %+v", end)
	}
}

// newStormOrdinaryCheckpoint sets up an ordinary run ASSISTED up to the card: bench.stormToCard
// heals the players every tick, puts them along the route and kills the units, as the scenario tests do; from the card's start
// the hands play with nothing healed, moved or killed.
func newStormOrdinaryCheckpoint(t *testing.T, card int) *ordinaryRun {
	t.Helper()
	r := newOrdinaryRun(t, ordinaryStorm)
	var players []*Player
	for _, h := range r.hands {
		players = append(players, h.p)
	}
	r.a.stormToCard(players, card)
	r.a.onTick = nil
	r.t.Logf("ASSISTED to card %d at %.0f s", card, r.a.now-1000)
	return r
}

func TestStormRisingsEscortIsPlayedByOrdinaryCommands(t *testing.T) {
	if end := newStormOrdinaryCheckpoint(t, 4).play(400, 4); end.stage < 5 {
		t.Fatalf("the truck did not reach the sea fort: %+v", end)
	}
}

func TestStormRisingsSeaFortIsPlayedByOrdinaryCommands(t *testing.T) {
	if end := newStormOrdinaryCheckpoint(t, 5).play(400, 5); end.stage < 6 {
		t.Fatalf("the sea fort was not cleared: %+v", end)
	}
}

func TestStormRisingsLastCardIsPlayedByOrdinaryCommands(t *testing.T) {
	if end := newStormOrdinaryCheckpoint(t, 6).play(400, 6); !end.won {
		t.Fatalf("not won: %+v", end)
	}
}
