// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: a timed teleport of the body itself (Sombra's Translocator) moving the script's view of the body in the frame it
// began, where its owner's client still reads the place it walked to (live 2026-11-18: a visible rollback of the begin
// frame's raycasts, C19 n43/n44), or flagging the move as a TeleportTo's.
func TestPlaceOwnWaitsForTheNextStep(t *testing.T) {
	t.Parallel()
	from := expr.Vec3{X: 1, Y: 0, Z: 2}
	w := &BodyWorld{body: 7, ServerMoves: true, Origin: &from}
	to := expr.Vec3{X: 5, Y: 0, Z: 9}
	if !w.PlaceOwn(7, to) {
		t.Fatal("the body's own place was refused")
	}
	if *w.Origin != from || w.Moved || w.Unpredicted {
		t.Fatalf("the frame's view moved (%v, moved %v, unpredicted %v): want it where the step left it", *w.Origin, w.Moved, w.Unpredicted)
	}
	if at, ok := w.TakePlaced(); !ok || at != [3]float64{5, 0, 9} {
		t.Fatalf("placed %v %v, want (5, 0, 9)", at, ok)
	}
	if _, ok := w.TakePlaced(); ok {
		t.Fatal("the place was taken twice")
	}
}
