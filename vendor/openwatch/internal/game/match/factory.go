// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"

	"openwatch/internal/catalog"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// ErrUnknownMap is a map the server cannot host in a mode: no data for it, or a mode its loading needs a script for.
var ErrUnknownMap = errors.New("match: the server cannot host this map in this mode")

// Factory makes the matches of a game server.
type Factory struct{ deps *Deps }

// NewFactory returns a factory over the shared data.
func NewFactory(deps *Deps) *Factory { return &Factory{deps} }

// NewMatch is a server.NewMatchFunc.
func (f *Factory) NewMatch(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
	var game catalog.GameMap
	if spec.Practice {
		game = f.deps.Maps.Practice()
		game.TeamSizes = spec.TeamSizes
	} else if spec.Loose {
		game = f.deps.Maps.Loose(spec.MapGUID, spec.ModeGUID, spec.ModeName, spec.FreeForAll, spec.TeamSizes[:])
	} else {
		var ok bool
		game, ok = f.deps.Maps.Find(spec.MapGUID, spec.ModeGUID, spec.ModeName, spec.FreeForAll, spec.TeamSizes[:])
		if !ok {
			return nil, ErrUnknownMap
		}
	}
	for _, a := range spec.AI {
		game.AI = append(game.AI, catalog.AITeam{Team: a.Team, Level: a.Level})
	}
	game.Fill, game.Roles = spec.Fill, spec.Roles
	game.RulesCard = spec.RulesCard
	if spec.Custom {
		game.PremadeRuleset = spec.PremadeRuleset
	}
	custom := CustomOf(spec)
	if spec.Workshop != "" && len(custom.WorkshopNative) == 0 {
		return nil, errors.New("the Workshop text must be prepared before starting the match")
	}
	var rules *preparedWorkshop
	if len(custom.WorkshopNative) > 0 {
		var err error
		rules, err = compileNativeWorkshop(f.deps, custom.WorkshopNative)
		if err != nil {
			return nil, err
		}
	}
	return newCustom(f.deps, game, card, custom, rules, onLeave), nil
}
