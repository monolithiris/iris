// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// Catches: a new body of a client that acknowledges creates taking its states' mods in the frames before the server learned
// of the create's ack (live 2026-11-18 DVa_boost_matrix_underfire: the pick at 2386, the ack learned at 2388; the server's
// pilot fell with gravity 0 at 2388 where her client stood with 1.75, a visible move_mismatch), a bot's body or a body
// whose client never acks (a bench) losing its mods for good, or the wait outliving its cap.
func TestANewBodyWaitsForItsCreateOnlyOnAnAckingClient(t *testing.T) {
	t.Parallel()
	live := &BodyScript{Stream: NewStream(7), Frame: 2386}
	live.WaitForCreate()
	if !live.unseenNow() {
		t.Fatal("a live client's new body took its mods before its create was acknowledged")
	}
	live.Frame += preAckFrames
	if live.unseenNow() {
		t.Fatalf("the wait for the create's ack outlived its cap of %d frames", preAckFrames)
	}
	bench := &BodyScript{Stream: NewStream(7), Frame: 2386}
	if bench.unseenNow() {
		t.Fatal("a body whose client never acks creates lost its mods")
	}
	bot := &BodyScript{Frame: 2386}
	bot.WaitForCreate()
	if bot.unseenNow() {
		t.Fatal("a body with no stream (a bot's) lost its mods")
	}
}
