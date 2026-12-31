// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/paths"
	"openwatch/internal/replays"
	"openwatch/internal/testutil"
)

func TestTheGameServersReplaySavedEventFilesTheReplayAndGivesThePlayerItsRow(t *testing.T) {
	store, err := replays.Open(filepath.Join(t.TempDir(), "replays"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var mm *matchmaker.Matchmaker
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		s.Replays = lobby.Replays{Store: store, Root: "http://127.0.0.1:13728/", Lookups: replays.NewLookups()}
		mm = matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
	}, lobby.Settings{})
	client := h.Login("Alpha")
	account, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	testutil.WaitFor(t, "Alpha logged in", func() bool {
		s := h.Server.SessionOf(account.ID)
		return s != nil && s.LoggedIn()
	})
	file := filepath.Join(t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09"), 0o644); err != nil {
		t.Fatal(err)
	}
	match := gamehost.MatchID{41, 42}
	applyEvent(h.Server, mm, gamehost.ReplaySaved{Match: match, File: file, Bytes: 4, Start: time.Now(), Seconds: 60, Winner: 1,
		Players: []gamehost.ReplayPlayer{{Account: account.ID, Name: "Alpha", Team: 1}}}, h.Log)
	client.Expect(jamgroups.Replays, 51800)
	client.Expect(jamgroups.Replays, 51802)
	e, ok := store.Get([2]uint64{41, 42})
	if !ok || e.Bytes != 4 || !e.Has(account.ID) {
		t.Fatalf("stored %+v, %v", e, ok)
	}

	// a broken one is dropped
	applyEvent(h.Server, mm, gamehost.ReplaySaved{Match: gamehost.MatchID{43, 44}, Broken: true,
		Players: []gamehost.ReplayPlayer{{Account: account.ID, Team: 1}}}, h.Log)
	if _, ok := store.Get([2]uint64{43, 44}); ok {
		t.Fatal("a broken recording was kept")
	}
}

func TestTheReplayRouteListensOnTheLobbysAddressAndStopsWithTheServer(t *testing.T) {
	root := t.TempDir()
	p := paths.New(root)
	// a recording a crashed server left unfinished goes at the start; a finished one waits for the lobby
	if err := os.MkdirAll(p.ReplaysIncoming, 0o755); err != nil {
		t.Fatal(err)
	}
	part, done1 := filepath.Join(p.ReplaysIncoming, "m1.prp.part"), filepath.Join(p.ReplaysIncoming, "m2.prp")
	for _, f := range []string{part, done1} {
		if err := os.WriteFile(f, []byte("prp"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(*lobby.Server) {}, lobby.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	done, err := startReplays(ctx, Config{}, p, l, h.Server, h.SignIns, h.Log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf("the unfinished recording is still there: %v", err)
	}
	if _, err := os.Stat(done1); err != nil {
		t.Errorf("the finished recording went: %v", err)
	}
	want := "http://" + l.Addr().String() + "/"
	if h.Server.Replays.Root != want || h.Server.Replays.Store == nil {
		t.Fatalf("root %q, want %q", h.Server.Replays.Root, want)
	}
	resp, err := http.Get(want + "r/0000000000000001-0000000000000002/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("an unknown replay answered %d", resp.StatusCode)
	}
	resp, err = http.Get(h.Server.PresenceRoot(0) + "presence/ruRU")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(labels) != string(content.PresenceLabels("ruRU")) {
		t.Fatalf("activity table = %d, %s, %v", resp.StatusCode, labels, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the replay route did not stop")
	}
	if _, err := os.Stat(filepath.Join(p.Replays, "index.json")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestTheReplayRootUsesLoopbackUnlessReplayURLIsSet(t *testing.T) {
	if got := replayRoot(Config{}, Loopback, 13728); got != "http://127.0.0.1:13728/" {
		t.Fatal(got)
	}
	if got := replayRoot(Config{Hosting: true, ReplayScheme: "https"}, Loopback, 443); got != "https://127.0.0.1:443/" {
		t.Fatal(got)
	}
}

func TestAReplayURLBehindAProxyIsTheRootAndAMalformedOneIsRefused(t *testing.T) {
	if got := replayRoot(Config{Hosting: true, ReplayURL: "https://replays.example.org/"}, Loopback, 13728); got != "https://replays.example.org/" {
		t.Fatal(got)
	}
	for _, bad := range []string{"replays.example.org/", "ftp://replays.example.org/", "https://replays.example.org", "https:///x/", "https://r.example.org/?a=1",
		"https://name@replays.example.org/", "https://replays.example.org:0/"} {
		cfg := DefaultConfig()
		cfg.ReplayURL = bad
		if checkReplays(cfg) == nil {
			t.Fatalf("%q was taken", bad)
		}
	}
	cfg := DefaultConfig()
	cfg.ReplayURL = "https://replays.example.org/r/"
	if err := checkReplays(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestAReplayPortThatIsAnotherTCPPortIsRefused(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ReplayPort = cfg.LobbyPort
	if checkPorts(cfg) == nil {
		t.Fatal("the replay and lobby ports were both taken")
	}
	cfg.NoReplays = true
	if err := checkPorts(cfg); err != nil {
		t.Fatalf("with replays off: %v", err)
	}
}

func TestTheJoinWelcomeAdvertisesTheReplayRoot(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		port int
		want string
	}{
		{"joined", Config{}, 13729, "http://192.0.2.1:13729/"},
		{"proxy", Config{ReplayURL: "https://replays.example.org/archive/"}, 13729, "https://replays.example.org/archive/"},
		{"disabled", Config{NoReplays: true, ReplayURL: "https://replays.example.org/"}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &Server{cfg: tc.cfg, replayPort: tc.port}
			text, err := srv.joinWelcome("192.0.2.1", 13724, 13730).Bytes()
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]string
			if err := json.Unmarshal(text, &got); err != nil {
				t.Fatal(err)
			}
			if root, present := got["replay"]; root != tc.want || present != (tc.want != "") {
				t.Fatalf("welcome replay root = %q (present %t), want %q", root, present, tc.want)
			}
		})
	}
}

func TestTheReplayRouteUsesTheHostOfEachReferral(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(*lobby.Server) {}, lobby.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	done, err := startReplays(ctx, Config{}, paths.New(t.TempDir()), l, h.Server, h.SignIns, h.Log)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	port := l.Addr().(*net.TCPAddr).AddrPort().Port()
	roots := make(map[uint64]string)
	for _, host := range []string{"192.0.2.1", "192.0.2.2"} {
		issued, err := h.SignIns.IssueForHost("same-account", host, false)
		if err != nil {
			t.Fatal(err)
		}
		roots[issued.CID] = "http://" + netip.AddrPortFrom(netip.MustParseAddr(host), port).String() + "/"
	}
	for cid, want := range roots {
		if h.Server.Replays.RootFor == nil {
			t.Fatal("no referral replay root lookup")
		}
		if got := h.Server.Replays.RootFor(cid); got != want {
			t.Fatalf("replay root = %q; want %q", got, want)
		}
	}
	if root := h.Server.Replays.RootFor(0); root != "" {
		t.Fatalf("root for unknown referral = %q", root)
	}
}
