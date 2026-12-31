// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
	"openwatch/internal/testutil"
)

func TestLauncherProbesLobbyFromSignedInEndpoint(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		_ = jamhandshake.ReplyLobbyStatus(conn, func() int { return 0 })
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	s := probeLauncherServer(context.Background(), "127.0.0.1:1", ln.Addr().String())
	if !s.Online || !s.HasPlayers || s.Players != 0 {
		t.Fatalf("launcher status = %+v, want the lobby's verified zero players", s)
	}
}

func TestLauncherHidesPingWithoutValidLobbyReply(t *testing.T) {
	s := &launcherServer{checkedAt: time.Now(), status: launcherServerStatus{NoStatus: true}}
	ping, players := serverReadouts(s)
	if ping != "No status" || players != "—" {
		t.Fatalf("unverified readouts = %q, %q", ping, players)
	}
}

func TestLauncherAutomaticStatusOmitsUnsavedPresets(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	const selected, saved, preset = "127.0.0.1:13727", "127.0.0.1:13728", "127.0.0.1:13729"
	if err := u.save(launcherSettings{Server: selected, Servers: []string{saved}}); err != nil {
		t.Fatal(err)
	}
	u = newLauncherUI(base, "unused.exe")
	selectedRow, savedRow := u.findServer(selected), u.findServer(saved)
	presetRow := &launcherServer{address: preset, label: "Bundled preset"}
	u.servers = []*launcherServer{selectedRow, savedRow, presetRow}
	t.Cleanup(func() {
		for _, server := range u.servers {
			server.stopProbe()
		}
	})
	checking := func(server *launcherServer) bool {
		ping, _ := serverReadouts(server)
		return ping == "Checking…"
	}

	u.rosterVisible = true
	u.refreshServers(false)
	if !checking(selectedRow) || !checking(savedRow) || checking(presetRow) {
		t.Fatal("automatic refresh must check only the selected, saved, and synced feed servers")
	}
	if serverStatusInterval != 60*time.Second {
		t.Fatalf("serverStatusInterval = %v, want 60s", serverStatusInterval)
	}
	syncedRow := &launcherServer{address: "127.0.0.1:13731", label: "Feed server", synced: true, external: true}
	u.servers = append(u.servers, syncedRow)
	u.refreshServers(false)
	if !checking(syncedRow) {
		t.Fatal("automatic refresh did not probe synced feed server on first open")
	}
	u.refreshServers(true)
	if !checking(presetRow) {
		t.Fatal("manual refresh did not start a status check for the preset")
	}
	u.dismissServerControls()
	if checking(presetRow) || !checking(selectedRow) || !checking(savedRow) {
		t.Fatal("dismissing server controls must cancel only the unsaved preset check")
	}

	u.rosterVisible = true
	u.refreshServers(true)
	if !checking(presetRow) {
		t.Fatal("the Play roster's Refresh action did not check the preset")
	}
	u.openPage("Settings")
	if checking(presetRow) {
		t.Fatal("leaving the Play roster did not cancel its unsaved preset check")
	}
}

func TestLauncherLegacyPresetRowsRequireExplicitSave(t *testing.T) {
	oldPresets := launcherPresets
	launcherPresets = []struct{ address, label string }{
		{"192.0.2.10:13726", "Test Server A"},
		{"192.0.2.11:13726", "Test Server B"},
		{"192.0.2.12:13726", "Test Server C"},
	}
	t.Cleanup(func() { launcherPresets = oldPresets })
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	selected, preset := launcherPresets[0].address, launcherPresets[1].address
	if err := u.save(launcherSettings{Server: selected, Servers: []string{selected, preset}}); err != nil {
		t.Fatal(err)
	}
	u = newLauncherUI(base, "unused.exe")
	if len(u.settings().Servers) != 0 {
		t.Fatalf("legacy preset rows became saved addresses: %v", u.settings().Servers)
	}
	for _, row := range u.servers {
		row.checkedAt = time.Now()
	}
	u.beginAddServer()
	u.chooseServer(preset)
	if err := u.selectServer(selected); err != nil {
		t.Fatal(err)
	}
	u = newLauncherUI(base, "unused.exe")
	if cfg := u.settings(); len(cfg.Servers) != 0 || len(cfg.SavedPresets) != 1 || cfg.SavedPresets[0] != preset {
		t.Fatalf("only the manually saved preset must persist as saved: %+v", cfg)
	}
	if !u.automaticallyChecks(u.findServer(preset)) || u.automaticallyChecks(u.findServer(launcherPresets[2].address)) {
		t.Fatal("only the explicitly saved unselected preset should be checked automatically")
	}
}

