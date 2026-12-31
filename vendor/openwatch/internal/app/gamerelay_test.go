// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"
	"io"
	"testing"

	"openwatch/internal/logx"
	"openwatch/internal/switches"
)

// The games of remote players are spread over the hosts the operator names, each account always on the same one; a game that
// dialed this PC, its network or an SSH tunnel's loopback stays on what it dialed (#709).
func TestGamesAreSpreadOverTheNamedRelays(t *testing.T) {
	const dialed, a, b = "203.0.113.7", "198.51.100.1", "198.51.100.2"
	count := map[string]int{}
	for i := range 3000 {
		name := fmt.Sprintf("Player%d", i)
		host := gameHost(a+", "+b+" "+b+",dialed", name, dialed)
		if again := gameHost(a+", "+b+" "+b+",dialed", name, dialed); again != host {
			t.Fatalf("%s is on %s and then on %s", name, host, again)
		}
		count[host]++
	}
	if len(count) != 3 || count[a] < 600 || count[dialed] < 600 || count[b] < 1350 {
		t.Fatalf("3000 players over a, b twice and the dialed host: %v, want about 750, 1500 and 750", count)
	}
	for _, c := range []struct{ relays, dialed string }{
		{"", dialed}, {"relay.example.org, ::1", dialed}, // nothing usable named
		{"0.0.0.0 127.0.0.1 169.254.1.1 224.0.0.1 255.255.255.255", dialed}, // nor an address a player can send to
		{a, "127.0.0.1"}, {a, "10.77.0.2"}, {a, "192.168.1.20"}, {a, "play.example.org"}, {a, "100.64.7.7"},
	} {
		if host := gameHost(c.relays, "Player", c.dialed); host != c.dialed {
			t.Errorf("relays %q and dialed %s: the game is at %s, want where it dialed", c.relays, c.dialed, host)
		}
	}

	s := &Server{log: logx.New(io.Discard), switches: switches.New([]string{GameRelaySwitch})}
	if err := s.switches.Set(GameRelaySwitch, a); err != nil {
		t.Fatal(err)
	}
	if w := s.relayedWelcome("Player", dialed, 13724, 13730); w.Game != a+":13730" || w.Lobby != dialed+":13724" {
		t.Errorf("the welcome names the game at %s and the lobby at %s, want the relay for the game alone", w.Game, w.Lobby)
	}
}
