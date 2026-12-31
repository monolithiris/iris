// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/runtime"
)

type privateViewer struct {
	Viewer
	body, driven, pet uint32
}

func (v privateViewer) Body() uint32                  { return v.body }
func (v privateViewer) Drives(body uint32) bool       { return body == v.driven }
func (v privateViewer) MastersPet(entity uint32) bool { return entity == v.pet }

// TestAPrivateEffectGoesToTheClientsOfItsParent: an effect seen by no ViewOthers client (runtime.Play.PrivateTo) goes to
// the client whose body is its parent, to the one driving it, and to the master of a pet parent (the client's
// world_is_local_player_id test on the pet's master), and to no third client. Catches: a turret's private effect lost for
// its master, or a player's own hit sound played on another client.
func TestAPrivateEffectGoesToTheClientsOfItsParent(t *testing.T) {
	const body, mech, turret = 0x10, 0x11, 0x12
	plays := []runtime.Play{{Instance: 1}, {Instance: 2, PrivateTo: body}, {Instance: 3, PrivateTo: mech}, {Instance: 4, PrivateTo: turret}}
	for _, c := range []struct {
		name   string
		viewer privateViewer
		want   []int
	}{
		{"own body", privateViewer{body: body}, []int{1, 2}},
		{"driver", privateViewer{body: 0x20, driven: mech}, []int{1, 3}},
		{"pet master", privateViewer{body: 0x21, pet: turret}, []int{1, 4}},
		{"third player", privateViewer{body: 0x22}, []int{1}},
	} {
		var got []int
		for _, p := range playsFor(c.viewer, plays) {
			got = append(got, p.Instance)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s gets instances %v, want %v", c.name, got, c.want)
		}
	}
}