// The game process can start before its lobby login. The initial zero must expire while it runs.
func TestLauncherRefreshesLobbyCountWhileGameRuns(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		if err := jamhandshake.ReplyLobbyStatus(conn, func() int { return 1 }); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() { listener.Close(); <-done })

	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:1"
	row := &launcherServer{address: u.server}
	u.servers = []*launcherServer{row}
	u.session = &signon.Session{Welcome: signon.Welcome{Lobby: listener.Addr().String()}}
	u.busy = true
	defer row.stopProbe()
	runPosted := func() {
		u.mu.Lock()
		pending := u.posted
		u.posted = nil
		u.mu.Unlock()
		for _, apply := range pending {
			apply()
		}
	}

	_, _ = io.WriteString(launcherActivity{u}, "The game runs.\n")
	runPosted()
	now := time.Now()
	row.checkedAt = now.Add(-10 * time.Second)
	row.status = launcherServerStatus{Online: true, HasPlayers: true, Players: 0}

	var router input.Router
	u.refreshVisibleServerStatus(layout.Context{Source: router.Source(), Now: now})
	testutil.WaitFor(t, "the running game's lobby count refresh", func() bool {
		runPosted()
		return row.status.HasPlayers && row.status.Players == 1
	})
}

func TestLauncherKeepsVerifiedReadoutsDuringRefresh(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	row := &launcherServer{
		checkedAt:   time.Now().Add(-serverStatusInterval - time.Second),
		status:      launcherServerStatus{Online: true, Latency: 8 * time.Millisecond, Players: 11, HasPlayers: true},
		cancelProbe: cancel,
	}
	if ping, players := serverReadouts(row); ping != "8 ms" || players != "11" {
		t.Fatalf("refresh replaced verified status with %q and %q", ping, players)
	}
}

func TestLauncherDoesNotDisplayExpiredServerReadouts(t *testing.T) {
	row := &launcherServer{
		checkedAt: time.Now().Add(-2 * serverStatusInterval),
		status:    launcherServerStatus{Online: true, Latency: time.Millisecond, Players: 11, HasPlayers: true},
	}
	if ping, players := serverReadouts(row); ping != "Unknown" || players != "—" {
		t.Fatalf("expired status still shows %q and %q", ping, players)
	}
}

