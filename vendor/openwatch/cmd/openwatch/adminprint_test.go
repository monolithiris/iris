// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResultsAreWrittenForAPerson(t *testing.T) {
	for _, c := range []struct {
		act, reply string
		lines      []string // of the text, each of them whole
	}{
		{"account.say", `"said"`, []string{"said"}},
		{"arcade.set", `{"slot":2,"message":"slot 2 shows X","warning":"no match","note":"no new login"}`, []string{"slot 2 shows X", "warning: no match", "no new login"}},
		// Several maps have no key map, so nothing but the message tells what was done.
		{"card.maps", `{"card":"0x1","maps":["0x2","0x3"],"on":false,"message":"Quick Play: 2 maps switched off"}`, []string{"Quick Play: 2 maps switched off"}},
		{"changes", `{"forced_map":{"map":"0x2","name":"Hanamura","cannot_play":[{"card":"0x9","name":"Busan"}]},"players_to_start":4,
			"settings":[{"name":"OW174_X","value":"on"}],"cards":[{"card":"0x1","name":"Quick Play","players_to_start":0,"fill_running":false,"pairs_changed":true}],
			"arcade":[{"slot":2},{"slot":3,"group":"0x5","name":"Mayhem"}],"competitive_season":5,"login_limit":0}`,
			[]string{"players that start a match: 4", "forced map: Hanamura (0x2)", "setting OW174_X = on", "Arcade slot 2 shows nothing", "Arcade slot 3 shows Mayhem (0x5)",
				"competitive season 5", "login limit: none"}},
		{"match", `{"players_to_start":0,"cards":[{"card":"0x1","name":"Quick Play","players_to_start":1,"fill_running":true}]}`,
			[]string{"players that start a match: 0, which means full teams", "  0x1  Quick Play: players to start 1; joining running matches on"}},
		{"card", `{"card":{"card":"0x1","name":"Quick Play","pairs_on":1,"pairs":2},"pairs":[{"map":"0x2","map_name":"Busan","mode":"0x3","mode_name":"Control","on":true},
			{"map":"0x4","map_name":"Paris","mode":"0x5","mode_name":"Assault","on":false,"why":"no spawns"}]}`,
			[]string{"0x1  Quick Play: 1 of 2 pairs of a map and a mode are on", "  on   Busan (0x2)  Control (0x3)", "  off  Paris (0x4)  Assault (0x5)  cannot be played: no spawns"}},
		{"card", `{"cards":[{"card":"0x1","name":"Quick Play","pairs_on":1,"pairs":2},{"card":"0x2","name":"","pairs_on":0,"pairs":0}]}`,
			[]string{"0x1  Quick Play: 1 of 2 pairs of a map and a mode are on", "0x2  (no name): 0 of 0 pairs of a map and a mode are on"}},
		{"season", `{"season":{"season":5,"card":{"card":"0x1","name":{"id":"0x7","text":"Season 5"}},"plays":false,"plays_why":"no map"},"default":32,"install":"no game",
			"choices":[{"season":5,"name":"Season 5","record":"data","current":true},{"season":33,"name":"","record":"none","current":false}]}`,
			[]string{"competitive season 5 runs: card 0x1, Season 5 (the default is season 32)", "no match can be made for it: no map", "the game install could not be read: no game"}},
		{"arcade", `{"account":"template","event":"off","slots":[{"slot":1,"cards":[],"why":"operator","own":{"card":"0x5","name":"Mayhem"},"plays":false},
			{"slot":2,"group":"0x6","name":"Yeti","cards":[{},{}],"why":"event","event":"winter","plays":false,"plays_why":"no map"}],
			"candidates":[{"name":"Yeti","source":"event:winter","cards":["a","b"],"available":true,"slot":2},{"name":"Bot","source":"event:x","cards":["a"],"available":false,"why":"not installed"},
			{"name":"Lone","source":"card","cards":["a"],"available":true}]}`,
			[]string{"  1  nothing  [operator]  the game itself would show Mayhem", "  2  Yeti (cards: 2)  [event winter]  no match can be made: no map",
				"  Yeti  [event:winter]  cards: 2  in slot 2", "  Bot  [event:x]  cards: 1  not available: not installed",
				"and 1 single cards: openwatch admin card lists them, and arcade --fields all prints everything"}},
		{"acts", `{"acts":[{"name":"match.set","about":"numbers","audited":true,"args":[{"name":"card","optional":true},{"name":"players"}]},{"name":"match","about":"the numbers","args":[]}]}`,
			[]string{"* match.set [card] players", "      numbers", "  match"}},
		{"items", `{"account":"Ana","total":2,"owned":1,"groups":[{"name":"Mei","kinds":[{"kind":"skin","items":[{"guid":"0x1","name":"Blue","rarity":"Rare","owned":true},
			{"guid":"0x2","name":"Red","rarity":"Epic","owned":false}]}]}],"names_error":"no game"}`,
			[]string{"Mei", "  skin", "    0x1  Rare       Blue  (owned)", "    0x2  Epic       Red", "2 items, Ana owns 1 of them"}},
		{"log.tail", `{"lines":[{"time":"12:00:00","level":"warn","text":"no disk"},{"time":"","level":"info","text":"at x"}]}`, []string{"12:00:00 ! no disk", "at x"}},
		{"maps", `{"maps":[{"guid":"0x1","name":"Paris"}]}`, []string{"0x1  Paris"}},
	} {
		text, ok := formatReply(c.act, json.RawMessage(c.reply))
		if !ok {
			t.Errorf("%s: not written", c.act)
			continue
		}
		for _, line := range c.lines {
			if !strings.Contains("\n"+text+"\n", "\n"+line+"\n") {
				t.Errorf("%s: no line %q in\n%s", c.act, line, text)
			}
		}
	}
	text, _ := formatReply("changes", json.RawMessage(`{"forced_map":null,"players_to_start":0,"settings":[],"cards":[],"arcade":[],"competitive_season":0,"login_limit":null}`))
	if text != "players that start a match: 0, which means full teams" {
		t.Errorf("nothing changed: %q", text)
	}
}

// The test tools parse these; and who asks for fields gets them all.
func TestSomeResultsStayJSON(t *testing.T) {
	for _, words := range [][]string{{"admin", "players"}, {"admin", "bots"}, {"admin", "snapshot", "1-1"}, {"admin", "card", "--fields", "modes"}, {"account", "list"}} {
		atServer(t, `{"cards":[{"card":"0x1"}],"entities":[]}`, nil)
		got := runWith("", words...)
		if got.code != 0 || !json.Valid([]byte(got.out)) || !strings.Contains(got.out, "\n  \"cards\"") {
			t.Errorf("%q: %+v", words, got)
		}
	}
	atServer(t, "no JSON at all", nil)
	if got := runWith("", "admin", "info"); got.out != "no JSON at all\n" {
		t.Errorf("a text that is no JSON: %+v", got)
	}
}
