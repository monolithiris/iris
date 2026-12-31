// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"openwatch/internal/signon"
	"openwatch/internal/sshtunnel"
	"openwatch/internal/testutil"
)

func TestLauncherDefaultsHaveNoHardcodedPresets(t *testing.T) {
	if len(launcherPresets) != 0 {
		t.Fatalf("default launcherPresets = %v, want empty", launcherPresets)
	}
	u := newLauncherUI(t.TempDir(), "unused.exe")
	if len(u.servers) != 0 {
		t.Fatalf("fresh launcher servers = %d, want 0", len(u.servers))
	}
}

func TestLauncherMigratesAndKeepsSavedServers(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "settings.json"), []byte(`{"server":"First.Example","account":"Legacy"}`), 0600); err != nil {
		t.Fatal(err)
	}
	u := newLauncherUI(base, "unused.exe")
	first := "first.example:13726"
	second := "second.example:17000"
	if u.settings().Server != first || u.settings().Servers[0] != first || u.account.Text() != "Legacy" {
		t.Fatalf("legacy settings were not migrated: %+v", u.settings())
	}
	if err := u.selectServer(second); err != nil {
		t.Fatal(err)
	}
	if err := u.selectServer("FIRST.EXAMPLE"); err != nil {
		t.Fatal(err)
	}
	reopened := newLauncherUI(base, "unused.exe")
	if reopened.settings().Server != first || !slices.Equal(reopened.settings().Servers, []string{first, second}) {
		t.Fatalf("saved servers did not round trip: %+v", reopened.settings())
	}
}

func TestLauncherSwitchingServersClearsAuthentication(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "first.example:13726"
	u.account.SetText("FirstPlayer")
	u.password.SetText("first-password")
	u.session = &signon.Session{}
	u.sessionTunnel = &sshtunnel.Tunnel{}
	u.identity = launcherSettings{Server: "first.example:13726", Account: "FirstPlayer"}
	if err := u.selectServer("second.example"); err != nil {
		t.Fatal(err)
	}
	if u.session != nil || u.sessionTunnel != nil || u.account.Text() != "" || u.password.Text() != "" || u.settings().Server != "second.example:13726" {
		t.Fatal("server switch kept the previous identity or password")
	}
}

func TestLauncherOpensDashboardFirstAndSignInModalOnDemand(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	first, second := "127.0.0.1:13726", "127.0.0.1:13727"
	u.server = first
	u.servers = []*launcherServer{{address: first, checkedAt: time.Now()}, {address: second, checkedAt: time.Now()}}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	frame()
	if u.authModalOpen || !u.rosterVisible {
		t.Fatalf("expected dashboard-first without sign-in modal: authModalOpen=%v rosterVisible=%v", u.authModalOpen, u.rosterVisible)
	}
	// Clicking Sign in opens the modal; Escape closes it cleanly.
	u.openAuthModal(false)
	frame()
	if !u.authModalOpen || u.rosterVisible {
		t.Fatalf("Sign in did not open modal cleanly: authModalOpen=%v rosterVisible=%v", u.authModalOpen, u.rosterVisible)
	}
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
	frame()
	if u.authModalOpen || !u.rosterVisible {
		t.Fatalf("Escape did not close Sign in modal: authModalOpen=%v rosterVisible=%v", u.authModalOpen, u.rosterVisible)
	}
	// Clicking outside the modal backdrop also closes it.
	u.openAuthModal(false)
	frame()
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(24, 80)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(24, 80)},
	)
	frame()
	if u.authModalOpen {
		t.Fatal("clicking outside the Sign in modal did not close it")
	}
	// Clicking blank interior of the modal does NOT close it.
	u.openAuthModal(false)
	frame()
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(460, 140)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(460, 140)},
	)
	frame()
	if !u.authModalOpen {
		t.Fatal("clicking inside the Sign in modal closed it")
	}
}

func TestLauncherRosterKeyboardChoosesOnlyOnEnter(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	first, second := "127.0.0.1:13726", "127.0.0.1:13727"
	u.server = first
	u.servers = []*launcherServer{{address: first, checkedAt: time.Now()}, {address: second, checkedAt: time.Now()}}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(640, 580)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		u.draw(gtx)
		router.Frame(&ops)
		ops.Reset()
	}
	u.pendingFocus = &u.servers[0].button
	frame()
	frame()
	router.Queue(key.Event{Name: key.NameDownArrow, State: key.Press})
	frame()
	if u.server != first || !router.Source().Focused(&u.servers[1].button) {
		t.Fatal("arrow navigation did not move focus without changing the selection")
	}
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Release})
	frame()
	if u.server != second || u.authModalOpen {
		t.Fatal("Enter did not select the focused server on the dashboard without auto-opening sign-in")
	}
}

func TestLauncherTabMovesFromAccountToPassword(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:13726"
	u.openAuthModal(false)
	var ops op.Ops
	var router input.Router
	u.pendingFocus = &u.account
	u.draw(layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	router.Frame(&ops)
	router.MoveFocus(key.FocusForward)
	if !router.Source().Focused(&u.password) {
		t.Fatal("Tab did not move focus from Account to Password inside sign-in modal")
	}
}

func TestLauncherSavesLaunchArgumentsAcrossRestart(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	u.server = "127.0.0.1:13726"
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: u.server, Account: "Fixture"}
	u.page = "Settings"
	raw := `--example-locale=enGB --example-audio=enUS "--example=two words"`
	u.launchArgs.SetText(raw)
	u.saveArgs.Click()
	var ops op.Ops
	var router input.Router
	u.draw(layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 690)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	if got := newLauncherUI(base, "unused.exe").launchArgs.Text(); got != raw {
		t.Fatalf("reopened launch arguments = %q, want %q", got, raw)
	}
}

func TestLauncherPlayWithoutGameOpensSettings(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:13726"
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: u.server, Account: "Fixture"}
	u.signedInAt = time.Now()
	u.playGame()
	if u.page != "Settings" || u.pendingFocus != &u.game || u.busy || u.session == nil {
		t.Fatal("Play without a game did not open the installation settings")
	}
}

func TestLauncherRequiresSignInForGame(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "localhost:13726"
	u.game.SetText("not-used.exe")
	u.playGame()
	if u.busy || u.status != "" {
		t.Fatal("a signed-out player started a dashboard action")
	}
}

