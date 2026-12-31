// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package fakeclient_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/fakeclient"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

func newLobby(t *testing.T) *lobbytest.Harness {
	t.Helper()
	data := lobbytest.FindData(t)
	maps, err := catalog.LoadGameMaps(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	return lobbytest.New(t, data, func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), maps, rules, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	})
}

// The fake client signs in, does the handshake with its sign-in's keys, logs in, reaches the state after the
// login and decodes every reply of the lobby.
// Catches: replies outside the client's schemas, with which the real game never gets past its login; no end-to-end test
// reads the lobby's messages.
func TestTheFakeClientDecodesEveryReplyOfTheLobby(t *testing.T) {
	h := newLobby(t)
	schemas, err := fakeclient.LoadSchemas(lobbytest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	signIn, err := h.SignIn("Smoke")
	if err != nil {
		t.Fatal(err)
	}
	// lunar has every optional part of an event (resource key, reward item, loot box), so the login decodes its record
	// (38900), its greeting (38901) and its cards too.
	account, err := h.Registry.Get("Smoke")
	if err != nil {
		t.Fatal(err)
	}
	account.Profile.Events = []string{"lunar"}
	if err := account.Save(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	summary, err := fakeclient.Run(fakeclient.Options{Addr: h.Addr, SignIn: signIn, Schemas: schemas}, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if summary.Bad() || !summary.LoggedIn || summary.LoginOK < 40 || summary.ReplyOK < 5 {
		t.Fatalf("logged in %v, login %d ok %d bad, replies %d ok %d bad\n%s", summary.LoggedIn, summary.LoginOK,
			summary.LoginBad, summary.ReplyOK, summary.ReplyBad, out.String())
	}
	smoke, err := h.Registry.Get("Smoke")
	if err != nil || summary.Account != smoke.ID {
		t.Fatalf("the hello named account %#x, the sign-in's is %#x (%v)", summary.Account, smoke.ID, err)
	}
	if !strings.Contains(out.String(), "login frames:") {
		t.Fatal("no summary line")
	}
}
