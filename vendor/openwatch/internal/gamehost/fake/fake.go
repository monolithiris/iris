// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package fake is an in-memory gamehost.GameHost for tests. It models what the lobby can observe of a game
// server (who is in which match, who has connected, who was sent home) without running any game. Tests drive
// the part a real game would play with Connect and Disconnect.
package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"openwatch/internal/gamehost"
)

const eventBuffer = 1024

// Host is a fake game server.
type Host struct {
	mu       sync.Mutex // guards the fields below
	matches  []*match
	handoffs map[uint64]*player // by connection id, until the game connects
	nextConn uint64
	nextID   int64
	nextBot  int
	info     gamehost.HostInfo
	events   chan gamehost.Event
}

type match struct {
	id        gamehost.MatchID
	card      uint64
	spec      gamehost.MapSpec
	ended     bool
	over      bool // GameOver's and EndGame's
	cancelled bool // CancelMatch's
	players   []*player
	startedAt float64
	// gameModeStarted is set by StartGameMode, endedEarly by EndMatch, end and endedBy by EndGame.
	gameModeStarted bool
	endedEarly      bool
	end             gamehost.GameEnd
	endedBy         uint64
	restarts        int // RestartMatch's
}

type player struct {
	spec      gamehost.PlayerSpec
	match     *match
	conn      uint64 // its hand-off's
	hero      uint64
	skin      gamehost.Skin
	connected bool
	gone      bool
	going     bool     // the server took it out of the match
	ult       *float64 // the share of the ultimate's cost the last FillUltimate set
	phase     *float64 // the seconds the last SetRemainingTime set
	bots      []uint64 // the heroes of the bots it spawned
	botInfo   []gamehost.Bot
	puppet    uint32 // the entity of the bot it steers, 0 for none
}

var _ gamehost.GameHost = (*Host)(nil)
var _ gamehost.CustomHost = (*Host)(nil)

// New returns a fake game server that reports info as its address.
func New(info gamehost.HostInfo) *Host {
	return &Host{
		handoffs: map[uint64]*player{},
		info:     info,
		events:   make(chan gamehost.Event, eventBuffer),
	}
}

// Close ends the event stream.
func (h *Host) Close() { close(h.events) }

// Events implements gamehost.GameHost.
func (h *Host) Events() <-chan gamehost.Event { return h.events }

func (h *Host) CreateMatch(_ context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	m := &match{id: gamehost.MatchID{h.nextID, h.nextID * 1000}, card: card, spec: spec, startedAt: float64(h.nextID)}
	h.matches = append(h.matches, m)
	return h.add(m, players), nil
}

func (h *Host) JoinMatch(_ context.Context, id gamehost.MatchID, players []gamehost.PlayerSpec) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	if m == nil || m.ended || m.cancelled {
		return nil, gamehost.ErrMatchEnded
	}
	ranked := m.ranked()
	for _, spec := range players {
		if ranked || spec.Rank != nil {
			if p := h.playerIn(spec.Account, id); p != nil && !p.gone {
				return nil, gamehost.ErrAlreadySeated
			}
		}
	}
	return h.add(m, players), nil
}

// add seats players in m and returns their handoffs; the caller holds the lock.
func (h *Host) add(m *match, specs []gamehost.PlayerSpec) []gamehost.Handoff {
	out := make([]gamehost.Handoff, 0, len(specs))
	for _, spec := range specs {
		p := &player{spec: spec, match: m, hero: spec.Hero, skin: spec.Skins[spec.Hero]}
		m.players = append(m.players, p)
		h.nextConn++
		p.conn = h.nextConn
		h.handoffs[h.nextConn] = p
		var in, outKey gamehost.Key
		in[0], outKey[0] = byte(h.nextConn), byte(h.nextConn)+1
		out = append(out, gamehost.Handoff{Conn: h.nextConn, KeyIn: in, KeyOut: outKey, Match: m.id})
	}
	return out
}

func (h *Host) find(id gamehost.MatchID) *match {
	for _, m := range h.matches {
		if m.id == id {
			return m
		}
	}
	return nil
}

