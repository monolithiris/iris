// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// AFK and inactivity enforcement, grounded in CASC 1.74:
//
// - STUStatescriptStateShowAFKWarning (0x0D2A, 0x0F44, 0x194E) -> 20317 AFKWarningID
//
// - STUStatescriptActionBootPlayer (0x0CA2, 0x0D2A, 0x0F44, 0x194E) -> 20304 LeaveGameID via BootReporter.
//
// - STUStatescriptActionResetAFKTimer (0x0BDE, 0x0C43, 0x1131, 0x224E) -> resets inactivity timers.
//
// - STUStatescriptStatePauseAFKForPlayer (0x1A5A) / STUStatescriptStatePauseAllAFK -> script pauses.
//
// - STUStatescriptStateAFKSettings (0x0C8C, 0x0D0B, 0x0D28, 0x0F60, 0x0F73, 0x100B, 0x197B, 0x1A59).
//
// - 21627 PauseAFKID.
const (
	afkWarningLead            = 15.0               // countdown lead in ShowAFKWarning (0x0CA2/0x0D2A/0x0F44/0x194E)
	afkIdleTimeout            = 45.0               // 30s idle before 15s 20317 warning -> boot at 45s
	afkCombatTimeout          = 120.0              // active-combat timeout used by 0x0D0B/0x0F60/0x0F73/0x1A59 (and 0x0D28/0x100B/0x197B default)
	afkPauseMaxSecs           = 30.0               // per-call clamp for 21627 client PauseAFKID heartbeats
	afkPauseBudgetSecs        = 90.0               // cumulative per-player per-match budget for 21627 client PauseAFKID credit
	afkNoXPText        uint64 = 0x0DE00000000075DC // 07C/75DC, inactivity experience warning
)

type afkSettingsEntry struct {
	key      *runtime.State
	settings nodes.AFKSettings
}

type matchAFK struct {
	lastStep        optional[float64]
	paused          map[*runtime.State]struct{} // STUStatescriptStatePauseAllAFK keys
	settings        []afkSettingsEntry          // active STUStatescriptStateAFKSettings states, newest last
	clientPauseUsed map[uint64]float64          // cumulative client 21627 pause credit by account (persists across rejoins)
}

type playerAFK struct {
	started          bool
	lastIdle         float64
	lastCombat       float64
	viewSet          bool
	lastYaw          int
	lastPitch        int
	clientPauseUntil float64
	clientPauseUsed  float64                     // cumulative client 21627 pause credit used by this player
	scriptPauses     map[*runtime.State]struct{} // STUStatescriptStatePauseAFKForPlayer keys
	scriptWarn       bool
	scriptWarnSecs   float64
	sentWarn         bool
	sentWarnSecs     float64
	xpWarned         bool
	noXP             bool
	noXPCanReset     bool
	booted           bool
}

type afkWorld struct{ m *Match }

var (
	_ nodes.AFKWorld    = afkWorld{}
	_ nodes.AFKResetter = objectHost{}
)

// ResetAFKTimer forwards STUStatescriptActionResetAFKTimer from map objects to the match AFK tracker.
func (h objectHost) ResetAFKTimer(player uint32) { afkWorld(h).ResetAFKTimer(player) }

func (w afkWorld) BootPlayer(player uint32, reason int) {
	if w.m.afkChecksDisabled() {
		return
	}
	if p := w.m.humanByEntity(player); p != nil {
		w.m.bootPlayer(p, fmt.Sprintf("booted for inactivity (script reason %d)", reason))
	}
}

func (w afkWorld) ResetAFKTimer(player uint32) {
	if p := w.m.humanByEntity(player); p != nil {
		w.m.resetPlayerAFK(p)
	}
}

func (w afkWorld) AFKWarn(player uint32, active bool, countdownSeconds float64) {
	p := w.m.humanByEntity(player)
	if p == nil {
		return
	}
	if countdownSeconds <= 0 {
		countdownSeconds = afkWarningLead
	}
	p.afk.scriptWarn = active
	p.afk.scriptWarnSecs = countdownSeconds
	if w.m.afkChecksDisabled() {
		return
	}
	if active {
		w.m.syncAFKWarning(p, true, countdownSeconds)
	} else {
		w.m.syncAFKWarning(p, false, 0)
	}
}

