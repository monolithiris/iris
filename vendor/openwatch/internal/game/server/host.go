// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"openwatch/internal/gamehost"
)

// The methods below are the lobby's view of the game server (gamehost.GameHost). Each one reaches a match on its runner, between its
// ticks, so it sees a consistent state and costs the match no more than its own work; it waits only for the matches it is about, and
// none waits past its context (call).

func (r *runner) addPlayer(m Match, spec gamehost.PlayerSpec) (gamehost.Handoff, error) {
	p, err := m.AddPlayer(spec)
	if err != nil {
		return gamehost.Handoff{}, err
	}
	s := r.server
	var h gamehost.Handoff
	s.mu.Lock()
	if len(s.planned) > 0 { // a replay's
		h, s.planned = s.planned[0], s.planned[1:]
		h.Match = m.ID()
	} else {
		h = gamehost.Handoff{Conn: s.nextConnection(), KeyIn: newKey(), KeyOut: newKey(), Match: m.ID()}
	}
	conn := h.Conn
	s.routes[conn] = &route{runner: r}
	r.accounts[p.Account()] = true
	s.mu.Unlock()
	r.admins[p.Account()], r.seats[p] = spec.Admin, conn
	r.handoffs[conn] = &handoff{conn: conn, player: p, match: m, h: h, deadline: r.now().Add(s.cfg.HandoffWait)}
	return h, nil
}

// seated notes a seat a match gave a player without a new link.
func (s *Server) seated(r *runner, p Player) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.accounts[p.Account()] = true
}

// addPlayers hands the players their seats, in order. When the match refuses one or panics, none of them joins: the hand-offs
// already made are given up as ReleaseHandoff gives one up.
func (r *runner) addPlayers(m Match, specs []gamehost.PlayerSpec) ([]gamehost.Handoff, error) {
	handoffs := make([]gamehost.Handoff, 0, len(specs))
	all := false
	defer func() {
		if !all {
			for _, made := range handoffs {
				r.handoffs[made.Conn].deadline = time.Time{}
			}
		}
	}()
	for _, spec := range specs {
		h, err := r.addPlayer(m, spec)
		if err != nil {
			return nil, err
		}
		handoffs = append(handoffs, h)
	}
	all = true
	return handoffs, nil
}

func describe(m Match, players int) string {
	all := m.Players()
	var names []string
	for _, p := range all[max(0, len(all)-players):] {
		names = append(names, p.Describe())
	}
	return strings.Join(names, ", ")
}

// CreateMatch implements gamehost.GameHost. The match is made off to the side: making one takes long, and no match waits for it.
func (s *Server) CreateMatch(ctx context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64) ([]gamehost.Handoff, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // so the call below reads that it was given up on, by whichever end
	return call2(ctx, s, func() ([]gamehost.Handoff, error) {
		cost, err := s.admitFresh(seatsOf(spec, len(players)), spec.Priority)
		full := err
		var yields []*runner // the matches cancelled for its room
		if spec.Priority && errors.Is(err, gamehost.ErrAtCapacity) {
			cost, yields, err = s.admitPriority(seatsOf(spec, len(players)), players)
		}
		if err != nil {
			s.cfg.Log.Warnf("[game] A match of %s for %d players is refused: %v", spec.ModeName, len(players), err)
			return nil, err
		}
		var made *runner // the runner that takes the reservation; nil gives it back
		r := s.newRunner()
		// Deferred so that a panic in making the match (call recovers it) also gives the room back, not only at a restart, and the
		// handoffs made go: the runner starts with no match, only to give them up.
		defer func() {
			if made == nil && len(r.handoffs) > 0 {
				r.match = nil
				for _, h := range r.handoffs {
					h.deadline = time.Time{}
				}
				r.start()
			}
			if made == nil {
				s.keep(yields)
			}
			s.admitted(cost, made)
		}()
		m, err := s.newMatch(spec, card, r)
		if err != nil {
			return nil, err
		}
		if err := s.cancelForAdmin(ctx, yields, m, players, full); err != nil {
			if retired, ok := m.(Retirer); ok {
				retired.Retire()
			}
			return nil, err
		}
		r.id, r.card = m.ID(), m.Card()
		handoffs, err := r.addPlayers(m, players)
		if err != nil {
			return nil, err
		}
		r.match = m
		r.replayTo(m)
		s.cfg.Log.Infof("[game] %s on %s (%s): %s", m.Label(), m.MapName(), spec.ModeName, describe(m, len(players)))
		r.safely("recording", func() { r.startRecording(m, spec, players, card, handoffs) })
		r.start()
		made = r
		return handoffs, nil
	})
}