func (h *Host) OpenMatches(_ context.Context, card uint64) ([]gamehost.RoomInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var rooms []gamehost.RoomInfo
	for _, m := range h.matches {
		if card == 0 || m.card != card || m.ended || m.cancelled {
			continue
		}
		free := m.free()
		open := false
		for _, n := range free {
			open = open || n > 0
		}
		if open {
			rooms = append(rooms, gamehost.RoomInfo{Match: m.id, MapName: m.spec.ModeName, MapGUID: m.spec.MapGUID, Waiting: true,
				Free: free, Roles: m.roles(), Accounts: m.accounts(), Started: m.startedAt})
		}
	}
	return rooms, nil
}

// free is the open places per team (one entry for free for all).
func (m *match) free() []int {
	teams := 2
	if m.spec.FreeForAll {
		teams = 1
	}
	free := make([]int, teams)
	for t := range free {
		free[t] = m.spec.TeamSizes[t]
	}
	for _, p := range m.players {
		if t := teamIndex(p, teams); !p.gone && t >= 0 {
			free[t]--
		}
	}
	return free
}

// teamIndex is the player's entry in the per-team lists (free for all has one entry), or -1.
func teamIndex(p *player, teams int) int {
	if teams == 1 {
		return 0
	}
	if p.spec.Team < teams {
		return p.spec.Team
	}
	return -1
}

// accounts is, per team, the accounts of the players who did not leave.
func (m *match) accounts() [][]uint64 {
	teams := len(m.free())
	out := make([][]uint64, teams)
	for _, p := range m.players {
		if t := teamIndex(p, teams); !p.gone && t >= 0 {
			out[t] = append(out[t], p.spec.Account)
		}
	}
	return out
}

// roles is, per team, how many players play each role of the role queue.
func (m *match) roles() []map[int]int {
	teams := len(m.free())
	out := make([]map[int]int, teams)
	for t := range out {
		out[t] = map[int]int{}
	}
	for _, p := range m.players {
		if t := teamIndex(p, teams); !p.gone && p.spec.Role != 0 && t >= 0 {
			out[t][p.spec.Role]++
		}
	}
	return out
}

func (h *Host) Lineup(_ context.Context, id gamehost.MatchID) ([]gamehost.LineupEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []gamehost.LineupEntry
	if m := h.find(id); m != nil {
		for _, p := range m.players {
			if !p.gone && p.spec.Team != gamehost.SpectatorTeam { // the loading screen lists the teams, as the game server's
				out = append(out, gamehost.LineupEntry{Account: p.spec.Account, Team: p.spec.Team, Role: p.spec.Role, Card: p.spec.Card})
			}
		}
	}
	return out, nil
}

func (h *Host) PlayerOf(_ context.Context, account uint64) (*gamehost.PlayerInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.info1(account, nil), nil
}

func (h *Host) Elsewhere(_ context.Context, account uint64, id gamehost.MatchID) (*gamehost.PlayerInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.info1(account, &id), nil
}

// info1 finds the account's live player; with notIn, only one in another match.
func (h *Host) info1(account uint64, notIn *gamehost.MatchID) *gamehost.PlayerInfo {
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && !p.gone && (notIn == nil || m.id != *notIn) {
				return &gamehost.PlayerInfo{Account: account, Name: p.spec.Name, Match: m.id, Waiting: m.card != 0 && !p.connected}
			}
		}
	}
	return nil
}

func (h *Host) TakeOut(_ context.Context, account uint64, id gamehost.MatchID, _ string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playerIn(account, id)
	if p == nil || p.gone {
		return "had left already", nil
	}
	p.going = true
	if p.connected {
		return "sent to the menu", nil
	}
	h.leave(p)
	return "left before its game connected", nil
}

func (h *Host) GoingHome(_ context.Context, account uint64, id gamehost.MatchID) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playerIn(account, id)
	return p != nil && p.going, nil
}

func (h *Host) playerIn(account uint64, id gamehost.MatchID) *player {
	if m := h.find(id); m != nil {
		for i := len(m.players) - 1; i >= 0; i-- {
			p := m.players[i]
			if p.spec.Account == account {
				return p
			}
		}
	}
	return nil
}

