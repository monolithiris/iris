// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"crypto/rand"
	"path/filepath"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/passwords"
	"openwatch/internal/srp"
)

// The act account.admin puts a connected account in the Staff room at once, and takes it out at once.
func TestTheAdminActOpensAndClosesTheStaffRoom(t *testing.T) {
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}, lobby.Settings{})
	store, err := passwords.Open(filepath.Join(t.TempDir(), "passwords"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := srp.NewVerifier(rand.Reader, "Alpha", []byte("password"), store.Iterations())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetVerifier("Alpha", verifier); err != nil {
		t.Fatal(err)
	}
	h.Server.ChatCommands = func(a *accounts.Account) bool { return store.Admin(a.Name) }
	acts := admin.NewServer(admin.Config{})
	(&Server{lobby: h.Server, security: &security{passwords: store}}).registerActs(acts)
	alpha := h.Login("Alpha")
	alpha.Expect(jamgroups.ChatIn, 20402) // General
	for _, c := range []struct {
		on string
		id uint32
	}{{"true", 20402}, {"false", 20404}} {
		if reply := acts.Do(t.Context(), "admin", "account.admin", map[string]string{"name": "Alpha", "on": c.on}); reply.Error != "" {
			t.Fatalf("on=%s: %s", c.on, reply.Error)
		}
		got := alpha.Expect(jamgroups.ChatIn, c.id).Value
		if !h.Server.Social.IsStaffChannel(jamcodec.MessageAt(got, "+0x78")) {
			t.Errorf("on=%s: %d of %v, want the Staff room", c.on, c.id, got)
		}
	}
	if reply := acts.Do(t.Context(), "admin", "account.admin", map[string]string{"name": "Nobody", "on": "true"}); reply.Error == "" {
		t.Error("an account nobody has was made an admin")
	}
}
