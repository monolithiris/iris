// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/world"
)

// viewOf is a player's client as the bench's outbox says what it was sent (package clientview): every entity update applied
// in the order it went, each question first taking the updates sent since. The box gives what the match queued, from the
// first update, the creates' and updates' records built when they were queued from the view's making on, so a bench makes
// the view before the updates whose records it reads.
func viewOf(t testing.TB, a *bench, p *Player) *clientview.Client {
	t.Helper()
	box := a.boxes[p]
	if box == nil {
		t.Fatalf("%s has no outbox", p.name)
	}
	c := clientview.New(&decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs})
	c.Names = a.m.deps.Names
	c.Fail = func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s's client: "+format, append([]any{p.name}, args...)...)
	}
	read := 0
	box.keep = true
	if box.records == nil {
		box.records = map[*world.EntityUpdate][]byte{}
	}
	c.Pull = func() []clientview.Sent {
		var out []clientview.Sent
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			out = append(out, clientview.Sent{Tick: box.ticks[read], Update: u, Record: box.records[u]})
		}
		return out
	}
	return c
}