func (h *Host) SwitchHero(_ context.Context, account, hero uint64, _ ...gamehost.Difficulty) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && p.connected && !p.gone {
				p.hero = hero
				p.skin = p.spec.Skins[hero]
				return true, nil
			}
		}
	}
	return false, nil
}

// ChangeTeam puts the player on the team; Lineup and Snapshot show it. The fake keeps no team sizes.
func (h *Host) ChangeTeam(_ context.Context, account uint64, team int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	switch {
	case p == nil:
		return gamehost.ErrNotPlaying
	case team != 0 && team != 1, p.match.spec.FreeForAll: // as the game server's: no move to the spectators either
		return gamehost.ErrNoTeam
	}
	p.spec.Team = team
	return nil
}

// ChooseSide knows no sides: the fake runs no game mode.
func (h *Host) ChooseSide(_ context.Context, account uint64, _ gamehost.Side) (gamehost.SideChoice, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.playing(account) == nil {
		return gamehost.SideChoice{}, gamehost.ErrNotPlaying
	}
	return gamehost.SideChoice{}, gamehost.ErrNoSides
}

func (h *Host) SendHome(_ context.Context, account uint64) (int, error) {
	return h.sendHome(func(p *player) bool { return p.spec.Account == account }), nil
}

func (h *Host) SendAllHome(context.Context) (int, error) {
	return h.sendHome(func(*player) bool { return true }), nil
}

func (h *Host) sendHome(want func(*player) bool) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	count := 0
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.connected && !p.gone && want(p) {
				p.going = true
				count++
			}
		}
	}
	return count
}

func (h *Host) SkinChanged(_ context.Context, account, hero uint64, skin gamehost.Skin) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && p.connected && !p.gone {
				if p.hero != hero {
					return false, nil
				}
				p.skin = skin
				return true, nil
			}
		}
	}
	return false, nil
}

// ReleaseHandoff gives up a seat whose game will not connect: the player leaves the match.
func (h *Host) ReleaseHandoff(_ context.Context, conn uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p, ok := h.handoffs[conn]; ok {
		delete(h.handoffs, conn)
		if !p.gone {
			h.leave(p)
		}
	}
	return nil
}

func (h *Host) Snapshot(context.Context) ([]gamehost.MatchSnapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []gamehost.MatchSnapshot{}
	for _, m := range h.matches {
		s := gamehost.MatchSnapshot{Label: m.id.Label(), Match: m.id, Card: m.card, Map: m.spec.ModeName, Over: m.over, Started: m.startedAt, Players: []gamehost.SnapshotPlayer{}}
		for _, p := range m.players {
			state := "loading"
			if p.connected {
				state = "playing"
			}
			s.Players = append(s.Players, gamehost.SnapshotPlayer{Name: p.spec.Name, Team: p.spec.Team + 1, State: state})
		}
		out = append(out, s)
	}
	return out, nil
}

func (h *Host) Info(context.Context) (gamehost.HostInfo, error) { return h.info, nil }

func (h *Host) NotifySafeLeave(_ context.Context, id gamehost.MatchID, departed uint64, team int, recipients []uint64) ([]uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	if m == nil || m.ended || m.spec.FreeForAll || !m.ranked() || m.card == 0 || team < 0 || team >= 2 {
		return nil, nil
	}
	var sent []uint64
	for _, p := range m.players {
		if p.gone || !p.connected {
			continue
		}
		if p.spec.Account == departed {
			return nil, nil
		}
		if p.spec.Team == team && !p.going && slices.Contains(recipients, p.spec.Account) {
			sent = append(sent, p.spec.Account)
		}
	}
	return sent, nil
}

// playing is the account's player whose game is connected and who has not left; the caller holds the lock.
func (h *Host) playing(account uint64) *player {
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && p.connected && !p.gone {
				return p
			}
		}
	}
	return nil
}

