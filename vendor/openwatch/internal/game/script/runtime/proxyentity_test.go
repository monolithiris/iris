// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// placedObjectWorld is a world of a map's placed objects (mapobjs implements PlacedWorld).
type placedObjectWorld struct{ BaseWorld }

func (*placedObjectWorld) PlacedObjects() {}

// Catches: parentEntityN answering anything but the own entity outside a placed object's graph (the Workshop's action graphs, whose
// per-target children read parentEntity1, must keep main's answer), and the spawn-room table button's press (0x23B0 n9, by proxy on
// the player's component) not reaching the button.
func TestParentEntityIsThePlacedObjectAboveElseTheOwnEntity(t *testing.T) {
	button := &Instance{Comp: &Component{Entity: 0x10, World: &placedObjectWorld{}}}
	action := &Instance{Comp: &Component{Entity: 0x20, World: &BaseWorld{}}} // a Workshop action on the mode or a player
	player := &Component{Entity: 0x30, World: &BaseWorld{}}
	for _, c := range []struct {
		name   string
		inst   *Instance
		levels int
		want   uint32
	}{
		{"PressOnThePlayerReachesTheButton", &Instance{Comp: player, Above: button}, 1, 0x10},
		{"WorkshopChildKeepsItsOwnEntity", &Instance{Comp: player, Above: action}, 1, 0x30},
		{"SubScriptOfAWorkshopActionKeepsItsOwnEntity", &Instance{Comp: player, Parent: action}, 1, 0x30},
		{"LevelZeroIsTheOwnEntity", &Instance{Comp: player, Above: button}, 0, 0x30},
		{"AChainShorterThanTheLevelsIsTheOwnEntity", &Instance{Comp: player, Above: button}, 2, 0x30},
		{"APlacedObjectsChildForAPlayerIsThatPlayer", &Instance{Comp: player, Above: &Instance{Comp: button.Comp, For: 0x40}}, 1, 0x40},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.inst.Context(nil).ProxyEntity(c.levels); got != (expr.Entity{ID: c.want}) {
				t.Errorf("parentEntity%d = %v, want entity %X", c.levels, got, c.want)
			}
		})
	}
}
