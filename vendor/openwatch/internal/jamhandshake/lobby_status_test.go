// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamhandshake

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestLobbyStatusMeasuresValidatedReply(t *testing.T) {
	t.Parallel()
	endpoint := statusEndpoint(t, func(conn net.Conn) {
		request := make([]byte, len(LobbyStatusHello)+12)
		if _, err := io.ReadFull(conn, request); err != nil {
			t.Error(err)
			return
		}
		// The TCP socket is already connected. Only the application's reply is delayed.
		time.Sleep(40 * time.Millisecond)
		answer := append([]byte("OWLR1"), request[len(LobbyStatusHello):]...)
		_, _ = conn.Write(binary.BigEndian.AppendUint32(answer, 4))
	}, nil)
	status, err := GetLobbyStatus(context.Background(), endpoint)
	if err != nil || !status.HasPlayers || status.Players != 4 || status.Latency < 35*time.Millisecond {
		t.Fatalf("status = %+v, %v, want four players and the reply delay", status, err)
	}
}

func TestLobbyStatusRejectsWrongNonceAndUnverifiedFallback(t *testing.T) {
	t.Parallel()
	endpoint := statusEndpoint(t, func(conn net.Conn) {
		request := make([]byte, len(LobbyStatusHello)+12)
		if _, err := io.ReadFull(conn, request); err != nil {
			t.Error(err)
			return
		}
		nonce := request[len(LobbyStatusHello):]
		nonce[0] ^= 1
		answer := append([]byte("OWLR1"), nonce...)
		_, _ = conn.Write(binary.BigEndian.AppendUint32(answer, 99))
	}, func(conn net.Conn) {
		payload := make([]byte, len(helloClient))
		_, _ = io.ReadFull(conn, payload)
		_, _ = conn.Write(payload) // An echo server cannot prove it is a lobby.
	})
	status, err := GetLobbyStatus(context.Background(), endpoint)
	if err == nil || !status.Connected || status.HasPlayers || status.Latency != 0 {
		t.Fatalf("unverified status must not have a ping or count: %+v, %v", status, err)
	}
}

func TestLegacyLobbyShowsOnlyVerifiedPing(t *testing.T) {
	t.Parallel()
	endpoint := statusEndpoint(t, func(conn net.Conn) {
		request := make([]byte, len(LobbyStatusHello)+12)
		_, _ = io.ReadFull(conn, request)
	}, func(conn net.Conn) {
		payload := make([]byte, len(helloClient))
		if _, err := io.ReadFull(conn, payload); err != nil || !bytes.Equal(payload, helloClient) {
			t.Errorf("hello = %q, %v", payload, err)
			return
		}
		time.Sleep(40 * time.Millisecond)
		_, _ = conn.Write(helloServer)
	})
	status, err := GetLobbyStatus(context.Background(), endpoint)
	if err != nil || !status.Connected || status.HasPlayers || status.Latency < 35*time.Millisecond {
		t.Fatalf("legacy status = %+v, %v, want verified ping only", status, err)
	}
}

func statusEndpoint(t *testing.T, first, second func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, reply := range []func(net.Conn){first, second} {
			if reply == nil {
				return
			}
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			reply(conn)
			conn.Close()
		}
	}()
	t.Cleanup(func() { l.Close(); <-done })
	return l.Addr().String()
}

// Cancelling a refresh must close a request waiting on an unresponsive lobby.
func TestPendingLobbyStatusCanBeCancelled(t *testing.T) {
	t.Parallel()
	requested := make(chan struct{})
	released := make(chan struct{})
	endpoint := statusEndpoint(t, func(conn net.Conn) {
		defer close(released)
		var request [len(LobbyStatusHello) + lobbyStatusNonceSize]byte
		if _, err := io.ReadFull(conn, request[:]); err != nil {
			t.Error(err)
			return
		}
		close(requested)
		var byteAfterRequest [1]byte
		_, _ = conn.Read(byteAfterRequest[:])
	}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := GetLobbyStatus(ctx, endpoint); done <- err }()
	select {
	case <-requested:
	case <-time.After(time.Second):
		t.Fatal("lobby did not receive request")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled status returned a reply")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled lobby request did not end")
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("cancelled lobby request kept its socket open")
	}
}
