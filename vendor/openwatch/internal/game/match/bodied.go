// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/heroes"
	"openwatch/internal/gamehost"
)

// What the create of a body has to know of the player who owns it.
func (p *Player) heroGUID() uint64      { return p.hero.GUID }
func (p *Player) teamBits() uint64      { return p.teamBit() | p.concealBits() }
func (p *Player) skinOf() gamehost.Skin { return p.skin }
func (p *Player) feet() [3]float64      { return p.mover.Position }
func (p *Player) yawNow() int           { return p.mover.Yaw }
func (p *Player) poolsOf() heroes.Pools { return p.pools() }

// SkinTheme implements projectiles.Skinned: the skin theme the player's hero wears.
func (p *Player) SkinTheme() (uint32, bool) { return uint32(p.skin.Theme), p.skin.Golden }