func (w afkWorld) PauseAFK(player uint32, key *runtime.State, paused bool) {
	if key == nil {
		return
	}
	if player == 0 {
		if w.m.afk.paused == nil {
			w.m.afk.paused = map[*runtime.State]struct{}{}
		}
		if paused {
			w.m.afk.paused[key] = struct{}{}
		} else {
			delete(w.m.afk.paused, key)
		}
		return
	}
	p := w.m.humanByEntity(player)
	if p == nil {
		return
	}
	if p.afk.scriptPauses == nil {
		p.afk.scriptPauses = map[*runtime.State]struct{}{}
	}
	if paused {
		p.afk.scriptPauses[key] = struct{}{}
	} else {
		delete(p.afk.scriptPauses, key)
	}
}

func (w afkWorld) SetAFKSettings(key *runtime.State, settings nodes.AFKSettings, on bool) {
	if key == nil {
		return
	}
	idx := slices.IndexFunc(w.m.afk.settings, func(e afkSettingsEntry) bool { return e.key == key })
	if !on {
		if idx >= 0 {
			w.m.afk.settings = slices.Delete(w.m.afk.settings, idx, idx+1)
		}
		return
	}
	entry := afkSettingsEntry{key: key, settings: settings}
	if idx >= 0 {
		w.m.afk.settings[idx] = entry
	} else {
		w.m.afk.settings = append(w.m.afk.settings, entry)
	}
}

// PauseAFK implements server.AFKPauseTaker: handles client 21627 PauseAFKID heartbeats.
// Each call is clamped to afkPauseMaxSecs (30s) and total pause credit per player per match is
// capped at afkPauseBudgetSecs (90s) so repeated heartbeats cannot bypass AFK enforcement indefinitely.
func (m *Match) PauseAFK(sp server.Player, seconds float64) {
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil || seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return
	}
	remaining := afkPauseBudgetSecs - m.afkClientPauseUsed(p)
	if remaining <= 0 {
		return
	}
	if seconds > afkPauseMaxSecs {
		seconds = afkPauseMaxSecs
	}
	if seconds > remaining {
		seconds = remaining
	}
	until := m.now + seconds
	if until > p.afk.clientPauseUntil {
		p.afk.clientPauseUntil = until
	}
}

func (m *Match) afkClientPauseUsed(p *Player) float64 {
	if p.account != 0 && m.afk.clientPauseUsed != nil {
		return max(p.afk.clientPauseUsed, m.afk.clientPauseUsed[p.account])
	}
	return p.afk.clientPauseUsed
}

func (m *Match) addAFKClientPauseUsed(p *Player, dt float64) {
	if dt <= 0 {
		return
	}
	used := min(afkPauseBudgetSecs, m.afkClientPauseUsed(p)+dt)
	p.afk.clientPauseUsed = used
	if p.account != 0 {
		if m.afk.clientPauseUsed == nil {
			m.afk.clientPauseUsed = map[uint64]float64{}
		}
		m.afk.clientPauseUsed[p.account] = used
	}
}

func (m *Match) humanByEntity(entity uint32) *Player {
	if p := m.playerByEntity(entity); p != nil && p.bot == nil {
		return p
	}
	return nil
}

func (m *Match) resetPlayerAFK(p *Player) {
	m.afkCombatActivity(p)
	if !p.afk.scriptWarn {
		m.syncAFKWarning(p, false, 0)
	}
}

func (m *Match) afkInputActivity(p *Player) {
	p.afk.lastIdle = m.now
}

func (m *Match) afkCombatActivity(p *Player) {
	if p == nil || p.gone || p.bot != nil {
		return
	}
	p.afk.lastCombat = m.now
	p.afk.lastIdle = m.now
	p.afk.xpWarned = false
	if p.afk.noXPCanReset {
		p.afk.noXP = false
		p.afk.noXPCanReset = false
	}
}

