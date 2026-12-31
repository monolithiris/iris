// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/jamcodec"
)

func TestTheAuthoredHighlightDispatchSendsWithoutAPlayablePOTG(t *testing.T) {
	a, players, _ := highlightBench(t, 2)
	p, late := players[0], players[1]
	const (
		killCategory = 0x0830000000000003
		lateCategory = 0x0830000000000002
	)
	a.m.takeOrder(potgOrder(p.body, killCategory, 100))
	a.m.takeOrder(potgOrder(late.body, killCategory, 30))
	a.run(3)
	play := a.m.top.playFor(p)
	if play == nil || len(play.reel) == 0 || !a.m.potg.has || a.m.potg.cutAt != 0 {
		t.Fatal("the benchmark did not hold a personal reel and settle the POTG cut")
	}
	if play := a.m.top.playFor(late); play == nil || len(play.reel) == 0 {
		t.Fatal("the second player has no earlier reel to supersede")
	}
	// Simulate an unavailable match reel while preserving the player's held personal reel.
	a.m.potg.reel = nil
	candidatesBefore := len(sentOf(a, p, reel.CandidateID))
	if _, err := a.m.SetRemainingTime(p, 1); err != nil {
		t.Fatal(err)
	}
	var dispatch nodes.Order
	var sawPOTGGraph bool
	seen := len(a.m.Orders())
	for limit := a.now + 10; a.now < limit && dispatch.Class == ""; {
		a.step()
		if !sawPOTGGraph && a.m.modePlay.mode.Comp.Running(0xD94) != nil {
			sawPOTGGraph = true
			a.m.takeOrder(potgOrder(late.body, lateCategory, 80))
		}
		orders := a.m.Orders()
		for _, order := range orders[seen:] {
			if order.Class == stuname.STUStatescriptActionDistributePersonalHighlightReels && order.Source == GameModeEntity {
				dispatch = order
				break
			}
		}
		seen = len(orders)
	}
	if dispatch.Class == "" || !sawPOTGGraph {
		t.Fatal("the normal Deathmatch results sequence did not dispatch from 0xD94")
	}
	if a.m.Finished() || a.m.potg.sent || len(sentOf(a, p, reel.CandidateID)) != candidatesBefore {
		t.Fatal("the results sequence finished or sent a POTG candidate before the distribution check")
	}
	if got := len(sentOf(a, p, reel.HighlightID)); got != 1 {
		t.Fatalf("the authored action sent %d personal highlights before handoff, want 1", got)
	}
	var personalTransfers int
	for _, announcement := range sentOf(a, p, reel.AnnouncementID) {
		if announcement["+0x94"] == int64(reel.KindHighlight) {
			personalTransfers++
		}
	}
	if personalTransfers != 1 {
		t.Fatalf("sent %d kind-3 reel transfers, want 1", personalTransfers)
	}
	if a.m.top.playFor(late).cutAt <= a.m.tick || len(sentOf(a, late, reel.HighlightID)) != 0 {
		t.Fatal("the second player's held reel went before the better play was cut")
	}
	a.run(3)
	if got := sentOf(a, late, reel.HighlightID); len(got) != 1 || got[0]["+0x78"].(jamcodec.Message)["+0x7C"] != float64(80) {
		t.Fatalf("sent %d highlights for the second player, want the single 80-point play", len(got))
	}
	a.m.takeOrder(dispatch)
	if got := len(sentOf(a, p, reel.HighlightID)); got != 1 {
		t.Fatalf("repeated dispatch sent %d total highlights, want 1", got)
	}
}
