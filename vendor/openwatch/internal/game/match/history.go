// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"openwatch/internal/gamehost"
	"openwatch/internal/version"
)

// The shared match history (hl1's design, hl12): beside reel.Views (what each viewer was told in the last reelKeep ticks) the
// match keeps the input recorder's lines of the same ticks: every human command (inputs and aim), the body poses, the hero
// picks and the test commands, each at the match tick it was taken. The <match>-inputs.jsonl file is this ring written
// through as it grows; a reel cut writes the ring's lines of the reel's own ticks as <match>-<name>-inputs.jsonl in the same
// format (the match line first), so tools/replay.py replays the very window the reel shows and a desync replay reads the
// same ticks. The kinds a later window still needs (a hero, a bot, the bots gone) stay held past the ring, newest per player.

// historyLine is one recorder line at the match tick it was taken.
type historyLine struct {
	tick   int
	fields map[string]any
	// json is the line as the recorder wrote it, nil when it wrote none: a line is never changed after it is recorded, so a cut
	// reuses these bytes and does not encode a window again at every kill cam. It is a part of a historyText.
	json []byte
}

// historyText is the size of the blocks the lines' JSON is kept in: a full match keeps some 20,000 lines, each an object of its own
// for the garbage collector otherwise.
const historyText = 64 << 10

// inputHistory is the bounded per-tick ring of recorder lines and the held lines a window starts from.
type inputHistory struct {
	keep int
	// lines are the ring's lines from head on, oldest first: the ones before head were dropped, and the kept ones move to the
	// front once the dropped are more, so a line moves one line on average, not the whole ring (reel.Recorder's ring)
	lines []historyLine
	head  int
	text  []byte        // the block being filled; what a line of it holds is never written again
	held  []historyLine // hero, bot, botsgone and every lines in order (a botsgone drops the bot lines before it)
}

// kept are the ring's lines, oldest first.
func (h *inputHistory) kept() []historyLine { return h.lines[h.head:] }

// add takes a line at tick, with its JSON when the recorder wrote it, and drops the lines older than keep ticks.
func (h *inputHistory) add(tick int, fields map[string]any, json []byte) {
	keep := h.keep
	if keep <= 0 {
		keep = reelKeep
	}
	if json != nil {
		if len(h.text)+len(json) > cap(h.text) {
			h.text = make([]byte, 0, max(historyText, len(json)))
		}
		at := len(h.text)
		h.text = append(h.text, json...)
		json = h.text[at:len(h.text):len(h.text)]
	}
	line := historyLine{tick, fields, json}
	switch fields["t"] {
	case "hero":
		h.held = h.dropHeld(func(l historyLine) bool { return l.fields["t"] == "hero" && l.fields["p"] == fields["p"] })
		h.held = append(h.held, line)
	case "bot":
		h.held = append(h.held, line)
	case "botsgone":
		h.held = h.dropHeld(func(l historyLine) bool { return l.fields["t"] == "bot" || l.fields["t"] == "botsgone" })
		h.held = append(h.held, line)
	case "every": // the send rate a window begins at
		h.held = h.dropHeld(func(l historyLine) bool { return l.fields["t"] == "every" })
		h.held = append(h.held, line)
	default:
		if json != nil {
			line.fields = nil // read of a held line alone, or to make the JSON
		}
	}
	h.lines = append(h.lines, line)
	drop := h.head
	for drop < len(h.lines) && h.lines[drop].tick <= tick-keep {
		drop++
	}
	clear(h.lines[h.head:drop])
	h.head = drop
	if h.head > len(h.lines)/2 {
		n := copy(h.lines, h.lines[h.head:])
		clear(h.lines[n:])
		h.lines, h.head = h.lines[:n], 0
	}
}

func (h *inputHistory) dropHeld(gone func(historyLine) bool) []historyLine {
	out := h.held[:0]
	for _, l := range h.held {
		if !gone(l) {
			out = append(out, l)
		}
	}
	return out
}

