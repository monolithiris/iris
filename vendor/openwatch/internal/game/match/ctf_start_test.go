// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestCaptureTheFlagManualStartUsesTheGraphForAssembly(t *testing.T) {
	t.Parallel()
	const (
		ctfGraph      = 0xCE8
		waitingState  = 7  // n29, UID 327
		assembleState = 12 // n40, UID 344
	)
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangGarden, guidname.ModeCaptureTheFlag, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Capture the Flag data")
	}
	a := newCustomBench(t, game, Custom{On: true, ModeRules: []gamehost.HeroSetting{
		{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual},
	}})
	a.m.deps.Settings.AssembleSeconds = 2
	r := a.m.modePlay.mode
	if r == nil || r.Graph != ctfGraph {
		t.Fatal("no Capture the Flag mode graph")
	}
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 4, nil)
	a.spawn(p)
	a.run(3)
	if a.now < a.m.assembleEnds.Get() || !r.Raised(guidname.MessageWaiting) {
		t.Fatal("the graph must still wait after the hand countdown expires")
	}
	if got := a.m.Phase(); got != combat.PhaseAssemble {
		t.Fatalf("server phase %d while the graph waits for Manual Start, want assembly pending", got)
	}
	if !view.State(GameModeEntity, ctfGraph, waitingState) {
		t.Fatal("the client did not receive the graph's waiting state")
	}

	a.m.StartGameMode()
	a.run(2)
	if got := a.m.Phase(); got != combat.PhaseAssemble || !r.Raised(guidname.MessageAssembling) {
		t.Fatalf("server phase %d after Manual Start, want the graph's assembly", got)
	}
	if !view.State(GameModeEntity, ctfGraph, assembleState) {
		t.Fatal("the client did not receive the graph's assembly state")
	}

	r.SetSeconds(1)
	a.run(2)
	if got := a.m.Phase(); got != combat.PhasePlaying || r.Raised(guidname.MessageAssembling) {
		t.Fatalf("server phase %d after the graph's assembly ends, want playing", got)
	}
	if view.State(GameModeEntity, ctfGraph, assembleState) {
		t.Fatal("the client kept the graph's assembly state after the timer")
	}
}
