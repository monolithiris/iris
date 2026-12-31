// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"maps"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// The team pain an AI team holds against each enemy body (TargetSelectorTeamPainFrom rates a candidate by it): what the body has
// done to the team's made bodies, by the game's settings STUGenericSettings_AITeamEnemyDamageKillData (0x0CA0000000000128:
// m_teamMaxPain 2400, m_teamPainDecayRate 20, m_teamKillPainBonus 100, m_teamKillTimeout 90). The client has no code for team
// pain on either build (no runtime class for the settings, for STUStatescriptStateAddBaseTeamPain or for the selector; no
// access to the four fields: research B5 (a), absent once), so how the four combine is the server's own, INFERRED from the
// field names and units: a hit adds its damage after the pain has decayed by the rate per second since the last change, a
// kill adds the bonus for the timeout's seconds after it, and what is read is held at the cap.

// teamPainClass is the class of the settings record: a generic setting, found by its class as the game finds one.
const teamPainClass = "STUGenericSettings_AITeamEnemyDamageKillData"

// TeamPainSettings are the four fields of the team pain settings; the zero value (no record) neither caps, decays nor adds for
// a kill.
type TeamPainSettings struct {
	Max, DecayRate, KillBonus, KillTimeout float64
}

// TeamPainSettingsOf are the team pain settings of the graph data: its one STUGenericSettings_AITeamEnemyDamageKillData record;
// the zero settings when it has none.
func TeamPainSettingsOf(store *graph.Store) TeamPainSettings {
	if store == nil {
		return TeamPainSettings{}
	}
	for _, r := range store.RecordsOfClass(teamPainClass) {
		return TeamPainSettings{Max: data.Float(r.Fields["m_teamMaxPain"]), DecayRate: data.Float(r.Fields["m_teamPainDecayRate"]),
			KillBonus: data.Float(r.Fields["m_teamKillPainBonus"]), KillTimeout: data.Float(r.Fields["m_teamKillTimeout"])}
	}
	return TeamPainSettings{}
}

// teamPain is the pain held against one enemy body: the damage part at the time it last changed, and the times of its kills.
type teamPain struct {
	pain, at float64
	kills    []float64
}

// teamPainSettings are the combat's settings, read once from its graph data.
func (c *Combat) teamPainSettings() TeamPainSettings {
	if c.painSettings == nil {
		s := TeamPainSettingsOf(c.cfg.Graphs)
		c.painSettings = &s
	}
	return *c.painSettings
}

// damagePart is the damage part of the pain at now: decayed by the rate per second since it last changed (INFERRED), never
// below zero.
func (p *teamPain) damagePart(s TeamPainSettings, now float64) float64 {
	return max(0, p.pain-s.DecayRate*max(0, now-p.at))
}

// capped is the pain held at the settings' cap (none without settings).
func (s TeamPainSettings) capped(pain float64) float64 {
	if s.Max > 0 {
		return min(pain, s.Max)
	}
	return pain
}

// painOf is the pain held against the body, made the first time it is asked for.
func (c *Combat) painOf(foe uint32) *teamPain {
	if c.teamPain == nil {
		c.teamPain = map[uint32]*teamPain{}
	}
	p := c.teamPain[foe]
	if p == nil {
		p = &teamPain{at: c.now}
		c.teamPain[foe] = p
	}
	return p
}

// forgetPain drops the pain that has run out: with no damage left and no kill within the timeout it reads as none, for
// TeamPainFrom and for the next hit or kill (painOf makes it anew), as long as it only decays (a positive rate) and now only grows.
func (c *Combat) forgetPain() {
	if len(c.teamPain) == 0 {
		return
	}
	s := c.teamPainSettings()
	if s.DecayRate <= 0 {
		return
	}
	maps.DeleteFunc(c.teamPain, func(_ uint32, p *teamPain) bool {
		return p.damagePart(s, c.now) == 0 && !slices.ContainsFunc(p.kills, func(at float64) bool { return c.now-at < s.KillTimeout })
	})
}

// addTeamPain adds a hit's damage by the body to its pain (INFERRED: after the decay, held at the cap).
func (c *Combat) addTeamPain(foe uint32, dealt float64) {
	s, p := c.teamPainSettings(), c.painOf(foe)
	p.pain, p.at = s.capped(p.damagePart(s, c.now)+dealt), c.now
}

// addTeamKill counts a kill of one of the team's made bodies by the body (INFERRED: its bonus is held for the timeout).
func (c *Combat) addTeamKill(foe uint32) {
	p := c.painOf(foe)
	p.kills = append(p.kills, c.now)
}

// TeamPainFrom is the pain the AI team holds against a body now: the decayed damage it has done to made bodies plus the bonus of
// each kill within the timeout, held at the cap (INFERRED, see above).
func (c *Combat) TeamPainFrom(foe uint32) float64 {
	p := c.teamPain[foe]
	if p == nil {
		return 0
	}
	s := c.teamPainSettings()
	kept := p.kills[:0]
	for _, at := range p.kills {
		if c.now-at < s.KillTimeout {
			kept = append(kept, at)
		}
	}
	p.kills = kept
	return s.capped(p.damagePart(s, c.now) + s.KillBonus*float64(len(kept)))
}