func (m *Match) afkCombatDamage(shooter combat.Combatant, target combat.Target, dealt float64) {
	if dealt <= 0 {
		return
	}
	a, _ := shooter.(*Player)
	if a == nil || a.bot != nil {
		return
	}
	if v, _ := target.Player.(*Player); v == a {
		return
	}
	m.afkCombatActivity(a)
}

func (m *Match) afkCombatHeal(healer combat.Combatant, target combat.Target, given float64) {
	if given <= 0 {
		return
	}
	h, _ := healer.(*Player)
	if h == nil || h.bot != nil {
		return
	}
	if v, _ := target.Player.(*Player); v == h {
		return
	}
	m.afkCombatActivity(h)
}

func (m *Match) afkCommand(p *Player, c commands.Command) {
	if p == nil || p.bot != nil || p.spectator() || p.gone {
		return
	}
	if !p.afk.viewSet {
		p.afk.viewSet = true
		p.afk.lastYaw, p.afk.lastPitch = c.Yaw, c.Pitch
	}
	if c.Forward != 0 || c.Right != 0 || c.Buttons != 0 || c.Action != 0 ||
		c.Yaw != p.afk.lastYaw || c.Pitch != p.afk.lastPitch {
		p.afk.lastYaw, p.afk.lastPitch = c.Yaw, c.Pitch
		m.afkInputActivity(p)
	}
}

func (m *Match) afkRoundOver() {
	if s, ok := m.activeAFKSettings(); ok && s.CombatCarryOverRounds {
		return
	}
	for _, p := range m.players {
		if !p.gone && p.bot == nil {
			p.afk.lastCombat = m.now
			p.afk.xpWarned = false
			if !p.afk.scriptWarn {
				m.syncAFKWarning(p, false, 0)
			}
		}
	}
}

func (m *Match) activeAFKSettings() (nodes.AFKSettings, bool) {
	if len(m.afk.settings) == 0 {
		return nodes.AFKSettings{}, false
	}
	return m.afk.settings[len(m.afk.settings)-1].settings, true
}

func (m *Match) afkChecksDisabled() bool {
	return m.IsCustom() || m.deps.Settings.NoAFK
}

func (m *Match) afkModeExempt() bool {
	if m.afkChecksDisabled() {
		return true
	}
	switch m.maps.ModeGUID {
	case guidname.ModePracticeRange, guidname.ModeTutorial, guidname.ModeSkirmish:
		return true
	}
	return false
}