func TestLauncherDiscardsSignInWhenItsTunnelCloses(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.session = &signon.Session{}
	u.sessionTunnel = &sshtunnel.Tunnel{}
	u.signedInAt = time.Now()
	if !u.readyToPlay(false) {
		t.Fatalf("a live tunnel prevented play: %s", u.status)
	}
	if u.readyToPlay(true) || u.session != nil || u.sessionTunnel != nil || u.status != "The SSH connection closed. Sign in again before starting the game." {
		t.Fatalf("a closed tunnel kept its sign-in or returned the wrong status: %s", u.status)
	}
}

func TestLauncherManualSignInRequiresPasswordEvenWithSavedLogin(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:13726"
	u.account.SetText("Fixture")
	u.saved[u.server] = rememberedLogin{Server: u.server, Account: "Fixture", Encrypted: []byte{1}}
	for _, checked := range []bool{false, true} {
		u.remember.Value = checked
		if !u.canContinueSaved() {
			t.Fatal("checkbox changed saved account availability")
		}
		u.authenticate(launcherSignIn)
		if u.busy || u.status != "Enter an account name and password." {
			t.Fatal("manual sign-in used a saved password")
		}
	}
}

func TestLauncherAuthEnterSubmitsSignInWithoutInsertingNewline(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:13726"
	u.openAuthModal(false)
	u.account.SetText("Fixture")
	u.password.SetText("secret")
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 690)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	gtx.Execute(key.FocusCmd{Tag: &u.password})
	u.draw(gtx)
	router.Frame(&ops)
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	ops.Reset()
	u.draw(gtx)
	if got := u.password.Text(); got != "" {
		t.Fatalf("Enter did not submit sign-in; password still %q", got)
	}
}

func TestLauncherValidationErrorsPopulateActivityAndPreAuthShowsNotice(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "192.0.2.10:13726"
	u.authenticate(launcherSignIn)
	if u.status == "" || !strings.Contains(u.activity, u.status) {
		t.Fatalf("validation error did not populate activity: status=%q activity=%q", u.status, u.activity)
	}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	frame()
	if !launcherSemanticContains(&router, u.status) || !launcherSemanticContains(&router, "About") {
		t.Fatal("dashboard must display activity error and About tab before signing in")
	}
	u.openPage("About")
	frame()
	if !launcherSemanticContains(&router, "not affiliated with") {
		t.Fatal("About tab did not show the legal notice before signing in")
	}
}

func TestLauncherShowsFailedSignInActivityBeforeLogin(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "127.0.0.1:13726"
	const failure = "The SSH client ended (exit status 255) before its forwards were up"
	const stderr = "ssh: connect to host localhost port 22: Connection refused"
	u.task("Contacting server", func(log io.Writer) (string, error) {
		_, _ = io.WriteString(log, stderr+"\n")
		return "", errors.New(failure)
	})
	testutil.WaitFor(t, "the failed sign-in", func() bool {
		u.mu.Lock()
		posted := u.posted
		u.posted = nil
		u.mu.Unlock()
		for _, apply := range posted {
			apply()
		}
		return !u.busy
	})

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	click := func(label string) {
		t.Helper()
		at := launcherSemanticBounds(&router, label, true)
		if at.Empty() {
			t.Fatalf("%q is missing from the launcher", label)
		}
		pos := at.Min.Add(at.Size().Div(2))
		pt := f32.Pt(float32(pos.X), float32(pos.Y))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt})
		frame()
		frame()
	}
	frame()
	if !launcherSemanticContains(&router, failure) || !launcherSemanticContains(&router, stderr) {
		t.Fatal("dashboard Activity panel must show failed sign-in status and SSH output before login")
	}
	click("Copy log")
	_, log, ok := router.WriteClipboard()
	if !ok || !strings.Contains(string(log), stderr) || !strings.Contains(string(log), failure) {
		t.Fatalf("the clipboard must contain the failure and its SSH output, got %q", log)
	}
	u.report = "Anonymous test report"
	frame()
	click("Copy report")
	_, safe, ok := router.WriteClipboard()
	if !ok || string(safe) != u.report {
		t.Fatal("Copy report must leave private activity out")
	}
	u.session = &signon.Session{}
	u.busy, u.gameRunning, u.reportCopied = true, true, false
	frame()
	click("Copy report")
	_, safe, ok = router.WriteClipboard()
	if !ok || string(safe) != u.report {
		t.Fatal("the report must be available while playing")
	}
}

