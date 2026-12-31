// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/testutil"
)

// Catches: the board's lists, read once at the load, answering otherwise than reading the file's pairs at every ask did.
// Oracle: that reading (old), over the data's lists and a file with the odd cases (a null and an empty list, short and long pairs).
func TestTheListsReadAtTheLoadAnswerAsTheFilesPairs(t *testing.T) {
	old := func(l listFile, mode uint64) []Entry {
		raw, ok := l.Modes[fmt.Sprintf("0x%016X", mode)]
		if !ok {
			raw = l.Default
		}
		out := make([]Entry, 0, len(raw))
		for _, pair := range raw {
			var fields [4]uint64
			for _, i := range []int{0, 2, 3} {
				var text string
				_ = json.Unmarshal(pair[i], &text)
				fields[i], _ = strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
			}
			noMedal := strings.TrimSpace(string(pair[1])) != "0" && strings.TrimSpace(string(pair[1])) != "false"
			out = append(out, Entry{Stat: fields[0], NoMedal: noMedal, Average: fields[2], HeroAverage: fields[3]})
		}
		return out
	}
	d, err := Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(testutil.DataDir(t), statsFileName))
	if err != nil {
		t.Fatal(err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	var odd listFile
	if err := json.Unmarshal([]byte(`{"default": [["0x1F", 0], ["0x2A", true], ["x", " false "], ["0xZZ"], [7, 1, 2]], "modes": {
		"0x0000000000000001": null, "0x0000000000000002": [], "0x0000000000000003": [["0x31C", "0"], ["0x31D", false]]}}`), &odd); err != nil {
		t.Fatal(err)
	}
	type testList struct {
		raw  listFile
		pick func(uint64) []Entry
	}
	oddData := &Data{player: odd.decode()}
	all := []testList{{f.Player, d.PlayerStats}, {odd, oddData.PlayerStats}}
	for key, l := range f.Heroes {
		hero, err := statKey(key)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, testList{l, func(mode uint64) []Entry { return d.HeroStats(hero, mode) }})
	}
	for _, l := range all {
		modes := []uint64{0, 1, 2, 3, 0xFFFF}
		for key := range l.raw.Modes {
			n, _ := strconv.ParseUint(strings.TrimPrefix(key, "0x"), 16, 64)
			modes = append(modes, n)
		}
		for _, mode := range modes {
			got, want := l.pick(mode), old(l.raw, mode)
			if !slices.Equal(got, want) || (got == nil) != (want == nil) || cap(got) != cap(want) {
				t.Fatalf("mode %#x: %v (cap %d), the pairs read %v (cap %d)", mode, got, cap(got), want, cap(want))
			}
			if len(got) > 0 {
				got[0].Stat++ // the caller's own: the next answer is as before
				if again := l.pick(mode); !slices.Equal(again, want) {
					t.Fatalf("mode %#x: %v after a caller changed its answer, want %v", mode, again, want)
				}
			}
		}
	}
}

// Catches: a stat the Tab board shows in the wrong format.
// Oracle: gamestats.json of ow-private-server@0ce61e97d6; the install's own stat assets (.062) would be a stronger one.
func TestDisplayTypes(t *testing.T) {
	d, err := Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Display map[string]*int `json:"display"`
	}
	testutil.LoadJSONNumbers(t, "gamestats", &v)
	for stat, want := range v.Display {
		n, _ := strconv.ParseUint(stat[2:], 16, 64)
		got, ok := d.DisplayType(n)
		if ok != (want != nil) || (ok && got != *want) {
			t.Errorf("stat %s: %d %v, vector %v", stat, got, ok, want)
		}
	}
}
