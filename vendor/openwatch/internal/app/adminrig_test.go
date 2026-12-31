// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/bnet"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/bnet/stall"
	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/match"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/paths"
	"openwatch/internal/srp"
	"openwatch/internal/switches"
	"openwatch/internal/testutil"
)

// adminRig is a server with everything the admin acts touch, in temporary folders, and its admin surface on a free loopback port.
// It has no game install.
type adminRig struct {
	*lobbytest.Harness
	t     *testing.T
	srv   *Server
	paths paths.Paths
}

// everywhere is an install that has every map, with a spawn point for each team in every mode, so that every map can be hosted.
type everywhere struct{}

func (everywhere) Has(uint64) bool              { return true }
func (everywhere) Entered(uint64, uint64) []int { return nil }
func (everywhere) EventName(uint64) string      { return "" }
func (everywhere) FileName(uint64) string       { return "" }
func (everywhere) TeamSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: 0}, {Team: 1, Position: [3]float64{10, 0, 0}}}
}
func (everywhere) FreeSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: -1}, {Team: -1, Position: [3]float64{10, 0, 0}}}
}

func newAdminRig(t *testing.T) *adminRig {
	t.Helper()
	data := testutil.DataDir(t)
	maps, err := catalog.LoadGameMaps(data, everywhere{})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &adminRig{t: t, paths: paths.New(t.TempDir())}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	srv := &Server{switches: switches.New(match.SwitchNames()), logFile: filepath.Join(t.TempDir(), "server.log")}
	srv.cfg.Game = filepath.Join(t.TempDir(), "Overwatch.exe") // there is no install round it
	srv.kept = &keeper{path: filepath.Join(r.paths.Local, "operator.json"), sw: srv.switches}
	r.srv = srv
	r.Harness = lobbytest.New(t, data, func(l *lobby.Server) {
		srv.mm = matchmaker.New(l.MatchEnv(), maps, rules, matchmaker.Settings{Persist: srv.kept.save,
			ModesPath: filepath.Join(r.paths.Local, "matchmaking.json"), Context: ctx})
		l.Matchmaker = srv.mm
		handlers.Register(l, srv.mm)
	})
	srv.lobby, srv.store, srv.log = r.Server, r.SignIns, r.Log
	srv.game = server.New(server.Config{Host: "127.0.0.1", Log: r.Log, NewMatch: (&servertest.Factory{}).NewMatch}) // nobody plays: a ban has no match to cancel
	srv.aim = openAimBook(filepath.Join(t.TempDir(), "aim.json"), r.Log)
	srv.kept.mm, srv.kept.arcade, srv.kept.ranked = srv.mm, srv.lobby.Content.Arcade, srv.lobby.Content.Ranked
	if srv.security, err = openSecurity(r.paths, r.Log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.security.close)

	srv.emulator, err = bnet.Start(ctx, bnet.Config{Stall: stall.Config{Log: r.Log}, RPC: rpc.Config{LobbyPort: 1, Store: r.SignIns, Log: r.Log,
		Identify: func(rpc.Peer) (string, error) { return "", os.ErrPermission },
		Profile:  func(string) (rpc.Profile, error) { return rpc.Profile{}, os.ErrPermission }}}, r.listen(), r.listen())
	if err != nil {
		t.Fatal(err)
	}

	movers := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	srv.deps = &match.Deps{Graphs: &graph.Store{}, Objects: &mapobjs.Table{}, Bots: &bots.Table{}, Maps: maps, Movers: movers}
	srv.library, err = collision.NewLibrary(data, t.TempDir(), filepath.Join(t.TempDir(), "game_path.txt"), nil, r.Log)
	if err != nil {
		t.Fatal(err)
	}
	srv.games = noGames{}

	surface := admin.NewServer(admin.Config{Dir: r.paths.AdminDir, Log: r.Log, Audit: srv.security.record})
	srv.registerActs(surface)
	done, err := surface.Start(ctx, r.listen())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); <-done })
	return r
}

type noGames struct{ Games }

func (r *adminRig) listen() net.Listener {
	r.t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	return l
}

// call sends an act over the surface, as a client does. The arguments are names and values in turn.
func (r *adminRig) call(act string, args ...string) (string, error) {
	named := map[string]string{}
	for i := 0; i < len(args); i += 2 {
		named[args[i]] = args[i+1]
	}
	result, err := admin.Call(r.paths.AdminDir, act, named)
	return string(result), err
}

// must is call for an act that has to work; reply gets its result.
func (r *adminRig) must(reply any, act string, args ...string) string {
	r.t.Helper()
	result, err := r.call(act, args...)
	if err != nil {
		r.t.Fatalf("%s %q: %v", act, args, err)
	}
	if reply != nil {
		if err := json.Unmarshal([]byte(result), reply); err != nil {
			r.t.Fatalf("%s %q answered %s: %v", act, args, result, err)
		}
	}
	return result
}