func TestLauncherUsesVerifiedDefaultLobbyForLegacySignIn(t *testing.T) {
	// Use an alternate loopback address so a developer's usual local game can stay up.
	signin, err := net.Listen("tcp4", "127.0.0.2:13726")
	if err != nil {
		t.Skipf("no isolated sign-in port: %v", err)
	}
	address := signin.Addr().String()
	signInDone := make(chan struct{})
	go func() {
		defer close(signInDone)
		conn, err := signin.Accept()
		if err == nil {
			conn.Close()
		}
	}()
	t.Cleanup(func() { signin.Close(); <-signInDone })
	lobby, err := net.Listen("tcp4", "127.0.0.2:13724")
	if err != nil {
		t.Skipf("no isolated lobby port: %v", err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		conn, err := lobby.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		_ = jamhandshake.ReplyLobbyStatus(conn, func() int { return 9 })
	}()
	t.Cleanup(func() { lobby.Close(); <-ended })
	got := probeLauncherServer(context.Background(), address, "")
	if !got.Online || !got.HasPlayers || got.Players != 9 {
		t.Fatalf("legacy server status = %+v, want the default lobby's verified player count", got)
	}
}

// A server the player added is renamed and moved to another address, and both stay after a restart; an address already in the
// list is refused.
func TestLauncherRenamesAndMovesAnAddedServer(t *testing.T) {
	oldPresets := launcherPresets
	launcherPresets = []struct{ address, label string }{
		{"192.0.2.10:13726", "Test Server A"},
	}
	t.Cleanup(func() { launcherPresets = oldPresets })
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	u.beginAddServer()
	u.chooseServer("10.0.0.1:13726")
	if err := u.editServer(u.findServer("10.0.0.1:13726"), "  Home  ", "10.0.0.2:13726"); err != nil {
		t.Fatal(err)
	}
	if err := u.editServer(u.findServer("10.0.0.2:13726"), "", launcherPresets[0].address); err == nil {
		t.Fatal("moving a server onto an address already in the list was accepted")
	}
	u = newLauncherUI(base, "unused.exe")
	moved := u.findServer("10.0.0.2:13726")
	if u.findServer("10.0.0.1:13726") != nil || moved == nil || moved.label != "Home" || moved.preset || !moved.savedAddress {
		t.Fatalf("after a restart the old address is %v and the new one %+v", u.findServer("10.0.0.1:13726"), moved)
	}
	if cfg := u.settings(); u.server != "10.0.0.2:13726" || !slices.Equal(cfg.Servers, []string{"10.0.0.2:13726"}) || cfg.Labels["10.0.0.2:13726"] != "Home" {
		t.Fatalf("the selected server moved with its address: server %q, settings %+v", u.server, cfg)
	}
}

// A preset renamed keeps its address and stays a preset; renamed to nothing it has its built-in name again. Moved to another
// address it becomes the player's own server with the name, and the preset stays out of the list.
func TestLauncherRenamesAndMovesAPreset(t *testing.T) {
	oldPresets := launcherPresets
	launcherPresets = []struct{ address, label string }{
		{"192.0.2.10:13726", "Test Server A"},
		{"192.0.2.11:13726", "Test Server B"},
	}
	t.Cleanup(func() { launcherPresets = oldPresets })
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	preset := launcherPresets[1]
	if err := u.editServer(u.findServer(preset.address), "Friends", preset.address); err != nil {
		t.Fatal(err)
	}
	u = newLauncherUI(base, "unused.exe")
	if s := u.findServer(preset.address); s == nil || s.label != "Friends" || !s.preset || !slices.Contains(u.settings().SavedPresets, preset.address) {
		t.Fatalf("the renamed preset after a restart: %+v", s)
	}
	if err := u.editServer(u.findServer(preset.address), " ", preset.address); err != nil {
		t.Fatal(err)
	}
	if s := u.findServer(preset.address); s.label != preset.label || len(u.settings().Labels) != 0 {
		t.Fatalf("an empty name left %q and labels %v", s.label, u.settings().Labels)
	}
	if err := u.editServer(u.findServer(preset.address), "Moved", "10.0.0.9:13726"); err != nil {
		t.Fatal(err)
	}
	u = newLauncherUI(base, "unused.exe")
	if u.findServer(preset.address) != nil {
		t.Fatal("the preset came back at its old address after it was moved")
	}
	if s := u.findServer("10.0.0.9:13726"); s == nil || s.label != "Moved" || s.preset || !slices.Contains(u.settings().Servers, s.address) {
		t.Fatalf("the moved preset after a restart: %+v", s)
	}
}

// Delete takes two presses through the unified confirmRemove flow. A deleted preset and a deleted added server stay out
// after a restart, deleting an active server moves selection to an adjacent server (or empty when none remain), and a
// deleted preset added again comes back as the preset.
func TestLauncherDeletesTheSelectedServer(t *testing.T) {
	oldPresets := launcherPresets
	launcherPresets = []struct{ address, label string }{
		{"192.0.2.10:13726", "Test Server A"},
		{"192.0.2.11:13726", "Test Server B"},
		{"192.0.2.12:13726", "Test Server C"},
	}
	t.Cleanup(func() { launcherPresets = oldPresets })
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	preset := launcherPresets[2]
	if err := u.selectServer(preset.address); err != nil {
		t.Fatal(err)
	}
	u.pressDelete()
	if u.findServer(preset.address) == nil || u.confirmRemove != preset.address {
		t.Fatal("the first press of Remove deleted the server or did not arm confirmRemove")
	}
	u.pressDelete()
	if u.findServer(preset.address) != nil || u.server != launcherPresets[1].address {
		t.Fatalf("the second press left the preset (%v) or wrong fallback selection %q", u.findServer(preset.address), u.server)
	}
	u.beginAddServer()
	u.chooseServer("10.0.0.5:13726")
	u.beginEditServer()
	if err := u.removeServer("10.0.0.5:13726"); err != nil {
		t.Fatal(err)
	}
	if u.editingServer != nil {
		t.Fatal("the edit form stayed open on the server deleted under it")
	}
	u = newLauncherUI(base, "unused.exe")
	if u.findServer(preset.address) != nil || u.findServer("10.0.0.5:13726") != nil {
		t.Fatalf("deleted servers came back after a restart: %+v", u.settings())
	}
	u.beginAddServer()
	u.chooseServer(preset.address)
	u = newLauncherUI(base, "unused.exe")
	if s := u.findServer(preset.address); s == nil || !s.preset || s.label != preset.label || !s.savedAddress {
		t.Fatalf("the preset added again after a restart: %+v", s)
	}
	if cfg := u.settings(); len(cfg.HiddenPresets) != 0 || len(cfg.Servers) != 0 {
		t.Fatalf("the preset added again is still hidden or saved as an address: %+v", cfg)
	}
}

func TestLauncherSignedInServerEditPersistsNewAddress(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	const oldAddr = "10.0.0.21:13726"
	const newAddr = "10.0.0.22:13726"
	if err := u.selectServer(oldAddr); err != nil {
		t.Fatal(err)
	}
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: oldAddr, Account: "SignedInPlayer"}
	u.signedInAt = time.Now()
	if err := u.editServer(u.findServer(oldAddr), "Moved While Signed In", newAddr); err != nil {
		t.Fatal(err)
	}
	if u.session != nil || u.server != newAddr {
		t.Fatalf("signed-in edit did not sign out and switch to new address: session=%v server=%q", u.session, u.server)
	}
	reopened := newLauncherUI(base, "unused.exe")
	if reopened.server != newAddr || reopened.findServer(oldAddr) != nil || reopened.findServer(newAddr) == nil {
		t.Fatalf("signed-in edit did not persist cleanly across restart: server=%q old=%v new=%v",
			reopened.server, reopened.findServer(oldAddr), reopened.findServer(newAddr))
	}
}

