// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"io"
	"slices"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
)

// fieldViewer is a connected, spawned player that keeps what is queued to it.
type fieldViewer struct {
	Player
	slot int
	got  []*world.EntityUpdate
}

func (v *fieldViewer) Slot() int                            { return v.slot }
func (v *fieldViewer) Name() string                         { return "p" }
func (v *fieldViewer) Connected() bool                      { return true }
func (v *fieldViewer) Spawned() bool                        { return true }
func (v *fieldViewer) Queue(updates ...*world.EntityUpdate) { v.got = append(v.got, updates...) }

type fieldArena struct{ players []Player }

func (a fieldArena) Players() []Player { return a.players }
func (fieldArena) Tick() int           { return 0 }
func (fieldArena) Label() string       { return "test" }

// Catches: the Biotic Field's create (03DC.003, a definition with an STUPetComponent) carrying no components, so that no
// client knew the field's team and its ring took no ally/enemy colour (user report 2026-10-31, w147). Its create on the
// owner's client (parented to the canister) and on another client (placed) carries the shooter's team word (26) and the
// shooter's player entity as its pet master (72), as entities.Entity.Create gives a made pet.
func TestTheBioticFieldsCreateCarriesItsMastersTeamAndPetMaster(t *testing.T) {
	t.Parallel()
	owner, other := &fieldViewer{slot: 0}, &fieldViewer{slot: 1}
	p := &Projectiles{cfg: Config{
		Arena: fieldArena{[]Player{owner, other}},
		Log:   logx.New(io.Discard),
		PetMaster: func(shooter Player) (uint64, uint32, bool) {
			if shooter != owner {
				t.Errorf("PetMaster asked about another player")
			}
			return 0x1000000, 0x41, true
		},
	}}
	shot := &Shot{Player: owner, Created: []uint32{0x300}, Where: [3]float64{1, 2, 3}}
	p.openField(shot, false)
	p.openField(shot, true)
	for name, v := range map[string]*fieldViewer{"owner": owner, "other": other} {
		if len(v.got) != 1 {
			t.Fatalf("%s: %d updates, want the field's create", name, len(v.got))
		}
		r, err := v.got[0].Build(0)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(r.Declared, 26) || !slices.Contains(r.Declared, 72) {
			t.Errorf("%s: the field's create declares components %v, want 26 (team) and 72 (pet master)", name, r.Declared)
		}
	}
	want := world.Components{{Index: 26, Values: []any{uint64(0x1000000)}}, {Index: 72, Values: []any{uint32(0x41)}}}
	if got := p.FieldComponents(owner); len(got) != 2 || got[0].Values[0] != want[0].Values[0] || got[1].Values[0] != want[1].Values[0] {
		t.Errorf("FieldComponents = %v, want %v", got, want)
	}
	// in a free-for-all it also carries the master's group
	ffa := uint64(0x800000) << runtime.FreeForAllTeam
	p.cfg.PetMaster = func(Player) (uint64, uint32, bool) { return ffa, 0x41, true }
	if got := p.FieldComponents(owner); len(got) != 3 || got[0].Values[0] != ffa || got[2].Index != world.GroupComponent || got[2].Values[0] != uint32(0x41) {
		t.Errorf("FieldComponents in a free-for-all = %v, want team, master and group (0x41)", got)
	}
}

func BenchmarkFieldWithExistingViewers(b *testing.B) {
	players := make([]Player, 12)
	for slot := range players {
		players[slot] = &fieldViewer{slot: slot}
	}
	p := &Projectiles{cfg: Config{
		Arena:     fieldArena{players},
		Heal:      func(Player, Vec, float64, float64) {},
		PetMaster: func(Player) (uint64, uint32, bool) { return 0x1000000, 0x10041, true },
	}}
	shot := &Shot{Player: players[0], HasField: true, FieldTick: 100}
	p.openField(shot, false)
	p.openField(shot, true)
	shot.OwnerField = true
	b.ReportAllocs()
	for b.Loop() {
		if err := p.field(shot, 101); err != nil {
			b.Fatal(err)
		}
	}
}
