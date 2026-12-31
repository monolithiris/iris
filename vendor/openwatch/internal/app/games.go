// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/netowner"
)

// localGames is the rule by which the server tells its games on this PC apart (D40). Any process of the game's
// executable (the paths compared cleaned and without case) may reach the listeners (D31). Which account it plays is the
// Battle.net sign-in's: a game its launcher registered plays the account registered with it, and while one is
// registered a process no launcher registered signs in as none; while none is, a process of the game plays the
// server's account. A registration names a process by its id and its start, so a later process given the same id is
// not taken for it, and a registration whose process has ended is dropped.
type localGames struct {
	game, account string
	peerOf        func(net.Conn) (netowner.Process, error)
	lookup        func(pid uint32) (netowner.Process, error)

	adding     sync.Mutex // one registration at a time, from vetting to making it (AddGame)
	mu         sync.Mutex
	registered map[uint32]registeredGame // by process id
	dropped    []droppedGame             // the registrations dropped because their games ended, the oldest first
}

type registeredGame struct {
	account string
	started int64
}

// droppedGame is a registration that was dropped when its game ended. Its launcher's removal, which comes after the
// game's end, still finds it.
type droppedGame struct {
	pid     uint32
	started int64
}

// droppedKept is how many dropped registrations are remembered.
const droppedKept = 32

func newLocalGames(game, account string) *localGames {
	return &localGames{game: game, account: account, peerOf: netowner.Peer, lookup: netowner.Lookup,
		registered: map[uint32]registeredGame{}}
}

func (g *localGames) isGame(image string) bool {
	return strings.EqualFold(filepath.Clean(image), filepath.Clean(g.game))
}

// process is the program at the other end of conn, when it is a process of the game.
func (g *localGames) process(conn net.Conn) (netowner.Process, error) {
	process, err := g.peerOf(conn)
	if err != nil {
		return netowner.Process{}, fmt.Errorf("the program at the other end is not known: %w", err)
	}
	if !g.isGame(process.Image) {
		return netowner.Process{}, fmt.Errorf("%q (process %d) is not the game", filepath.Base(process.Image), process.PID)
	}
	return process, nil
}

// Admit lets a connection through when its other end is a process of the game, registered or not: a game that joined
// with a password signs in by its password and reaches the lobby as any game of this PC does.
func (g *localGames) Admit(conn net.Conn) error {
	_, err := g.process(conn)
	return err
}

