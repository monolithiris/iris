// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package servertest has a match with no game in it, for tests of the game server's transport and of the programs
// that run it.
package servertest

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/outbox"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Player is a player of a Match.
type Player struct {
	mu    sync.Mutex // guards taken
	spec  gamehost.PlayerSpec
	hero  uint64
	gone  bool
	out   outbox.Outbox
	taken int
	bots  int    // the bots it spawned
	steer uint32 // the entity of the bot it steers, 0 for none
	made  []gamehost.Bot
}

func (p *Player) Account() uint64        { return p.spec.Account }
func (p *Player) Name() string           { return p.spec.Name }
func (p *Player) Describe() string       { return p.spec.Name }
func (p *Player) Team() int              { return p.spec.Team }
func (p *Player) Role() int              { return p.spec.Role }
func (p *Player) Card() json.RawMessage  { return p.spec.Card }
func (p *Player) Gone() bool             { return p.gone }
func (p *Player) Spawned() bool          { return p.out != nil }
func (p *Player) HasClient() bool        { return p.out != nil }
func (p *Player) Attach(o outbox.Outbox) { p.out = o }
func (p *Player) TakeCommands([]commands.Command) {
	p.mu.Lock()
	p.taken++
	p.mu.Unlock()
}

// Match is a match whose players only connect and leave.
type Match struct {
	id      gamehost.MatchID
	spec    gamehost.MapSpec
	card    uint64
	players []*Player
	onLeave func(server.Player)
	ended   bool
	over    bool // EndGame's
	loaded  atomic.Int32
}

func (m *Match) ID() gamehost.MatchID { return m.id }

// KeepID implements server.IDKeeper.
func (m *Match) KeepID(id gamehost.MatchID) { m.id = id }

func (m *Match) Label() string   { return m.id.Label() }
func (m *Match) MapName() string { return "Test Map" }
func (m *Match) Card() uint64    { return m.card }
func (m *Match) Ranked() bool {
	for _, p := range m.players {
		if p.spec.Rank != nil {
			return true
		}
	}
	return false
}
func (m *Match) Ended() bool      { return m.ended }
func (m *Match) Started() float64 { return 1 }
func (m *Match) AddPlayer(spec gamehost.PlayerSpec) (server.Player, error) {
	p := &Player{spec: spec, hero: spec.Hero}
	m.players = append(m.players, p)
	return p, nil
}
func (m *Match) Players() []server.Player {
	out := make([]server.Player, len(m.players))
	for i, p := range m.players {
		out[i] = p
	}
	return out
}
func (m *Match) Update(float64, int, int) {}
func (m *Match) Leave(p server.Player, reason string) {
	fp := p.(*Player)
	if fp.gone {
		return
	}
	fp.gone = true
	m.onLeave(p)
	for _, o := range m.players {
		if !o.gone {
			return
		}
	}
	m.ended = true
}
func (m *Match) FreePlaces() []int {
	teams := 2
	if m.spec.FreeForAll {
		teams = 1
	}
	free := make([]int, teams)
	for t := range free {
		free[t] = m.spec.TeamSizes[t]
	}
	for _, p := range m.players {
		if !p.gone && p.spec.Team < teams {
			free[p.spec.Team]--
		}
	}
	return free
}
func (m *Match) RolesTaken() []map[int]int {
	out := []map[int]int{{}, {}}
	for _, p := range m.players {
		if !p.gone && p.spec.Role != 0 && p.spec.Team < 2 {
			out[p.spec.Team][p.spec.Role]++
		}
	}
	return out
}
func (m *Match) WaitingForPlayers() bool { return true }
func (m *Match) InstanceMessage(server.Player) jamcodec.Message {
	return jamcodec.Message{}
}
func (m *Match) RemoteMovements(server.Player) []*world.EntityUpdate  { return nil }
func (m *Match) BreakableField() []byte                               { return nil }
func (m *Match) TimeDilation(server.Player, int) world.Dilation       { return 0 }
func (m *Match) CommandAck(server.Player, int) uint32                 { return 0 }
func (m *Match) MapLoaded(server.Player, float64)                     { m.loaded.Add(1) }
func (m *Match) GameMessage(server.Player, jamcodec.Message, float64) {}
func (m *Match) ChangeTeam(p server.Player, team int) error {
	if m.spec.FreeForAll || (team != 0 && team != 1) {
		return gamehost.ErrNoTeam
	}
	p.(*Player).spec.Team = team
	return nil
}

func (m *Match) SwitchHero(p server.Player, hero uint64, _ ...gamehost.Difficulty) {
	p.(*Player).hero = hero
}
func (m *Match) SkinChanged(p server.Player, hero uint64, _ gamehost.Skin) bool {
	return p.(*Player).hero == hero
}
func (m *Match) Snapshot() gamehost.MatchSnapshot {
	s := gamehost.MatchSnapshot{Label: m.Label(), Map: m.MapName(), Started: 1, Players: []gamehost.SnapshotPlayer{}}
	for _, p := range m.players {
		state := "loading"
		if p.HasClient() {
			state = "playing"
		}
		s.Players = append(s.Players, gamehost.SnapshotPlayer{Name: p.spec.Name, Team: p.spec.Team + 1, State: state})
	}
	return s
}