// FillUltimate keeps the share with the player (UltShare); the fake's ultimate costs 1.
func (h *Host) FillUltimate(_ context.Context, account uint64, share float64) (gamehost.Ultimate, error) {
	if !(share >= 0 && share <= 1) {
		return gamehost.Ultimate{}, gamehost.ErrShare
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	if p == nil {
		return gamehost.Ultimate{}, gamehost.ErrNotPlaying
	}
	p.ult = &share
	return gamehost.Ultimate{Charge: share, Cost: 1}, nil
}

// HealPlayer answers a full hero.
func (h *Host) HealPlayer(_ context.Context, account uint64, share float64) (gamehost.Health, error) {
	if !(share >= 0 && share <= 1) {
		return gamehost.Health{}, gamehost.ErrShare
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.playing(account) == nil {
		return gamehost.Health{}, gamehost.ErrNotPlaying
	}
	return gamehost.Health{Total: 1, Most: 1}, nil
}

// ToggleBoost keeps no boost: it is on at every call.
func (h *Host) ToggleBoost(_ context.Context, account uint64, _ gamehost.Boost, name string) (gamehost.Boosted, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.playing(account) == nil {
		return gamehost.Boosted{}, gamehost.ErrNotPlaying
	}
	return gamehost.Boosted{Player: name, On: true}, nil
}

// SetRemainingTime keeps the seconds with the player (PhaseSeconds); the fake has no phase whose timer they could set.
func (h *Host) SetRemainingTime(_ context.Context, account uint64, seconds float64, _ ...gamehost.PhaseOptions) (gamehost.PhaseTime, error) {
	if !(seconds > 0 && seconds <= gamehost.MaxPhaseSeconds) {
		return gamehost.PhaseTime{}, gamehost.ErrSeconds
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	if p == nil {
		return gamehost.PhaseTime{}, gamehost.ErrNotPlaying
	}
	p.phase = &seconds
	return gamehost.PhaseTime{Seconds: seconds}, nil
}

// SpawnBot keeps the bot's hero with the player who asked (Bots); hero 0 is no hero.
func (h *Host) SpawnBot(_ context.Context, account, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	switch {
	case p == nil:
		return gamehost.Bot{}, gamehost.ErrNotPlaying
	case hero == 0:
		return gamehost.Bot{}, gamehost.ErrUnknownHero
	case p.match.bots() >= gamehost.MaxBots:
		return gamehost.Bot{}, gamehost.ErrTooManyBots
	}
	var option gamehost.BotOptions
	if len(options) > 1 {
		return gamehost.Bot{}, gamehost.ErrBotTeam
	}
	if len(options) == 1 {
		option = options[0]
	}
	if option.Team != gamehost.BotEnemy && option.Team != gamehost.BotSelf {
		return gamehost.Bot{}, gamehost.ErrBotTeam
	}
	p.bots = append(p.bots, hero)
	h.nextBot++
	team := 2
	if p.spec.Team == 1 {
		team = 1
	}
	if option.Team == gamehost.BotSelf {
		team = p.spec.Team + 1
	}
	b := gamehost.Bot{Entity: uint32(h.nextBot), Name: fmt.Sprintf("Bot%d", h.nextBot), Hero: fmt.Sprintf("%X", hero), Team: team, Match: p.match.id}
	p.botInfo = append(p.botInfo, b)
	if option.Puppet {
		p.puppet = b.Entity
	}
	return b, nil
}

// Puppet steers the newest bot, the fake having no crosshair, or gives the control back when one is steered.
func (h *Host) Puppet(_ context.Context, account uint64) (gamehost.Puppeting, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	if p == nil {
		return gamehost.Puppeting{}, gamehost.ErrNotPlaying
	}
	if p.puppet != 0 {
		p.puppet = 0
		return gamehost.Puppeting{}, nil
	}
	if len(p.botInfo) == 0 {
		return gamehost.Puppeting{}, gamehost.ErrNoBot
	}
	b := p.botInfo[len(p.botInfo)-1]
	p.puppet = b.Entity
	return gamehost.Puppeting{Active: true, Bot: b}, nil
}

// RemoveBot takes away the bot the player steers, or else the newest, the fake having no crosshair.
func (h *Host) RemoveBot(_ context.Context, account uint64) (gamehost.Bot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	if p == nil {
		return gamehost.Bot{}, gamehost.ErrNotPlaying
	}
	if len(p.botInfo) == 0 {
		return gamehost.Bot{}, gamehost.ErrNoBot
	}
	i := len(p.botInfo) - 1
	for j, b := range p.botInfo {
		if b.Entity == p.puppet {
			i = j
			break
		}
	}
	b := p.botInfo[i]
	p.botInfo = append(p.botInfo[:i], p.botInfo[i+1:]...)
	p.bots = append(p.bots[:i], p.bots[i+1:]...)
	p.puppet = 0
	return b, nil
}

// RemoveBots forgets the player's bots.
func (h *Host) RemoveBots(_ context.Context, account uint64) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	if p == nil {
		return 0, gamehost.ErrNotPlaying
	}
	n := len(p.bots)
	p.bots = nil
	p.botInfo, p.puppet = nil, 0
	return n, nil
}

// bots is how many bots the match holds: its players' who have not left.
func (m *match) bots() int {
	n := 0
	for _, p := range m.players {
		if !p.gone {
			n += len(p.bots)
		}
	}
	return n
}

// UltShare is the share of the ultimate the last FillUltimate gave the account's player in a match; false for none.
func (h *Host) UltShare(account uint64) (float64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && p.ult != nil {
				return *p.ult, true
			}
		}
	}
	return 0, false
}

