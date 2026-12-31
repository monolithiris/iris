// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"encoding/base64"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/zstd"
)

func TestTheEsMXEditorsRulesRoundTripThroughTheLobby(t *testing.T) {
	const text = `configuración
{
}
regla("Prueba")
{
 evento { En curso - Global; }
 acciones { Establecer variable global(A, 17); }
}
`
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	packed := base64.StdEncoding.EncodeToString(zstd.EncodeRaw([]byte(text)))
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x168": packed, "+0x190": uint64(1)})
	a.Flush()
	if got := f.room(a).WorkshopScript(); got != text {
		t.Fatalf("room script = %q, want %q", got, text)
	}
	code := shareRoom(f, a)
	createRoom(b, "Imported")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	b.Flush()
	if got := f.room(b).WorkshopScript(); got != text {
		t.Fatalf("imported room script = %q, want %q", got, text)
	}
	if spec := startedSpec(f, b); spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("Start got raw text %q and prepared payload %s", spec.Workshop, spec.WorkshopNative)
	}
}
