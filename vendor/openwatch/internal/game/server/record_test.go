// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

type recordedMatch struct{ Match }

func (recordedMatch) Label() string        { return "a test match" }
func (recordedMatch) ID() gamehost.MatchID { return gamehost.MatchID{} }
func (recordedMatch) Ended() bool          { return true }

// Catches: a line another reader of the recordings cannot take: a field renamed, moved, or written when it is empty.
// Oracle: the format, written out here.
func TestARecordingsLines(t *testing.T) {
	root, at := t.TempDir(), time.Unix(1000, 0)
	s := New(Config{Now: func() time.Time { return at }, Record: func() string { return root }, Log: logx.New(io.Discard)})
	r, m := &runner{server: s}, recordedMatch{}
	r.match = m
	r.startRecording(m, gamehost.MapSpec{}, []gamehost.PlayerSpec{{Account: 7, Name: "one"}}, 3, []gamehost.Handoff{{Conn: 9}})
	at = at.Add(1500 * time.Millisecond)
	r.recordTicks(at, 1001.5, 1)
	r.recordCallOf(7, RecordedCall{Name: "set_remaining_time", Seconds: 5})
	r.recordIn(m, 9, []byte{0xAB, 1}, nil, at)
	r.recordIn(m, 8, []byte{2}, nil, at) // a link that is not the match's
	r.flushRecordings()
	if len(r.recordings) != 0 {
		t.Fatal("the recording of an ended match is still open")
	}
	lines := func(name string) []string {
		found, _ := filepath.Glob(filepath.Join(root, "*-a-test-match", name))
		if len(found) != 1 {
			t.Fatalf("%d files %s, want one", len(found), name)
		}
		raw, err := os.ReadFile(found[0])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	}
	match, player := lines("match.replay.jsonl"), lines("player-7-9.replay.jsonl")
	if len(match) != 5 || len(player) != 2 {
		t.Fatalf("%d lines of the match and %d of the player, want 5 and 2:\n%s\n%s", len(match), len(player), match, player)
	}
	const later = `"ns":1001500000000,"t":1.5,`
	for i, want := range []string{
		`{"n":1,"ns":1000000000000,"t":0,"init":{"match":`,
		`{"n":2,"ns":1000000000000,"t":0,"handoff":{"conn":9,"account":7,"name":"one","key_in":"`,
		`{"n":4,` + later + `"tick":{"number":0,"now":1001.5}}`,
		`{"n":5,` + later + `"call":{"name":"set_remaining_time","account":7,"seconds":5}}`,
		`{"n":7,` + later + `"end":"the match ended"}`,
	} {
		if !strings.HasPrefix(match[i], want) {
			t.Errorf("line %d of the match is %s, want %s", i, match[i], want)
		}
	}
	if want := fmt.Sprintf(`{"n":6,%s"hex":"ab01"}`, later); player[1] != want {
		t.Errorf("the player's datagram is %s, want %s", player[1], want)
	}
}
