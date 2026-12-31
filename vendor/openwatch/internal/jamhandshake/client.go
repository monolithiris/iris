// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamhandshake

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"time"

	"openwatch/internal/jamcipher"
)

// Client handshake errors caused by a malformed or unauthenticated peer.
var (
	ErrBadChallenge   = errors.New("jamhandshake: unsupported challenge difficulty")
	ErrBadServerProof = errors.New("jamhandshake: server proof does not match")
	ErrBadStateBlob   = errors.New("jamhandshake: invalid state blob")
)

// Client runs the client side of the lobby handshake on conn using the referral's connection id and four keys.
// The returned Channel has Tx keyed for client->server frames and Rx keyed for server->client frames, positioned
// immediately after the encrypted 292-byte state blob.
func (h *Handshaker) Client(conn io.ReadWriter, cid uint64, keys Keys) (ch *Channel, err error) {
	if !h.weakKeys {
		if weak := keys.check(); weak != nil {
			return nil, fmt.Errorf("jamhandshake: weak referral keys: %w", weak)
		}
	}
	if d, ok := conn.(interface{ SetDeadline(time.Time) error }); ok && h.Timeout > 0 {
		if err := d.SetDeadline(time.Now().Add(h.Timeout)); err != nil {
			return nil, err
		}
		defer func() {
			if clear := d.SetDeadline(time.Time{}); clear != nil && err == nil {
				ch, err = nil, clear
			}
		}()
	}

	if _, err := conn.Write(helloClient); err != nil {
		return nil, err
	}
	serverHello := make([]byte, len(helloServer))
	if _, err := io.ReadFull(conn, serverHello); err != nil {
		return nil, fmt.Errorf("server closed: %w", err)
	}
	if !bytes.Equal(serverHello, helloServer) {
		return nil, fmt.Errorf("%w: %q", ErrBadHello, serverHello)
	}

	clientNonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(h.Rand, clientNonce); err != nil {
		return nil, err
	}
	helloMsg := make([]byte, clientMessageSize)
	binary.LittleEndian.PutUint64(helloMsg[:8], cid)
	copy(helloMsg[8:], clientNonce)
	if _, err := conn.Write(helloMsg); err != nil {
		return nil, err
	}

	challenge := make([]byte, 2*nonceSize+1)
	if _, err := io.ReadFull(conn, challenge); err != nil {
		return nil, fmt.Errorf("server closed: %w", err)
	}
	if challenge[nonceSize] != difficulty {
		return nil, fmt.Errorf("%w: %d", ErrBadChallenge, challenge[nonceSize])
	}
	serverNonce := challenge[nonceSize+1:]

	schedule := keys.Derive(clientNonce, serverNonce)
	proofMsg := make([]byte, clientMessageSize)
	copy(proofMsg[8:], schedule.ClientProof)
	if _, err := conn.Write(proofMsg); err != nil {
		return nil, err
	}

	reply := make([]byte, sha256.Size+StateBlobSize)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return nil, fmt.Errorf("server closed: %w", err)
	}
	if !hmac.Equal(reply[:sha256.Size], schedule.ServerProof) {
		return nil, ErrBadServerProof
	}

	rx, err := jamcipher.New(schedule.ServerToClient)
	if err != nil {
		return nil, err
	}
	tx, err := jamcipher.New(schedule.ClientToServer)
	if err != nil {
		return nil, err
	}
	blob := rx.Crypt(append([]byte(nil), reply[sha256.Size:]...))
	if len(blob) != StateBlobSize || blob[0] != 0x02 || blob[255] != 0xFF {
		return nil, ErrBadStateBlob
	}
	key := h.BlobKey
	if len(key) == 0 {
		key = DefaultStateBlobKey()
	}
	if len(key) != StateBlobKeySize {
		return nil, ErrNoStateBlobKey
	}
	m := hmac.New(sha256.New, key)
	m.Write(blob[:176])
	m.Write(blob[208:256])
	if !hmac.Equal(blob[176:208], m.Sum(nil)) {
		return nil, ErrBadStateBlob
	}
	seq := binary.LittleEndian.Uint32(blob[256:260])
	return &Channel{Tx: tx, Rx: rx, Seq: seq, CID: cid}, nil
}

// ServerWithSeq runs the server side of the handshake like Server, but invokes seqFor(cid, referral) only AFTER
// verifying the client's HMAC proof so an unauthenticated peer never triggers an upstream connection, and signs the
// outgoing state blob with the sequence number seqFor returns (preserving upstream session identity through a proxy).
func (h *Handshaker) ServerWithSeq(conn Conn, keys KeySource, seqFor func(cid uint64, referral Keys) (uint32, error)) (ch *Channel, err error) {
	if d, ok := conn.(interface{ SetDeadline(time.Time) error }); ok && h.Timeout > 0 {
		if err := d.SetDeadline(time.Now().Add(h.Timeout)); err != nil {
			return nil, err
		}
		defer func() {
			if clear := d.SetDeadline(time.Time{}); clear != nil && err == nil {
				ch, err = nil, clear
			}
		}()
	}
	if err := h.greet(conn); err != nil {
		return nil, err
	}
	cid, clientNonce, err := h.readHello(conn)
	if err != nil {
		return nil, err
	}
	referral, refused := keys(cid)
	if refused != nil {
		referral = decoyKeys
	}
	if weak := referral.check(); weak != nil && refused == nil && !h.weakKeys {
		refused = weak
	}
	serverNonce, err := h.challenge(conn)
	if err != nil {
		return nil, err
	}
	proof, err := h.readValue(conn)
	if err != nil {
		return nil, err
	}
	schedule := referral.Derive(clientNonce, serverNonce)
	proved := hmac.Equal(proof, schedule.ClientProof)
	if refused != nil {
		return nil, fmt.Errorf("%w %d: %w", ErrNoKeys, cid, refused)
	}
	if !proved {
		return nil, ErrBadProof
	}

	seq, err := seqFor(cid, referral)
	if err != nil {
		return nil, err
	}
	tx, err := jamcipher.New(schedule.ServerToClient)
	if err != nil {
		return nil, err
	}
	rx, err := jamcipher.New(schedule.ClientToServer)
	if err != nil {
		return nil, err
	}
	local := h.Address
	if !local.IsValid() {
		local, err = netip.ParseAddrPort(conn.LocalAddr().String())
	}
	if err != nil || !local.Addr().Is4() || local.Port() == 0 {
		return nil, fmt.Errorf("%w: %s", ErrAddress, local)
	}
	key := h.BlobKey
	if len(key) == 0 {
		key = DefaultStateBlobKey()
	}
	blob, err := BuildStateBlobWithKey(key, seq, local.Addr().As4(), local.Port())
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(append([]byte(nil), schedule.ServerProof...), tx.Crypt(blob)...)); err != nil {
		return nil, err
	}
	return &Channel{Tx: tx, Rx: rx, Seq: seq, CID: cid}, nil
}
