// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamhandshake

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"io"
	"math"
	"net"
	"time"
)

// LobbyStatusHello marks an unauthenticated status request on the lobby listener.
const LobbyStatusHello = "OWLP1"

const (
	lobbyStatusReply     = "OWLR1"
	lobbyStatusNonceSize = 12
	// LobbyStatusTimeout bounds one request to the lobby.
	LobbyStatusTimeout = 2 * time.Second
)

// LobbyStatus is valid when GetLobbyStatus returns no error. Older lobbies only report latency.
type LobbyStatus struct {
	Connected  bool
	Latency    time.Duration
	Players    int
	HasPlayers bool
}

// ReplyLobbyStatus answers a public status request with its nonce and the current player count.
func ReplyLobbyStatus(conn io.ReadWriter, players func() int) error {
	var request [len(LobbyStatusHello) + lobbyStatusNonceSize]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		return err
	}
	if string(request[:len(LobbyStatusHello)]) != LobbyStatusHello {
		return ErrBadHello
	}
	var reply [len(lobbyStatusReply) + lobbyStatusNonceSize + 4]byte
	copy(reply[:], lobbyStatusReply)
	copy(reply[len(lobbyStatusReply):], request[len(LobbyStatusHello):])
	binary.BigEndian.PutUint32(reply[len(reply)-4:], uint32(min(max(players(), 0), math.MaxInt32)))
	_, err := conn.Write(reply[:])
	return err
}

// GetLobbyStatus measures request-to-reply latency on the actual lobby connection.
// A stock hello proves a legacy lobby replied, but does not supply a player count.
func GetLobbyStatus(ctx context.Context, address string) (LobbyStatus, error) {
	var request [len(LobbyStatusHello) + lobbyStatusNonceSize]byte
	copy(request[:], LobbyStatusHello)
	rand.Read(request[len(LobbyStatusHello):])
	var reply [len(lobbyStatusReply) + lobbyStatusNonceSize + 4]byte
	status, err := lobbyRoundTrip(ctx, address, request[:], reply[:])
	if err == nil && string(reply[:len(lobbyStatusReply)]) == lobbyStatusReply &&
		bytes.Equal(reply[len(lobbyStatusReply):len(reply)-4], request[len(LobbyStatusHello):]) {
		players := binary.BigEndian.Uint32(reply[len(reply)-4:])
		if players <= math.MaxInt32 {
			status.Players, status.HasPlayers = int(players), true
			return status, nil
		}
	}
	if !status.Connected {
		return status, err
	}
	hello := make([]byte, len(helloServer))
	legacy, err := lobbyRoundTrip(ctx, address, helloClient, hello)
	if err == nil && bytes.Equal(hello, helloServer) {
		return legacy, nil
	}
	if err == nil {
		err = ErrBadHello
	}
	return LobbyStatus{Connected: true}, err
}

func lobbyRoundTrip(ctx context.Context, address string, request, reply []byte) (LobbyStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, LobbyStatusTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", address)
	if err != nil {
		return LobbyStatus{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	status := LobbyStatus{Connected: true}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return status, err
	}
	start := time.Now()
	n, err := conn.Write(request)
	if err != nil {
		return status, err
	}
	if n != len(request) {
		return status, io.ErrShortWrite
	}
	if _, err := io.ReadFull(conn, reply); err != nil {
		return status, err
	}
	status.Latency = time.Since(start)
	return status, nil
}