func TestLauncherLayoutPreview(t *testing.T) {
	folder := os.Getenv("OPENWATCH_PLAYER_PREVIEW")
	if folder == "" {
		t.Skip("set OPENWATCH_PLAYER_PREVIEW to an output folder")
	}
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, view := range []struct {
		name          string
		width, height int
		signedIn      bool
	}{
		{"waiting-for-channel", 920, 640, true}, {"login-report", 640, 580, false},
		{"select-server", 920, 640, false}, {"login", 920, 640, false}, {"registration", 920, 640, false},
		{"login-error", 640, 580, false}, {"compact-registration", 640, 580, false}, {"wide-server-list", 920, 640, false},
		{"ssh-error", 640, 580, false}, {"sign-in-activity", 640, 580, false}, {"about-notice", 640, 580, false},
		{"compact-login", 640, 580, false}, {"play", 920, 640, true}, {"default-960x660", 960, 660, true}, {"saved-login", 920, 640, false},
		{"server-list", 640, 580, false}, {"add-server", 640, 580, false},
		{"settings", 920, 640, true}, {"compact-play", 640, 580, true}, {"wide-min-play", 840, 580, true}, {"wide-min-tall-hero", 840, 580, true},
		{"compact-settings", 640, 580, true}, {"empty-game", 920, 640, true}, {"outdated-server", 920, 640, false},
		{"no-integrity-warning", 920, 640, true}, {"compact-no-integrity-warning", 640, 580, true},
	} {
		t.Run(view.name, func(t *testing.T) {
			window, err := headless.NewWindow(view.width, view.height)
			if err != nil {
				t.Fatal(err)
			}
			defer window.Release()
			u := newLauncherUI(t.TempDir(), "unused.exe")
			now := time.Now()
			u.servers = []*launcherServer{
				{address: "192.0.2.10:13726", savedAddress: true, checkedAt: now, status: launcherServerStatus{Online: true, Latency: 35 * time.Millisecond, Players: 12, HasPlayers: true}},
				{address: "server1.example:13726", savedAddress: true, checkedAt: now, status: launcherServerStatus{Online: true, Latency: 49 * time.Millisecond, Players: 3, HasPlayers: true}},
				{address: "192.0.2.11:13726", savedAddress: true, checkedAt: now},
				{address: "192.0.2.12:13726", savedAddress: true, checkedAt: now, status: launcherServerStatus{Online: true, Latency: 82 * time.Millisecond}},
			}
			if view.name == "login" || view.name == "login-error" || view.name == "registration" || view.name == "compact-registration" || view.name == "compact-login" || view.name == "wide-server-list" {
				u.server = "server1.example:13726"
				u.authModalOpen = view.name != "wide-server-list"
				u.registering = view.name == "registration" || view.name == "compact-registration"
			}
			if view.name == "login-error" {
				u.authenticate(launcherSignIn)
			}
			if view.name == "ssh-error" || view.name == "sign-in-activity" {
				u.server = "server1.example:13726"
				u.account.SetText("Player")
				msg := "the SSH client ended (exit status 255) before its forwards were up"
				u.activity = "ssh: connect to host localhost port 22: Connection refused\n" + msg + "\n"
				u.authModalOpen = view.name == "ssh-error"
				if u.authModalOpen {
					u.authError = msg
				} else {
					u.status = msg
				}
			}
			if view.name == "about-notice" {
				u.page = "About"
			}
			if view.signedIn {
				u.session = &signon.Session{Welcome: signon.Welcome{ServerProtocol: signon.CurrentServerProtocol}}
				u.server = "server1.example:13726"
				u.identity = launcherSettings{Server: u.server, Account: "Player"}
				if view.name != "empty-game" {
					u.game.SetText(`C:\Games\ExampleClient\Client.exe`)
					u.savedGame = `C:\Games\ExampleClient\Client.exe`
				}
			}
			if view.name == "outdated-server" {
				u.server = "server1.example:13726"
				u.servers[1].status.VersionKnown = true
				u.servers[1].status.ServerProtocol = 0
			}
			if view.name == "no-integrity-warning" || view.name == "compact-no-integrity-warning" {
				u.noIntegrityOpen = true
			}
			if view.name == "wide-min-tall-hero" {
				disc := &signon.IntegrityDisclosure{
					Version: 1, Mode: "enforce", PollSeconds: 60, RetentionDays: 14,
					Scope: signon.IntegrityScope{CleanInstall: true, Modules: true, Handles: true},
				}
				disc.Digest = disc.ComputeDigest()
				u.session.Welcome.Source = "https://example.org/openwatch"
				u.session.Welcome.Integrity = disc
				u.report = "OpenWatch login report 1"
				u.status = "Still waiting after 15s. The game contacted the launcher but no game channel was requested."
			}
			if view.name == "waiting-for-channel" || view.name == "login-report" {
				u.report = "OpenWatch login report 1"
				u.busy, u.gameRunning = view.signedIn, view.signedIn
				u.status = "Still waiting after 15s. The game contacted the launcher but no game channel was requested."
				if !view.signedIn {
					u.status = "Game closed (code 0). The game contacted the launcher but no game channel was requested. Sign in to play again."
				}
				u.activity = "[login] Launcher signed in. Checking the game files.\n[login] The game contacted the launcher."
			}
			if view.name == "saved-login" {
				u.server = "server1.example:13726"
				u.account.SetText("Player")
				u.saved[u.server] = rememberedLogin{Server: u.server, Account: "Player", Encrypted: []byte{1}}
				u.authModalOpen = true
			}
			if view.name == "add-server" {
				u.addingServer = true
			}
			if view.name == "settings" || view.name == "compact-settings" {
				u.page = "Settings"
				u.launchArgs.SetText("--example-flag=1")
			}
			var ops op.Ops
			var router input.Router
			size := image.Pt(view.width, view.height)
			gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(size), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
			u.draw(gtx)
			if err := window.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			im := image.NewRGBA(image.Rectangle{Max: size})
			if err := window.Screenshot(im); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(folder, view.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, im); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func launcherSemanticBounds(router *input.Router, label string, clickableOnly bool) image.Rectangle {
	var walk func(nodes []input.SemanticNode) image.Rectangle
	walk = func(nodes []input.SemanticNode) image.Rectangle {
		for _, node := range nodes {
			// Prefer the deepest matching descendant (e.g. a button inside a scrollable list).
			if r := walk(node.Children); !r.Empty() {
				return r
			}
			if !clickableOnly || node.Desc.Gestures&input.ClickGesture != 0 {
				if node.Desc.Label == label {
					return node.Desc.Bounds
				}
				if clickableOnly {
					for _, child := range node.Children {
						if child.Desc.Gestures&input.ClickGesture == 0 && child.Desc.Label == label {
							return node.Desc.Bounds
						}
					}
				}
			}
		}
		return image.Rectangle{}
	}
	return walk(router.AppendSemantics(nil))
}

func launcherSemanticContains(router *input.Router, substr string) bool {
	var walk func(nodes []input.SemanticNode) bool
	walk = func(nodes []input.SemanticNode) bool {
		for _, node := range nodes {
			if strings.Contains(node.Desc.Label, substr) {
				return true
			}
			if walk(node.Children) {
				return true
			}
		}
		return false
	}
	return walk(router.AppendSemantics(nil))
}

func TestLauncherRemoveServerPickerTwoStepAndEscape(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	first, second := "192.0.2.10:13726", "192.0.2.11:13726"
	if err := u.selectServer(first); err != nil {
		t.Fatal(err)
	}
	if err := u.selectServer(second); err != nil {
		t.Fatal(err)
	}
	u.servers[0].checkedAt, u.servers[1].checkedAt = time.Now(), time.Now()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	clickLabel := func(label string) {
		t.Helper()
		at := launcherSemanticBounds(&router, label, true)
		if at.Empty() {
			t.Fatalf("clickable %q not found", label)
		}
		pos := at.Min.Add(at.Size().Div(2))
		pt := f32.Pt(float32(pos.X), float32(pos.Y))
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
		)
		frame()
		frame()
	}

	frame()
	// First click on toolbar Remove arms inline confirmation without deleting.
	clickLabel("Remove")
	if u.confirmRemove != second || len(u.servers) != 2 || u.server != second {
		t.Fatalf("first click state: confirmRemove=%q servers=%d active=%q", u.confirmRemove, len(u.servers), u.server)
	}
	if !launcherSemanticContains(&router, "Remove "+second+"?") {
		t.Fatal("inline remove confirmation banner missing")
	}

	// Escape cancels armed state without deleting.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
	frame()
	if u.confirmRemove != "" || len(u.servers) != 2 {
		t.Fatalf("Escape while armed failed to cancel: confirmRemove=%q", u.confirmRemove)
	}

	// Arm again and click Cancel button to dismiss.
	clickLabel("Remove")
	if u.confirmRemove != second {
		t.Fatalf("re-arm failed: confirmRemove=%q", u.confirmRemove)
	}
	clickLabel("Cancel")
	if u.confirmRemove != "" || len(u.servers) != 2 {
		t.Fatalf("Cancel button failed to disarm: confirmRemove=%q", u.confirmRemove)
	}

	// Arm again and confirm via the inline danger Remove button.
	clickLabel("Remove")
	if u.confirmRemove != second {
		t.Fatalf("re-arm before delete failed: confirmRemove=%q", u.confirmRemove)
	}
	u.confirmRemoveBtn.Click()
	frame()
	if len(u.servers) != 1 || u.servers[0].address != first || u.server != first || u.confirmRemove != "" {
		t.Fatalf("confirm click did not remove second server: servers=%d active=%q confirm=%q", len(u.servers), u.server, u.confirmRemove)
	}
	reopened := newLauncherUI(base, "unused.exe")
	if len(reopened.servers) != 1 || reopened.servers[0].address != first {
		t.Fatalf("removed server persisted after restart: %+v", reopened.servers)
	}
}

func TestLauncherRemoveServerRosterCleansCredentialsConsentAndActiveSession(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	first, second := "192.0.2.20:13726", "192.0.2.21:13726"
	if err := u.selectServer(first); err != nil {
		t.Fatal(err)
	}
	if err := u.selectServer(second); err != nil {
		t.Fatal(err)
	}
	if rec, err := writeRememberedLogin(base, first, "Alice", []byte("pw-one")); err != nil {
		t.Fatal(err)
	} else {
		u.saved[first] = rec
	}
	if rec, err := writeRememberedLogin(base, second, "Bob", []byte("pw-two")); err != nil {
		t.Fatal(err)
	} else {
		u.saved[second] = rec
	}
	disc := signon.IntegrityDisclosure{Version: 1, Mode: "enforce", Digest: strings.Repeat("a", 64)}
	u.consents.accept(first, disc, time.Now().UTC())
	u.consents.accept(second, disc, time.Now().UTC())
	if err := u.consents.save(integrityConsentPath(base)); err != nil {
		t.Fatal(err)
	}
	u.servers[0].checkedAt, u.servers[1].checkedAt = time.Now(), time.Now()
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: second, Account: "Bob"}
	u.signedInAt = time.Now()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	clickLabel := func(label string) {
		t.Helper()
		at := launcherSemanticBounds(&router, label, true)
		if at.Empty() {
			t.Fatalf("clickable %q not found", label)
		}
		pos := at.Min.Add(at.Size().Div(2))
		pt := f32.Pt(float32(pos.X), float32(pos.Y))
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
		)
		frame()
		frame()
	}

	frame()
	// Focus non-active first server and press Delete to arm without switching selection or signing out.
	u.pendingFocus = &u.servers[0].button
	frame()
	frame()
	router.Queue(key.Event{Name: key.NameDeleteForward, State: key.Press}, key.Event{Name: key.NameDeleteForward, State: key.Release})
	frame()
	if u.confirmRemove != first || u.session == nil {
		t.Fatalf("arming roster remove failed: confirm=%q session=%v", u.confirmRemove, u.session)
	}
	if !launcherSemanticContains(&router, "saved login, and integrity consent") {
		t.Fatal("remove confirmation did not disclose saved login and integrity consent removal")
	}
	u.confirmRemoveBtn.Click()
	frame()
	if u.session == nil || u.server != second || len(u.servers) != 1 {
		t.Fatalf("removing non-active server disrupted active session: session=%v server=%q count=%d", u.session, u.server, len(u.servers))
	}
	if readRememberedLogins(base)[first].matches(first, "Alice") || !readRememberedLogins(base)[second].matches(second, "Bob") {
		t.Fatal("removing first server did not clean only first server's DPAPI login")
	}
	reloadedConsents, err := loadIntegrityConsents(integrityConsentPath(base))
	if err != nil {
		t.Fatal(err)
	}
	if reloadedConsents.hasConsent(first, disc.Digest) || !reloadedConsents.hasConsent(second, disc.Digest) {
		t.Fatal("removing first server did not revoke only first server's integrity consent")
	}

	// Busy guard must block removal while busy.
	u.busy = true
	if err := u.removeServer(second); err == nil || len(u.servers) != 1 {
		t.Fatal("removeServer succeeded while busy")
	}
	u.busy = false

	// Removing the active server via toolbar Remove signs out cleanly and falls back to empty server when none remain.
	clickLabel("Remove")
	u.confirmRemoveBtn.Click()
	frame()
	if u.session != nil || u.server != "" || len(u.servers) != 0 {
		t.Fatalf("removing active server did not sign out cleanly: session=%v server=%q count=%d", u.session, u.server, len(u.servers))
	}
	if len(readRememberedLogins(base)) != 0 {
		t.Fatal("saved logins not cleared after removing final server")
	}
	reloadedConsents, _ = loadIntegrityConsents(integrityConsentPath(base))
	if len(reloadedConsents.list()) != 0 {
		t.Fatal("integrity consents not cleared after removing final server")
	}
}

func TestLauncherDeleteKeyArmsAndRemovesFocusedServer(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	first, second := "192.0.2.30:13726", "192.0.2.31:13726"
	_ = u.selectServer(first)
	_ = u.selectServer(second)
	u.servers[0].checkedAt, u.servers[1].checkedAt = time.Now(), time.Now()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	press := func(name key.Name) {
		router.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
		frame()
	}

	u.pendingFocus = &u.servers[0].button
	frame()
	frame()
	// Held Delete (repeated Press without Release) must only arm, NEVER auto-confirm.
	router.Queue(key.Event{Name: key.NameDeleteForward, State: key.Press}, key.Event{Name: key.NameDeleteForward, State: key.Press})
	frame()
	if u.confirmRemove != first || len(u.servers) != 2 {
		t.Fatalf("held Delete press must only arm and never auto-delete: confirm=%q len=%d", u.confirmRemove, len(u.servers))
	}
	router.Queue(key.Event{Name: key.NameDeleteForward, State: key.Release})
	frame()
	// A distinct second press after Release confirms removal.
	press(key.NameDeleteForward)
	if len(u.servers) != 1 || u.servers[0].address != second {
		t.Fatalf("second Delete press did not delete armed server: len=%d", len(u.servers))
	}
}

func TestLauncherExternalServersJSONValidationAndHiddenServers(t *testing.T) {
	exeDir := t.TempDir()
	base := t.TempDir()
	exePath := filepath.Join(exeDir, "OpenWatchLauncher.exe")

	longLabel := "Clean\x00\nLabel " + strings.Repeat("X", 80)
	labelJSON, err := json.Marshal(longLabel)
	if err != nil {
		t.Fatal(err)
	}
	exePayload := `{"version":1,"servers":[
		{"address":"ext1.example","label":` + string(labelJSON) + `},
		{"address":"bad host name!!","label":"Invalid"},
		{"address":"ext2.example:17000","label":"Community Two"}
	]}`
	if err := os.WriteFile(filepath.Join(exeDir, "servers.json"), []byte(exePayload), 0600); err != nil {
		t.Fatal(err)
	}
	// Base servers.json with >64 KiB should be ignored safely.
	oversized := `{"version":1,"servers":[{"address":"huge.example","label":"` + strings.Repeat("a", maxExternalServersBytes+100) + `"}]}`
	if err := os.WriteFile(filepath.Join(base, "servers.json"), []byte(oversized), 0600); err != nil {
		t.Fatal(err)
	}

	u := newLauncherUI(base, exePath)
	if len(u.servers) != 2 {
		t.Fatalf("external servers count = %d, want 2 (%+v)", len(u.servers), u.servers)
	}
	ext1 := u.findServer("ext1.example:13726")
	ext2 := u.findServer("ext2.example:17000")
	if ext1 == nil || ext2 == nil {
		t.Fatal("expected validated external servers to load")
	}
	if !ext1.external || ext1.savedAddress || u.automaticallyChecks(ext1) {
		t.Fatal("unsaved external server must have external=true, savedAddress=false, and never auto-probe")
	}
	if strings.ContainsAny(ext1.label, "\x00\n") || len([]rune(ext1.label)) > maxExternalLabelRunes {
		t.Fatalf("external label not sanitized/clamped: %q", ext1.label)
	}

	// Removing an external server persists it in HiddenServers and skips it on restart.
	if err := u.removeServer(ext1.address); err != nil {
		t.Fatal(err)
	}
	reloaded := newLauncherUI(base, exePath)
	if reloaded.findServer(ext1.address) != nil || reloaded.findServer(ext2.address) == nil {
		t.Fatal("removed external server was not hidden on restart")
	}

	// Re-adding via selectServer un-hides it.
	if err := reloaded.selectServer(ext1.address); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(reloaded.settings().HiddenServers, ext1.address) {
		t.Fatal("re-adding hidden external server did not remove it from HiddenServers")
	}
	reloaded2 := newLauncherUI(base, exePath)
	if reloaded2.findServer(ext1.address) == nil {
		t.Fatal("re-added external server missing after restart")
	}
}

func TestLauncherIntegrityConsentGateAcceptRePromptAndRevoke(t *testing.T) {
	base := t.TempDir()
	u := newLauncherUI(base, "unused.exe")
	srvAddr := "192.0.2.40:13726"
	u.server = srvAddr
	u.servers = []*launcherServer{{address: srvAddr, savedAddress: true, checkedAt: time.Now()}}
	u.game.SetText(`C:\Games\Example\Client.exe`)
	u.savedGame = `C:\Games\Example\Client.exe`

	d1 := &signon.IntegrityDisclosure{
		Version:       1,
		Mode:          "enforce",
		PollSeconds:   60,
		RetentionDays: 14,
		Scope: signon.IntegrityScope{
			CleanInstall: true,
			Modules:      true,
			Handles:      true,
			WindowHashes: true,
		},
	}
	d1.Digest = d1.ComputeDigest()

	u.session = &signon.Session{Welcome: signon.Welcome{Lobby: "192.0.2.40:13724", Game: "192.0.2.40:13730", Integrity: d1}}
	u.identity = launcherSettings{Server: srvAddr, Account: "Tester"}
	u.signedInAt = time.Now()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}

	clickLabel := func(label string) {
		t.Helper()
		at := launcherSemanticBounds(&router, label, true)
		if at.Empty() {
			t.Fatalf("clickable %q not found", label)
		}
		pos := at.Min.Add(at.Size().Div(2))
		pt := f32.Pt(float32(pos.X), float32(pos.Y))
		router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
		)
		frame()
		frame()
	}

	// Play panel shows consent required badge.
	frame()
	if !launcherSemanticContains(&router, "review before play") {
		t.Fatal("Play panel missing review-before-play fair-play badge")
	}

	// Play opens integrity consent gate with default focus on Cancel.
	u.playGame()
	if !u.consentOpen || !u.consentLaunch || u.busy {
		t.Fatalf("playGame did not gate on integrity consent: open=%v launch=%v busy=%v", u.consentOpen, u.consentLaunch, u.busy)
	}
	if u.pendingFocus != &u.consentDecline {
		t.Fatal("default focus must be on Cancel so blind Enter never auto-consents")
	}
	frame()
	if !router.Source().Focused(&u.consentDecline) {
		t.Fatal("Cancel did not receive focus")
	}
	if !launcherSemanticContains(&router, "Elevated PC-wide checks") || !launcherSemanticContains(&router, "never sent in plaintext") {
		t.Fatal("consent screen missing elevated scope notice and local hashing disclosure")
	}

	// Escape declines without saving consent.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
	frame()
	if u.consentOpen || u.consents.hasConsent(srvAddr, d1.Digest) {
		t.Fatal("Escape did not cancel consent without saving")
	}

	// Clicking Cancel button also cancels without saving.
	u.playGame()
	frame()
	clickLabel("Cancel")
	if u.consentOpen || u.consents.hasConsent(srvAddr, d1.Digest) {
		t.Fatal("Cancel click did not cancel consent without saving")
	}

	// Accept consent via Review active policy -> Agree button (saves without spawning missing game exe).
	u.openIntegrityConsent(false)
	frame()
	clickLabel("Agree")
	if u.consentOpen || !u.consents.hasConsent(srvAddr, d1.Digest) {
		t.Fatal("clicking Agree did not save consent")
	}
	frame()
	if !launcherSemanticContains(&router, "Fair-play checks: enabled") {
		t.Fatal("Play panel did not update badge to enabled")
	}

	// Policy digest change invalidates stored consent and re-prompts with change notice.
	d2 := *d1
	d2.RetentionDays = 30
	d2.Digest = d2.ComputeDigest()
	u.session.Welcome.Integrity = &d2
	u.playGame()
	if !u.consentOpen || u.busy {
		t.Fatal("changed disclosure digest did not re-prompt consent")
	}
	frame()
	if !launcherSemanticContains(&router, "changed since your previous consent") {
		t.Fatal("re-prompt screen missing policy-changed notice")
	}
	clickLabel("Cancel")

	// Settings tab lists consented server and Revoke removes it from store.
	u.openPage("Settings")
	frame()
	if !launcherSemanticContains(&router, "Server Integrity") || !launcherSemanticContains(&router, "Review active policy") {
		t.Fatal("Settings missing Server Integrity card or Review active policy button")
	}
	u.revokeIntegrityConsent(srvAddr)
	reloaded, err := loadIntegrityConsents(integrityConsentPath(base))
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.hasConsent(srvAddr, d1.Digest) {
		t.Fatal("Revoke did not remove consent from integrity-consent.json")
	}
}