// refused is call for an act that has to fail with every one of the words in its error.
func (r *adminRig) refused(words []string, act string, args ...string) string {
	r.t.Helper()
	result, err := r.call(act, args...)
	if err == nil {
		r.t.Errorf("%s %q answered %s, want a refusal", act, args, result)
		return ""
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			r.t.Errorf("%s %q: %q does not say %q", act, args, err, w)
		}
	}
	return err.Error()
}

// player makes an account with a password, "pw", from a verifier of few rounds.
func (r *adminRig) player(names ...string) {
	r.t.Helper()
	for _, name := range names {
		v, err := srp.NewVerifier(rand.Reader, name, []byte("pw"), srp.AbsoluteMinIterations)
		if err != nil {
			r.t.Fatal(err)
		}
		if err := r.srv.security.passwords.SetVerifier(name, v); err != nil {
			r.t.Fatal(err)
		}
	}
}

// online makes an account and signs a game in as it; it returns once the lobby has logged it in.
func (r *adminRig) online(name string) *lobbytest.Client {
	r.t.Helper()
	r.player(name)
	c := r.Login(name)
	r.waitLogin(name)
	return c
}

func (r *adminRig) waitLogin(name string) {
	r.t.Helper()
	testutil.WaitFor(r.t, name+" logged in", func() bool {
		s := r.Server.SessionOf(accounts.ID(name))
		return s != nil && s.LoggedIn()
	})
}

// profile is a copy of the live profile of an account, or of its file.
func (r *adminRig) profile(name string) *accounts.Profile {
	r.t.Helper()
	r.Server.LockState()
	defer r.Server.UnlockState()
	p, err := r.Registry.ProfileOf(name)
	if err != nil {
		r.t.Fatal(err)
	}
	return p.Clone()
}

// edit changes the live profile of an account, which it opens.
func (r *adminRig) edit(name string, change func(p *accounts.Profile)) *accounts.Account {
	r.t.Helper()
	r.Server.LockState()
	defer r.Server.UnlockState()
	account, err := r.Registry.Get(name)
	if err != nil {
		r.t.Fatal(err)
	}
	change(account.Profile)
	if err := account.Save(); err != nil {
		r.t.Fatal(err)
	}
	return account
}

// profileFiles are the names of the files in the profiles folder.
func (r *adminRig) profileFiles() []string {
	r.t.Helper()
	entries, err := os.ReadDir(filepath.Join(r.Dir, "profiles"))
	if err != nil {
		r.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// blockWrites makes every later write of a file fail: a folder that is not empty takes its place. It returns what undoes that.
func (r *adminRig) blockWrites(path string) (restore func()) {
	r.t.Helper()
	aside := path + ".aside"
	_ = os.Rename(path, aside)
	if err := os.MkdirAll(filepath.Join(path, "full"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	return func() {
		if err := os.RemoveAll(path); err != nil {
			r.t.Fatal(err)
		}
		_ = os.Rename(aside, path)
	}
}

// matches gives the rig a game server with matches that look like the snapshots; the players of a snapshot are in its match.
func (r *adminRig) matches(snapshots ...gamehost.MatchSnapshot) []gamehost.MatchID {
	r.t.Helper()
	next := 0
	factory := &servertest.Factory{}
	r.srv.game = server.New(server.Config{Host: "127.0.0.1", Log: r.Log, Capacity: server.Capacity{Cores: 64, FullMatchCores: 1, Share: 1}, NewMatch: func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
		made, err := factory.NewMatch(spec, card, onLeave)
		if err != nil {
			return nil, err
		}
		m := &shownMatch{made.(*servertest.Match), snapshots[next]}
		next++
		return m, nil
	}})
	if err := r.srv.game.Start(); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(r.srv.game.Stop)
	var ids []gamehost.MatchID
	for _, s := range snapshots {
		specs := []gamehost.PlayerSpec{{Account: 1}} // of a match without players only its handoff tells the id
		if len(s.Players) > 0 {
			specs = nil
		}
		for i, p := range s.Players {
			specs = append(specs, gamehost.PlayerSpec{Account: p.Account, Name: p.Name, Team: i % 2})
		}
		handoffs, err := r.srv.game.CreateMatch(context.Background(), gamehost.MapSpec{MapGUID: guidname.MapTempleOfAnubis,
			ModeGUID: guidname.ModeAssault, ModeName: "Assault", TeamSizes: [2]int{6, 6}}, specs, 0)
		if err != nil {
			r.t.Fatal(err)
		}
		ids = append(ids, handoffs[0].Match)
	}
	return ids
}

// shownMatch is a fake match whose snapshot the test wrote.
type shownMatch struct {
	*servertest.Match
	shown gamehost.MatchSnapshot
}

func (m *shownMatch) Snapshot() gamehost.MatchSnapshot {
	s := m.shown
	s.Match = m.ID()
	return s
}
