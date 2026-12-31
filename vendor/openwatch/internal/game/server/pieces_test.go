// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"io"
	"net"
	"testing"

	"openwatch/internal/game/link"
	"openwatch/internal/logx"
)

// A kill cam goes first and at the full rate, the reels that are not shown at once behind it at theirs, and a lost piece goes
// again in the queue it came from.
func TestLatePiecesGiveWayToAKillCam(t *testing.T) {
	cipher, err := link.NewCipher(bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{server: &Server{conn: &addrConn{got: map[string][][]byte{}}, cfg: Config{Log: logx.New(io.Discard)}}, runner: &runner{},
		addr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3074}, cipher: cipher, player: pingPlayer{name: "Reel"}, match: &lossyMatch{},
		open: true, inFlight: map[uint32]*inFlight{}}
	left := func(pieces, late int) {
		t.Helper()
		if len(c.pieces) != pieces || len(c.latePieces) != late {
			t.Fatalf("%d pieces and %d late ones wait, want %d and %d", len(c.pieces), len(c.latePieces), pieces, late)
		}
	}
	for range 10 {
		c.QueuePiece([]byte{1}, false)
	}
	c.sendPieces()
	left(0, 10-latePiecesPerTick)
	for range piecesPerTick + 1 {
		c.QueuePiece([]byte{2}, true)
	}
	c.sendPieces()
	left(1, 10-latePiecesPerTick)
	c.sendPieces()
	left(0, 10-latePiecesPerTick)
	c.acked(c.seq+64, 0) // none of them arrived
	left(piecesPerTick+1, 10)

	const ending = 2000 // a match's end: the Play of the Game and the highlights behind it, at the same rate however many wait
	c.pieces, c.latePieces = nil, make([][]byte, ending)
	c.sendPieces()
	left(0, ending-latePiecesPerTick)
	c.latePieces = make([][]byte, 20)
	c.runner.pace.every = 2 // a frame every second tick carries two ticks' pieces
	c.sendPieces()
	left(0, 20-2*latePiecesPerTick)
}