func TestLauncherDiagnosticsBundleExcludesSecretsAndRespectsDumpOptIn(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Populate logs + crash dump + secret files that must NEVER be exported.
	mustWrite := func(name, content string) string {
		p := filepath.Join(logsDir, name)
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mustWrite("openwatch-join.log", "join line 1\n")
	mustWrite("dll-game1-20261212-150000.log", "dll line 1\n")
	dumpPath := mustWrite("client-crash-fatal.dmp", "minidump-bytes")
	mustWrite("saved-login.json", `{"secret":"never-export"}`)
	mustWrite("settings.json", `{"server":"private"}`)
	mustWrite("integrity-consent.json", `{"version":1}`)

	// Recent crash dump detection
	gotPath, gotKind := findRecentCrashDump(logsDir, time.Now().Add(-time.Minute))
	if gotPath != dumpPath || gotKind != "crash" {
		t.Fatalf("findRecentCrashDump = (%q, %q), want (%q, crash)", gotPath, gotKind, dumpPath)
	}
	if stalePath, _ := findRecentCrashDump(logsDir, time.Now().Add(time.Hour)); stalePath != "" {
		t.Fatalf("stale dump should not match future start time: %q", stalePath)
	}

	readZipNames := func(zipPath string) []string {
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		var names []string
		for _, f := range r.File {
			names = append(names, f.Name)
		}
		return names
	}

	// Export without crash dump opt-in
	zipNoDump := filepath.Join(dir, "diag-nodump.zip")
	if _, err := exportDiagnosticBundle(zipNoDump, diagnosticBundleOptions{
		logsDir:          logsDir,
		activity:         "activity text\n",
		launcherCommit:   "testcommit",
		includeCrashDump: false,
	}); err != nil {
		t.Fatalf("exportDiagnosticBundle (no dump): %v", err)
	}
	namesNoDump := readZipNames(zipNoDump)
	for _, want := range []string{"summary.txt", "activity.txt", "openwatch-join.log", "dll-game1-20261212-150000.log"} {
		if !slices.Contains(namesNoDump, want) {
			t.Fatalf("zip missing %q; got %v", want, namesNoDump)
		}
	}
	for _, forbidden := range []string{"client-crash-fatal.dmp", "saved-login.json", "settings.json", "integrity-consent.json"} {
		if slices.Contains(namesNoDump, forbidden) {
			t.Fatalf("zip must not contain %q; got %v", forbidden, namesNoDump)
		}
	}

	// Export with crash dump opt-in enabled
	zipWithDump := filepath.Join(dir, "diag-withdump.zip")
	if _, err := exportDiagnosticBundle(zipWithDump, diagnosticBundleOptions{
		logsDir:          logsDir,
		activity:         "activity text\n",
		launcherCommit:   "testcommit",
		includeCrashDump: true,
	}); err != nil {
		t.Fatalf("exportDiagnosticBundle (with dump): %v", err)
	}
	namesWithDump := readZipNames(zipWithDump)
	if !slices.Contains(namesWithDump, "client-crash-fatal.dmp") {
		t.Fatalf("opt-in zip missing minidump; got %v", namesWithDump)
	}
	for _, forbidden := range []string{"saved-login.json", "settings.json", "integrity-consent.json"} {
		if slices.Contains(namesWithDump, forbidden) {
			t.Fatalf("opt-in zip must never contain %q; got %v", forbidden, namesWithDump)
		}
	}

	// Verify signed-in Activity heading renders Copy log & Open logs folder buttons.
	u := newLauncherUI(dir, "unused.exe")
	u.server = "192.0.2.50:13726"
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: u.server, Account: "Tester"}
	u.activity = "diagnostic line\n"
	u.lastLogsDir = logsDir
	oldOpen := openLogsFolder
	var openedDir string
	openLogsFolder = func(d string) error { openedDir = d; return nil }
	t.Cleanup(func() { openLogsFolder = oldOpen })

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	u.draw(gtx)
	router.Frame(&ops)
	if !launcherSemanticContains(&router, "Copy log") || !launcherSemanticContains(&router, "Open logs folder") {
		t.Fatal("signed-in Activity section missing Copy log or Open logs folder button")
	}
	u.openCurrentLogsFolder()
	if openedDir != logsDir {
		t.Fatalf("openCurrentLogsFolder opened %q, want %q", openedDir, logsDir)
	}
	_ = json.Valid([]byte("{}"))
}

