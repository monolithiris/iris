// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/admin"
	"openwatch/internal/bnet"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/logx"
	"openwatch/internal/signin"
	"openwatch/internal/srp"
	"openwatch/internal/testutil"
)

// Catches: a damaged aim book lost instead of put aside, or the book unusable after it.
func TestADamagedAimBookIsPutAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aim.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	book := openAimBook(path, logx.New(io.Discard))
	if kept, err := os.ReadFile(path + ".bad"); err != nil || string(kept) != "{" {
		t.Errorf("the damaged book: %q, %v", kept, err)
	}
	if _, err := book.Add("m", []aimstat.Summary{{Player: "Alpha"}}, time.Now()); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

// Catches: a suspect no admin hears of, a player who is no admin told of one, a banned player named again, an account banned by the score.
func TestOnlyAdminsHearOfASuspect(t *testing.T) {
	srv := signUpServer(t)
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}, lobby.Settings{})
	srv.lobby, srv.log = h.Server, h.Log
	srv.aim = openAimBook(filepath.Join(t.TempDir(), "aim.json"), h.Log)
	v, err := srp.NewVerifier(rand.Reader, "x", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	store := srv.security.passwords
	for _, name := range []string{"Alpha", "Bravo", "Echo", "Delta"} {
		if err := store.SetVerifier(name, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(store.SetAdmin("Alpha", true), store.SetBanned("Delta", true, "")); err != nil {
		t.Fatal(err)
	}
	boss, player := h.Login("Alpha"), h.Login("Bravo")
	testutil.WaitFor(t, "both logged in", func() bool { return h.Server.InLobby("Alpha") && h.Server.InLobby("Bravo") })
	cheat := func(name string) aimstat.Summary {
		return aimstat.Summary{Player: name, Flicks: 60, Snaps: 30, Reactions: 40, FastReaction: 20, Presses: 200, PressesOn: 60, PressesFirst: 50}
	}
	srv.reportAim("m", []aimstat.Summary{cheat("Delta"), cheat("Echo")})
	got := jamcodec.StringAt(boss.Expect(0x5F8C3ADD, lobby.NoticeMessage).Value, "+0x78")
	if !strings.HasPrefix(got, "Anti-cheat: Echo aims like a cheat (matches: 1): 50% of flicks") {
		t.Errorf("the admin reads %q", got)
	}
	for who, c := range map[string]*lobbytest.Client{"the admin, again,": boss, "a player": player} {
		for _, m := range c.Collect(100 * time.Millisecond) {
			if m.CRC == 0x5F8C3ADD && m.ID == lobby.NoticeMessage {
				t.Errorf("%s was told: %v", who, m.Value)
			}
		}
	}
	if store.Banned("Echo") {
		t.Error("the score banned an account")
	}
	var listeners [3]net.Listener
	for i := range listeners {
		if listeners[i], err = net.Listen("tcp4", net.JoinHostPort(Loopback, "0")); err != nil {
			t.Fatal(err)
		}
	}
	srv.store = signin.New(signin.Config{})
	srv.emulator, err = bnet.Start(t.Context(), bnet.Config{RPC: rpc.Config{
		LobbyPort: 13724, Store: srv.store, Identify: func(rpc.Peer) (string, error) { return "", nil },
		Profile: func(string) (rpc.Profile, error) { return rpc.Profile{}, nil },
	}}, listeners[0], listeners[1])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	acts := admin.NewServer(admin.Config{Dir: dir})
	srv.registerActs(acts)
	if _, err := acts.Start(t.Context(), listeners[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Call(dir, "account.delete", map[string]string{"name": "Echo"}); err != nil {
		t.Fatal(err)
	}
	for _, s := range srv.aim.Suspects() {
		if s.Name == "Echo" {
			t.Error("the deleted account's sums wait for the next player of the name")
		}
	}
}

func TestIsStoredIntegrityDetectionExemptsBenignSelfTests(t *testing.T) {
	for name, raw := range map[string]string{
		"selfTest-flag": `{"check":115,"code":0,"selfTest":true}`,
		"check115-0":    `{"check":115,"code":0}`,
		"check115-2":    `{"check":115,"code":2}`,
	} {
		if isStoredIntegrityDetection(38202, "integrityCheck", json.RawMessage(raw)) {
			t.Fatalf("%s was falsely classified as a stored detection", name)
		}
	}
	for name, raw := range map[string]string{
		"check4-hit": `{"check":4,"code":1}`,
		"check115-1": `{"check":115,"code":1}`,
	} {
		if !isStoredIntegrityDetection(38202, "integrityCheck", json.RawMessage(raw)) {
			t.Fatalf("%s was NOT classified as a stored detection", name)
		}
	}
}
