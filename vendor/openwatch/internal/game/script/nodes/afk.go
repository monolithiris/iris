// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Server-side AFK and inactivity nodes:
// - STUStatescriptActionBootPlayer {m_player, m_reason} (0x0CA2, 0x0D2A, 0x0F44, 0x194E)
// - STUStatescriptStateShowAFKWarning {m_countDownTime} (0x0D2A, 0x0F44, 0x194E: 15s countdown -> 20317)
// - STUStatescriptActionResetAFKTimer {m_targets} (0x0BDE, 0x0C43, 0x1131, 0x224E)
// - STUStatescriptStatePauseAFKForPlayer {m_player} (0x1A5A)
// - STUStatescriptStatePauseAllAFK {}
// - STUStatescriptStateAFKSettings (0x0C8C, 0x0D0B, 0x0D28, 0x0F60, 0x0F73, 0x100B, 0x197B, 0x1A59)

// AFKSettings holds the evaluated fields of a mode graph's STUStatescriptStateAFKSettings state.
type AFKSettings struct {
	EnableAFK              bool
	HasIdleTimeout         bool
	IdleTimeout            float64
	CombatEnabled          bool
	HasCombatTimeout       bool
	CombatTimeout          float64
	CombatMinParticipants  int
	CombatIgnorePassives   bool
	CombatNoXPOnly         bool
	CombatNoXPCanReset     bool
	CombatCarryOverRounds  bool
	CustomGameAccMoveCheck bool
	InActiveCombat         bool
}

// AFKResetter is a world that resets a player's inactivity countdown.
type AFKResetter interface {
	ResetAFKTimer(player uint32)
}

// AFKWorld is a world that tracks inactivity warnings, AFK settings, pauses, timer resets, and boots.
type AFKWorld interface {
	AFKResetter
	BootPlayer(player uint32, reason int)
	AFKWarn(player uint32, active bool, countdownSeconds float64)
	PauseAFK(player uint32, key *runtime.State, paused bool)
	SetAFKSettings(key *runtime.State, settings AFKSettings, on bool)
}

func registerAFK(r *runtime.Registry) {
	r.Handler(bootPlayer, "STUStatescriptActionBootPlayer")
	r.Handler(resetAFKTimer, "STUStatescriptActionResetAFKTimer")
	r.State(func(s *runtime.State) runtime.Hooks { return &showAFKWarning{Base: runtime.Base{State: s}} }, "STUStatescriptStateShowAFKWarning")
	r.State(func(s *runtime.State) runtime.Hooks { return &pauseAFKForPlayer{Base: runtime.Base{State: s}} }, "STUStatescriptStatePauseAFKForPlayer")
	r.State(func(s *runtime.State) runtime.Hooks { return &pauseAllAFK{Base: runtime.Base{State: s}} }, "STUStatescriptStatePauseAllAFK")
	r.State(func(s *runtime.State) runtime.Hooks { return &afkSettingsState{Base: runtime.Base{State: s}} }, "STUStatescriptStateAFKSettings")
}