func (g *localGames) Account(conn net.Conn) (string, error) {
	process, err := g.process(conn)
	if err != nil {
		return "", err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune()
	if len(g.registered) == 0 {
		return g.account, nil
	}
	if r, ok := g.registered[process.PID]; ok && r.started == process.Started {
		return r.account, nil
	}
	return "", fmt.Errorf("the game in process %d is not one its launcher registered", process.PID)
}

// Registered is the account registered for the game at the other end of conn; false when none is.
func (g *localGames) Registered(conn net.Conn) (string, bool) {
	process, err := g.process(conn)
	if err != nil {
		return "", false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.registered[process.PID]
	if !ok || r.started != process.Started {
		return "", false
	}
	return r.account, true
}

// prune drops the registrations whose games have ended without their launchers taking them off. g.mu is held.
func (g *localGames) prune() {
	for pid, r := range g.registered {
		if g.ended(pid, r) {
			g.drop(pid, r)
		}
	}
}

// drop takes a registration off because its game has ended, and remembers that. g.mu is held.
func (g *localGames) drop(pid uint32, r registeredGame) {
	delete(g.registered, pid)
	g.dropped = append(g.dropped, droppedGame{pid, r.started})
	if len(g.dropped) > droppedKept {
		g.dropped = g.dropped[1:]
	}
}

// ended reports whether the game registered as r no longer runs as process pid: the process has ended, or the id is
// another process's now. A process that cannot be read for another reason is taken to run on.
func (g *localGames) ended(pid uint32, r registeredGame) bool {
	p, err := g.lookup(pid)
	if err != nil {
		return errors.Is(err, netowner.ErrEnded)
	}
	return p.Started != r.started || !g.isGame(p.Image)
}

// GameRegistration is a game registered with the server: its process, when that process started, and the account it
// plays. The start goes back with the game's removal, so that a removal never takes off a later game given the id.
type GameRegistration struct {
	PID     uint32 `json:"pid"`
	Started int64  `json:"started"`
	Account string `json:"account"`
}

// check is the running process of the game with this id.
func (g *localGames) check(pid int64) (netowner.Process, error) {
	if pid <= 0 || pid > math.MaxUint32 {
		return netowner.Process{}, fmt.Errorf("process id %d", pid)
	}
	process, err := g.lookup(uint32(pid))
	if err != nil {
		return netowner.Process{}, err
	}
	if !g.isGame(process.Image) {
		return netowner.Process{}, fmt.Errorf("process %d runs %q, not the game %q", pid, filepath.Base(process.Image), g.game)
	}
	return process, nil
}

// conflict is what keeps a process from being registered to play account, nil when nothing does: a process plays one
// account and an account one running game. The games that have ended are dropped first. g.mu is held.
func (g *localGames) conflict(process netowner.Process, account string) error {
	g.prune()
	if r, ok := g.registered[process.PID]; ok && r.started == process.Started && !accounts.SameName(r.account, account) {
		return fmt.Errorf("process %d plays %q already", process.PID, r.account)
	}
	for other, r := range g.registered {
		if other != process.PID && accounts.SameName(r.account, account) {
			return fmt.Errorf("the account %q plays the game in process %d already", r.account, other)
		}
	}
	return nil
}

// refuse is conflict, with g.mu taken.
func (g *localGames) refuse(process netowner.Process, account string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.conflict(process, account)
}

// register registers a process of the game to play account; the game's launcher does so before it lets the game run.
func (g *localGames) register(process netowner.Process, account string) (GameRegistration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.conflict(process, account); err != nil {
		return GameRegistration{}, err
	}
	if r, ok := g.registered[process.PID]; ok && r.started == process.Started {
		return GameRegistration{PID: process.PID, Started: r.started, Account: r.account}, nil
	}
	g.registered[process.PID] = registeredGame{account: account, started: process.Started}
	return GameRegistration{PID: process.PID, Started: process.Started, Account: account}, nil
}

// remove takes a registered game off, as its launcher does once the game has ended. It reports whether the game was
// registered, or was and has been dropped since its game ended.
func (g *localGames) remove(pid int64, started int64) bool {
	if pid <= 0 || pid > math.MaxUint32 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r, ok := g.registered[uint32(pid)]; ok && r.started == started {
		delete(g.registered, uint32(pid))
		return true
	}
	return g.forget(uint32(pid), started)
}

// forget reports whether the game's registration was dropped because its game ended, and forgets that. g.mu is held.
func (g *localGames) forget(pid uint32, started int64) bool {
	for i, d := range g.dropped {
		if d == (droppedGame{pid, started}) {
			g.dropped = slices.Delete(g.dropped, i, i+1)
			return true
		}
	}
	return false
}

// errFixedGames is the answer to a registration when the configuration fixed the server's games.
var errFixedGames = errors.New("this server's games are fixed by its configuration: none can be registered")

// AddGame registers the game that runs as process pid to play account, the server's own when it is empty. The
// game's launcher does so before it lets the game run (D40). The account is spelt as its password record has it (one
// that several records spell must be named exactly), else as its profile does; an account banned under any spelling is
// refused. An account's profile is made on its first use, as the server's own is, once the process has been found to be
// a game and nothing is known to refuse the registration.
func (s *Server) AddGame(pid int64, account string) (GameRegistration, error) {
	games, ok := s.games.(*localGames)
	if !ok {
		return GameRegistration{}, errFixedGames
	}
	games.adding.Lock() // what is found not to refuse the registration here still does not when it is made
	defer games.adding.Unlock()
	process, err := games.check(pid)
	if err != nil {
		return GameRegistration{}, err
	}
	name := strings.TrimSpace(account)
	if name == "" {
		name = s.cfg.Account
	}
	if err := accounts.ValidName(name); err != nil {
		return GameRegistration{}, err
	}
	spellings := s.security.passwords.Spellings(name)
	recorded := len(spellings) > 0
	switch {
	case slices.Contains(spellings, name):
	case len(spellings) == 1:
		name = spellings[0]
	case len(spellings) > 1:
		return GameRegistration{}, fmt.Errorf("%q is spelt %s by the password records: name one of them", name,
			strings.Join(spellings, " and "))
	}
	if sanction, held := s.security.passwords.SanctionAnySpelling(name, time.Now()); held {
		return GameRegistration{}, fmt.Errorf("the account %q is %s", name, sanctionText(sanction))
	}
	if err := games.refuse(process, name); err != nil {
		return GameRegistration{}, err
	}
	profile, err := func() (*accounts.Account, error) {
		s.lobby.LockState()
		defer s.lobby.UnlockState()
		return s.lobby.Accounts.Get(name)
	}()
	if err != nil {
		return GameRegistration{}, fmt.Errorf("the account %q: %w", name, err)
	}
	if !recorded {
		name = profile.Name
	}
	return games.register(process, name)
}

// RemoveGame takes a registered game off once it has ended; started is the start its registration gave. It reports
// whether that game was registered, or was and has been dropped since its game ended.
func (s *Server) RemoveGame(pid, started int64) bool {
	games, ok := s.games.(*localGames)
	return ok && games.remove(pid, started)
}

// RegisteredGames is the games registered with the server, by process id.
func (s *Server) RegisteredGames() []GameRegistration {
	if games, ok := s.games.(*localGames); ok {
		return games.list()
	}
	return nil
}

// list is the registered games, by process id; a game that has ended is not among them.
func (g *localGames) list() []GameRegistration {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune()
	out := make([]GameRegistration, 0, len(g.registered))
	for pid, r := range g.registered {
		out = append(out, GameRegistration{PID: pid, Started: r.started, Account: r.account})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}