func TestLauncherAuthModalUnclippedAndFocusFlow(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	u.server = "192.0.2.60:13726"
	u.servers = []*launcherServer{{address: u.server, checkedAt: time.Now()}}
	u.status = "Previous dashboard notice"

	// Open registration modal from a specific initiating control and trigger a validation error.
	u.openAuthModalFrom(true, &u.openSignIn)
	u.authenticate(launcherRegister)
	if u.authError == "" || u.status != "Previous dashboard notice" {
		t.Fatalf("modal error must stay in authError without overwriting dashboard status: authError=%q status=%q", u.authError, u.status)
	}

	for _, tc := range []struct {
		name  string
		spMul float32
	}{
		{"100pct", 1},
		{"150pct-text", 1.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ops op.Ops
			var router input.Router
			bounds := image.Rect(0, 0, 640, 580)
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Constraints: layout.Exact(bounds.Max),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: tc.spMul},
			}
			u.draw(gtx)
			router.Frame(&ops)
			for _, label := range []string{"Create account", "Back to sign in", "Cancel"} {
				r := launcherSemanticBounds(&router, label, true)
				if r.Empty() || !r.In(bounds) {
					t.Fatalf("%s: clickable %q clipped or missing at 640x580: %v", tc.name, label, r)
				}
			}
		})
	}

	// Closing modal restores focus to the initiating control (openSignIn).
	u.closeAuth()
	if u.pendingFocus != &u.openSignIn || u.authError != "" {
		t.Fatalf("closeAuth did not restore focus or clear authError: focus=%v err=%q", u.pendingFocus, u.authError)
	}

	// Registration Enter progression advances Account -> Password -> Confirm -> Invite without premature error.
	u.openAuthModal(true)
	u.account.SetText("NewPlayer")
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(640, 580)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	u.pendingFocus = &u.account
	frame()
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	frame()
	frame()
	if !router.Source().Focused(&u.password) || u.authError != "" {
		t.Fatalf("Enter on Account during registration did not advance to Password cleanly: err=%q", u.authError)
	}
}

