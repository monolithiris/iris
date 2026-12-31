// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// Catches: map.objects, map.volumes and map.routes had no CLI words (a tester had to hand-write the act's JSON to find a flag or a
// spawn point), and the test tools' words (bot ... ally,follow, bot-teleport) must reach their acts with the arguments the admin
// usage documents.
func TestTheMapAndBotToolWordsReadTheirForms(t *testing.T) {
	for _, c := range []struct {
		command  string
		operands []string
		act      string
		args     map[string]string
	}{
		{"map-objects", []string{"0x08000000000000D4"}, "map.objects", map[string]string{"map": "0x08000000000000D4"}},
		{"map-objects", []string{"0x08000000000000D4", "0x0230000000000016"}, "map.objects", map[string]string{"map": "0x08000000000000D4", "mode": "0x0230000000000016"}},
		{"map-volumes", []string{"0x08000000000000D4"}, "map.volumes", map[string]string{"map": "0x08000000000000D4"}},
		{"map-routes", []string{"0x08000000000000D4"}, "map.routes", map[string]string{"map": "0x08000000000000D4"}},
		{"bot", []string{"blue", "Mercy", "ally,follow"}, "bot", map[string]string{"account": "blue", "hero": "Mercy", "mode": "ally,follow"}},
		{"bot-teleport", []string{"blue", "allies", "-90,3.2,-100.5"}, "bot.teleport", map[string]string{"account": "blue", "bot": "allies", "at": "-90,3.2,-100.5"}},
		{"face", []string{"blue", "104", "-30"}, "player.face", map[string]string{"account": "blue", "yaw": "104", "pitch": "-30"}},
		{"face", []string{"blue", "at", "22.2,6,-73.5"}, "player.face", map[string]string{"account": "blue", "yaw": "at", "pitch": "22.2,6,-73.5"}},
		{"notice", []string{"Server", "restarts", "in", "5", "minutes."}, "notice.all", map[string]string{"text": "Server restarts in 5 minutes."}},
	} {
		act, args, ok := adminForm(c.command, c.operands)
		if !ok || act != c.act || !maps.Equal(args, c.args) {
			t.Fatalf("%s %v: %q %v %v, want %q %v", c.command, c.operands, act, args, ok, c.act, c.args)
		}
	}
	for _, bad := range []struct {
		command  string
		operands []string
	}{{"map-objects", nil}, {"map-routes", []string{"0x08000000000000D4", "0x0230000000000016"}}, {"bot-teleport", []string{"blue", "allies"}}, {"face", []string{"blue"}}, {"notice", nil}} {
		if _, _, ok := adminForm(bad.command, bad.operands); ok {
			t.Fatalf("%s %v taken", bad.command, bad.operands)
		}
	}
}

// Catches: the map acts' JSON is tens of KB; a tester needs a line per object with a place teleport takes as it is.
func TestTheMapRepliesAreWrittenALineEach(t *testing.T) {
	objects := `{"map":"0x08000000000000D4","first_entity":1024,"objects":[{"placeable":12,"entity":"0x0000040C","kind":"spawn","label":"spawn point","position":[-90,3.2,-100.5],"rotation":[0,0,0,1],"graphs":[],"teams":[0,1],"tags":["0x1"]},{"placeable":-1,"kind":"bot","label":"Reaper","hero":"0x02E0000000000002","position":[1,2,3],"rotation":[0,0,0,1],"graphs":[],"teams":[],"tags":[]}]}`
	text, ok := formatMapReply("map.objects", json.RawMessage(objects))
	if !ok || !strings.Contains(text, "2 objects") || !strings.Contains(text, "spawn    0x0000040C   -90.00,3.20,-100.50  spawn point  teams 0,1") || !strings.Contains(text, "bot      p-1          1.00,2.00,3.00  Reaper") {
		t.Fatalf("objects:\n%s", text)
	}
	volumes := `{"map":"0x08000000000000D4","volumes":[{"placeable":40,"identifier":"0x1","amount":0,"lethal":true,"flags":[0,0],"boxes":[{"centre":[0,-20,0],"half":[50,5,50],"rotation":[0,0,0,1]}]}]}`
	if text, ok = formatMapReply("map.volumes", json.RawMessage(volumes)); !ok || !strings.Contains(text, "volume p40") || !strings.Contains(text, "lethal") || !strings.Contains(text, "centre 0.00,-20.00,0.00  half 50.00,5.00,50.00") {
		t.Fatalf("volumes:\n%s", text)
	}
	routes := `{"map":"0x08000000000000D4","routes":[{"kind":"payload","placeable":7,"points":[[0,0,0],[10,0,5]],"stops":[{"phase":1,"distance":115,"letter":"B","end":false,"placeable":9,"position":[10,0,5]}]}]}`
	if text, ok = formatMapReply("map.routes", json.RawMessage(routes)); !ok || !strings.Contains(text, "payload  p7      2 points  from 0.00,0.00,0.00 to 10.00,0.00,5.00") || !strings.Contains(text, "stop B  phase 1 at 115.0 m  10.00,0.00,5.00  p9") {
		t.Fatalf("routes:\n%s", text)
	}
	if _, ok := formatMapReply("maps", json.RawMessage(`{}`)); ok {
		t.Fatal("another act's reply was taken")
	}
}
