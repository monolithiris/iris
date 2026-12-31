// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Catches: a create the stock reader refuses passing the check: a definition the install lacks and a movement
// block on a definition without component 28 (0x40135, Moira's Fade voice pet 0x1ED3); a placeable create, a body's
// definition (no component list) and a modelled one with a movement block pass.
func TestTheCheckRefusesWhatTheStockCreateReaderRefuses(t *testing.T) {
	t.Parallel()
	c := &Checker{
		Definitions: map[uint32]bool{0x1ED3: true, 0xAE: true, 0x24: true, 0x1330: true},
		Entities: map[uint32]graph.Entity{
			0x1ED3: {Components: []string{"STUPetComponent", "STUStatescriptComponent", "STUVoiceSetComponent", stuname.STUSceneComponent}},
			0xAE:   {Components: []string{"STUModelComponent", "STUPetComponent", stuname.STUSimpleMovementComponent}},
			0x1330: {Components: []string{"STUModelComponent", "STUStatescriptComponent"}},
		},
	}
	create := func(def uint64, movement bool) []byte {
		o := world.DefaultCreate()
		if movement {
			o.Movement = &world.Movement{}
			o.FrameBack = 1
		}
		r, err := world.Create(0, def, nil, o)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := r.Bytes()
		return b
	}
	placeable, _ := world.CreatePlaceable(0, 0x80000001)
	pb, _ := placeable.Bytes()
	for _, k := range []struct {
		name   string
		record []byte
		want   string
	}{
		{"unknown definition", create(0x0400000000009999, false), "0x40131"},
		{"pet without component 28, movement", create(guidname.EntityFadeVoice, true), "0x40135"},
		{"pet without component 28, transform", create(guidname.EntityFadeVoice, false), ""},
		{"mine (component 32 adds 28), movement", create(guidname.EntityVenomMine, true), ""},
		{"model and statescript only (Tutorial target), movement", create(guidname.EntityTutorialTarget, true), "0x40135"},
		{"body definition, movement", create(guidname.EntityReinhardt, true), ""},
		{"placeable", pb, ""},
	} {
		err := c.CheckCreate(k.record)
		switch {
		case k.want == "" && err != nil:
			t.Errorf("%s: refused: %v", k.name, err)
		case k.want != "" && (err == nil || !strings.HasPrefix(err.Error(), k.want)):
			t.Errorf("%s: got %v, want %s", k.name, err, k.want)
		}
	}
}

// Catches: an update of a component the entity definition does not provide passing the check (error 0x40134);
// declared create components, participant component 74, and unknown definitions pass.
func TestTheCheckRefusesAnUpdateOfAComponentTheEntityLacks(t *testing.T) {
	t.Parallel()
	c := &Components{Builds: func(def uint64, k int) (bool, bool) {
		if def == 0x0400000000009999 {
			return false, false
		}
		return k == 26 || k == 44, true
	}}
	c.Create(1, guidname.EntityPlayer, world.WithParticipant, []int{26})
	c.Create(2, 0x0400000000009999, 0, nil)
	for _, k := range []struct {
		name   string
		entity uint32
		comps  []int
		want   bool
	}{
		{"created with it", 1, []int{26}, false},
		{"definition builds it", 1, []int{44}, false},
		{"participant flag adds 74", 1, []int{74}, false},
		{"lacks it", 1, []int{29}, true},
		{"unknown definition", 2, []int{29}, false},
		{"no create seen", 3, []int{29}, false},
	} {
		if err := c.Update(k.entity, k.comps); (err != nil) != k.want {
			t.Errorf("%s: got %v", k.name, err)
		}
	}
	c.Destroy(1)
	if err := c.Update(1, []int{29}); err != nil {
		t.Errorf("destroyed entity: %v", err)
	}
}

// Catches: a placeable create the stock reader refuses passing (an index before the map's first entity, i.e. a light or
// area record: 0x4012D; one past its entity chunk: 0x4012F), and an entity of the chunk or an unknown map refused.
func TestThePlaceableCheckTakesOnlyTheMapsEntityRecords(t *testing.T) {
	t.Parallel()
	p := &Placeables{First: map[uint64]int{guidname.MapKingsRow: 400}, Count: map[uint64]int{guidname.MapKingsRow: 100}}
	for _, k := range []struct {
		mapGUID uint64
		index   uint32
		want    string
	}{
		{guidname.MapKingsRow, 400, ""}, {guidname.MapKingsRow, 499, ""},
		{guidname.MapKingsRow, 399, "0x4012D"}, {guidname.MapKingsRow, 500, "0x4012F"}, {guidname.MapKingsRow, 0xFFFFFFFF, "0x4012F"},
		{0x0800000000000001, 5, ""},
	} {
		err := p.Check(k.mapGUID, k.index)
		if (k.want == "") != (err == nil) || err != nil && !strings.HasPrefix(err.Error(), k.want) {
			t.Errorf("%016X/%d: got %v, want %q", k.mapGUID, k.index, err, k.want)
		}
	}
}
