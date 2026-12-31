// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// TestAMadeEntityAnswersItsComponent50Links: STUConfigVarGetProjectileOwner mode 1 is the owner chain (Master), modes 2/3
// (+0x1c) and 4 (+0x20) the maker; STUConfigVarGetEntityHero of a made entity is asset 0 (no component 75/59).
func TestAMadeEntityAnswersItsComponent50Links(t *testing.T) {
	made := &Entity{ID: 7, Maker: 5, Master: 3}
	set := &Set{byID: map[uint32]*Entity{7: made, 5: {ID: 5}, 3: {ID: 3}}}
	w := &entityWorld{set: set, entity: made}
	for mode, want := range map[float64]uint32{1: 3, 2: 5, 3: 5, 4: 5} {
		got := w.Native(expr.Config{"$": ownerLinkNative, stuname.M_ownerType: mode}, nil)
		if got != (expr.Entity{ID: want}) {
			t.Errorf("mode %v: %v, want entity %d", mode, got, want)
		}
	}
	delete(set.byID, 3) // an owner gone from the world answers the invalid id
	if got := w.Native(expr.Config{"$": ownerLinkNative, stuname.M_ownerType: float64(1)}, nil); got != (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("mode 1, owner gone: %v, want the invalid id", got)
	}
	if got := w.Native(expr.Config{"$": heroOfNative, "m_entity": int64(0)}, nil); got != (expr.Asset{}) {
		t.Errorf(stuname.STUConfigVarGetEntityHero+" of a made entity: %v, want asset 0", got)
	}
}

// Catches: STUConfigVarGetProjectileOwner unanswered for an entity that destroyed itself this frame. Moira's heal orb 0x10FF n5 -> n6
// DestroyEntity(self) -> n13 sends 0x60E (Simple Trigonometry's report) to GetProjectileOwner(GetOwner), and the damage orb
// 0x1100 n5 -> n12 the same; the client deletes a destroyed entity after the frame, so the orb still answers its maker then.
// The frame after, it is gone.
func TestAnEntityGoneThisFrameStillAnswersItsOwner(t *testing.T) {
	orb := &Entity{ID: 7, Maker: 5, gone: true, goneFrame: 40}
	set := &Set{byID: map[uint32]*Entity{5: {ID: 5}}, leaving: []*Entity{orb}, frame: 40}
	w := &entityWorld{set: set, entity: orb}
	if got := w.Native(expr.Config{"$": ownerLinkNative, stuname.M_ownerType: float64(2)}, nil); got != (expr.Entity{ID: 5}) {
		t.Errorf("the orb that went this frame: %v, want its maker 5", got)
	}
	set.frame++
	if owner, ok := set.OwnerLink(7, 2); ok {
		t.Errorf("the orb a frame after it went answers %d", owner)
	}
}

// Catches: a made entity of a body pet's graph answering the pet's own maker. Echo's copy (a body pet, made by her body 3)
// throws Sombra's beacon 7; the copy's 0x0C19 n8 translocates only while STUConfigVarGetProjectileOwner(beacon, 0) is
// GetOwner, the copy. Something the beacon makes answers the copy too.
func TestAMadeEntityOfABodyPetAnswersThePet(t *testing.T) {
	set := &Set{byID: map[uint32]*Entity{
		5: {ID: 5, Maker: 3, Master: 3, Body: true},
		7: {ID: 7, Maker: 5, Master: 3},
		9: {ID: 9, Maker: 7, Master: 3},
	}}
	for _, id := range []uint32{7, 9} {
		for mode := 0; mode <= 1; mode++ {
			if owner, ok := set.OwnerLink(id, mode); !ok || owner != 5 {
				t.Errorf("entity %d mode %d: %d %v, want the copy 5", id, mode, owner, ok)
			}
		}
	}
	if owner, _ := set.OwnerLink(5, 0); owner != 3 {
		t.Errorf("the copy itself answers %d, want Echo's body 3", owner)
	}
}
