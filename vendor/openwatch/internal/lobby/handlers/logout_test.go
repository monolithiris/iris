// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/testutil"
)

// A logout leaves the party and tells the others while other players' handlers run. What it reads and changes, the
// party's fields, the sessions' watched groups and party channel and the profiles, belongs to the state lock the handlers
// run under. That a stress test passes proves nothing. A fault shows as the Go runtime's fatal error for a map that is read
// and written at once, which ends the whole test binary, so run a stress test by its name and on several CPUs:
// -run '^Name$' -cpu 2,8.

type fixture struct {
	t  *testing.T
	h  *lobbytest.Harness
	mm *matchmaker.Matchmaker
}

// newFixtureWith is newFixture over a lobby of these settings.
func newFixtureWith(t *testing.T, settings matchmaker.Settings, lobbySettings lobby.Settings) *fixture {
	t.Helper()
	return newFixtureOver(t, settings, lobbySettings, nil)
}

// newFixtureOver is newFixtureWith over a map install (nil: the Practice Range alone is hosted).
func newFixtureOver(t *testing.T, settings matchmaker.Settings, lobbySettings lobby.Settings, install catalog.Install) *fixture {
	t.Helper()
	return newFixtureFrom(t, settings, install, lobbytest.Options{Settings: lobbySettings})
}

// newFixtureFrom is newFixtureOver with the harness's options (its data folder and handlers are the fixture's).
func newFixtureFrom(t *testing.T, settings matchmaker.Settings, install catalog.Install, o lobbytest.Options) *fixture {
	t.Helper()
	data := lobbytest.FindData(t)
	maps, err := catalog.LoadGameMaps(data, install)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := matchmaker.LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t}
	o.DataDir = data
	o.Register = func(s *lobby.Server) {
		f.mm = matchmaker.New(s.MatchEnv(), maps, rules, settings)
		f.mm.Pick = func(int) int { return 0 } // the first: a new room's map is the list's first (rollRoomMap), as the tests expect
		s.Matchmaker = f.mm
		s.PrepareWorkshop = prepareWorkshopForFakeHost
		handlers.Register(s, f.mm)
	}
	f.h = lobbytest.NewOver(t, o)
	return f
}

// player is a logged-in client.
type player struct {
	*lobbytest.Client
	account *accounts.Account
}

func (f *fixture) login(name string) *player {
	f.t.Helper()
	c := f.h.Login(name)
	account, err := f.h.Registry.Get(name)
	if err != nil {
		f.t.Fatal(err)
	}
	testutil.WaitFor(f.t, name+" logged in", func() bool {
		s := f.h.Server.SessionOf(account.ID)
		return s != nil && s.LoggedIn()
	})
	return &player{c, account}
}

func (f *fixture) members(a *accounts.Account) int {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	return len(f.h.Server.Social.PartyOf(a).Members)
}

func id16(a *accounts.Account) jamcodec.Message { return jamcodec.ID16(a.ID) }

// unbounded is a lobby whose sessions may ask the handlers that reach other players as often as they like: the stress
// tests log a player in and out faster than a hand would, an invite each time, and that bound is no part of what they test.
var unbounded = lobby.Settings{FanOutBurst: 1 << 20, RequestRate: 1e9, RequestBurst: 1 << 30, RequestDropLimit: 1 << 30}

// inParallel skips a stress test where two goroutines never run at once: with one CPU, the map accesses it hammers
// cannot overlap, and the test would only take time.
func inParallel(t *testing.T) {
	t.Helper()
	if runtime.GOMAXPROCS(0) < 2 {
		t.Skip("two goroutines must run at once: -cpu 2 or more")
	}
}

// drain reads what the server sends a client, so that its connection never backs up, until stop is closed.
func drain(c *lobbytest.Client, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		default:
			c.Next(20 * time.Millisecond)
		}
	}
}

// sessionGone waits until a session has left the server: its logout is over.
func sessionGone(t *testing.T, f *fixture, s *lobby.Session) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); slices.Contains(f.h.Server.Sessions(), s); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the session did not finish its logout")
		}
	}
}

// loggedIn logs a player in and returns once the login has been handled: the server answers a ping after it.
func loggedIn(f *fixture, name string) *player {
	f.t.Helper()
	c := f.h.Login(name)
	c.Flush()
	account, err := f.h.Registry.Get(name)
	if err != nil {
		f.t.Fatal(err)
	}
	if s := f.h.Server.SessionOf(account.ID); s == nil || !s.LoggedIn() {
		f.t.Fatalf("%s is not logged in", name)
	}
	return &player{c, account}
}