// newMatch makes a match for the runner, one at a time.
func (s *Server) newMatch(spec gamehost.MapSpec, card uint64, r *runner) (Match, error) {
	s.making.Lock()
	defer s.making.Unlock()
	var made Match // the match a leave is of: one a restart replaced still reports its own (playerLeftOf)
	m, err := s.cfg.NewMatch(spec, card, func(p Player) { r.playerLeftOf(made, p) })
	made = m
	if t, ok := m.(TeamReporter); ok && err == nil {
		t.ReportTeams(func(p Player) { r.teamSet(m.ID(), p) }) // m.ID() at the call: a restart keeps the old id (KeepID)
	}
	if b, ok := m.(BootReporter); ok && err == nil {
		b.ReportBoots(r.bootPlayer)
	}
	return m, err
}

// JoinMatch implements gamehost.GameHost.
func (s *Server) JoinMatch(ctx context.Context, id gamehost.MatchID, players []gamehost.PlayerSpec) ([]gamehost.Handoff, error) {
	return call2(ctx, s, func() ([]gamehost.Handoff, error) {
		var handoffs []gamehost.Handoff
		err := gamehost.ErrMatchEnded
		s.onMatch(id, func(r *runner, m Match) {
			if r.broken || r.cancelled != 0 || s.yielding(r) || m.Ended() || gameOver(m) {
				return
			}
			for _, spec := range players {
				if (spec.Rank != nil || r.rankedDrops.Load()) &&
					slices.ContainsFunc(m.Players(), func(p Player) bool { return p.Account() == spec.Account && !p.Gone() }) {
					err = gamehost.ErrAlreadySeated
					return
				}
			}
			handoffs, err = r.addPlayers(m, players)
			if err != nil {
				return
			}
			s.cfg.Log.Infof("[game] %s: %s join", m.Label(), describe(m, len(players)))
			r.safely("recording", func() {
				r.recordCall(m, RecordedCall{Name: "join_match", Players: players})
				r.recordHandoffs(m, players, handoffs)
			})
		})
		if err != nil {
			return nil, err
		}
		return handoffs, nil
	})
}

// call2 is call for a function that returns a value and an error.
func call2[T any](ctx context.Context, s *Server, f func() (T, error)) (T, error) {
	type pair struct {
		v   T
		err error
	}
	p, err := call(ctx, s, func() pair { v, e := f(); return pair{v, e} })
	if err != nil {
		var zero T
		return zero, err
	}
	return p.v, p.err
}

// OpenMatches implements gamehost.GameHost.
func (s *Server) OpenMatches(ctx context.Context, card uint64) ([]gamehost.RoomInfo, error) {
	return call2(ctx, s, func() ([]gamehost.RoomInfo, error) {
		var rooms []gamehost.RoomInfo
		if card == 0 {
			return rooms, nil
		}
		for _, r := range s.listedRunners() {
			if r.card != card {
				continue
			}
			r.do(func() {
				m := r.match
				if m == nil || r.cancelled != 0 || m.Ended() || finished(m) {
					return
				}
				free := m.FreePlaces()
				open := false
				for _, n := range free {
					open = open || n > 0
				}
				if open {
					var mapGUID uint64
					if mm, ok := m.(interface{ MapAndMode() (uint64, uint64) }); ok {
						mapGUID, _ = mm.MapAndMode()
					}
					accounts := make([][]uint64, len(free))
					for _, p := range m.Players() {
						if t := p.Team(); !p.Gone() && t >= 0 && t < len(accounts) {
							accounts[t] = append(accounts[t], p.Account())
						}
					}
					rooms = append(rooms, gamehost.RoomInfo{
						Match: m.ID(), MapName: m.MapName(), MapGUID: mapGUID, Waiting: m.WaitingForPlayers(), Free: free,
						Roles: m.RolesTaken(), Accounts: accounts, Started: m.Started(),
					})
				}
			})
		}
		return rooms, nil
	})
}

