// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Catches: one predicted shot confirmed as a new entity on every owner frame that carried its volley state. An owner delta
// is made from the acknowledged base, so each owner frame until the acknowledgement carries the state again, and a held
// state's key changes in many frames: each was taken as a report and its CmFD's lease id created (live 2026-11-03, Blizzard
// 0x0946 confirmed as A013080D, 0E, 0F... until the game was dropped with 2049 records waiting; a mine and a Pulse Bomb
// shown twice). The shot takes the first report only and is confirmed under its press frame's lease id alone.
func TestAShotIsConfirmedOnceUnderItsPressFrameHoweverManyOwnerFramesCarryItsState(t *testing.T) {
	t.Parallel()
	p := New(Config{Names: &expr.Names{}})
	p.t.ReportWindow, p.t.Unreported = 64, 8
	const frame, instance, state = 1000, 7, 3
	key := driver.KeySet{driver.Key{Kind: driver.KindState, A: instance, B: state}: true}
	shot := &Shot{Frame: frame, Instance: instance, State: state, SeenReports: 10}
	var reports []driver.Report
	for k := range 20 { // the state carried from K = f+1 (the server stepped two frames) in 20 owner frames, chunks 101...
		reports = append(reports, driver.Report{Number: 11 + k, CMFD: frame + 1 + k, Last: 101 + k, Keys: key})
	}
	p.takeReport(shot, reports[:5], 15)
	if got := p.confirmFrames(shot, 100, frame+2); got != nil {
		t.Fatalf("confirmed under %v before the report's chunk was acknowledged", got)
	}
	p.takeReport(shot, reports[5:], 30)
	if want := [][2]int{{frame + 1, 101}}; !slices.Equal(shot.Reports, want) {
		t.Fatalf("reports %v, want only the first owner frame that carried the state %v", shot.Reports, want)
	}
	if got := p.confirmFrames(shot, 120, frame+20); !slices.Equal(got, []int{frame}) {
		t.Fatalf("confirmed under frames %v, want the press frame %d alone", got, frame)
	}
	shot.Created = []uint32{0xA0000001}
	if got := p.confirmFrames(shot, 120, frame+21); got != nil {
		t.Fatalf("a confirmed shot was confirmed again under %v", got)
	}
	unreported := &Shot{Frame: frame}
	if got := p.confirmFrames(unreported, 0, frame+7); got != nil {
		t.Fatalf("an unreported shot confirmed under %v before Unreported frames", got)
	}
	if got := p.confirmFrames(unreported, 0, frame+8); !slices.Equal(got, []int{frame}) {
		t.Fatalf("an unreported shot confirmed under %v, want %d", got, frame)
	}
}
