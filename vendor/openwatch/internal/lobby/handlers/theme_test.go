// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"errors"
	"maps"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// .theme runs the act event.all with the event it names, in any letter case, off the state lock the act takes, and tells the
// admin how it ended. Catches: a name nobody can run sent to the act, an event that is left out of the names, and a failed act
// told as done.
func TestThemeSetsTheEventOfEveryone(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	var got []map[string]string
	var refuse error
	f.h.Server.AdminAct = func(by *accounts.Account, act string, args map[string]string) error {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		if by != a.account || act != "event.all" {
			t.Errorf("%s ran %s", by.Name, act)
		}
		got = append(got, args)
		return refuse
	}
	usage := "Use .theme <event> or .theme off. Events: "
	for i, p := range catalog.EventPresets {
		if i > 0 {
			usage += ", "
		}
		usage += p.Name
	}
	usage += "."
	for _, c := range []struct{ text, reply, event string }{
		{".theme halloween", "The event of everyone is halloween now.", "halloween"},
		{".Theme Lunar", "The event of everyone is lunar now.", "lunar"},
		{".theme OFF", "The event is off for everyone.", "off"},
		{".theme", usage, ""},
		{".theme easter", usage, ""},
		{".theme 0x105", usage, ""},
	} {
		got = nil
		if reply := f.say(a, c.text); reply != c.reply {
			t.Errorf("%s: %q, want %q", c.text, reply, c.reply)
		}
		if c.event == "" && len(got) != 0 || c.event != "" && (len(got) != 1 || !maps.Equal(got[0], map[string]string{"event": c.event})) {
			t.Errorf("%s ran the act with %v, want the event %q", c.text, got, c.event)
		}
	}
	refuse = errors.New("the audit log refused the act")
	if reply, want := f.say(a, ".theme winter"), "The event was not set for everyone: the audit log refused the act."; reply != want {
		t.Errorf("a refused act: %q, want %q", reply, want)
	}
}