// Loaded is how many times a game said its map was loaded.
func (m *Match) Loaded() int { return int(m.loaded.Load()) }

var _ server.Tester = (*Match)(nil)

// FillUltimate implements server.Tester: the match has no heroes, so the share is the charge of an ultimate of cost 1.
func (m *Match) FillUltimate(_ server.Player, share float64) (gamehost.Ultimate, error) {
	return gamehost.Ultimate{Charge: share, Cost: 1}, nil
}

// SetRemainingTime implements server.Tester. Without a mode graph there is no phase timer to set.
func (m *Match) SetRemainingTime(server.Player, float64, ...gamehost.PhaseOptions) (gamehost.PhaseTime, error) {
	return gamehost.PhaseTime{}, gamehost.ErrNoPhaseTimer
}

var (
	_ server.GameEnder = (*Match)(nil)
	_ server.Canceller = (*Match)(nil)
)

// EndGame implements server.GameEnder: the match is over (GameOver), and its players stay in it.
func (m *Match) EndGame(server.Player, gamehost.GameEnd) error {
	if m.over {
		return gamehost.ErrMatchEnded
	}
	m.over = true
	return nil
}

// GameOver reports whether EndGame ended the match.
func (m *Match) GameOver() bool { return m.over }

// Cancel implements server.Canceller: the match files no results anyway.
func (m *Match) Cancel(bool) {}

// HasResult implements server.Canceller.
func (m *Match) HasResult() bool { return true }

// PlayedFor implements server.Canceller: long, so that a leave cancels nothing.
func (m *Match) PlayedFor() float64 { return 3600 }

// SpawnBot implements server.Tester: the match counts the player's bots, up to gamehost.MaxBots; hero 0 is no hero.
func (m *Match) SpawnBot(p server.Player, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error) {
	if hero == 0 {
		return gamehost.Bot{}, gamehost.ErrUnknownHero
	}
	var option gamehost.BotOptions
	if len(options) > 1 || (len(options) == 1 && options[0].Team != gamehost.BotEnemy && options[0].Team != gamehost.BotSelf) {
		return gamehost.Bot{}, gamehost.ErrBotTeam
	}
	if len(options) == 1 {
		option = options[0]
	}
	bots := 0
	for _, o := range m.players {
		if !o.gone {
			bots += o.bots
		}
	}
	if bots >= gamehost.MaxBots {
		return gamehost.Bot{}, gamehost.ErrTooManyBots
	}
	fp := p.(*Player)
	fp.bots++
	b := gamehost.Bot{Entity: uint32(bots + 1), Name: fmt.Sprintf("Bot%d", bots+1), Match: m.id}
	fp.made = append(fp.made, b)
	if option.Puppet {
		fp.steer = b.Entity
	}
	return b, nil
}

// RemoveBots implements server.Tester.
func (m *Match) RemoveBots(p server.Player) int {
	fp := p.(*Player)
	n := fp.bots
	fp.bots, fp.made, fp.steer = 0, nil, 0
	return n
}

var _ server.BotController = (*Match)(nil)

// Puppet implements server.BotController: it steers the player's newest bot, the match having no crosshair, or gives the
// control back when one is steered.
func (m *Match) Puppet(p server.Player) (gamehost.Puppeting, error) {
	fp := p.(*Player)
	if fp.steer != 0 {
		fp.steer = 0
		return gamehost.Puppeting{}, nil
	}
	if len(fp.made) == 0 {
		return gamehost.Puppeting{}, gamehost.ErrNoBot
	}
	b := fp.made[len(fp.made)-1]
	fp.steer = b.Entity
	return gamehost.Puppeting{Active: true, Bot: b}, nil
}

// RemoveBot implements server.BotController: the bot the player steers, else its newest.
func (m *Match) RemoveBot(p server.Player) (gamehost.Bot, error) {
	fp := p.(*Player)
	if len(fp.made) == 0 {
		return gamehost.Bot{}, gamehost.ErrNoBot
	}
	i := len(fp.made) - 1
	for j, b := range fp.made {
		if b.Entity == fp.steer {
			i = j
		}
	}
	b := fp.made[i]
	fp.made = append(fp.made[:i], fp.made[i+1:]...)
	fp.bots--
	fp.steer = 0
	return b, nil
}

// Factory makes Matches. Made lists them in order.
type Factory struct {
	mu   sync.Mutex // guards next and made
	next int64
	made []*Match
}

// NewMatch is a server.NewMatchFunc.
func (f *Factory) NewMatch(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	m := &Match{id: gamehost.MatchID{f.next, f.next * 1000}, spec: spec, card: card, onLeave: onLeave}
	f.made = append(f.made, m)
	return m, nil
}

// Made are the matches made so far.
func (f *Factory) Made() []*Match {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Match(nil), f.made...)
}