// Lineup implements gamehost.GameHost.
func (s *Server) Lineup(ctx context.Context, id gamehost.MatchID) ([]gamehost.LineupEntry, error) {
	return call2(ctx, s, func() ([]gamehost.LineupEntry, error) {
		var out []gamehost.LineupEntry
		s.onMatch(id, func(_ *runner, m Match) {
			for _, p := range m.Players() {
				if !p.Gone() {
					out = append(out, gamehost.LineupEntry{Account: p.Account(), Team: p.Team(), Role: p.Role(), Card: p.Card()})
				}
			}
		})
		return out, nil
	})
}

func notGone(p Player) bool { return !p.Gone() }

// playerInfo is the account's player in a match it has not left; skip excludes one match.
func (s *Server) playerInfo(account uint64, skip *gamehost.MatchID) *gamehost.PlayerInfo {
	var out *gamehost.PlayerInfo
	s.onPlayer(account, skip, notGone, func(r *runner, m Match, p Player) {
		out = &gamehost.PlayerInfo{Account: p.Account(), Name: p.Name(), Match: m.ID()}
		for _, h := range r.handoffs {
			out.Waiting = out.Waiting || h.player == p && m.Card() != 0
		}
	})
	return out
}

// PlayerOf implements gamehost.GameHost.
func (s *Server) PlayerOf(ctx context.Context, account uint64) (*gamehost.PlayerInfo, error) {
	return call2(ctx, s, func() (*gamehost.PlayerInfo, error) { return s.playerInfo(account, nil), nil })
}

// Elsewhere implements gamehost.GameHost.
func (s *Server) Elsewhere(ctx context.Context, account uint64, id gamehost.MatchID) (*gamehost.PlayerInfo, error) {
	return call2(ctx, s, func() (*gamehost.PlayerInfo, error) { return s.playerInfo(account, &id), nil })
}

// TakeOut implements gamehost.GameHost: a connected game goes back to the menu (20304) and leaves the match when
// its link closes; a game that has not connected leaves the match now, and gets 20304 if it still connects.
func (s *Server) TakeOut(ctx context.Context, account uint64, id gamehost.MatchID, reason string) (string, error) {
	return call2(ctx, s, func() (string, error) {
		out := "had left already"
		s.onMatch(id, func(r *runner, m Match) {
			var p Player
			for _, q := range m.Players() {
				if q.Account() == account {
					p = q
				}
			}
			if p == nil || p.Gone() {
				return
			}
			r.safely("recording", func() { r.recordCall(m, RecordedCall{Name: "take_out", Account: account, Reason: reason}) })
			r.sentHome[p] = true
			if c := r.clientOf(p); c != nil && !c.closed {
				c.goHome(r.now())
				out = "sent to the menu"
				return
			}
			m.Leave(p, reason)
			out = "left before its game connected"
		})
		return out, nil
	})
}

func (r *runner) clientOf(p Player) *Client {
	for _, c := range r.clients {
		if c.player == p {
			return c
		}
	}
	return nil
}

// GoingHome implements gamehost.GameHost.
func (s *Server) GoingHome(ctx context.Context, account uint64, id gamehost.MatchID) (bool, error) {
	return call2(ctx, s, func() (bool, error) {
		going := false
		s.onMatch(id, func(r *runner, m Match) {
			for _, p := range m.Players() {
				if p.Account() == account && r.sentHome[p] {
					going = true
					return
				}
			}
		})
		return going, nil
	})
}

// SwitchHero implements gamehost.GameHost.
func (s *Server) SwitchHero(ctx context.Context, account, hero uint64, difficulty ...gamehost.Difficulty) (bool, error) {
	return call2(ctx, s, func() (bool, error) {
		return s.onPlayer(account, nil, Player.HasClient, func(r *runner, m Match, p Player) {
			call := RecordedCall{Name: "switch_hero", Account: account, Hero: hero}
			if len(difficulty) > 0 {
				call.Difficulty = difficulty[0]
			}
			r.safely("recording", func() { r.recordCall(m, call) })
			m.SwitchHero(p, hero, difficulty...)
		}), nil
	})
}