// accepted has b accept the invite a sent, and returns once a's party has both.
func accepted(f *fixture, a, b *player) {
	f.t.Helper()
	b.Expect(jamgroups.Party, 20704)
	b.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
	b.Flush()
	if n := f.members(a.account); n != 2 {
		f.t.Fatalf("the party has %d members, want 2", n)
	}
}

// framed is a message as the harness's client frames it on its connection (it announces Schemas.Groups() in order).
func framed(t *testing.T, f *fixture, crc, id uint32, value jamcodec.Message) []byte {
	t.Helper()
	schemas := f.h.Server.Schemas
	header, err := schemas.Header(crc, byte(slices.Index(schemas.Groups(), crc)+1), id)
	if err != nil {
		t.Fatal(err)
	}
	body, err := schemas.Encode(crc, id, value)
	if err != nil {
		t.Fatal(err)
	}
	return append(header, body...)
}

// partyIDs16 is n party ids as 52204 and 52205 carry them.
func partyIDs16(n int) jamcodec.Message {
	ids := make([]any, n)
	for i := range ids {
		ids[i] = jamcodec.Message{"+0x0": uint64(i + 1), "+0x8": uint64(0x1D0000000000)}
	}
	return jamcodec.Message{"+0x78": ids}
}

// Through the clients' own messages only. Alpha picks and drops groups in the group finder: the 52204 and 52205 handlers
// write Alpha's watched groups. Bravo joins Alpha's party and logs out, again and again: each logout sends the party
// state to Alpha and then reads every session's watched groups, to tell the watchers of a group that closed. One
// goroutine sends all of Alpha's messages, as a client does.
// Catches: a logout that crashes the lobby for everyone when another player picks a group in the group finder at that moment.
// Oracle: Go's documented fatal error for unsynchronised map access (needs -cpu 2).
func TestAClientPickingGroupsWhileAnotherPlayerLogsOutStress(t *testing.T) {
	inParallel(t)
	f := newFixtureWith(t, matchmaker.Settings{}, unbounded)
	a := f.login("Alpha")
	watch := framed(t, f, jamgroups.GroupFinder, 52204, partyIDs16(500))
	unwatch := framed(t, f, jamgroups.GroupFinder, 52205, partyIDs16(500))
	invites := make(chan []byte)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); drain(a.Client, stop) }()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case invite := <-invites:
				if a.SendRaw(invite) != nil {
					return
				}
			default:
			}
			if a.SendRaw(watch) != nil || a.SendRaw(unwatch) != nil {
				return
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	for range 300 {
		b := loggedIn(f, "Bravo")
		invites <- framed(t, f, jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(b.account)})
		accepted(f, a, b)
		bs := f.h.Server.SessionOf(b.account.ID)
		b.Close()
		sessionGone(t, f, bs)
	}
}

// lookingUp is a lobby whose logins report on looked once their lookup is done: lobby.Server.LoginLookup, which reads or
// makes the account's profile on disk before the login waits for the state lock. Without lookup the logins have none, and
// Get does that work under the lock, as it did before lookups.
func lookingUp(t *testing.T, lookup bool) (*lobbytest.Harness, <-chan struct{}) {
	t.Helper()
	looked := make(chan struct{}, 8)
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		handlers.Register(s, mm)
		look := s.LoginLookup
		s.LoginLookup = nil
		if lookup {
			s.LoginLookup = func(sess *lobby.Session, value jamcodec.Message) func() {
				defer func() { looked <- struct{}{} }()
				return look(sess, value)
			}
		}
	}, unbounded)
	return h, looked
}

// lookedUp waits for n logins' lookups, which end while the test holds the state lock.
func lookedUp(t *testing.T, looked <-chan struct{}, n int) {
	t.Helper()
	for range n {
		select {
		case <-looked:
		case <-time.After(10 * time.Second):
			t.Fatal("a login's lookup did not end while the state lock was held")
		}
	}
}

