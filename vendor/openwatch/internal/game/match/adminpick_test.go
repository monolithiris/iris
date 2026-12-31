// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"reflect"
	"testing"
)

// An admin's (or the chat command's) pick goes through the same path as the client's own pick, so the stock client is sent
// exactly what a real pick makes: two benches on the Practice Range, one picked on the hero select screen and one through
// SwitchHero, send the same messages and entity updates for the next seconds.
func TestAnAdminPickSendsWhatAClientPickSends(t *testing.T) {
	t.Parallel()
	type wire struct {
		messages []string
		entities []string // each update's entity, op and the bytes of its record and chunk
		hero     uint64
		body     bool
	}
	play := func(admin bool) wire {
		a := newBenchWith(t, practice([2]int{1, 0}), nil)
		p := a.join(1, "blue", 0)
		a.spawn(p)
		a.pick(p, chargeHero)
		for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != chargeHero); i++ {
			a.step()
		}
		if !p.hasBody {
			t.Fatalf("no body of the first pick")
		}
		a.run(2)
		box := a.boxes[p]
		sent, entities := len(box.sent), len(box.entities)
		if admin {
			a.m.SwitchHero(p, strikeHero)
		} else {
			a.pick(p, strikeHero)
		}
		a.run(5)
		var w wire
		for _, s := range box.sent[sent:] {
			w.messages = append(w.messages, fmt.Sprintf("%d %v", s.id, s.value))
		}
		for _, u := range box.entities[entities:] {
			line := fmt.Sprintf("%08X op %d", u.Entity, u.Op)
			if u.Build != nil {
				r, err := u.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := r.Bytes()
				line += fmt.Sprintf(" record %x", raw)
			}
			if u.Chunk != nil {
				raw, _ := u.Chunk.Bytes()
				line += fmt.Sprintf(" chunk %x", raw)
			}
			w.entities = append(w.entities, line)
		}
		w.hero, w.body = p.hero.GUID, p.hasBody
		return w
	}
	client, admin := play(false), play(true)
	if client.hero != strikeHero || !client.body || len(client.entities) == 0 {
		t.Fatalf("the client's pick: hero %X, body %v, %d updates; want %X with a body and updates", client.hero, client.body,
			len(client.entities), strikeHero)
	}
	if !reflect.DeepEqual(client, admin) {
		t.Fatalf("the admin's pick differs from the client's:\nclient %d messages, %d updates, hero %X\nadmin  %d messages, %d updates, hero %X\nfirst client %.200v\nfirst admin  %.200v",
			len(client.messages), len(client.entities), client.hero, len(admin.messages), len(admin.entities), admin.hero, client.entities, admin.entities)
	}
}
