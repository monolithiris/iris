// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package reel is the server's side of the client's replays: the transfer that carries a reel (25010 announces it, raw
// datagrams of header nibble 15 carry its bytes in pieces), the kill cam's viewpoint (25011), the Play of the Game's candidate
// (25012), and a per-viewer recorder of ticked records a reel is built from.
//
// The stock client records nothing: its one replay record writer is reached only from a completed transfer
// . Wire facts below are verified in client behavior.
package reel

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Nibble is the datagram header nibble of a replay piece: the client's body reader hands a nibble-15 body whole
// to the last registered net queue's raw reader, the replay transfer's.
const Nibble = 15

// PieceMax is the most bytes one piece carries: the client copies the piece into a 0x404-byte block whose data part is
// 0x400, with no bound check.
const PieceMax = 0x400

// IDMax is the largest transfer id and piece index: both are read as signed shorts and compared sign-extended
const IDMax = 0x7fff

// PieceHead is the bytes before a piece's data: u16 transfer id, u16 piece index, u16 length, little-endian.
const PieceHead = 6

// Kinds of a transfer (25010 +0x94); stores 0..4 as replay records, 5 goes elsewhere.
const (
	KindKillCam   = 1
	KindPOTG      = 2
	KindHighlight = 3
	KindGoal      = 4
)

// Piece is one raw piece.
type Piece struct {
	Transfer uint16
	Index    uint16
	Data     []byte
}

// Body is the piece's whole datagram body: nothing follows the data (no tick, no acknowledgement trailer).
func (p Piece) Body() ([]byte, error) {
	if p.Transfer > IDMax || p.Index > IDMax {
		return nil, fmt.Errorf("reel: transfer %d / index %d above 0x7fff", p.Transfer, p.Index)
	}
	if len(p.Data) > PieceMax {
		return nil, fmt.Errorf("reel: piece of %d bytes, over %d", len(p.Data), PieceMax)
	}
	b := make([]byte, PieceHead+len(p.Data))
	binary.LittleEndian.PutUint16(b[0:], p.Transfer)
	binary.LittleEndian.PutUint16(b[2:], p.Index)
	binary.LittleEndian.PutUint16(b[4:], uint16(len(p.Data)))
	copy(b[PieceHead:], p.Data)
	return b, nil
}

// ParsePiece reads a piece body as the client does, refusing what the client would mishandle: a short body (the client
// stores the piece uncopied), trailing bytes, ids above 0x7fff and data over PieceMax.
func ParsePiece(b []byte) (Piece, error) {
	if len(b) < PieceHead {
		return Piece{}, errors.New("reel: piece body shorter than its head")
	}
	p := Piece{Transfer: binary.LittleEndian.Uint16(b[0:]), Index: binary.LittleEndian.Uint16(b[2:])}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	switch {
	case p.Transfer > IDMax || p.Index > IDMax:
		return Piece{}, fmt.Errorf("reel: transfer %d / index %d above 0x7fff", p.Transfer, p.Index)
	case n > PieceMax:
		return Piece{}, fmt.Errorf("reel: piece length %d over %d", n, PieceMax)
	case len(b) != PieceHead+n:
		return Piece{}, fmt.Errorf("reel: piece body of %d bytes, its length says %d", len(b), PieceHead+n)
	}
	p.Data = b[PieceHead:]
	return p, nil
}

// Split cuts a reel into piece bodies whose lengths add up to the reel's size exactly: the client's assembly
// copies each piece's length in index order into a buffer of the announced size without checking the sum.
func Split(transfer uint16, reel []byte) ([][]byte, error) {
	if len(reel) == 0 {
		return nil, errors.New("reel: an empty reel never completes (size 0)")
	}
	count := (len(reel) + PieceMax - 1) / PieceMax
	if count > IDMax {
		return nil, fmt.Errorf("reel: %d pieces, over 0x7fff", count)
	}
	bodies := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		end := min((i+1)*PieceMax, len(reel))
		b, err := Piece{Transfer: transfer, Index: uint16(i), Data: reel[i*PieceMax : end]}.Body()
		if err != nil {
			return nil, err
		}
		bodies = append(bodies, b)
	}
	return bodies, nil
}

// Assemble is the client's table for one transfer: pieces in any order, a repeated index
// dropped, complete when the announcement's count of pieces is held; the result is the pieces in index order.
func Assemble(size, count int, bodies [][]byte) ([]byte, error) {
	held := map[uint16][]byte{}
	for _, b := range bodies {
		p, err := ParsePiece(b)
		if err != nil {
			return nil, err
		}
		if _, dup := held[p.Index]; !dup {
			held[p.Index] = p.Data
		}
	}
	if len(held) != count {
		return nil, fmt.Errorf("reel: %d pieces held, %d announced", len(held), count)
	}
	out := make([]byte, 0, size)
	for i := 0; i < count; i++ {
		d, ok := held[uint16(i)]
		if !ok {
			return nil, fmt.Errorf("reel: piece %d missing", i)
		}
		out = append(out, d...)
	}
	if len(out) != size {
		return nil, fmt.Errorf("reel: pieces add up to %d, announced %d (the client would write past its buffer)", len(out), size)
	}
	return out, nil
}

// IDs hands out transfer ids for one match: from 1, never reused (a late piece of a completed id makes a client entry
// nothing completes), exhausted after 0x7fff.
type IDs struct{ next uint16 }

// Next returns a fresh id, or false when the match has used them all.
func (ids *IDs) Next() (uint16, bool) {
	if ids.next >= IDMax {
		return 0, false
	}
	ids.next++
	return ids.next, true
}
