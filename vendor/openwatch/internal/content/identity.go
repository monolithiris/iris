// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	crand "crypto/rand"
	"encoding/binary"
	"io"

	"openwatch/internal/jamcodec"
)

const (
	partyEntityType uint64 = 0x1D << 40
	idHighTag       uint64 = 1 << 56 // the high half every id in these messages carries
)

// Identity is the account, session and party ids of one player, as the lobby messages use them.
type Identity struct {
	AccountLo   uint64
	Session     [2]uint64
	PartyID     [2]uint64
	PartyEntity [2]uint64
	// Patched: the player's game has the change of the install add-on whose events the server offers, as its sign-in recorded
	// (signin.Store.Patched). An event the add-on brings is shown as the add-on's then, else as 1.74's of the same type
	// (catalog.ActiveEvent).
	Patched bool
}

// NewIdentity makes fresh ids for a new connection. random is the source of the party ids; nil means the
// system's.
func NewIdentity(accountLo uint64, connectionSeq uint32, random io.Reader) (Identity, error) {
	if random == nil {
		random = crand.Reader
	}
	connection := uint64(connectionSeq)
	var ids [3]uint64
	for i := range ids {
		var b [8]byte
		if _, err := io.ReadFull(random, b[:]); err != nil {
			return Identity{}, err
		}
		ids[i] = binary.LittleEndian.Uint64(b[:])
	}
	return Identity{
		AccountLo:   accountLo,
		Session:     [2]uint64{connection, 1},
		PartyID:     [2]uint64{ids[0], ids[1]},
		PartyEntity: [2]uint64{connection | partyEntityType | idHighTag, ids[2]},
	}, nil
}

// IdentityFor is an identity for a player who is not connected (friends, party members).
func IdentityFor(accountLo uint64) Identity {
	return Identity{AccountLo: accountLo, Session: [2]uint64{accountLo, 1}}
}

// Account is the account id in the two-part form the messages use.
func (i Identity) Account() Message { return jamcodec.ID16(i.AccountLo) }
