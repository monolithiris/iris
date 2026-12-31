// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

const (
	hudGraph      = 0x4B   // starts the communication wheel on a hero's body (n12), with values its own schema gives
	speedCapGraph = 0x11A0 // holds a body's speed to #12207 of its controller (n2): the missions' units run it
	speedCapVar   = 12207

	talonPoolsGraph = 0x143A // gives a Talon unit's body its pools by the difficulty (n2)
)

// keyedBodyGUID is the 003 entity whose mover, graphs and client body the own body has. It is ownBodyGUID but for the robots 0x1403, 0x143E
// and 0x146E: their ground friction is 15 times their acceleration (DATA), so the keys do not move them, only the AI's own mover does.
// 0x14ED is the same robot (model, animations, voice, graphs) with a mover for the keys. INFERRED: the server's choice.
func (p *Player) keyedBodyGUID() uint64 {
	if p.hero.NPC {
		if own, ok := p.m.deps.Movers.Of(p.ownBodyGUID()); ok && own.AccelGround < own.DecelGroundBase {
			return guidname.EntityTrainingBot16E
		}
	}
	return p.ownBodyGUID()
}

// npcGraphs adds to an NPC body what its definition does not name: the communication wheel for a player's, and the own body's values
// and speed for one another definition moves (keyedBodyGUID).
func (m *Match) npcGraphs(p *Player, cfg *driver.Config) {
	if !p.hero.NPC {
		return
	}
	own := m.deps.Graphs.Bodies()[p.ownBodyGUID()]
	if cfg.Body != p.ownBodyGUID() {
		cfg.Overrides = map[int][]runtime.VarValue{}
		for _, g := range own.Graphs {
			cfg.Overrides[g.Graph] = entities.Overrides(g, nil, m.deps.Names)
		}
		cfg.Added = append(cfg.Added, graph.BodyGraph{Graph: speedCapGraph})
		if p.controller != nil {
			m.capSpeed(p, p.controller.Comp)
		}
	}
	if p.bot == nil && m.deps.Comms != nil && !m.deps.Settings.NoComms && !slices.ContainsFunc(own.Graphs, func(g graph.BodyGraph) bool { return g.Graph == hudGraph }) {
		cfg.Added = append(cfg.Added, m.wheelGraph())
	}
}

// difficultyOf is the difficulty (archives.Normal to Legendary) the player's body has its stats of: the one a command asked for the NPC it
// plays, else the mission's; 0 with neither.
func (m *Match) difficultyOf(p *Player) int {
	switch asked := p.difficulties[p.hero.GUID]; {
	case asked != 0:
		return int(asked)
	case m.waves != nil:
		return m.waves.mission.Difficulty
	}
	return 0
}

// tune gives a script of the player's body, or of its AI, the difficulty and an NPC bot's profile. A person who plays an NPC has the profile
// when a command asked for a difficulty: the unit's damage, with no other trait of an AI (BodyWorld.Played).
func (m *Match) tune(p *Player, s *driver.BodyScript) {
	level := m.difficultyOf(p)
	if level == 0 {
		return
	}
	s.World.Difficulty = level
	if !p.npc() {
		if p.difficulties[p.hero.GUID] == 0 {
			return
		}
		s.World.Played = true
	}
	at := archives.Mission{Difficulty: level}
	values, err := m.deps.Graphs.AIDifficultyProfile(p.ownBodyGUID(), at.Identifier())
	if err != nil || values == nil {
		values = at.Profile(p.hero.GUID) // an older data pack has no profile records
	}
	s.World.AIValues = values
}

// capSpeed gives the body's controller the own definition's share of the speed the body has (keyedBodyGUID).
func (m *Match) capSpeed(p *Player, controller *runtime.Component) {
	own, _ := m.deps.Movers.Of(p.ownBodyGUID())
	if keyed, ok := m.deps.Movers.Of(p.keyedBodyGUID()); ok && keyed.RunForward > own.RunForward {
		controller.Set(speedCapVar, own.RunForward/keyed.RunForward)
	}
}

// keepsPeace reports whether the AI of a player's NPC bot perceives nobody (0xC10 n4 and 0xD7D n4, a range of 0: the Practice Range's and the
// tutorial's robots), so that it never fights by itself. INFERRED: the server picks its targets and fires for it.
func (br *botBrain) keepsPeace(p *Player) bool {
	radius, sees := br.engine.PerceptionRange(p.entity, aiSight)
	return sees && radius == 0 && p.npc() && p.bot.owner != nil
}

// wheelGraph is the communication wheel with the values 0x4B gives it on a hero's body. INFERRED: the bodies of the Practice Range's bots and of
// the mission units have no 0x4B (DATA), so a player in one gets the wheel from the server.
func (m *Match) wheelGraph() graph.BodyGraph {
	wheel := graph.BodyGraph{Graph: comms.WheelGraph}
	hud, own := m.deps.Graphs.Graph(hudGraph), m.deps.Graphs.Graph(comms.WheelGraph)
	if hud == nil || own == nil {
		return graph.BodyGraph{Graph: graph.NoGraph}
	}
	inputs := data.Lst(data.Obj(own.Fields[stuname.M_subscriptConfiguration])[stuname.M_inputs])
	for _, entry := range data.Lst(data.Obj(hud.Fields["m_publicSchema"])["m_entries"]) {
		if slices.ContainsFunc(inputs, func(in any) bool { return data.Obj(in)["m_dstDecl"] == data.Obj(entry)["m_decl"] }) {
			wheel.Overrides = append(wheel.Overrides, entry)
		}
	}
	return wheel
}
