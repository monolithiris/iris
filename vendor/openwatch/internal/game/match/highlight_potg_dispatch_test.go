// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

func TestPersonalHighlightWaitsForItsBetterCutAfterPOTG(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	c := newCartRun(t, nil)
	a := c.a
	star, late := c.players[0][0], c.players[1][0]
	a.m.deps.Messages = codec
	a.onTick = func() {
		a.m.RemoteMovements(star)
		a.m.RemoteMovements(late)
	}

	c.set(0, 0)
	c.tick(11 * 1000 / 16)
	a.m.takeOrder(potgOrder(star.body, guidname.PotgResurrection, 100))
	a.m.takeOrder(potgOrder(late.body, guidname.PotgResurrection, 30))
	c.tick(3 * 1000 / 16)
	play := a.m.top.playFor(late)
	if play == nil || len(play.reel) == 0 || len(a.m.potg.reel) == 0 {
		t.Fatal("the game did not cut the POTG and the earlier personal reel")
	}

	candidatesBefore := len(sentOf(a, late, reel.CandidateID))
	if _, err := a.m.SetRemainingTime(star, 1); err != nil {
		t.Fatal(err)
	}
	for end := a.now + 12; a.now < end && a.m.modePlay.mode.Comp.Running(0xD94) == nil; {
		c.tick(1)
	}
	if !a.m.GameOver() || a.m.modePlay.mode.Comp.Running(0xD94) == nil || a.m.potg.sent {
		t.Fatal("the team match did not enter the POTG graph before its transfer")
	}
	a.m.takeOrder(potgOrder(late.body, guidname.PotgSharpshooter, 80))
	for end := a.now + 1; a.now < end && !a.m.potg.sent; {
		c.tick(1)
	}
	if !a.m.potg.sent || play.cutAt <= a.m.tick || len(sentOf(a, late, reel.CandidateID)) != candidatesBefore+1 {
		t.Fatal("the POTG did not transfer while the better personal cut was due later")
	}
	if got := sentOf(a, late, reel.HighlightID); len(got) != 0 {
		t.Fatal("the POTG transfer sent the older personal reel before the better cut")
	}

	c.tick(3 * 1000 / 16)
	got := sentOf(a, late, reel.HighlightID)
	if len(got) != 1 || got[0]["+0x78"].(jamcodec.Message)["+0x7C"] != float64(80) {
		t.Fatalf("personal highlights = %v, want one 80-point reel", got)
	}
	var kinds []int64
	for _, msg := range sentOf(a, late, reel.AnnouncementID) {
		kind := msg["+0x94"].(int64)
		if kind == int64(reel.KindPOTG) || kind == int64(reel.KindHighlight) {
			kinds = append(kinds, kind)
		}
	}
	if want := []int64{int64(reel.KindPOTG), int64(reel.KindHighlight)}; !slices.Equal(kinds, want) {
		t.Fatalf("reel announcements = %v, want %v", kinds, want)
	}
}