// ChangeTeam implements gamehost.GameHost: the match of the account's player whose game is connected and who has not left
// moves it to the team.
func (s *Server) ChangeTeam(ctx context.Context, account uint64, team int) error {
	if team != 0 && team != 1 {
		return gamehost.ErrNoTeam
	}
	_, err := call2(ctx, s, func() (struct{}, error) {
		err := gamehost.ErrNotPlaying
		s.onPlayer(account, nil, connected, func(r *runner, m Match, p Player) {
			changer, ok := m.(TeamChanger)
			if !ok {
				err = gamehost.ErrNoTeam
				return
			}
			r.safely("recording", func() { r.recordCall(m, RecordedCall{Name: "change_team", Account: account, Team: &team}) })
			err = changer.ChangeTeam(p, team)
		})
		return struct{}{}, err
	})
	return err
}

// ChooseSide implements gamehost.GameHost: the match of the account's connected player puts it on the team of that side.
func (s *Server) ChooseSide(ctx context.Context, account uint64, side gamehost.Side) (gamehost.SideChoice, error) {
	return call2(ctx, s, func() (gamehost.SideChoice, error) {
		var choice gamehost.SideChoice
		err := gamehost.ErrNotPlaying
		s.onPlayer(account, nil, connected, func(r *runner, m Match, p Player) {
			chooser, ok := m.(SideChooser)
			if !ok {
				err = gamehost.ErrNoSides
				return
			}
			r.safely("recording", func() { r.recordCall(m, RecordedCall{Name: "choose_side", Account: account, Side: side}) })
			choice, err = chooser.ChooseSide(p, side)
		})
		return choice, err
	})
}

// SendHome implements gamehost.GameHost.
func (s *Server) SendHome(ctx context.Context, account uint64) (int, error) {
	return call2(ctx, s, func() (int, error) {
		count, recorded := 0, false
		for _, r := range s.runnersOf(account) {
			r.do(func() {
				if !recorded && r.match != nil && slices.ContainsFunc(r.match.Players(), func(p Player) bool { return p.Account() == account && !p.Gone() }) {
					recorded = true
					r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "send_home"}) })
				}
				count += r.sendHome(func(p Player) bool { return p.Account() == account })
			})
		}
		return count, nil
	})
}

// SendAllHome implements gamehost.GameHost.
func (s *Server) SendAllHome(ctx context.Context) (int, error) {
	return call2(ctx, s, func() (int, error) {
		count := 0
		for _, r := range s.listedRunners() {
			r.do(func() {
				r.safely("recording", func() { r.recordCall(nil, RecordedCall{Name: "send_all_home"}) })
				count += r.sendHome(func(Player) bool { return true })
			})
		}
		return count, nil
	})
}

// sendHome sends the games of the players who match back to the menu: 20304 with 0 = leave for good
// . It returns how many games were told.
func (r *runner) sendHome(want func(Player) bool) int {
	count := 0
	for _, c := range r.sortedClients() {
		if want(c.player) {
			r.sentHome[c.player] = true
			c.goHome(r.now())
			count++
		}
	}
	return count
}

// SkinChanged implements gamehost.GameHost: the lobby equipped an item of a hero (24500); a player in a match who
// plays that hero gets the new skin. Hero select equips skins through the lobby, even in a match, and picks
// nothing again.
func (s *Server) SkinChanged(ctx context.Context, account, hero uint64, skin gamehost.Skin) (bool, error) {
	return call2(ctx, s, func() (bool, error) {
		changed := false
		s.onPlayer(account, nil, connected, func(r *runner, m Match, p Player) {
			r.safely("recording", func() {
				r.recordCall(m, RecordedCall{Name: "skin_changed", Account: account, Hero: hero, Skin: &skin})
			})
			changed = m.SkinChanged(p, hero, skin)
		})
		return changed, nil
	})
}

