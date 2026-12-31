// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

const snowballDeathmatchMode = 0x0230000000000059

func (m *Match) confirmSnowballHero(p *Player) {
	if m.maps.ModeGUID != snowballDeathmatchMode || !p.spawned || p.hasBody || p.left.IsSet() || p.controller == nil || screenInstance(p) == 0 {
		return
	}
	comp := p.controller.Comp
	hero := comp.EntityVar(controllerHero, false)
	open := comp.EntityVar(heroselect.OpenSelect, false)
	if hero == nil || hero.Value() != (expr.Asset{GUID: guidname.HeroMei}) || open == nil || !expr.Truthy(open.Value()) {
		return
	}
	// The mode's 0x6FE locks Mei. Confirm once when the selection graph is ready.
	p.left.Set(guidname.HeroMei)
	pick := clientPick(p, guidname.HeroMei)
	m.controllerMessage(p, pick, guidname.MessagePickHero, jamcodec.BytesAt(pick, "+0x80"))
}

func (m *Match) startSnowballRoom() {
	r := m.modePlay.mode
	if m.maps.ModeGUID != snowballDeathmatchMode || !m.custom.On || !m.worldSent || m.gameModeStarted || r == nil || !r.Waiting() {
		return
	}
	const gameModeStart = 0x25C8
	for _, rule := range m.custom.ModeRules {
		if rule.ID == gameModeStart {
			return // Respect the room's explicit start setting.
		}
	}
	ready := 0
	for _, p := range m.players {
		if !p.gone && p.bot == nil && !p.spectator() && p.stepsDone >= 4 {
			ready++
			if ready == 2 {
				m.StartGameMode()
				return
			}
		}
	}
}