// An older launcher's settings that name a retired preset address load it at the preset's replacement address: selected,
// saved, named as the player named it, and the old address in no row.
func TestLauncherMovesAPresetsOldAddress(t *testing.T) {
	old, now := "192.0.2.50:13726", "192.0.2.51:13726"
	oldPresets, oldMoved := launcherPresets, movedPresets
	launcherPresets = []struct{ address, label string }{{now, "Moved Test Server"}}
	movedPresets = map[string]string{old: now}
	t.Cleanup(func() { launcherPresets, movedPresets = oldPresets, oldMoved })
	base := t.TempDir()
	raw := `{"server":"` + old + `","servers":["` + old + `","10.0.0.1:13726"],"savedPresets":["` + old + `"],"labels":{"` + old + `":"Home"}}`
	if err := os.WriteFile(filepath.Join(base, "settings.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	u := newLauncherUI(base, "unused.exe")
	s := u.findServer(now)
	if u.findServer(old) != nil || s == nil || !s.preset || !s.savedAddress || s.label != "Home" || u.server != now {
		t.Fatalf("the old address loaded as %v, the new one as %+v, selected %q", u.findServer(old), s, u.server)
	}
	if cfg := u.settings(); slices.Contains(cfg.Servers, old) || !slices.Equal(cfg.SavedPresets, []string{now}) || cfg.Labels[now] != "Home" {
		t.Fatalf("settings after the move: %+v", cfg)
	}
}

func TestLauncherKeepsOneServerAndItsNewLabelAfterMove(t *testing.T) {
	base := t.TempDir()
	old, now := "192.0.2.50:13726", "192.0.2.51:13726"
	oldPresets, oldMoved := launcherPresets, movedPresets
	launcherPresets = []struct{ address, label string }{{now, "Moved Test Server"}}
	movedPresets = map[string]string{old: now}
	t.Cleanup(func() { launcherPresets, movedPresets = oldPresets, oldMoved })
	cfg := launcherSettings{Server: old, Servers: []string{old, now}, SavedPresets: []string{old}, Labels: map[string]string{old: "Old", now: "New"}}
	if err := newLauncherUI(base, "unused.exe").save(cfg); err != nil {
		t.Fatal(err)
	}
	u := newLauncherUI(base, "unused.exe")
	found := 0
	for _, row := range u.servers {
		if row.address == now {
			found++
		}
	}
	if found != 1 || u.findServer(old) != nil || u.findServer(now).label != "New" {
		t.Fatal("the updated preset must keep the new label and appear once")
	}
}

// A server of servers.json keeps its place when renamed, and renamed to nothing it has the file's name again. Moved to another
// address it becomes the player's own, and the file's address stays out of the list.
func TestLauncherRenamesAndMovesAnExternalServer(t *testing.T) {
	base := t.TempDir()
	const given = "10.0.0.7:13726"
	if err := os.WriteFile(filepath.Join(base, externalServersFileName), []byte(`{"version":1,"servers":[{"address":"`+given+`","label":"Given"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := func(address, name, to string) *launcherUI {
		t.Helper()
		u := newLauncherUI(base, "unused.exe")
		if err := u.editServer(u.findServer(address), name, to); err != nil {
			t.Fatal(err)
		}
		return newLauncherUI(base, "unused.exe")
	}
	if s := edit(given, "Friends", given).findServer(given); s == nil || s.label != "Friends" || !s.external {
		t.Fatalf("the renamed server after a restart: %+v", s)
	}
	if s := edit(given, " ", given).findServer(given); s == nil || s.label != "Given" {
		t.Fatalf("an empty name left %+v", s)
	}
	u := edit(given, "Moved", "10.0.0.9:13726")
	if u.findServer(given) != nil {
		t.Fatal("the server came back at its old address after it was moved")
	}
	if s := u.findServer("10.0.0.9:13726"); s == nil || s.label != "Moved" || s.external {
		t.Fatalf("the moved server after a restart: %+v", s)
	}
}

func TestClassifyServerVersion(t *testing.T) {
	p := signon.CurrentServerProtocol
	for _, tc := range []struct {
		name      string
		ver       string
		commit    string
		proto     int
		known     bool
		clientVer string
		minVer    string
		wantState serverVersionState
		wantSub   string
	}{
		{"unknown offline", "", "", 0, false, "v1.0.3", "", serverVersionOK, ""},
		{"legacy server without version", "", "", 0, true, "v1.0.3", "", serverVersionOutdated, "Older server build"},
		{"same major.minor patch diff stays ok", "v1.0.1", "abc", p, true, "v1.0.3", "", serverVersionOK, ""},
		{"older minor than launcher warns", "v1.0.1", "abc", p, true, "v1.1.0", "", serverVersionOutdated, "v1.0.1"},
		{"older patch than explicit feed min warns", "v1.0.1", "abc", p, true, "v1.0.3", "v1.0.2", serverVersionOutdated, "v1.0.2 available"},
		{"exact match up to date", "v1.0.1", "abc", p, true, "v1.0.1", "v1.0.1", serverVersionOK, ""},
		{"unstamped dev current protocol", "", "deadbeef", p, true, "v1.0.3", "", serverVersionOK, ""},
		{"newer minor server than launcher", "v1.2.0", "abc", p, true, "v1.0.3", "", serverVersionNewer, "v1.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyServerVersion(tc.ver, tc.commit, tc.proto, tc.known, tc.clientVer, tc.minVer)
			if got.State != tc.wantState {
				t.Fatalf("state = %v (%q), want %v", got.State, got.Summary, tc.wantState)
			}
			if tc.wantSub != "" && !strings.Contains(got.Summary, tc.wantSub) {
				t.Fatalf("summary = %q, want substring %q", got.Summary, tc.wantSub)
			}
		})
	}
}

type noopRecords struct{}

func (noopRecords) FirstReply(string) (srp.Verifier, error) { return srp.Verifier{}, io.EOF }

func TestLauncherProbeCapturesServerInfoAndLegacyFallback(t *testing.T) {
	t.Parallel()
	// Start a mock lobby responder.
	lobbyLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	lobbyPort := uint16(lobbyLn.Addr().(*net.TCPAddr).Port)
	go func() {
		for {
			conn, err := lobbyLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(time.Second))
				_ = jamhandshake.ReplyLobbyStatus(c, func() int { return 4 })
			}(conn)
		}
	}()
	t.Cleanup(func() { lobbyLn.Close() })

	// 1. Modern sign-on server answering kindServerInfo (10).
	srv, err := signon.NewServer(signon.Config{
		Records:        noopRecords{},
		Welcome:        func(string, string) signon.Welcome { return signon.Welcome{} },
		Channel:        func(string, *signon.Channel) {},
		LobbyPort:      lobbyPort,
		ServerVersion:  "v1.0.1",
		ServerCommit:   "cafebabe1234",
		ServerProtocol: signon.CurrentServerProtocol,
	})
	if err != nil {
		t.Fatal(err)
	}
	signLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, signLn) }()
	t.Cleanup(func() { cancel(); <-done })

	st := probeLauncherServer(context.Background(), signLn.Addr().String(), "")
	if !st.Online || !st.VersionKnown || st.ServerVersion != "v1.0.1" || st.ServerProtocol != signon.CurrentServerProtocol || st.Players != 4 {
		t.Fatalf("modern server probe = %+v", st)
	}

	// 2. Legacy sign-on server that rejects kind 10 (closes connection) and only answers kind 7 (DiscoverLobby).
	legacyLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := legacyLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				var head [5]byte
				if _, err := io.ReadFull(c, head[:]); err != nil {
					return
				}
				if string(head[:4]) == "OWS3" && head[4] == 7 {
					reply := []byte{'O', 'W', 'S', '3', 7, byte(lobbyPort >> 8), byte(lobbyPort)}
					_, _ = c.Write(reply)
				}
			}(conn)
		}
	}()
	t.Cleanup(func() { legacyLn.Close() })

	legacy := probeLauncherServer(context.Background(), legacyLn.Addr().String(), "")
	if !legacy.Online || !legacy.VersionKnown || legacy.ServerProtocol != 0 || legacy.ServerVersion != "" || legacy.Players != 4 {
		t.Fatalf("legacy server probe = %+v", legacy)
	}
}
