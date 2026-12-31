// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"testing"

	"openwatch/internal/gamehost"
)

// Catches: the bot act's mode words and place, and bot.teleport's at, must read as docs/ADMIN-PROTOCOL.md documents them
// (ally,follow for an escort that walks after the account) and refuse the rest.
func TestTheBotToolActsReadTheirArguments(t *testing.T) {
	o, err := parseBotOptions(map[string]string{"mode": "ally,follow", "place": "4,1"})
	if err != nil || o.Team != gamehost.BotSelf || !o.Follow || o.Passive || o.Place == nil || o.Place.Ahead != 4 || o.Place.Right != 1 {
		t.Fatalf("ally,follow 4,1: %+v, %v", o, err)
	}
	o, err = parseBotOptions(map[string]string{"mode": "passive", "place": "-90, 3.2, -100.5"})
	if err != nil || !o.Passive || o.Follow || o.Team != gamehost.BotEnemy || o.Place == nil || o.Place.At == nil || *o.Place.At != [3]float64{-90, 3.2, -100.5} {
		t.Fatalf("passive at: %+v, %v", o, err)
	}
	if o, err = parseBotOptions(map[string]string{}); err != nil || o != (gamehost.BotOptions{}) {
		t.Fatalf("no mode: %+v, %v", o, err)
	}
	for _, bad := range []map[string]string{{"mode": "chase"}, {"place": "1,2,3,4"}, {"place": "x"}} {
		if _, err := parseBotOptions(bad); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	at, err := parseAt("174.9,-1.2,-20.6")
	if err != nil || at != [3]float64{174.9, -1.2, -20.6} {
		t.Fatalf("at: %v, %v", at, err)
	}
	for _, bad := range []string{"", "1,2", "1,2,NaN", "a,b,c"} {
		if _, err := parseAt(bad); err == nil {
			t.Fatalf("at %q taken", bad)
		}
	}
}

// Catches: player.face must read a yaw with an optional pitch, or a point by its at argument or by the CLI's word at with the
// point as the pitch, and refuse both together, words that are not degrees and a bad point.
func TestTheFaceActReadsItsAim(t *testing.T) {
	aim, err := parseFaceAim(map[string]string{"yaw": "104", "pitch": "-30"})
	if err != nil || aim.Yaw != 104 || aim.Pitch != -30 || aim.At != nil {
		t.Fatalf("104 -30: %+v, %v", aim, err)
	}
	if aim, err = parseFaceAim(map[string]string{"yaw": "-90"}); err != nil || aim.Yaw != -90 || aim.Pitch != 0 {
		t.Fatalf("-90: %+v, %v", aim, err)
	}
	for _, args := range []map[string]string{{"yaw": "at", "pitch": "22.2,6,-73.5"}, {"at": "22.2,6,-73.5"}} {
		if aim, err = parseFaceAim(args); err != nil || aim.At == nil || *aim.At != [3]float64{22.2, 6, -73.5} {
			t.Fatalf("%v: %+v, %v", args, aim, err)
		}
	}
	for _, bad := range []map[string]string{{}, {"yaw": "north"}, {"yaw": "1", "pitch": "up"}, {"yaw": "NaN"}, {"yaw": "at", "pitch": "1,2"},
		{"yaw": "1", "at": "1,2,3"}} {
		if _, err := parseFaceAim(bad); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
}