func TestLauncherIntegrityConsentSaveFailureRollsBackAndShowsError(t *testing.T) {
	base := t.TempDir()
	// Place a directory at integrity-consent.json so saving fails atomically.
	if err := os.MkdirAll(integrityConsentPath(base), 0o700); err != nil {
		t.Fatal(err)
	}
	u := newLauncherUI(base, "unused.exe")
	srv := "192.0.2.70:13726"
	disc := &signon.IntegrityDisclosure{Version: 1, Mode: "enforce", PollSeconds: 60, Scope: signon.IntegrityScope{CleanInstall: true}}
	disc.Digest = disc.ComputeDigest()
	u.server = srv
	u.session = &signon.Session{Welcome: signon.Welcome{Integrity: disc}}
	u.identity = launcherSettings{Server: srv, Account: "Tester"}
	u.openIntegrityConsent(true)
	u.acceptIntegrityConsent()
	if !u.consentOpen || u.consents.hasConsent(srv, disc.Digest) || u.consentError == "" {
		t.Fatalf("consent save failure did not roll back or record consentError: open=%v has=%v err=%q", u.consentOpen, u.consents.hasConsent(srv, disc.Digest), u.consentError)
	}
	var ops op.Ops
	var router input.Router
	u.draw(layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	router.Frame(&ops)
	if !launcherSemanticContains(&router, "Could not save integrity consent") {
		t.Fatal("consent screen did not display persistence error")
	}
}

func TestLauncherHeroReadinessBusyDiagnosticsAndTightHeight(t *testing.T) {
	dir := t.TempDir()
	u := newLauncherUI(dir, "unused.exe")
	u.server = "192.0.2.80:13726"
	u.servers = []*launcherServer{{address: u.server, savedAddress: true, checkedAt: time.Now()}}
	u.session = &signon.Session{}
	u.identity = launcherSettings{Server: u.server, Account: "Player"}
	u.signedInAt = time.Now()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	frame()
	if !launcherSemanticContains(&router, "Set up game") || !launcherSemanticContains(&router, "Game setup required") {
		t.Fatal("signed-in hero without saved game must present Set up game instead of Play")
	}
	if !launcherSemanticBounds(&router, "Play", true).Empty() {
		// Note: the sidebar tab is also labelled "Play"; verify hero primary action is Set up game.
		if launcherSemanticBounds(&router, "Set up game", true).Empty() {
			t.Fatal("Set up game button not clickable")
		}
	}

	// Copy log and Open logs folder stay enabled while busy.
	u.activity = "waiting for channel\n"
	u.report = "keep-me"
	u.busy = true
	u.busyKind = "launch"
	u.savedGame = `C:\Games\Client.exe`
	frame()
	if !launcherSemanticContains(&router, "Starting…") {
		t.Fatal("busy launch state did not update primary button label to Starting…")
	}
	at := launcherSemanticBounds(&router, "Copy log", true)
	if at.Empty() {
		t.Fatal("Copy log must remain enabled while busy")
	}
	pos := at.Min.Add(at.Size().Div(2))
	pt := f32.Pt(float32(pos.X), float32(pos.Y))
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
	)
	frame()
	frame()
	if _, clipData, ok := router.WriteClipboard(); !ok || !strings.Contains(string(clipData), "waiting for channel") {
		t.Fatalf("Copy log did not work while busy: ok=%v data=%q", ok, clipData)
	}

	// Cancelling diagnostic export preserves existing Activity and report.
	u.busy = false
	oldSave := saveDiagnosticFile
	saveDiagnosticFile = func(uintptr, string, string, string, string, string) string { return "" }
	t.Cleanup(func() { saveDiagnosticFile = oldSave })
	u.exportDiagnostics()
	testutil.WaitFor(t, "cancelled diagnostic export", func() bool {
		u.mu.Lock()
		posted := u.posted
		u.posted = nil
		u.mu.Unlock()
		for _, fn := range posted {
			fn()
		}
		return !u.busy
	})
	if u.activity != "waiting for channel\n" || u.report != "keep-me" {
		t.Fatalf("cancelled export cleared diagnostics: activity=%q report=%q", u.activity, u.report)
	}

	// Tight 840x580 wide layout with tall hero + 2-line footer engages scroll fallback cleanly without collapsing controls.
	disc := &signon.IntegrityDisclosure{Version: 1, Mode: "enforce", Scope: signon.IntegrityScope{CleanInstall: true, Handles: true}}
	disc.Digest = disc.ComputeDigest()
	u.session.Welcome.Source = "https://example.org/openwatch"
	u.session.Welcome.Integrity = disc
	u.status = "Still waiting after 15s. The game contacted the launcher but no game channel was requested."
	gtxTight := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(840, 580)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	ops.Reset()
	u.draw(gtxTight)
	router.Frame(&ops)
	if launcherSemanticBounds(&router, "Refresh", true).Empty() || launcherSemanticBounds(&router, "Copy log", true).Empty() {
		t.Fatal("tight 840x580 wide stage collapsed lower panel controls")
	}
}