// EndGame keeps how the match ended and for whom (EndedAs); the match is over and its players stay in it.
func (h *Host) EndGame(_ context.Context, account uint64, end gamehost.GameEnd) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.playing(account)
	switch {
	case p == nil:
		return gamehost.ErrNotPlaying
	case p.match.over || p.match.cancelled:
		return gamehost.ErrMatchEnded
	}
	p.match.over, p.match.end, p.match.endedBy = true, end, account
	return nil
}

// EndedAs is how EndGame ended the match and the account that asked; "" for a match it did not end.
func (h *Host) EndedAs(id gamehost.MatchID) (gamehost.GameEnd, uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.find(id); m != nil {
		return m.end, m.endedBy
	}
	return "", 0
}

// CancelMatch sends every player of the account's matches home, after the Cancelled that names them.
func (h *Host) CancelMatch(_ context.Context, account, cheater uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := gamehost.ErrNotPlaying
	for _, m := range h.matches {
		if !slices.ContainsFunc(m.players, func(p *player) bool { return p.spec.Account == account && !p.gone }) {
			continue
		}
		if m.over || m.cancelled {
			if err != nil {
				err = gamehost.ErrMatchEnded
			}
			continue
		}
		m.cancelled = true
		ev := gamehost.Cancelled{Match: m.id, Cheater: cheater}
		for _, p := range m.players {
			if !p.gone {
				ev.Accounts = append(ev.Accounts, p.spec.Account)
			}
		}
		h.events <- ev
		for _, p := range m.players {
			if p.gone {
				continue
			}
			p.going = true
			if !p.connected {
				h.leave(p)
			}
		}
		err = nil
	}
	return err
}

// PhaseSeconds are the seconds the last SetRemainingTime set for the account's player in a match; false for none.
func (h *Host) PhaseSeconds(account uint64) (float64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && p.phase != nil {
				return *p.phase, true
			}
		}
	}
	return 0, false
}

// Bots are the heroes of the bots the account's player spawned and still has.
func (h *Host) Bots(account uint64) []uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []uint64
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && !p.gone {
				out = append(out, p.bots...)
			}
		}
	}
	return out
}

// Connect plays the part of the player's game connecting: a Joined event.
func (h *Host) Connect(account uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && !p.gone && !p.connected {
				p.connected = true
				h.events <- gamehost.Joined{Account: account, Name: p.spec.Name, Match: m.id, Ranked: m.ranked(), Card: m.card, Map: m.spec.MapGUID, Mode: m.spec.ModeGUID, Team: p.spec.Team}
				return
			}
		}
	}
}

