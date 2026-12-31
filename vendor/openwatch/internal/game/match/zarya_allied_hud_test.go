// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

func TestZaryasAlliedHealthBarTagUsesTheResendQueue(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Zarya", guidname.HeroZarya, 0})
	a, zarya := s.a, s.order[0]
	s.acked = map[*Player]int{}
	s.ack(zarya)
	baseTags := a.m.addedTags(zarya.body, zarya.ownBodyGUID())
	if slices.Contains(baseTags, 0x42) {
		t.Fatal("Zarya has the allied health bar tag before choosing Always")
	}
	showTags := append([]uint32{0x42}, baseTags...)
	slices.Sort(showTags)
	pickOption := func(choice uint64) {
		a.m.HeroOptions(zarya, jamcodec.Message{"+0x78": []any{
			jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(0x0D80000000002090), "+0x10": choice},
		}, "+0x90": true, "+0x91": true})
		a.run(0.1)
	}
	sendTags := func(want []uint32) *world.EntityUpdate {
		t.Helper()
		if !slices.Equal(a.m.addedTags(zarya.body, zarya.ownBodyGUID()), want) {
			t.Fatalf("the authored graph holds %x, want %x", a.m.addedTags(zarya.body, zarya.ownBodyGUID()), want)
		}
		box := a.boxes[zarya]
		before := len(box.entities)
		a.m.RemoteMovements(zarya)
		for _, update := range box.entities[before:] {
			if update.Entity == zarya.body && update.Op == world.OpUpdate {
				record, err := update.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				if slices.Equal(record.Declared, []int{76}) {
					if !update.Resend {
						t.Error("component 76 cannot be resent after frame loss")
					}
					return update
				}
			}
		}
		t.Fatal("component 76 was not queued for delivery")
		return nil
	}
	check := func(update *world.EntityUpdate, tags []uint32) {
		t.Helper()
		got, err := update.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		want, err := world.Update(0, world.Components{{Index: 76, Values: []any{tags}}})
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := got.Bytes()
		wantBytes, _ := want.Bytes()
		if got.Len() != want.Len() || !bytes.Equal(gotBytes, wantBytes) {
			t.Errorf("component 76 encodes %x, want %x for tags %x", gotBytes, wantBytes, tags)
		}
	}

	pickOption(0x0D80000000002092) // Always
	show := sendTags(showTags)
	check(show, showTags)
	pickOption(0x0D80000000006E2D) // Off
	hide := sendTags(baseTags)
	check(hide, baseTags)
	check(show, baseTags) // An older frame retried after Off must not restore Always.

	pickOption(0x0D80000000002092)
	oldBody := zarya.body
	a.m.SwitchHero(zarya, guidname.HeroGenji)
	a.run(0.1)
	a.m.SwitchHero(zarya, guidname.HeroZarya)
	a.run(0.1)
	s.ack(zarya)
	if zarya.body == oldBody {
		t.Fatal("hero switches did not make a new body")
	}
	check(sendTags(showTags), showTags)
}