// loggedInAlone waits until the lobby has one session left, logged in, and returns its client among cs once that session
// has handled what came before a ping: its login, the login's profile write and the end of its lookup.
func loggedInAlone(t *testing.T, h *lobbytest.Harness, cs ...*lobbytest.Client) *lobbytest.Client {
	t.Helper()
	testutil.WaitFor(t, "one session left, logged in", func() bool {
		s := h.Server.Sessions()
		return len(s) == 1 && s[0].LoggedIn()
	})
	signIn := h.Server.Sessions()[0].SignIn()
	for _, c := range cs {
		if c.SignIn.CID == signIn {
			c.Flush()
			return c
		}
	}
	t.Fatal("the session left is none of the test's clients")
	return nil
}

// fileText is a file's content.
func fileText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// liveFile is what an account's profile file holds once every save is made: the live profile, saved by hand.
func liveFile(t *testing.T, h *lobbytest.Harness, a *accounts.Account) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live.json")
	h.Server.LockState()
	err := a.Profile.Save(path)
	h.Server.UnlockState()
	if err != nil {
		t.Fatal(err)
	}
	return fileText(t, path)
}

// folderNames is the names of a folder's files; none when there is no folder.
func folderNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Two logins of one new account at once, while another holder of the state lock keeps both waiting. Each is looked up
// without the lock, and the lookups show the account nowhere: no profile file, not listed. Once the lock is free one
// login opens the account, the other finds it open, and the later one replaces the first. The profile folder then holds
// one profile file, the live profile, byte for byte as when the logins look nothing up and Get makes it under the lock.
// Catches: a lookup that waits for the state lock; an account shown before its login; a second profile file or a staged
// file left behind; a profile file other than the one made without lookups; a lost login save.
// Oracle: the same logins over a lobby without lookups (LoginLookup nil), and the live profile saved by hand.
func TestTwoLoginsOfOneNewAccountAtOnce(t *testing.T) {
	saved := map[bool]string{}
	for _, lookup := range []bool{false, true} {
		h, looked := lookingUp(t, lookup)
		profiles := filepath.Join(h.Dir, "profiles")
		h.Server.LockState()
		first, second := h.Login("Twice"), h.Login("Twice")
		if lookup {
			lookedUp(t, looked, 2)
			if names := folderNames(t, profiles); slices.Contains(names, "Twice.json") {
				t.Errorf("the profile file is there before a login opened it: %v", names)
			}
			if slices.Contains(h.Registry.AllSaved(), "Twice") {
				t.Error("the account is listed before a login opened it")
			}
		}
		h.Server.UnlockState()
		loggedInAlone(t, h, first, second)
		if n := strings.Count(h.Log.Text(), "Replaced by a new login"); n != 1 {
			t.Errorf("lookup %v: %d logins replaced, want 1", lookup, n)
		}
		if names := folderNames(t, profiles); !slices.Equal(names, []string{"Twice.json"}) {
			t.Errorf("lookup %v: the profiles folder holds %v, want the one profile file", lookup, names)
		}
		account, err := h.Registry.Get("Twice")
		if err != nil {
			t.Fatal(err)
		}
		if saved[lookup] = fileText(t, account.Path); saved[lookup] != liveFile(t, h, account) {
			t.Errorf("lookup %v: the profile file is not the live profile", lookup)
		}
	}
	if saved[true] != saved[false] {
		t.Error("the profile file differs from the one made without lookups")
	}
}

// A login of an account while its last session logs out, both waiting for the state lock. In either order the old session
// ends, the new one is logged in, and the profile file is the live profile: the change the logout saves, and the login's
// own save, written after the lock (the test clears the achievements, which the login earns again and saves).
// Catches: a login save lost, or written over by an older one; a logout save lost.
// Oracle: the live profile saved by hand.
func TestALoginWhileItsAccountLogsOut(t *testing.T) {
	h, looked := lookingUp(t, true)
	old := h.Login("Leaving")
	lookedUp(t, looked, 1)
	loggedInAlone(t, h, old)
	account, err := h.Registry.Get("Leaving")
	if err != nil {
		t.Fatal(err)
	}
	h.Server.LockState()
	account.Profile.Credits = 4321
	account.Profile.Achievements = map[string]int64{}
	old.Close()
	again := h.Login("Leaving")
	lookedUp(t, looked, 1)
	h.Server.UnlockState()
	loggedInAlone(t, h, again)
	file := fileText(t, account.Path)
	if file != liveFile(t, h, account) {
		t.Error("the profile file is not the live profile")
	}
	if !strings.Contains(file, `"credits": 4321`) || strings.Contains(file, `"achievements": {}`) {
		t.Error("the profile file lacks the logout's change or the login's achievements")
	}
}