// window is the lines a replay of ticks from..to reads: the held lines from before from, then the ring's lines in from..to.
func (h *inputHistory) window(from, to int) []historyLine {
	var out []historyLine
	for _, l := range h.held {
		if l.tick < from {
			out = append(out, l)
		}
	}
	for _, l := range h.kept() {
		if l.tick >= from && l.tick <= to {
			out = append(out, l)
		}
	}
	return out
}

// recordingName is the match's recording file name stem.
func (m *Match) recordingName() string {
	return fmt.Sprintf("%016x%016x", uint64(m.id[0]), uint64(m.id[1]))
}

// matchLine is the recording's first line: the match, its map, mode and card, the map spec's mode name, free-for-all and
// team sizes (Factory.NewMatch's Find), its seed (decimal text: a JSON number would
// lose its low bits), the build it runs on (version.Commit), the switches set when it was made and a custom game room's
// settings (Custom, with the premade ruleset its mode names; none for any other match) and the card whose rules a match without
// one plays, and the seats the queue card or the operator gives to bots (none left out), what a replay needs to make the same match.
func (m *Match) matchLine() map[string]any {
	line := map[string]any{"t": "match", "match": m.recordingName(), "map": m.maps.Name, "map_guid": "0x" + hex(m.maps.MapGUID),
		"mode": "0x" + hex(m.maps.ModeGUID), "card": "0x" + hex(m.card), "mode_name": m.maps.ModeName,
		"free_for_all": m.maps.FreeForAll, "team_sizes": m.maps.TeamSizes, "seed": strconv.FormatUint(m.seed, 10),
		"build": version.Commit, "switches": m.switches}
	if m.custom.On {
		line["custom"] = m.custom
	}
	if m.maps.PremadeRuleset != 0 {
		line["premade_ruleset"] = "0x" + hex(m.maps.PremadeRuleset)
	}
	if m.maps.RulesCard != 0 {
		line["rules_card"] = "0x" + hex(m.maps.RulesCard)
	}
	if len(m.maps.AI) > 0 {
		ai := make([]gamehost.AITeam, len(m.maps.AI))
		for i, a := range m.maps.AI {
			ai[i] = gamehost.AITeam{Team: a.Team, Level: a.Level}
		}
		line["ai"] = ai
	}
	if m.maps.Fill {
		line["fill"] = true
	}
	if len(m.maps.Roles) > 0 {
		line["roles"] = m.maps.Roles
	}
	return line
}

// dumpHistory writes the history of ticks from..to as <InputsDir>/<match>-<name>-inputs.jsonl (replaced each time); nothing
// when the match records no inputs. The lines are taken on the tick (the JSON of the match line, which holds the match's
// switches, and of a line the recorder wrote none for, is made there); the file's bytes are put together and written off it,
// after the match's earlier dumps (historyWritten), so the last dump of a name is the file left. MEASURED 2026-11-27 21:17
// (live host, slow-tick-2 trace): the kill cam's WriteFile took most of a 52 ms tick in 20 syscalls; putting a live-sized
// window's 3.6 MB together on the tick took 0.8 ms (2026-11-29, a 13.7k-line window).
func (m *Match) dumpHistory(name string, from, to int) {
	if m.deps == nil || m.deps.InputsDir == "" || os.Getenv("OW174_INPUT_RECORD") == "off" {
		return
	}
	lines := append([]historyLine{{fields: m.matchLine()}}, m.history.window(from, to)...)
	for i, l := range lines {
		if l.json == nil {
			lines[i].json, _ = json.Marshal(l.fields) // nil when it fails: the line is left out
		}
	}
	path := filepath.Join(m.deps.InputsDir, m.recordingName()+"-"+name+"-inputs.jsonl")
	before, done := m.historyWritten, make(chan struct{})
	m.historyWritten = done
	go func() {
		defer close(done)
		size := 0
		for _, l := range lines {
			size += len(l.json) + 1
		}
		b := make([]byte, 0, size) // a recorded line's JSON is never changed (historyLine)
		for _, l := range lines {
			if l.json != nil {
				b = append(append(b, l.json...), '\n')
			}
		}
		if before != nil {
			<-before
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			m.logf("input history: %v", err)
		}
	}()
}
