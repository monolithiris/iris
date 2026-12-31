// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Custom is a custom game room's match as its MapSpec gives it (gamehost.MapSpec Custom, Owner, HeroSettings, ModeRules).
// Every rule reaches the graphs as a ruleset value (GetGameRulesetValue, rulesets.Table): the mode settings over the match's
// own values (playedRules), each team's hero settings as that team's values and its hero's (rulesets.TeamRule Values and
// Body, rulesFor). Nothing of a rule's effect is written here: the graphs that read the key make it, on the server as on the
// client. The zero value is no custom game.
type Custom struct {
	On    bool
	Owner uint64
	// PauseOnDisconnect is the room's Pause Game on Player Disconnect (gamehost.MapSpec.PauseOnDisconnect, Disconnected).
	PauseOnDisconnect bool
	// MinimumLatency is the room's Minimum Latency (gamehost.MapSpec.MinimumLatencyNS, CGOptions.minimumLatencyNS): the
	// floor of the games' round trip (server.LatencyFloor).
	MinimumLatency time.Duration
	HeroSettings   [2]gamehost.TeamSettings
	ModeRules      []gamehost.HeroSetting
	AI             []gamehost.AISpec // the room's AI players on a team (gamehost.MapSpec.CustomAI; SetAI while it plays)
	// WorkshopNative is the numeric or prepared Workshop rules from the lobby. None is left out of the recording line, not
	// written as null, so the replay reads it back nil.
	WorkshopNative json.RawMessage `json:",omitempty"`
}

// CustomOf is the custom game of a spec; the zero Custom for a match that is not one.
func CustomOf(spec gamehost.MapSpec) Custom {
	if !spec.Custom {
		return Custom{}
	}
	return Custom{On: true, Owner: spec.Owner, PauseOnDisconnect: spec.PauseOnDisconnect, MinimumLatency: time.Duration(spec.MinimumLatencyNS), HeroSettings: spec.HeroSettings, ModeRules: spec.ModeRules, AI: slices.Clone(spec.CustomAI), WorkshopNative: slices.Clone(spec.WorkshopNative)}
}

// spawnTrainingBots is the Practice Range schema's (0x0A3...60) Spawn Training Bots, true when unset. No graph of the 1.74 data
// reads it (the server's native code did): the match makes the map's training bots only while it is not false.
const spawnTrainingBots = 0x6B7A

// settingValue is a room's setting as the graphs read it, and whether the 1.74 schema allows it (rulesets.LimitOf: the
// kind, an int's or a float's bounds, an enum's choices). A setting the schema does not allow is left out.
func settingValue(s gamehost.HeroSetting) (expr.Value, bool) {
	limit, ok := rulesets.LimitOf(int(s.ID))
	if !ok {
		return nil, false
	}
	switch s.Kind {
	case gamehost.SettingBool:
		return s.Bits != 0, limit.Kind == rulesets.Bool
	case gamehost.SettingInt:
		v := int(int32(s.Bits))
		return v, limit.Kind == rulesets.Int && limit.Within(float64(v))
	case gamehost.SettingFloat:
		v := float64(math.Float32frombits(s.Bits))
		return v, limit.Kind == rulesets.Float && limit.Within(v)
	case gamehost.SettingEnum:
		return expr.Asset{GUID: guidname.TypeIdentifier | uint64(s.Bits)}, limit.Kind == rulesets.Enum && slices.Contains(limit.Choices, int(s.Bits))
	}
	return nil, false
}

// settingValues are the settings the schema allows, key to value; nil for none.
func settingValues(list []gamehost.HeroSetting) map[int]expr.Value {
	var out map[int]expr.Value
	for _, s := range list {
		if v, ok := settingValue(s); ok {
			if out == nil {
				out = map[int]expr.Value{}
			}
			out[int(s.ID)] = v
		}
	}
	return out
}

// masterVars is the game setup's +0xD8 as the viewer's client is sent it: the viewer's entity, as the first servers sent
// it, then a custom game's mode settings (CGGameRuleset.masterVars, entries of 8 bytes: the bits, the key at +0x4, the
// kind at +0x6). The client's ruleset read looks a key up there before the mode's own values, so the
// graphs the clients run themselves (0x2543 Enemy Health Bars only in the nameplate graph 0D24, 0x2544 Kill Feed only in
// 0DEA) see the room's values. Only the lobby's room check tests the list against the mode's
// schemas, not 20300. A setting settingValue does not allow is left out, as from the server's graphs. Lost in the merge
// a784ace50 and put back on 2026-11-25.
func (m *Match) masterVars(viewer *Player) []any {
	vars := []any{jamcodec.Message{"+0x0": viewer.entity}}
	for _, s := range m.custom.ModeRules {
		if _, ok := settingValue(s); ok {
			vars = append(vars, jamcodec.Message{"+0x0": s.Bits, "+0x4": s.ID, "+0x6": uint8(s.Kind)})
		}
	}
	return vars
}

// over is base with the values of top over it, a new map; base when top is empty.
func over(base, top map[int]expr.Value) map[int]expr.Value {
	if len(top) == 0 {
		return base
	}
	out := maps.Clone(base)
	if out == nil {
		out = map[int]expr.Value{}
	}
	maps.Copy(out, top)
	return out
}

