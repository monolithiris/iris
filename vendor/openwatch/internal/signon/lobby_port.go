// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// Lobby discovery returns only the port of the lobby on the same host as sign-in.
const kindLobbyPort = 7

func (s *Server) writeLobbyPort(conn net.Conn) {
	if s.cfg.LobbyPort == 0 {
		return
	}
	reply := [len(magic) + 1 + 2]byte{}
	copy(reply[:], magic)
	reply[len(magic)] = kindLobbyPort
	binary.BigEndian.PutUint16(reply[len(magic)+1:], s.cfg.LobbyPort)
	_, _ = conn.Write(reply[:])
}

// DiscoverLobby asks sign-in where the lobby listens without opening an account session.
func DiscoverLobby(ctx context.Context, address string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", address)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return "", err
	}
	if _, err := io.WriteString(conn, magic+string(byte(kindLobbyPort))); err != nil {
		return "", err
	}
	var reply [len(magic) + 1 + 2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return "", err
	}
	port := binary.BigEndian.Uint16(reply[len(magic)+1:])
	if string(reply[:len(magic)]) != magic || reply[len(magic)] != kindLobbyPort || port == 0 {
		return "", fmt.Errorf("%w: lobby port reply", errProtocol)
	}
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port))), nil
}
