// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/signin"
)

// testdata/bnet.json holds the base's vectors: each case a connection's request frames and the frames its server
// answered, for its test player and clock, and the hashes of the service names. They are the base emulator's output,
// not a capture of the real service. The Connect answers carry server_time in microseconds, where the base sent milliseconds.
type baseVectors struct {
	Hashes map[string]uint32 `json:"hashes"`
	FNV    map[string]uint32 `json:"fnv"`
	Clock  struct {
		ServerTimeMS int64  `json:"server_time_ms"`
		Uptime       uint32 `json:"uptime"`
	} `json:"clock"`
	Cases []struct {
		Name   string   `json:"name"`
		Frames []string `json:"frames"`
		Sent   []string `json:"sent"`
	} `json:"cases"`
}

// drawn gives a sign-in the values the base's emulator used for every sign-in: its connection id, four zero
// keys, and its session key of the account.
func drawn(sessionKey []byte) *bytes.Reader {
	b := binary.LittleEndian.AppendUint64(nil, 379775058)
	b = append(b, make([]byte, 4*64)...)
	return bytes.NewReader(append(b, sessionKey...))
}

// recordedSessionKey is the session key in the logon result the vectors record.
func recordedSessionKey(t *testing.T, v baseVectors) []byte {
	t.Helper()
	for _, c := range v.Cases {
		if c.Name != "logon without connect" {
			continue
		}
		raw, _ := hex.DecodeString(c.Sent[1])
		_, body, err := protocol.DecodeFrame(raw)
		if err != nil {
			t.Fatal(err)
		}
		_, result, err := protocol.ReadLogonResult(body)
		if err != nil || len(result.SessionKey) != signin.SessionKeySize {
			t.Fatalf("the recorded logon result: %v", err)
		}
		return result.SessionKey
	}
	t.Fatal("no recorded logon")
	return nil
}

// dispatchOnly runs requests through one connection without a socket, as the base's tests do.
func dispatchOnly(t *testing.T, v baseVectors, frames []string) []string {
	t.Helper()
	cfg := Config{
		LobbyPort: 12357,
		JoinHost:  func(Peer) string { return "192.168.1.20" },
		Store:     signin.New(signin.Config{Rand: drawn(recordedSessionKey(t, v))}),
		Identify:  func(Peer) (string, error) { return "Researcher", nil },
		Profile: func(string) (Profile, error) {
			return Profile{AccountID: 0x15FF2EDE, GameAccountID: 0x1EF42EDE, BattleTag: "Researcher#1214"}, nil
		},
		Log:    &recordLog{},
		Now:    func() time.Time { return time.UnixMilli(v.Clock.ServerTimeMS) },
		Uptime: func() uint32 { return v.Clock.Uptime },
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	c := s.newConn(Peer{}, func(b []byte) error { sent = append(sent, hex.EncodeToString(b)); return nil })
	for _, f := range frames {
		raw, err := hex.DecodeString(f)
		if err != nil {
			t.Fatal(err)
		}
		s.dispatch(c, raw)
	}
	return sent
}

func TestTheBasesVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/bnet.json")
	if err != nil {
		t.Fatal(err)
	}
	var v baseVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Cases) != 12 {
		t.Fatalf("%d cases", len(v.Cases))
	}
	hashes := map[string]uint32{
		"CONNECTION_HASH": protocol.ConnectionService, "AUTH_SERVER_HASH": protocol.AuthenticationServer,
		"ACCOUNT_HASH": protocol.AccountService, "GAME_UTILITIES_HASH": protocol.GameUtilities,
		"AUTH_CLIENT_HASH": protocol.AuthenticationClient, "CHALLENGE_NOTIFY_HASH": protocol.ChallengeNotify,
		"ACCOUNT_NOTIFY_HASH": protocol.AccountNotify,
	}
	if len(v.Hashes) != len(hashes) {
		t.Errorf("%d hashes", len(v.Hashes))
	}
	for name, want := range v.Hashes {
		if hashes[name] != want {
			t.Errorf("%s = %08x, want %08x", name, hashes[name], want)
		}
	}
	for text, want := range v.FNV {
		if got := protocol.FNV1a32(text); got != want {
			t.Errorf("FNV1a32(%q) = %08x, want %08x", text, got, want)
		}
	}
	byName := map[string][]string{}
	for _, c := range v.Cases {
		byName[c.Name] = c.Frames
		got := dispatchOnly(t, v, c.Frames)
		want := c.Sent
		if c.Name == "process task" {
			// The base answers a referral asked for before any logon; this server issues keys to a sign-in only.
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: sent\n%s\nwant\n%s", c.Name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	// After a logon, the referral is the recorded one byte for byte.
	logon, task := byName["logon without connect"], byName["process task"]
	got := dispatchOnly(t, v, append(slices.Clone(logon), task...))
	var want []string
	for _, c := range v.Cases {
		if c.Name == "logon without connect" || c.Name == "process task" {
			want = append(want, c.Sent...)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("a logon then the referral: sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