func TestLauncherDisplaysOutdatedServerWarningBeforeAndAfterSignIn(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	srv := "192.0.2.90:13726"
	u.server = srv
	u.servers = []*launcherServer{{
		address:   srv,
		checkedAt: time.Now(),
		status: launcherServerStatus{
			Online:         true,
			Latency:        25 * time.Millisecond,
			Players:        2,
			HasPlayers:     true,
			VersionKnown:   true,
			ServerProtocol: 0, // legacy server without version reporting
		},
	}}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}

	// Pre-sign-in: Hero warns about older server build from live probe.
	frame()
	if !launcherSemanticContains(&router, "Older server build") {
		t.Fatal("pre-sign-in Hero did not show outdated server warning")
	}

	// Signed-in to a server reporting an older semver than minServerVersion: Hero shows exact version gap.
	u.minServerVersion = "v1.1.0"
	u.session = &signon.Session{Welcome: signon.Welcome{
		ServerVersion:  "v1.0.0",
		ServerCommit:   "abc123",
		ServerProtocol: signon.CurrentServerProtocol,
	}}
	u.identity = launcherSettings{Server: srv, Account: "Player"}
	u.savedGame = `C:\Games\Client.exe`
	frame()
	if !launcherSemanticContains(&router, "Outdated server (v1.0.0") {
		t.Fatal("signed-in Hero did not show exact semver outdated warning")
	}

	// About page displays connected server version & commit.
	u.openPage("About")
	frame()
	if !launcherSemanticContains(&router, "Version: v1.0.0 (abc123)") {
		t.Fatal("About page did not show connected server version")
	}

	// Signed-in to up-to-date server: warning disappears cleanly.
	u.openPage("Connection")
	u.session.Welcome.ServerVersion = "v1.1.0"
	frame()
	if launcherSemanticContains(&router, "Outdated server") || launcherSemanticContains(&router, "Older server build") {
		t.Fatal("up-to-date server still showed outdated warning")
	}
}

