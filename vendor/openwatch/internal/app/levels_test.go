// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/testutil"
)

// The level of every account is set in the background: the saved ones in their files alone, the connected ones live with their level
// (24313) and card (20502), and an account made afterwards starts at it. The admin is told when it is done; a second one is refused
// meanwhile, another act is not. Catches: profiles left in memory, an act that keeps every other waiting, and a file that cannot be
// read ending the work for the rest.
func TestTheLevelOfEveryAccountIsSet(t *testing.T) {
	const saved = 60
	srv, ana, bob := actServer(t, server.Capacity{})
	srv.lobby.LockState()
	a, errAna := srv.lobby.Accounts.Get("Ana")
	b, errBob := srv.lobby.Accounts.Get("Bob")
	srv.lobby.UnlockState()
	if errAna != nil || errBob != nil {
		t.Fatal(errAna, errBob)
	}
	srv.lobby.ChatCommands = func(who *accounts.Account) bool { return who == b }
	file := func(name string) string {
		return filepath.Join(filepath.Dir(a.Path), strings.Replace(filepath.Base(a.Path), "Ana", name, 1))
	}
	name := func(i int) string { return fmt.Sprintf("Saved%d", i) }
	for i := range saved {
		p := accounts.New()
		p.PlayerName, p.Level, p.Experience, p.Credits, p.FrameGUID = name(i), 100+i, 500, 1234, 0x1
		if err := p.Save(file(name(i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file("Broken"), []byte("not a profile"), 0o644); err != nil {
		t.Fatal(err)
	}
	ana.Flush()
	bob.Flush()
	if err := srv.chatAct(b, "level.all", map[string]string{"level": "0"}); err == nil {
		t.Error("level 0 was taken")
	}
	if err := srv.chatAct(b, "level.all", map[string]string{"level": "25"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.chatAct(b, "level.all", map[string]string{"level": "30"}); err == nil {
		t.Error("a second one was taken while the first works")
	}
	if err := srv.chatAct(b, "account.kick", map[string]string{"name": "Nobody"}); err != nil {
		t.Errorf("another act meanwhile: %v", err)
	}
	testutil.WaitFor(t, "the levels", func() bool { return !srv.levelling.Load() })
	level, border := uint64(0), uint64(0)
	for _, m := range ana.Collect(500 * time.Millisecond) {
		switch {
		case m.CRC == jamgroups.ProgressionIn && m.ID == 24313:
			level = jamcodec.UintAt(m.Value, "+0x78")
		case m.CRC == jamgroups.InConnect && m.ID == 20502:
			border = jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x28")
		}
	}
	if want := srv.lobby.Content.Collection.Border(25); level != 25 || border != want {
		t.Errorf("Ana's client got the level %d and the border %X, want 25 and %X", level, border, want)
	}
	told := ""
	for _, m := range bob.Collect(500 * time.Millisecond) {
		if m.CRC == jamgroups.ChatIn && m.ID == 20400 {
			told = jamcodec.StringAt(m.Value, "+0x100")
		}
	}
	if want := fmt.Sprintf("%d accounts are at level 25 now. 1 were not set; the server's log says why.", saved+2); told != want {
		t.Errorf("the admin reads %q, want %q", told, want)
	}
	for i := range saved {
		if open, err := srv.lobby.Accounts.ChangeClosed(name(i), func(p *accounts.Profile) bool {
			if p.Level != 25 || p.Experience != 0 || p.FrameGUID != 0 || p.Credits != 1234 || p.PlayerName != name(i) {
				t.Errorf("%s: level %d, experience %d, border %X, credits %d", p.PlayerName, p.Level, p.Experience, uint64(p.FrameGUID), p.Credits)
			}
			return false
		}); open || err != nil {
			t.Fatalf("%s: open %v, %v", name(i), open, err)
		}
	}
	srv.lobby.LockState()
	defer srv.lobby.UnlockState()
	if made, err := srv.lobby.Accounts.Get("Newcomer"); err != nil || made.Profile.Level != 25 || made.Profile.PlayerName != "Newcomer" {
		t.Errorf("a new account: %+v %v", made, err)
	}
}