func (m *Match) stepAFK(now float64) {
	var dt float64
	if m.afk.lastStep.IsSet() {
		dt = now - m.afk.lastStep.Get()
		if dt < 0 {
			dt = 0
		}
	}
	m.afk.lastStep.Set(now)

	if m.afkModeExempt() {
		return
	}

	settings, hasSettings := m.activeAFKSettings()
	modePaused := !m.playing() || m.over() || m.pause.on || len(m.afk.paused) > 0 ||
		(hasSettings && (!settings.EnableAFK || !settings.InActiveCombat))

	activeHumans := 0
	for _, p := range m.players {
		if !p.gone && p.bot == nil && !p.spectator() && p.spawned {
			activeHumans++
		}
	}

	idleTimeout := afkIdleTimeout
	combatCheck := true
	combatTimeout := afkCombatTimeout
	if hasSettings {
		if settings.HasIdleTimeout && settings.IdleTimeout > 0 {
			idleTimeout = settings.IdleTimeout
		}
		combatCheck = settings.CombatEnabled && activeHumans >= settings.CombatMinParticipants
		if combatCheck && settings.HasCombatTimeout && settings.CombatTimeout > 0 {
			combatTimeout = settings.CombatTimeout
		}
	}

	var toBoot []*Player
	for _, p := range m.players {
		if p == nil || p.gone || p.bot != nil || p.spectator() || p.afk.booted || !p.spawned || p.out == nil {
			continue
		}
		if !p.afk.started {
			p.afk.started = true
			p.afk.lastIdle = now
			p.afk.lastCombat = now
			continue
		}
		scriptPaused := len(p.afk.scriptPauses) > 0
		if modePaused || scriptPaused {
			p.afk.lastIdle += dt
			p.afk.lastCombat += dt
			if !p.afk.scriptWarn {
				m.syncAFKWarning(p, false, 0)
			}
			continue
		}
		if p.afk.clientPauseUntil > 0 {
			prev := now - dt
			if overlap := min(now, p.afk.clientPauseUntil) - prev; overlap > 0 {
				remaining := afkPauseBudgetSecs - m.afkClientPauseUsed(p)
				if remaining > 0 {
					pauseDT := min(overlap, remaining)
					m.addAFKClientPauseUsed(p, pauseDT)
					p.afk.lastIdle += pauseDT
					p.afk.lastCombat += pauseDT
					if pauseDT >= dt && now < p.afk.clientPauseUntil && m.afkClientPauseUsed(p) < afkPauseBudgetSecs {
						if !p.afk.scriptWarn {
							m.syncAFKWarning(p, false, 0)
						}
						continue
					}
					if m.afkClientPauseUsed(p) >= afkPauseBudgetSecs {
						p.afk.clientPauseUntil = 0
					}
				} else {
					p.afk.clientPauseUntil = 0
				}
			} else if now >= p.afk.clientPauseUntil {
				p.afk.clientPauseUntil = 0
			}
		}

		rem := idleTimeout - (now - p.afk.lastIdle)
		if combatCheck {
			remCombat := combatTimeout - (now - p.afk.lastCombat)
			if settings.CombatNoXPOnly {
				if !p.afk.noXP && remCombat <= 0 {
					p.afk.noXP = true
					p.afk.noXPCanReset = settings.CombatNoXPCanReset
				} else if !p.afk.noXP && !p.afk.xpWarned && remCombat <= afkWarningLead && remCombat < rem {
					p.afk.xpWarned = true
					p.out.QueueReliable(messages.SystemNoticeID, jamcodec.Message{"+0x78": afkNoXPText})
				}
			} else {
				rem = min(rem, remCombat)
			}
		} else {
			p.afk.lastCombat += dt
		}

		if rem <= 0 {
			toBoot = append(toBoot, p)
			continue
		}

		wantWarn := p.afk.scriptWarn || rem <= afkWarningLead
		warnSecs := rem
		if p.afk.scriptWarn {
			warnSecs = p.afk.scriptWarnSecs
		}
		m.syncAFKWarning(p, wantWarn, warnSecs)
	}
	for _, p := range toBoot {
		m.bootPlayer(p, "booted for inactivity")
	}
}

func (m *Match) syncAFKWarning(p *Player, active bool, secs float64) {
	if p == nil || p.out == nil || p.gone || p.bot != nil {
		return
	}
	if !active {
		if !p.afk.sentWarn {
			return
		}
		p.afk.sentWarn = false
		p.afk.sentWarnSecs = 0
		p.out.QueueReliable(messages.AFKWarningID, jamcodec.Message{"+0x78": false, "+0x7C": float32(0)})
		return
	}
	if secs < 0 {
		secs = 0
	}
	if p.afk.sentWarn && math.Abs(secs-p.afk.sentWarnSecs) < 1.0 && (secs > 0 || p.afk.sentWarnSecs == 0) {
		return
	}
	p.afk.sentWarn = true
	p.afk.sentWarnSecs = secs
	p.out.QueueReliable(messages.AFKWarningID, jamcodec.Message{"+0x78": true, "+0x7C": float32(secs)})
}

func (m *Match) bootPlayer(p *Player, reason string) {
	if p == nil || p.gone || p.bot != nil || p.afk.booted {
		return
	}
	p.afk.booted = true
	if m.Ranked() && m.card != 0 { // the lobby offers it Rejoin Match (runner.playerLeftOf), so its result stays open as a dropped game's
		p.dropped = true
		p.dropAt.Set(m.now)
	}
	m.syncAFKWarning(p, false, 0)
	m.deps.Log.Infof("[game] %s: %s (%s)", m.Label(), p.name, reason)
	if m.onBoot != nil {
		m.onBoot(p, reason)
		return
	}
	m.Leave(p, reason)
}
