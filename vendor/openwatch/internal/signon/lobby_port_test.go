// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"net"
	"testing"
)

func TestSignOnAdvertisesNonDefaultLobbyPortWithoutLogin(t *testing.T) {
	t.Parallel()
	server, err := NewServer(Config{
		Records:   &testSignUps{},
		Welcome:   func(string, string) Welcome { t.Error("discovery triggered sign-in"); return Welcome{} },
		Channel:   func(string, *Channel) { t.Error("discovery opened a channel") },
		LobbyPort: 14605,
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, listener) }()
	defer func() { cancel(); <-done }()
	address, err := DiscoverLobby(ctx, listener.Addr().String())
	if err != nil || address != "127.0.0.1:14605" {
		t.Fatalf("lobby address = %q, %v", address, err)
	}
}