// ReleaseHandoff implements gamehost.GameHost: the server waits HandoffWait for each; with the wait over, its next
// tick drops the player as one who did not connect, and the lobby places the parties that wait.
func (s *Server) ReleaseHandoff(ctx context.Context, conn uint64) error {
	_, err := call(ctx, s, func() struct{} {
		if r := s.routeOf(conn); r != nil {
			r.do(func() {
				if h := r.handoffs[conn]; h != nil {
					r.safely("recording", func() { r.recordCall(h.match, RecordedCall{Name: "release_handoff", Conn: conn}) })
					h.deadline = time.Time{}
				}
			})
		}
		return struct{}{}
	})
	return err
}

// Snapshot implements gamehost.GameHost.
func (s *Server) Snapshot(ctx context.Context) ([]gamehost.MatchSnapshot, error) {
	return call2(ctx, s, func() ([]gamehost.MatchSnapshot, error) {
		out := []gamehost.MatchSnapshot{}
		for _, r := range s.listedRunners() {
			r.do(func() {
				if r.match != nil {
					out = append(out, r.match.Snapshot())
				}
			})
		}
		return out, nil
	})
}

// Info implements gamehost.GameHost.
func (s *Server) Info(ctx context.Context) (gamehost.HostInfo, error) {
	return gamehost.HostInfo{Host: s.cfg.Host, Port: s.port}, nil
}

// tested runs a test command on the match of the account's player whose game is connected and who has not left: gamehost.ErrNotPlaying
// when there is none, gamehost.ErrNoTests when the match takes no such commands.
func tested[T any](ctx context.Context, s *Server, account uint64, f func(r *runner, t Tester, p Player) (T, error)) (T, error) {
	return call2(ctx, s, func() (T, error) {
		var v T
		err := gamehost.ErrNotPlaying
		s.onPlayer(account, nil, connected, func(r *runner, m Match, p Player) {
			t, ok := m.(Tester)
			if !ok {
				err = gamehost.ErrNoTests
				return
			}
			v, err = f(r, t, p)
		})
		return v, err
	})
}

// connected reports whether the player's game is connected and the player has not left.
func connected(p Player) bool { return p.HasClient() && !p.Gone() }

// Teleport puts the account's living hero at position, at rest (Teleporter); gamehost.ErrNoTests when the match has no
// such command.
func (s *Server) Teleport(ctx context.Context, account uint64, position [3]float64) error {
	_, err := tested(ctx, s, account, func(_ *runner, m Tester, p Player) (struct{}, error) {
		t, ok := m.(Teleporter)
		if !ok {
			return struct{}{}, gamehost.ErrNoTests
		}
		return struct{}{}, t.Teleport(p, position)
	})
	return err
}

// Face turns the view of the account's living hero to a facing (Facer); gamehost.ErrNoTests when the match has no such command.
func (s *Server) Face(ctx context.Context, account uint64, aim gamehost.FaceAim) (gamehost.Facing, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.Facing, error) {
		f, ok := t.(Facer)
		if !ok {
			return gamehost.Facing{}, gamehost.ErrNoTests
		}
		return f.Face(p, aim)
	})
}

// KillSelf kills the account's hero as a kill volume does (SelfKiller); gamehost.ErrNoTests when the match has no such command.
func (s *Server) KillSelf(ctx context.Context, account uint64) error {
	_, err := tested(ctx, s, account, func(_ *runner, m Tester, p Player) (struct{}, error) {
		k, ok := m.(SelfKiller)
		if !ok {
			return struct{}{}, gamehost.ErrNoTests
		}
		return struct{}{}, k.KillSelf(p)
	})
	return err
}

// KillWithEnemyBot makes a kill between the account's hero and an enemy hero bot it spawned (BotKiller); gamehost.ErrNoTests
// when the match has no such command.
func (s *Server) KillWithEnemyBot(ctx context.Context, account uint64, playerDies bool) error {
	_, err := tested(ctx, s, account, func(_ *runner, m Tester, p Player) (struct{}, error) {
		k, ok := m.(BotKiller)
		if !ok {
			return struct{}{}, gamehost.ErrNoTests
		}
		return struct{}{}, k.KillWithEnemyBot(p, playerDies)
	})
	return err
}

