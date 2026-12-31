// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/passwords"
	"openwatch/internal/testutil"
)

// An admin's .theme gives the event to the players in the lobby first (38900), then to every saved account, and to the accounts
// made later. An account that cannot be opened stops the act where the players already have it.
//
// Catches: a player whose name comes late in a long list of accounts waiting for all of them, a connected client left with the old
// event until its next login, and an account made later without the event.
func TestTheThemeReachesTheConnectedPlayersTheSavedAndTheNewAccounts(t *testing.T) {
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}, lobby.Settings{})
	store, err := passwords.Open(filepath.Join(t.TempDir(), "passwords.json"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{lobby: h.Server, security: &security{passwords: store}, admin: admin.NewServer(admin.Config{})}
	srv.registerEventActs(srv.admin)
	h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	h.Server.AdminAct = srv.chatAct
	profiles := filepath.Join(h.Dir, "profiles")
	if err := accounts.Default().Save(filepath.Join(profiles, "Saved.json")); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(profiles, "Broken.json") // a folder: no profile can be read or made there
	if err := os.Mkdir(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	zoe, zulu := h.Login("Zoe"), h.Login("Zulu")
	for _, name := range []string{"Zoe", "Zulu"} {
		testutil.WaitFor(t, name+" logged in", func() bool {
			s := h.Server.SessionOf(accounts.ID(name))
			return s != nil && s.LoggedIn()
		})
	}
	zoe.Flush()
	zulu.Flush()
	theme := func(text string, celebration uint64) (reply string) {
		t.Helper()
		zoe.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": text, "+0xB8": 0})
		for _, c := range []*lobbytest.Client{zoe, zulu} {
			records := jamcodec.ListAt(c.Expect(jamgroups.Events, 38900).Value, "+0x78")
			if celebration == 0 && len(records) != 0 || celebration != 0 && (len(records) != 1 ||
				jamcodec.UintAt(records[0].(jamcodec.Message), "+0x40") != guidname.TypeCelebration|celebration) {
				t.Errorf("%s: the client is sent the events %v, want celebration %X", text, records, celebration)
			}
		}
		return jamcodec.StringAt(zoe.Expect(jamgroups.ChatIn, 20400).Value, "+0x100")
	}
	eventsOf := func(name string) []string {
		t.Helper()
		h.Server.LockState()
		defer h.Server.UnlockState()
		account, err := h.Registry.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		return account.Profile.Events
	}
	if reply := theme(".theme halloween", 0xFB); !strings.HasPrefix(reply, `Server: The event was not set for everyone: the account "Broken"`) {
		t.Errorf("with an account that cannot be opened: %q", reply)
	}
	if got := eventsOf("Later"); !slices.Equal(got, []string{"halloween"}) {
		t.Errorf("an account made later has the events %v", got)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	eventsOf("Fresh") // a new account has the folder listed again
	if reply := theme(".theme Lunar", 0x105); reply != "Server: The event of everyone is lunar now." {
		t.Errorf("the reply is %q", reply)
	}
	for _, name := range []string{"Saved", "Later", "Zoe", "Zulu", "Newer"} {
		if got := eventsOf(name); !slices.Equal(got, []string{"lunar"}) {
			t.Errorf("%s has the events %v, want lunar", name, got)
		}
	}
	theme(".theme off", 0)
	if got := eventsOf("Newest"); len(got) != 0 {
		t.Errorf("an account made after .theme off has the events %v", got)
	}
}