func TestLogoutDefersProfileWriteUntilAfterLobbyCleanup(t *testing.T) {
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	p := loggedIn(f, "Leaving")
	s := f.h.Server
	account := p.account
	session := s.SessionOf(account.ID)
	const savedCredits = `"credits": 4321`
	duringCleanup := make(chan string, 1)
	s.LockState()
	account.Profile.Credits = 4321
	s.Social.PartyOf(account).Custom = &services.CustomRoom{}
	s.RoomLeaving = func(uint64, *services.Party) {
		raw, err := os.ReadFile(account.Path)
		if err != nil {
			t.Errorf("reading the profile during cleanup: %v", err)
		}
		duringCleanup <- string(raw)
	}
	s.UnlockState()
	p.Close()
	select {
	case profile := <-duringCleanup:
		if strings.Contains(profile, savedCredits) {
			t.Error("logout wrote the profile during lobby cleanup")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("logout did not leave the custom room")
	}
	sessionGone(t, f, session)
	if !strings.Contains(fileText(t, account.Path), savedCredits) {
		t.Error("logout ended without saving the profile")
	}
}

// A login whose save fails: the login goes on as it would, the client logged in with its login messages, and the failure
// is logged once, as the save's warning. Nothing is written.
// Oracle: the save's warning text; the profile file as the logout left it.
func TestALoginWhoseSaveFails(t *testing.T) {
	h, looked := lookingUp(t, true)
	first := h.Login("Failing")
	lookedUp(t, looked, 1)
	loggedInAlone(t, h, first)
	account, err := h.Registry.Get("Failing")
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	testutil.WaitFor(t, "the logout", func() bool { return len(h.Server.Sessions()) == 0 })
	good, before := account.Path, fileText(t, account.Path)
	missing := filepath.Join(h.Dir, "missing")
	h.Server.LockState()
	account.Path = filepath.Join(missing, "Failing.json")
	account.Profile.Achievements = map[string]int64{} // the login earns them again and saves
	h.Server.UnlockState()
	again := h.Login("Failing")
	lookedUp(t, looked, 1)
	loggedInAlone(t, h, again)
	log := h.Log.Text()
	if n := strings.Count(log, "[!] Could not save the profile"); n != 1 {
		t.Errorf("%d save warnings, want 1:\n%s", n, log)
	}
	if n := strings.Count(log, "login messages"); n != 2 {
		t.Errorf("%d logins sent their messages, want 2", n)
	}
	if fileText(t, good) != before {
		t.Error("the profile file changed")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("the failed save made its folder: %v", err)
	}
	h.Server.LockState()
	account.Path = good
	h.Server.UnlockState()
}

// A login whose account cannot be made once the state lock is free: its lookup made the profile beside its path, and then
// the profiles folder went away. The login is refused as when nothing was looked up: the same warning, the same messages
// to the client, which is dropped, and no profile on disk.
// Oracle: the same login over a lobby without lookups.
func TestALoginWhoseProfileCannotBeMade(t *testing.T) {
	type outcome struct {
		messages [][2]uint32
		warnings int
	}
	got := map[bool]outcome{}
	for _, lookup := range []bool{false, true} {
		h, looked := lookingUp(t, lookup)
		profiles := filepath.Join(h.Dir, "profiles")
		h.Server.LockState()
		c := h.Login("Homeless")
		if lookup {
			lookedUp(t, looked, 1)
		}
		if err := os.RemoveAll(profiles); err != nil {
			t.Fatal(err)
		}
		h.Server.UnlockState()
		var o outcome
		for _, m := range c.Collect(10 * time.Second) { // until the client is dropped
			o.messages = append(o.messages, [2]uint32{m.CRC, m.ID})
		}
		o.warnings = strings.Count(h.Log.Text(), "[!] Login failed")
		if o.warnings != 1 || !c.Closed(5*time.Second) {
			t.Errorf("lookup %v: %d login warnings, want 1, and the client dropped", lookup, o.warnings)
		}
		if names := folderNames(t, profiles); len(names) != 0 {
			t.Errorf("lookup %v: the profiles folder holds %v", lookup, names)
		}
		got[lookup] = o
	}
	if !slices.Equal(got[true].messages, got[false].messages) {
		t.Errorf("the client got %v, want %v as without lookups", got[true].messages, got[false].messages)
	}
}