// PressWithAllyBot makes the account's ally hero bot hold buttons for ticks ticks facing the account's hero (BotPresser);
// gamehost.ErrNoTests when the match has no such command.
func (s *Server) PressWithAllyBot(ctx context.Context, account uint64, buttons, ticks int) error {
	_, err := tested(ctx, s, account, func(_ *runner, m Tester, p Player) (struct{}, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return struct{}{}, gamehost.ErrNoTests
		}
		return struct{}{}, k.PressWithAllyBot(p, buttons, ticks)
	})
	return err
}

var _ gamehost.BotTester = (*Server)(nil)

// PressBot implements gamehost.BotTester: the account's bot that press.Which picks holds press.Buttons (BotPresser);
// gamehost.ErrNoTests when the match has no such command.
func (s *Server) PressBot(ctx context.Context, account uint64, press gamehost.BotPress) (gamehost.Bot, error) {
	return tested(ctx, s, account, func(_ *runner, m Tester, p Player) (gamehost.Bot, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return gamehost.Bot{}, gamehost.ErrNoTests
		}
		return k.PressWithBot(p, press)
	})
}

// FillBotUltimate implements gamehost.BotTester (BotPresser); gamehost.ErrNoTests when the match has no such command.
func (s *Server) FillBotUltimate(ctx context.Context, account uint64, which gamehost.BotWhich, share float64) (gamehost.Ultimate, error) {
	if !(share >= 0 && share <= 1) {
		return gamehost.Ultimate{}, gamehost.ErrShare
	}
	return tested(ctx, s, account, func(_ *runner, m Tester, p Player) (gamehost.Ultimate, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return gamehost.Ultimate{}, gamehost.ErrNoTests
		}
		return k.FillBotUltimate(p, which, share)
	})
}

// HurtBots implements gamehost.BotTester (BotPresser); gamehost.ErrNoTests when the match has no such command.
func (s *Server) HurtBots(ctx context.Context, account uint64, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error) {
	if !(share >= 0 && share <= 1) {
		return nil, gamehost.ErrShare
	}
	return tested(ctx, s, account, func(_ *runner, m Tester, p Player) ([]gamehost.Bot, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return nil, gamehost.ErrNoTests
		}
		return k.HurtBots(p, which, share)
	})
}

// HealBots implements gamehost.BotTester (BotPresser); gamehost.ErrNoTests when the match has no such command.
func (s *Server) HealBots(ctx context.Context, account uint64, which gamehost.BotWhich, share float64) ([]gamehost.Bot, error) {
	if !(share >= 0 && share <= 1) {
		return nil, gamehost.ErrShare
	}
	return tested(ctx, s, account, func(_ *runner, m Tester, p Player) ([]gamehost.Bot, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return nil, gamehost.ErrNoTests
		}
		return k.HealBots(p, which, share)
	})
}

// TeleportBots implements gamehost.BotTester (BotPresser); gamehost.ErrNoTests when the match has no such command.
func (s *Server) TeleportBots(ctx context.Context, account uint64, which gamehost.BotWhich, position [3]float64) ([]gamehost.Bot, error) {
	return tested(ctx, s, account, func(_ *runner, m Tester, p Player) ([]gamehost.Bot, error) {
		k, ok := m.(BotPresser)
		if !ok {
			return nil, gamehost.ErrNoTests
		}
		return k.TeleportBots(p, which, position)
	})
}

// SetModeVar writes a variable of the game mode entity of the account's match (ModeVarSetter); gamehost.ErrNoTests when the match has
// no such command.
func (s *Server) SetModeVar(ctx context.Context, account uint64, id int, value float64) (gamehost.ModeVar, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.ModeVar, error) {
		k, ok := t.(ModeVarSetter)
		if !ok {
			return gamehost.ModeVar{}, gamehost.ErrNoTests
		}
		return k.SetModeVar(p, id, value)
	})
}

// JumpModeState jumps a graph of the game mode entity of the account's match to one of its states (ModeStateJumper);
// gamehost.ErrNoTests when the match has no such command.
func (s *Server) JumpModeState(ctx context.Context, account uint64, graph, node int) (gamehost.ModeState, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.ModeState, error) {
		k, ok := t.(ModeStateJumper)
		if !ok {
			return gamehost.ModeState{}, gamehost.ErrNoTests
		}
		return k.JumpModeState(p, graph, node)
	})
}