// applyCustom makes the match a custom game's: its mode settings go over the played values (every graph's
// GetGameRulesetValue for the mode), each team's hero settings over that team's values of the card's ruleset (the team's
// for every hero, then the hero's own: rulesFor). Called by NewCustom before any graph starts.
func (m *Match) applyCustom(c Custom) {
	if !c.On {
		return
	}
	m.custom = c
	m.customAIDue = len(c.AI) > 0
	if mode := settingValues(c.ModeRules); mode != nil {
		m.rules = over(m.rules, mode)
		if m.deps.Graphs != nil {
			m.rulesTable = m.deps.Graphs.Rulesets().With(m.maps.ModeGUID, m.rules)
		}
	}
	for team := range c.HeroSettings {
		s := c.HeroSettings[team]
		general := settingValues(s.General)
		rule := m.teamRules[team]
		body := maps.Clone(rule.Body)
		for hero, list := range s.Heroes {
			if v := settingValues(list); v != nil {
				if body == nil {
					body = map[uint64]map[int]expr.Value{}
				}
				body[hero] = over(body[hero], v)
			}
		}
		if general == nil && len(body) == len(rule.Body) && len(s.Heroes) == 0 {
			continue
		}
		rule.Values, rule.Body = over(rule.Values, general), body
		teams := maps.Clone(m.teamRules) // the card's rules are shared data
		if teams == nil {
			teams = map[int]rulesets.TeamRule{}
		}
		teams[team] = rule
		m.teamRules = teams
	}
	m.logf("a custom game: owner %d, %d mode settings", c.Owner, len(m.rules))
}

// rosterAllows says whether the custom game's hero roster lets a player of the team play the hero: every hero outside a custom
// game and for no team. A free-for-all has one team (+0x60 4, the rulesets' m_team 4), the mode entry's only one, which the lobby
// reads as its first (heroSettings): INFERRED that the room's entry for a free-for-all mode holds that one team, as the client's
// builds a setup's teams from the ruleset's.
func (m *Match) rosterAllows(team int, hero uint64) bool {
	if !m.custom.On || team < 0 {
		return true
	}
	if m.maps.FreeForAll {
		team = 0
	}
	return team >= len(m.custom.HeroSettings) || m.custom.HeroSettings[team].Allows(hero)
}

// IsCustom reports whether the match is a custom game room's.
func (m *Match) IsCustom() bool { return m.custom.On }

// GameModeStarted implements server.GameModeStarter.
func (m *Match) GameModeStarted() bool { return m.gameModeStarted }

// StartGameMode implements server.GameModeStarter: the owner starts the custom game's mode (24018 action 5). The mode graph
// gets guidname.MessageGameModeStart once; it decides by itself what that does under the Game Mode Start rule. Before the graph got its
// first message (the world was sent to nobody yet) the start waits for it (modeWorldSent).
func (m *Match) StartGameMode() {
	if !m.custom.On || m.gameModeStarted {
		return
	}
	m.gameModeStarted = true
	m.record(map[string]any{"t": "gamemodestart", "k": m.tick})
	m.logf("the owner started the game mode")
	if m.worldSent {
		m.sendGameModeStart()
	}
}

// sendGameModeStart gives the mode graph guidname.MessageGameModeStart, the engine's message when a custom game's owner starts
// its game mode (24018 action 5, Start Game Mode): 0xF4A pos 81 notes it in #9677, which the waiting stage takes at pos 80
// (main's mode.go, origin/main). The mode graph reads the mode setting Game Mode Start (0x0D800000000025C8: All Slots Filled
// 0x25CA, the schemas' default, Immediately 0x25C9, Manual 0x25CB; 0xF4A pos 79, 7, 14: GetGameRulesetValue), and its
// waiting stage waits for the message under Manual or while the teams are not full; the other mode graphs have the same
// three-way test of the rule.
func (m *Match) sendGameModeStart() {
	if r := m.modePlay.mode; r != nil {
		m.inMode("Start Game Mode", func() { r.Receive(guidname.MessageGameModeStart, &runtime.Params{ByID: map[int]expr.Value{}}, 0) })
	}
}

// EndMatch implements server.Ender: the owner ends the custom game's match now with no winner (End Match), as a game over
// of its mode graph would end it. A match that is not a custom game's, or is over, stays as it is.
func (m *Match) EndMatch() {
	if !m.custom.On || m.over() {
		return
	}
	if m.pause.on {
		m.pause.resumeAt.Set(m.pause.wall) // a paused match's time stands: stepPause ends the pause at the next Update
	}
	m.winner.Set(nodes.NoWinner)
	m.logf("the owner ended the match")
	m.endByRules(m.now)
}

// MapAndMode are the match's map and mode GUIDs (server.Server.RestartMatch).
func (m *Match) MapAndMode() (uint64, uint64) { return m.maps.MapGUID, m.maps.ModeGUID }

// KeepID implements server.IDKeeper: the match made again in place (server.Server.RestartMatch) goes on under the id of the one it
// replaces, which the lobby knows it by.
func (m *Match) KeepID(id gamehost.MatchID) { m.id = id }