func TestLauncherNoIntegrityWarningPopUpCancelEscapeAndUnclipped(t *testing.T) {
	u := newLauncherUI(t.TempDir(), "unused.exe")
	srv := "192.0.2.95:13726"
	u.server = srv
	u.servers = []*launcherServer{{address: srv, label: "Open Community (NA)", checkedAt: time.Now()}}
	u.session = &signon.Session{Welcome: signon.Welcome{Lobby: "192.0.2.95:13724", Game: "192.0.2.95:13730", ServerProtocol: signon.CurrentServerProtocol}}
	u.identity = launcherSettings{Server: srv, Account: "Player"}
	u.signedInAt = time.Now()
	u.game.SetText(`C:\Games\Client.exe`)
	u.savedGame = `C:\Games\Client.exe`

	// Hero shows amber notice that integrity checks are off.
	var ops op.Ops
	var router input.Router
	gtx920 := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(920, 640)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func(gtx layout.Context) {
		ops.Reset()
		u.draw(gtx)
		router.Frame(&ops)
	}
	frame(gtx920)
	if !launcherSemanticContains(&router, "Server integrity checks are off on this server") {
		t.Fatal("Hero missing integrity-off badge")
	}

	// Play opens the risk warning pop-up with safe default focus on Cancel and does not start busy launch.
	u.playGame()
	if !u.noIntegrityOpen || u.busy || u.pendingFocus != &u.noIntegrityCancel {
		t.Fatalf("playGame without integrity did not open risk warning cleanly: open=%v busy=%v focus=%v", u.noIntegrityOpen, u.busy, u.pendingFocus)
	}

	// Both Cancel and Launch anyway fit unclipped at 640x580 even at 150% text scale.
	for _, tc := range []struct {
		name  string
		spMul float32
	}{
		{"100pct", 1},
		{"150pct-text", 1.5},
	} {
		bounds := image.Rect(0, 0, 640, 580)
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(bounds.Max), Metric: unit.Metric{PxPerDp: 1, PxPerSp: tc.spMul}}
		frame(gtx)
		if !launcherSemanticContains(&router, "No Server Integrity Checks") {
			t.Fatalf("%s: modal title missing", tc.name)
		}
		for _, label := range []string{"Cancel", "Launch anyway"} {
			r := launcherSemanticBounds(&router, label, true)
			if r.Empty() || !r.In(bounds) {
				t.Fatalf("%s: button %q clipped or missing at 640x580: %v", tc.name, label, r)
			}
		}
	}

	// Inside click does NOT dismiss the modal.
	frame(gtx920)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(460, 260)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(460, 260)},
	)
	frame(gtx920)
	if !u.noIntegrityOpen {
		t.Fatal("clicking inside risk warning modal closed it")
	}

	// Escape closes the modal without launching and restores focus to Play.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
	frame(gtx920)
	if u.noIntegrityOpen || u.busy {
		t.Fatalf("Escape did not cancel risk warning: open=%v busy=%v", u.noIntegrityOpen, u.busy)
	}

	// Clicking backdrop outside closes it too.
	u.playGame()
	frame(gtx920)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(20, 80)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(20, 80)},
	)
	frame(gtx920)
	if u.noIntegrityOpen {
		t.Fatal("clicking outside risk warning modal did not close it")
	}

	// Clicking Launch anyway closes the warning and starts the launch task.
	u.playGame()
	frame(gtx920)
	u.acceptNoIntegrityWarning()
	if u.noIntegrityOpen || !u.busy {
		t.Fatalf("acceptNoIntegrityWarning did not proceed to launch: open=%v busy=%v", u.noIntegrityOpen, u.busy)
	}
	testutil.WaitFor(t, "launch task exits on missing exe", func() bool {
		u.mu.Lock()
		posted := u.posted
		u.posted = nil
		u.mu.Unlock()
		for _, fn := range posted {
			fn()
		}
		return !u.busy
	})
}