// PassModeVar plays the graph of the account's game mode entity that writes the variable's next value on to that write
// (ModeStateJumper); gamehost.ErrNoTests when the match has no such command.
func (s *Server) PassModeVar(ctx context.Context, account uint64, id int) (gamehost.ModeState, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.ModeState, error) {
		k, ok := t.(ModeStateJumper)
		if !ok {
			return gamehost.ModeState{}, gamehost.ErrNoTests
		}
		return k.PassModeVar(p, id)
	})
}

// FillUltimate implements gamehost.GameHost.
func (s *Server) FillUltimate(ctx context.Context, account uint64, share float64) (gamehost.Ultimate, error) {
	if !(share >= 0 && share <= 1) {
		return gamehost.Ultimate{}, gamehost.ErrShare
	}
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (gamehost.Ultimate, error) {
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "fill_ultimate", Share: share}) })
		return t.FillUltimate(p, share)
	})
}

// HealPlayer raises the pools of the account's living hero to share of their maximum (HeroRestorer); gamehost.ErrNoTests when
// the match has no such command.
func (s *Server) HealPlayer(ctx context.Context, account uint64, share float64) (gamehost.Health, error) {
	if !(share >= 0 && share <= 1) {
		return gamehost.Health{}, gamehost.ErrShare
	}
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.Health, error) {
		k, ok := t.(HeroRestorer)
		if !ok {
			return gamehost.Health{}, gamehost.ErrNoTests
		}
		return k.HealPlayer(p, share)
	})
}

// ToggleBoost implements gamehost.GameHost.
func (s *Server) ToggleBoost(ctx context.Context, account uint64, boost gamehost.Boost, name string) (gamehost.Boosted, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.Boosted, error) {
		k, ok := t.(Booster)
		if !ok {
			return gamehost.Boosted{}, gamehost.ErrNoTests
		}
		return k.ToggleBoost(p, boost, name)
	})
}

// ClearCooldowns sets the running ability cooldowns of the account's living hero to 0, every one with button 0, else the one
// on that logical button (HeroRestorer); gamehost.ErrNoTests when the match has no such command.
func (s *Server) ClearCooldowns(ctx context.Context, account uint64, button int) (gamehost.Cooldowns, error) {
	return tested(ctx, s, account, func(_ *runner, t Tester, p Player) (gamehost.Cooldowns, error) {
		k, ok := t.(HeroRestorer)
		if !ok {
			return gamehost.Cooldowns{}, gamehost.ErrNoTests
		}
		return k.ClearCooldowns(p, button)
	})
}

// SetRemainingTime implements gamehost.GameHost.
func (s *Server) SetRemainingTime(ctx context.Context, account uint64, seconds float64, options ...gamehost.PhaseOptions) (gamehost.PhaseTime, error) {
	if !(seconds > 0 && seconds <= gamehost.MaxPhaseSeconds) { // a NaN too
		return gamehost.PhaseTime{}, gamehost.ErrSeconds
	}
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (gamehost.PhaseTime, error) {
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "set_remaining_time", Seconds: seconds}) })
		return t.SetRemainingTime(p, seconds, options...)
	})
}

// EndGame implements gamehost.GameHost.
func (s *Server) EndGame(ctx context.Context, account uint64, end gamehost.GameEnd) error {
	_, err := tested(ctx, s, account, func(r *runner, t Tester, p Player) (struct{}, error) {
		k, ok := t.(GameEnder)
		if !ok {
			return struct{}{}, gamehost.ErrNoTests
		}
		if r.cancelled != 0 {
			return struct{}{}, gamehost.ErrMatchEnded
		}
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "end_game", Reason: string(end)}) })
		return struct{}{}, k.EndGame(p, end)
	})
	return err
}

// CancelMatch implements gamehost.GameHost. An account on its way from one match to the next has a seat in both: both are cancelled.
func (s *Server) CancelMatch(ctx context.Context, account, cheater uint64) error {
	_, err := call2(ctx, s, func() (struct{}, error) {
		err := gamehost.ErrNotPlaying
		for _, r := range s.runnersOf(account) {
			ran := r.do(func() {
				if r.match == nil || !seatedIn(r.match, account) {
					return
				}
				if e := r.cancelFor(cheater); err != nil {
					err = e
				}
			})
			if !ran && r.stuck(time.Now()) && err != nil { // it may have the account's seat (onPlayer)
				err = gamehost.ErrUnavailable
			}
		}
		return struct{}{}, err
	})
	return err
}