func bootPlayer(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(AFKWorld); ok {
		var player uint32
		if cfg := node.Fields["m_player"]; cfg != nil {
			player = expr.ToEntity(inst.Evaluate(cfg, nil))
		} else {
			player = inst.Comp.Entity
		}
		if player != 0 {
			world.BootPlayer(player, data.Int(node.Fields["m_reason"]))
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

func resetAFKTimer(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if world, ok := inst.Comp.World.(AFKResetter); ok {
		if cfg := node.Fields["m_targets"]; cfg != nil {
			for _, id := range expr.Entities(inst.EvaluateRef(cfg, nil)) {
				if id != 0 {
					world.ResetAFKTimer(id)
				}
			}
		} else if inst.Comp.Entity != 0 {
			world.ResetAFKTimer(inst.Comp.Entity)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

type showAFKWarning struct{ runtime.Base }

func (s *showAFKWarning) OnEnter() {
	world, ok := s.Inst.Comp.World.(AFKWorld)
	if !ok {
		return
	}
	secs := 15.0
	if raw := s.Field("m_countDownTime"); raw != nil {
		if data.Obj(raw) != nil {
			if v := s.Inst.Evaluate(raw, nil); v != nil {
				secs = expr.Float(v)
			}
		} else if f := data.Float(raw); f > 0 {
			secs = f
		}
	}
	world.AFKWarn(s.Inst.Comp.Entity, true, secs)
}

func (s *showAFKWarning) OnEnd(bool) {
	if world, ok := s.Inst.Comp.World.(AFKWorld); ok {
		world.AFKWarn(s.Inst.Comp.Entity, false, 0)
	}
}

type pauseAFKForPlayer struct {
	runtime.Base
	player uint32
}

func (s *pauseAFKForPlayer) OnEnter() {
	world, ok := s.Inst.Comp.World.(AFKWorld)
	if !ok {
		return
	}
	if cfg := s.Field("m_player"); cfg != nil {
		s.player = expr.ToEntity(s.Inst.Evaluate(cfg, nil))
	} else {
		s.player = s.Inst.Comp.Entity
	}
	if s.player != 0 {
		world.PauseAFK(s.player, s.State, true)
	}
}

func (s *pauseAFKForPlayer) OnEnd(bool) {
	if s.player != 0 {
		if world, ok := s.Inst.Comp.World.(AFKWorld); ok {
			world.PauseAFK(s.player, s.State, false)
		}
	}
}

type pauseAllAFK struct{ runtime.Base }

func (s *pauseAllAFK) OnEnter() {
	if world, ok := s.Inst.Comp.World.(AFKWorld); ok {
		world.PauseAFK(0, s.State, true)
	}
}

func (s *pauseAllAFK) OnEnd(bool) {
	if world, ok := s.Inst.Comp.World.(AFKWorld); ok {
		world.PauseAFK(0, s.State, false)
	}
}

type afkSettingsState struct{ runtime.Base }

func (s *afkSettingsState) OnEnter() {
	world, ok := s.Inst.Comp.World.(AFKWorld)
	if !ok {
		return
	}
	cfg := AFKSettings{
		EnableAFK:              s.evalBool("m_enableAFK", true),
		CombatEnabled:          s.evalBool("m_combatAFKEnabled", false),
		CombatMinParticipants:  s.evalInt("m_combatAFKMinParticipants", 0),
		CombatIgnorePassives:   s.evalBool("m_combatAFKIgnorePassives", false),
		CombatNoXPOnly:         s.evalBool("m_combatAFKNoXPOnly", false),
		CombatNoXPCanReset:     s.evalBool("m_combatAFKNoXPCanReset", false),
		CombatCarryOverRounds:  s.evalBool("m_combatAFKCarryOverRounds", false),
		CustomGameAccMoveCheck: s.evalBool("m_customGameAccMoveCheck", false),
		InActiveCombat:         s.evalBool("m_inActiveCombat", true),
	}
	if raw := s.Field("m_idleAFKTimeout"); raw != nil {
		if v := s.evalNumber(raw); v > 0 {
			cfg.HasIdleTimeout = true
			cfg.IdleTimeout = v
		}
	}
	if raw := s.Field("m_combatAFKTimeout"); raw != nil {
		if v := s.evalNumber(raw); v > 0 {
			cfg.HasCombatTimeout = true
			cfg.CombatTimeout = v
		}
	}
	world.SetAFKSettings(s.State, cfg, true)
}

func (s *afkSettingsState) OnEnd(bool) {
	if world, ok := s.Inst.Comp.World.(AFKWorld); ok {
		world.SetAFKSettings(s.State, AFKSettings{}, false)
	}
}

func (s *afkSettingsState) evalBool(field string, fallback bool) bool {
	raw := s.Field(field)
	if raw == nil {
		return fallback
	}
	if data.Obj(raw) != nil {
		v := s.Inst.Evaluate(raw, nil)
		if v == nil {
			return fallback
		}
		return expr.Truthy(v)
	}
	return data.Truthy(raw)
}

func (s *afkSettingsState) evalInt(field string, fallback int) int {
	raw := s.Field(field)
	if raw == nil {
		return fallback
	}
	if data.Obj(raw) != nil {
		if v := s.Inst.Evaluate(raw, nil); v != nil {
			return expr.Int(v)
		}
		return fallback
	}
	return data.Int(raw)
}

func (s *afkSettingsState) evalNumber(raw any) float64 {
	if data.Obj(raw) != nil {
		if v := s.Inst.Evaluate(raw, nil); v != nil {
			return expr.Float(v)
		}
		return 0
	}
	return data.Float(raw)
}
