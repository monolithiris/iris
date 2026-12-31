// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package link

import (
	"bytes"
	"testing"
)

// FuzzOpen feeds Open and PeekConnection any datagram: neither may panic, and a datagram that opens must be one of the
// cipher's own (a mutated one does not authenticate).
func FuzzOpen(f *testing.F) {
	a, b := bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{9}, 32)
	c, err := NewSaltedCipher(a, b, 1, 2)
	if err != nil {
		f.Fatal(err)
	}
	peer, err := NewSaltedCipher(b, a, 2, 1)
	if err != nil {
		f.Fatal(err)
	}
	sealed, err := peer.Seal(Packet{Conn: 5, Kind: 1, Seq: 9, Payload: []byte("hello")})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(sealed)
	f.Add([]byte{})
	f.Add(make([]byte, HeaderSize))
	f.Add(bytes.Repeat([]byte{Magic}, HeaderSize+3))
	f.Fuzz(func(t *testing.T, data []byte) {
		PeekConnection(data)
		p, ok := c.Open(data)
		if ok && !bytes.Equal(data, sealed) {
			t.Fatalf("a datagram that is not the sealed one opened: %+v", p)
		}
	})
}