// SpawnBot implements gamehost.GameHost.
func (s *Server) SpawnBot(ctx context.Context, account, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error) {
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (gamehost.Bot, error) {
		call := RecordedCall{Name: "spawn_bot", Hero: hero}
		if len(options) > 0 {
			call.Bot = &options[0]
		}
		r.safely("recording", func() { r.recordCallOf(account, call) })
		return t.SpawnBot(p, hero, options...)
	})
}

// Puppet implements gamehost.GameHost.
func (s *Server) Puppet(ctx context.Context, account uint64) (gamehost.Puppeting, error) {
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (gamehost.Puppeting, error) {
		c, ok := t.(BotController)
		if !ok {
			return gamehost.Puppeting{}, gamehost.ErrNoTests
		}
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "puppet"}) })
		return c.Puppet(p)
	})
}

// RemoveBot implements gamehost.GameHost.
func (s *Server) RemoveBot(ctx context.Context, account uint64) (gamehost.Bot, error) {
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (gamehost.Bot, error) {
		c, ok := t.(BotController)
		if !ok {
			return gamehost.Bot{}, gamehost.ErrNoTests
		}
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "remove_bot"}) })
		return c.RemoveBot(p)
	})
}

// RemoveBots implements gamehost.GameHost.
func (s *Server) RemoveBots(ctx context.Context, account uint64) (int, error) {
	return tested(ctx, s, account, func(r *runner, t Tester, p Player) (int, error) {
		r.safely("recording", func() { r.recordCallOf(account, RecordedCall{Name: "remove_bots"}) })
		return t.RemoveBots(p), nil
	})
}

// GameModeStarter is a match whose owner may start its game mode (a custom game's Start Game Mode, 24018 action 5).
type GameModeStarter interface {
	StartGameMode()
	// GameModeStarted reports whether StartGameMode reached the match.
	GameModeStarted() bool
}

// Ender is a match its owner may end before its rules do (a custom game's End Match). A match that is not one goes on.
type Ender interface {
	EndMatch()
}

// AIRoster is a match whose AI players its room may change while it plays (a custom game's).
type AIRoster interface {
	SetAI(ai []gamehost.AISpec)
}

// ErrNoRestartInPlace: the server makes no match again in place (RestartMatch); the lobby's default Restart (the games
// leave, then the new match's handoff: OW174_RESTART unset or leave:MS) does not ask for it.
var ErrNoRestartInPlace = errors.New("game server: the match cannot be made again in place (it keeps no id: IDKeeper)")

var _ gamehost.CustomHost = (*Server)(nil)

// customCall runs f on the match with the id, between its ticks; ErrMatchEnded when there is none.
func (s *Server) customCall(ctx context.Context, id gamehost.MatchID, f func(Match)) error {
	_, err := call2(ctx, s, func() (struct{}, error) {
		if !s.onMatch(id, func(_ *runner, m Match) { f(m) }) {
			return struct{}{}, gamehost.ErrMatchEnded
		}
		return struct{}{}, nil
	})
	return err
}

// SetAI implements gamehost.CustomHost. A match that keeps no AI roster ignores it.
func (s *Server) SetAI(ctx context.Context, id gamehost.MatchID, ai []gamehost.AISpec) error {
	return s.customCall(ctx, id, func(m Match) {
		if roster, ok := m.(AIRoster); ok {
			roster.SetAI(ai)
		}
	})
}

// StartGameMode implements gamehost.CustomHost.
func (s *Server) StartGameMode(ctx context.Context, id gamehost.MatchID) error {
	return s.customCall(ctx, id, func(m Match) {
		if starter, ok := m.(GameModeStarter); ok {
			starter.StartGameMode()
		}
	})
}

// EndMatch implements gamehost.CustomHost.
func (s *Server) EndMatch(ctx context.Context, id gamehost.MatchID) error {
	return s.customCall(ctx, id, func(m Match) {
		if ender, ok := m.(Ender); ok {
			ender.EndMatch()
		}
	})
}