// Disconnect plays the part of the player's game closing: the player leaves, with a Left event.
func (h *Host) Disconnect(account uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		for _, p := range m.players {
			if p.spec.Account == account && !p.gone {
				h.leave(p)
				return
			}
		}
	}
}

// leave removes a player from its match and reports it; the caller holds the lock.
func (h *Host) leave(p *player) {
	p.gone = true
	m := p.match
	h.events <- gamehost.Left{Account: p.spec.Account, Name: p.spec.Name, Match: m.id, Ranked: m.ranked(), Card: m.card,
		Team: p.spec.Team, Role: p.spec.Role, Cancelled: m.cancelled, Conn: p.conn}
	for _, other := range m.players {
		if !other.gone {
			return
		}
	}
	m.ended = true
	if m.ranked() && m.card != 0 {
		h.events <- gamehost.Finished{Match: m.id, RejoinsClosed: true}
	}
}

// ranked is true when any player of the match has a competitive rank.
func (m *match) ranked() bool {
	for _, p := range m.players {
		if p.spec.Rank != nil {
			return true
		}
	}
	return false
}

// SetAI keeps the match's AI players in its spec (MatchSpec shows them as CustomAI).
func (h *Host) SetAI(_ context.Context, id gamehost.MatchID, ai []gamehost.AISpec) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	if m == nil || m.ended {
		return gamehost.ErrMatchEnded
	}
	m.spec.CustomAI = append([]gamehost.AISpec(nil), ai...)
	return nil
}

// StartGameMode records the start of the match's game mode (GameModeStarted).
func (h *Host) StartGameMode(_ context.Context, id gamehost.MatchID) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	if m == nil || m.ended {
		return gamehost.ErrMatchEnded
	}
	m.gameModeStarted = true
	return nil
}

// EndMatch records that the match's owner ended it (EndedEarly); the match stays on, as the game server's stays up for
// its result.
func (h *Host) EndMatch(_ context.Context, id gamehost.MatchID) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	if m == nil || m.ended {
		return gamehost.ErrMatchEnded
	}
	m.endedEarly = true
	return nil
}

// RestartMatch counts the restart of the match (Restarts) and keeps its new spec (MatchSpec); the players it names stay
// in it with their new specs and heroes, the others go to the menu as TakeOut sends them.
func (h *Host) RestartMatch(_ context.Context, id gamehost.MatchID, spec gamehost.MapSpec, players []gamehost.PlayerSpec) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	switch {
	case m == nil || m.ended:
		return gamehost.ErrMatchEnded
	case spec.MapGUID != m.spec.MapGUID || spec.ModeGUID != m.spec.ModeGUID:
		return gamehost.ErrRestartElsewhere
	}
	m.restarts++
	m.spec = spec
	for _, p := range m.players {
		named := false
		for _, s := range players {
			if s.Account == p.spec.Account {
				p.spec, p.hero, named = s, s.Hero, true
			}
		}
		if !named && !p.gone {
			p.going = true // to the menu, as TakeOut sends a player
			if !p.connected {
				h.leave(p)
			}
		}
	}
	return nil
}

// GameOver marks the match as the game server's mode graph ends it: Snapshot reports it Over, the players stay in it.
func (h *Host) GameOver(id gamehost.MatchID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.matches {
		if m.id == id {
			m.over = true
		}
	}
}

// EndedEarly reports whether EndMatch reached the match.
func (h *Host) EndedEarly(id gamehost.MatchID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	return m != nil && m.endedEarly
}

// Restarts is how many times RestartMatch reached the match.
func (h *Host) Restarts(id gamehost.MatchID) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.find(id); m != nil {
		return m.restarts
	}
	return 0
}

// GameModeStarted reports whether StartGameMode reached the match.
func (h *Host) GameModeStarted(id gamehost.MatchID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.find(id)
	return m != nil && m.gameModeStarted
}

// MatchSpec is the map spec the match was created with (or restarted with); false for a match the host does not have.
func (h *Host) MatchSpec(id gamehost.MatchID) (gamehost.MapSpec, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.find(id); m != nil {
		return m.spec, true
	}
	return gamehost.MapSpec{}, false
}
