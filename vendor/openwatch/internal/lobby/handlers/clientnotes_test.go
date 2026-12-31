// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

// Catches: the client's notes that want no answer (locale, exit, activity, voice channel, squelch, whisper shown) went to
// the log as "not handled" each time the client sent one; they are taken, and the ones worth it logged.
func TestTheClientsNotesAreTakenAndLogged(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	a.Send(jamgroups.OutConnect, 21809, jamcodec.Message{"+0x78": "US"})
	f.waitLines(`Client locale "US"`, 1)
	a.Send(jamgroups.OutConnect, 21814, jamcodec.Message{})
	a.Send(jamgroups.FriendsOut, 27005, jamcodec.Message{"+0x78": id16(b.account)})
	a.Send(jamgroups.ChatOut, 21707, jamcodec.Message{"+0x78": uint64(2)})
	f.waitLines("[voice] Active channel 2", 1)
	a.Send(jamgroups.ChatOut, 21704, jamcodec.Message{"+0x78": id16(b.account), "+0x88": true})
	f.waitLines("[chat] Squelched Bravo", 1)
	a.Send(jamgroups.ChatOut, 21704, jamcodec.Message{"+0x78": id16(b.account), "+0x88": false})
	f.waitLines("[chat] Unsquelched Bravo", 1)
	a.Send(jamgroups.OutConnect, 21802, jamcodec.Message{"+0x78": false})
	f.waitLines("The player logs out (back to the login screen)", 1)
	a.Send(jamgroups.OutConnect, 21802, jamcodec.Message{"+0x78": true})
	f.waitLines("The player quits the game", 1)
	log := f.h.Log.Text()
	for _, id := range []string{"21809", "21802", "21814", "21707", "21704", "27005"} {
		if strings.Contains(log, fmt.Sprintf("/%s (wire", id)) {
			t.Fatalf("%s is still not handled:\n%s", id, log)
		}
	}
}
