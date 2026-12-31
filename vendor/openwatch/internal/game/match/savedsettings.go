// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

const (
	// settingBurst / settingRefill allow initial join bursts of client setting syncs while blocking floods.
	settingBurst  = 64
	settingRefill = 20.0
	// maxSavedSettings bounds unique persisted setting keys per player (stock client has ~108 settings).
	maxSavedSettings = 256
)

// ChangeSetting implements server.SettingTaker: a 21623 {+0x78 u64 value, +0x80 u32 key} (client message info
// , getter) is one persisted setting the player changed. The player keeps it for every later body,
// and the living body's control it names (driver.BodyScript.ChangeSetting) takes it at once.
func (m *Match) ChangeSetting(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil {
		return
	}
	if !p.refused.settingRate.allow(m.now, settingBurst, settingRefill) {
		if n := p.refused.rateLog.Hit("setting"); n > 0 {
			m.logf("%s's setting change dropped: rate limit exceeded (%d so far)", p.name, n)
		}
		return
	}
	m.recordMessage(p, recordedSetting, value)
	key, okKey := jamcodec.Int(value["+0x80"])
	bits, okValue := jamcodec.Int(value["+0x78"])
	if !okKey || !okValue {
		m.logf("%s's setting change has no key or value, dropped", p.name)
		return
	}
	if !p.setSetting(uint32(key), uint64(bits)) {
		if n := p.refused.rateLog.Hit("setting cap"); n > 0 {
			m.logf("%s's setting change dropped: key cap %d reached (%d so far)", p.name, maxSavedSettings, n)
		}
		return
	}
	if !p.hasBody {
		return
	}
	for _, script := range m.ownScripts(p) { // the body and the body pets it drives (s121)
		if script.ChangeSetting(uint32(key), uint64(bits)) {
			m.logf("%s changed control %#x to %#x on %#x", p.name, uint32(key)&0xFFFF, uint64(bits), script.Entity)
		}
	}
}

// setSetting keeps one changed setting for the player's later bodies (copy on write: a body's config may still hold
// the old map). Updating an existing key always succeeds; adding a new key past maxSavedSettings is refused.
func (p *Player) setSetting(key uint32, value uint64) bool {
	if _, exists := p.settings[key]; !exists && len(p.settings) >= maxSavedSettings {
		return false
	}
	settings := make(map[uint32]uint64, len(p.settings)+1)
	for k, v := range p.settings {
		settings[k] = v
	}
	settings[key] = value
	p.settings = settings
	return true
}
