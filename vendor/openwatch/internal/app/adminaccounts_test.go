// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/content"
	"openwatch/internal/srp"
	"openwatch/internal/testutil"
)

// signsIn says whether the password opens the account, by the handshake a game does.
func (r *adminRig) signsIn(name, password string) bool {
	r.t.Helper()
	record, err := r.srv.security.passwords.FirstReply(name)
	if err != nil {
		r.t.Fatal(err)
	}
	client, a, err := srp.NewClient(rand.Reader, name, srp.WithMinIterations(srp.AbsoluteMinIterations))
	if err != nil {
		r.t.Fatal(err)
	}
	gate, b, err := srp.NewServer(rand.Reader, name, record)
	if err != nil {
		r.t.Fatal(err)
	}
	proof, err := client.Finish([]byte(password), record.Salt, record.Iterations, b)
	if err != nil {
		r.t.Fatal(err)
	}
	_, _, err = gate.Finish(a, proof)
	return err == nil
}

// countVerifiers replaces the slow making of verifiers by one of few rounds that counts its calls.
func countVerifiers(t *testing.T) *int {
	made := 0
	newVerifier = func(random io.Reader, name string, password []byte, _ uint32) (srp.Verifier, error) {
		made++
		return srp.NewVerifier(random, name, password, srp.AbsoluteMinIterations)
	}
	t.Cleanup(func() { newVerifier = srp.NewVerifier })
	return &made
}

func TestEveryActIsRegisteredOnce(t *testing.T) {
	surface := admin.NewServer(admin.Config{}) // it panics on a second registration of a name
	srv := &Server{}
	for _, register := range []func(*admin.Server){srv.registerAdminActs, srv.registerMatchActs, srv.registerMapActs, srv.registerArcadeActs,
		srv.registerSeasonActs, srv.registerAccountActs} {
		register(surface)
	}
	if n := len(surface.Acts()); n != 50 {
		t.Errorf("%d acts, want 50", n)
	}
}

func TestAccountCreateMakesAnAccountThatSignsIn(t *testing.T) {
	r := newAdminRig(t)
	var reply map[string]string
	r.must(&reply, "account.create", "name", "Newcomer", "password", "a fine password")
	if reply["account"] != "Newcomer" || reply["message"] == "" || reply["note"] == "" || len(reply) != 3 {
		t.Errorf("the reply is %v", reply)
	}
	if !slices.Contains(r.profileFiles(), "Newcomer.json") {
		t.Errorf("no profile was made: %v", r.profileFiles())
	}
	if !r.signsIn("Newcomer", "a fine password") || r.signsIn("Newcomer", "another password") {
		t.Error("the password does not open the account, or another one does")
	}
}

func TestAccountCreateRefusesNamesAndPasswords(t *testing.T) {
	r := newAdminRig(t)
	made := countVerifiers(t)
	r.player("Taken", "Outlaw")
	if err := r.srv.security.passwords.SetBanned("Outlaw", true, ""); err != nil {
		t.Fatal(err)
	}
	files := r.profileFiles()
	for _, name := range []string{"taken", "Taken", "OUTLAW", " Fresh", "Fresh ", "ab", "abcdefghijklm", "1abc"} {
		r.refused(nil, "account.create", "name", name, "password", "pw")
	}
	r.refused([]string{"1 to 1024"}, "account.create", "name", "Fresh", "password", "")
	r.refused([]string{"1 to 1024"}, "account.create", "name", "Fresh", "password", strings.Repeat("x", 1025))
	if *made != 0 {
		t.Errorf("%d verifiers were made for refused requests", *made)
	}
	if names := r.srv.security.passwords.Names(); !slices.Equal(r.profileFiles(), files) || len(names) != 2 {
		t.Errorf("a refused request left files %v and accounts %v", r.profileFiles(), names)
	}
	r.must(nil, "account.create", "name", "Fresh", "password", strings.Repeat("x", 1024))
}

// Catches: a player who signs up while the server makes the verifier, and whose password the admin's then replaces.
func TestANameTakenMeanwhileIsNotOverwritten(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	cheap := newVerifier
	newVerifier = func(random io.Reader, name string, password []byte, rounds uint32) (srp.Verifier, error) {
		r.player("Fresh") // with the password pw
		return cheap(random, name, password, rounds)
	}
	r.refused([]string{"Fresh"}, "account.create", "name", "Fresh", "password", "admin's")
	if !r.signsIn("Fresh", "pw") {
		t.Error("the password of the player who came first is gone")
	}
}

// lobbyIsFree says whether the lobby's state lock can be had, which every player's message needs.
func (r *adminRig) lobbyIsFree() bool {
	free := make(chan struct{})
	go func() {
		r.Server.LockState()
		defer r.Server.UnlockState()
		close(free)
	}()
	select {
	case <-free:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// Catches: a lobby that stands still for every player while the server makes a verifier or opens the game install.
func TestSlowWorkDoesNotHoldTheLobby(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	r.player("Alpha")
	cheap := newVerifier
	newVerifier = func(random io.Reader, name string, password []byte, rounds uint32) (srp.Verifier, error) {
		if !r.lobbyIsFree() {
			t.Error("the lobby waits for a verifier")
		}
		return cheap(random, name, password, rounds)
	}
	r.must(nil, "account.create", "name", "Fresh", "password", "pw")
	r.must(nil, "account.password", "name", "Alpha", "password", "pw")

	for _, act := range [][]string{{"season"}, {"season.set", "season", "3"}, {"items", "account", "Alpha"}, {"maps", "fields", "picture"}} {
		install := r.srv.installReader()
		install.mu.Lock() // as while it is opened
		done := make(chan error, 1)
		go func() {
			_, err := r.call(act[0], act[1:]...)
			done <- err
		}()
		select {
		case <-done:
			t.Errorf("%s does not read the install, so this test shows nothing", act[0])
		case <-time.After(200 * time.Millisecond):
			if !r.lobbyIsFree() {
				t.Errorf("the lobby waits for the install that %s opens", act[0])
			}
		}
		install.mu.Unlock()
		if err := <-done; err != nil {
			t.Errorf("%s: %v", act[0], err)
		}
	}
}

func TestAccountCreateKeepsAProfileFromBefore(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	r.edit("old_name", func(p *accounts.Profile) { p.Level = 77 }) // a name of the old form, which no new account can take
	r.must(nil, "account.create", "name", "old_name", "password", "pw")
	if level := r.profile("old_name").Level; level != 77 {
		t.Errorf("level %d, want the saved profile's 77", level)
	}
}

func TestAPasswordStoreThatCannotBeWrittenMakesNoAccount(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	restore := r.blockWrites(r.paths.Passwords)
	r.refused([]string{"not made"}, "account.create", "name", "Fresh", "password", "pw")
	if r.srv.security.passwords.Known("Fresh") {
		t.Error("the account has a password although its record was not written")
	}
	restore()
	r.must(nil, "account.create", "name", "Fresh", "password", "pw")
}

// Catches: a password in a reply, an error, the server's log, the audit log or the lines of log.tail.
func TestAPasswordIsShownNowhere(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	const secret = "Zx9-distinctive-secret"
	var said []string
	say := func(act string, args ...string) {
		result, err := r.call(act, args...)
		said = append(said, result)
		if err != nil {
			said = append(said, err.Error())
		}
	}
	try := func() {
		say("account.create", "name", "Fresh", "password", secret)
		say("account.create", "name", "1bad", "password", secret)
		say("account.password", "name", "Fresh", "password", secret)
		say("account.password", "name", "Nobody", "password", secret)
		say("account.create", "name", "Other", "password", secret+strings.Repeat("x", 1100))
	}
	try()
	newVerifier = func(io.Reader, string, []byte, uint32) (srp.Verifier, error) {
		return srp.Verifier{}, errors.New("no entropy")
	}
	try()
	countVerifiers(t)
	r.blockWrites(r.paths.Passwords)
	try()
	if err := os.WriteFile(r.srv.logFile, []byte(r.Log.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	said = append(said, r.must(nil, "log.tail", "limit", "1000"), r.must(nil, "audit.list", "limit", "1000"), r.Log.Text())
	audited, err := os.ReadFile(r.paths.AuditLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range append(said, string(audited)) {
		if strings.Contains(text, secret) {
			t.Fatalf("the password is in %.400q", text)
		}
	}
	if !strings.Contains(string(audited), "account.password") {
		t.Error("the audit log has no entry of the acts, so this test looked at nothing")
	}
}

func TestAccountPasswordChangesOnlyAKnownAccount(t *testing.T) {
	r := newAdminRig(t)
	made := countVerifiers(t)
	r.player("Alpha")
	r.refused([]string{"Nobody"}, "account.password", "name", "Nobody", "password", "new")
	r.refused([]string{"Alpha"}, "account.password", "name", "ALPHA", "password", "new")
	if *made != 0 {
		t.Errorf("%d verifiers were made for accounts that do not exist", *made)
	}
	if err := r.srv.security.passwords.SetBanned("Alpha", true, "cheating"); err != nil {
		t.Fatal(err)
	}
	r.must(nil, "account.password", "name", "Alpha", "password", "new")
	if !r.srv.security.passwords.Banned("Alpha") {
		t.Error("the new password lifted the ban")
	}
	if !r.signsIn("Alpha", "new") || r.signsIn("Alpha", "pw") {
		t.Error("the new password does not open the account, or the old one still does")
	}
}

func TestAccountPasswordEndsTheSession(t *testing.T) {
	r := newAdminRig(t)
	countVerifiers(t)
	client := r.online("Alpha")
	var reply struct{ Message string }
	r.must(&reply, "account.password", "name", "Alpha", "password", "new")
	if !strings.Contains(reply.Message, "the lobby session ended") {
		t.Errorf("the message %q does not say that the session ended", reply.Message)
	}
	if !client.Closed(10 * time.Second) {
		t.Error("the game is still connected")
	}
}

// profileActs are the acts that change one profile, each with arguments that work.
var profileActs = [][]string{
	{"account.letter", "type", "thanks"},
	{"account.unavoid"},
	{"account.silence", "until", "7d"},
	{"account.unsilence"},
	{"account.comp-suspend", "until", "7d"},
	{"account.comp-unsuspend"},
	{"account.sr", "queue", "tank", "sr", "2500"},
}

// Catches: an act that makes an account, with a profile file, of a name typed wrong.
func TestTheProfileActsRefuseAnUnknownAccount(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	files := r.profileFiles()
	acts := append(slices.Clone(profileActs), []string{"account.avoids"}, []string{"account.give", "items", "all"},
		[]string{"account.take", "items", "all"}, []string{"account.balance", "credits", "1"}, []string{"arcade", "account", "Alhpa"},
		[]string{"items", "account", "Alhpa"})
	for _, act := range acts {
		r.refused([]string{"Alhpa"}, act[0], append([]string{"name", "Alhpa"}, act[1:]...)...)
	}
	if now := r.profileFiles(); !slices.Equal(now, files) {
		t.Errorf("the profiles folder has %v, before %v", now, files)
	}
	if saved := r.Registry.AllSaved(); slices.Contains(saved, "Alhpa") {
		t.Errorf("the accounts are %v", saved)
	}
}

func TestTheProfileActsTakeAnAccountThatNeverPlayed(t *testing.T) {
	r := newAdminRig(t)
	for i, act := range profileActs {
		name := "Player" + string(rune('A'+i))
		r.player(name)
		r.must(nil, act[0], append([]string{"name", name}, act[1:]...)...)
		if !slices.Contains(r.profileFiles(), name+".json") {
			t.Errorf("%s made no profile", act[0])
		}
	}
}

// Catches: a live profile that keeps a change its file never got.
func TestAProfileThatCannotBeSavedIsUnchanged(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	account := r.edit("Alpha", func(p *accounts.Profile) { p.Credits = 5 })
	before, err := json.Marshal(account.Profile)
	if err != nil {
		t.Fatal(err)
	}
	r.blockWrites(account.Path)
	for _, act := range append(slices.Clone(profileActs), []string{"account.balance", "credits", "9"}, []string{"account.give", "items", r.newItem("Alpha")}) {
		r.refused([]string{"unchanged"}, act[0], append([]string{"name", "Alpha"}, act[1:]...)...)
		after, err := json.Marshal(r.profile("Alpha"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("%s failed and changed the live profile", act[0])
		}
	}
}

func TestASilenceLastsAsAsked(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	var reply profileReply
	r.must(&reply, "account.silence", "name", "Alpha", "until", "Permanent", "reason", " bad words ")
	if p := r.profile("Alpha"); p.SilencedUntil != accounts.Forever || p.SilenceReason != "bad words" {
		t.Errorf("silenced until %d for %q", p.SilencedUntil, p.SilenceReason)
	}
	if !reply.Online || reply.Message == "" {
		t.Errorf("the reply is %+v", reply)
	}
	r.must(nil, "account.silence", "name", "Alpha", "until", "7d")
	if left := time.Until(time.Unix(r.profile("Alpha").SilencedUntil, 0)); left < 167*time.Hour || left > 169*time.Hour {
		t.Errorf("silenced for %v, want 7 days", left)
	}
	r.refused([]string{"permanent"}, "account.silence", "name", "Alpha", "until", "0")
	r.refused([]string{"1024"}, "account.silence", "name", "Alpha", "until", "7d", "reason", strings.Repeat("x", 1025))
	r.must(nil, "account.unsilence", "name", "Alpha")
	if p := r.profile("Alpha"); p.SilencedUntil != 0 || p.SilenceReason != "" {
		t.Errorf("after the end: silenced until %d for %q", p.SilencedUntil, p.SilenceReason)
	}
}

// Catches: the message of one competitive sanction that hides the other one, which holds too.
func TestTheCompetitiveSanctionsHoldSideBySide(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha", "Bravo")
	r.must(nil, "account.comp-suspend", "name", "Alpha", "until", "7d")
	var reply profileReply
	r.must(&reply, "account.comp-suspend", "name", "Alpha", "until", "season")
	p := r.profile("Alpha")
	if p.CompSuspended <= time.Now().Unix() || p.CompBanSeason != content.DefaultSeason {
		t.Errorf("suspended until %d, banned for season %d; want both", p.CompSuspended, p.CompBanSeason)
	}
	if !strings.Contains(reply.Message, "season 32") || !strings.Contains(reply.Message, utcMinute(time.Unix(p.CompSuspended, 0))) {
		t.Errorf("the message %q does not name both", reply.Message)
	}
	r.must(&reply, "account.comp-suspend", "name", "Alpha", "until", "1d")
	if !strings.Contains(reply.Message, "season 32") {
		t.Errorf("the message %q does not name the ban that stays", reply.Message)
	}
	r.must(&reply, "account.comp-suspend", "name", "Bravo", "until", "season")
	if strings.Contains(reply.Message, "suspension") {
		t.Errorf("the message %q names a suspension that is none", reply.Message)
	}
	r.must(nil, "account.comp-unsuspend", "name", "Alpha")
	if p := r.profile("Alpha"); p.CompSuspended != 0 || p.CompBanSeason != 0 {
		t.Errorf("after the end: %d, %d", p.CompSuspended, p.CompBanSeason)
	}
}

func (r *adminRig) sr(name, queue string) int {
	r.t.Helper()
	return r.profile(name).Ratings[queue]
}

func TestAccountSRSetsTheQueuesAsked(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	for _, bad := range [][2]string{{"tank", "0"}, {"tank", "5001"}, {"tank", "x"}, {"healer", "2000"}, {"", "2000"}} {
		r.refused(nil, "account.sr", "name", "Alpha", "queue", bad[0], "sr", bad[1])
	}
	r.must(nil, "account.sr", "name", "Alpha", "queue", "All", "sr", "3000")
	r.must(nil, "account.sr", "name", "Alpha", "queue", "tank", "sr", "1234")
	for queue, want := range map[string]int{"tank": 1234, "damage": 3000, "support": 3000, "open": 3000} {
		if got := r.sr("Alpha", queue); got != want {
			t.Errorf("%s: %d SR, want %d", queue, got, want)
		}
	}
}

// Catches: an sr.all that stops at a failed save without saying which accounts have the new rating.
func TestSRForEverybodyStopsAtAFailedSave(t *testing.T) {
	r := newAdminRig(t)
	for _, name := range []string{"Ana", "Bea", "Cid"} {
		r.player(name)
		r.must(nil, "account.sr", "name", name, "queue", "tank", "sr", "1000")
	}
	restore := r.blockWrites(filepath.Join(r.Dir, "profiles", "Bea.json"))
	r.refused([]string{`"Bea"`, "1 of 3", "Ana"}, "sr.all", "queue", "tank", "sr", "2000")
	for name, want := range map[string]int{"Ana": 2000, "Bea": 1000, "Cid": 1000} {
		if got := r.sr(name, "tank"); got != want {
			t.Errorf("%s has %d SR, want %d", name, got, want)
		}
	}
	restore()
	var reply struct {
		Accounts int
		Updated  []string
	}
	r.must(&reply, "sr.all", "queue", "tank", "sr", "2000")
	if reply.Accounts != 3 || !slices.Equal(reply.Updated, []string{"Ana", "Bea", "Cid"}) || r.sr("Cid", "tank") != 2000 {
		t.Errorf("the reply is %+v, Cid has %d SR", reply, r.sr("Cid", "tank"))
	}
}

func TestAPlayerIsToldSomething(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	for _, act := range []string{"account.say", "account.notice"} {
		r.refused([]string{"Alpha is not in the lobby"}, act, "name", "Alpha", "text", "hello")
		r.refused([]string{"text"}, act, "name", "Alpha", "text", "  ")
	}
	r.refused([]string{"text"}, "notice.all")
	r.online("Alpha")
	if got := r.must(nil, "account.say", "name", "Alpha", "text", "hello"); got != `"said"` {
		t.Errorf("account.say answered %s", got)
	}
	if got := r.must(nil, "account.notice", "name", "Alpha", "text", "hello"); got != `"shown"` {
		t.Errorf("account.notice answered %s", got)
	}
	if got := r.must(nil, "notice.all", "text", "hello"); got != `{"players":1}` {
		t.Errorf("notice.all answered %s", got)
	}
}

func TestLettersAndAvoids(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	for _, wrong := range []string{"love", "Chat"} {
		r.refused([]string{"thanks", "avoid"}, "account.letter", "name", "Alpha", "type", wrong)
	}
	var letter struct {
		Account string
		Online  *bool
		ID      uint64
		Note    string
	}
	r.must(&letter, "account.letter", "name", "Alpha", "type", "chat")
	if letter.Account != "Alpha" || letter.Online == nil || *letter.Online || letter.ID == 0 || letter.Note == "" {
		t.Errorf("the reply is %+v", letter)
	}
	if got := r.must(nil, "account.avoids", "name", "Alpha"); got != `{"account":"Alpha","avoided_by":[],"avoids":[]}` {
		t.Errorf("no avoids: %s", got)
	}
	r.edit("Alpha", func(p *accounts.Profile) {
		for _, name := range []string{"Bravo", "Cid"} {
			if _, err := p.AddAvoid(name, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	})
	ended := func(player string) string { return r.must(nil, "account.unavoid", "name", "Alpha", "player", player) }
	if got := ended("Zoe"); got != `{"account":"Alpha","ended":0}` {
		t.Errorf("a player who is not avoided: %s", got)
	}
	if got := ended("bravo"); got != `{"account":"Alpha","ended":1}` {
		t.Errorf("one of two: %s", got)
	}
	if got := ended(""); got != `{"account":"Alpha","ended":1}` {
		t.Errorf("all that are left: %s", got)
	}
}

// Catches: a removed account whose ending session writes the profile again.
func TestRemovingAnAccountMovesItsProfileAside(t *testing.T) {
	r := newAdminRig(t)
	client := r.online("Alpha")
	r.player("Bravo")
	r.edit("Bravo", func(p *accounts.Profile) { p.Friends = []string{"Alpha"} })
	r.edit("Alpha", func(*accounts.Profile) {})
	said, err := r.srv.removeAccount("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	testutil.WaitFor(t, "the session's end", func() bool { return r.Server.SessionOf(accounts.ID("Alpha")) == nil })
	var aside string
	for _, name := range r.profileFiles() {
		if strings.HasPrefix(name, "Alpha.json.removed-") {
			aside = name
		}
		if name == "Alpha.json" {
			t.Error("the ending session wrote the removed profile again")
		}
	}
	if aside == "" || !strings.Contains(said, aside) || !strings.Contains(said, "1 friends lists") {
		t.Errorf("the files are %v, the text %q", r.profileFiles(), said)
	}
	if friends := r.profile("Bravo").Friends; len(friends) != 0 {
		t.Errorf("Bravo's friends are still %v", friends)
	}
	if said, err := r.srv.removeAccount("Nobody"); err != nil || !strings.Contains(said, "no saved profile") {
		t.Errorf("an account without a file: %q, %v", said, err)
	}
}

// Catches: a removal that fails half way and does not say that the profile is moved.
func TestRemovingAnAccountSaysWhatItDidBeforeItFailed(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha", "Bravo")
	r.edit("Alpha", func(*accounts.Profile) {})
	friend := r.edit("Bravo", func(p *accounts.Profile) { p.Friends = []string{"Alpha"} })
	restore := r.blockWrites(friend.Path)
	_, err := r.srv.removeAccount("Alpha")
	if err == nil || !strings.Contains(err.Error(), "Alpha.json.removed-") {
		t.Fatalf("the error %v does not say where the profile is", err)
	}
	restore()
	if _, err := r.srv.removeAccount("Alpha"); err != nil {
		t.Errorf("the second call: %v", err)
	}
}

// Catches: a deletion that takes the profile away for good, leaves the name with the friends, or leaves the ban on the name.
func TestAccountDelete(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	r.player("Bravo")
	r.edit("Bravo", func(p *accounts.Profile) { p.Friends = []string{"Alpha", "Charlie"} })
	r.edit("Alpha", func(p *accounts.Profile) { p.UnlockAll = true })
	r.refused(nil, "account.delete", "name", "Alpha", "profile", "maybe")
	if r.Server.SessionOf(accounts.ID("Alpha")) == nil || !r.signsIn("Alpha", "pw") {
		t.Error("a refused deletion did something")
	}
	r.must(nil, "account.ban", "name", "Alpha")

	r.must(nil, "account.delete", "name", "Alpha", "profile", "keep")
	if len(r.srv.security.passwords.Spellings("Alpha")) != 0 || r.srv.security.passwords.Banned("Alpha") {
		t.Error("the password record or its ban stayed")
	}
	testutil.WaitFor(t, "Alpha out of the lobby", func() bool { return r.Server.SessionOf(accounts.ID("Alpha")) == nil })
	if !r.profile("Alpha").UnlockAll || !slices.Contains(r.profile("Bravo").Friends, "Alpha") {
		t.Error("the profile that was to be kept, or its friends, changed")
	}
	r.refused(nil, "account.delete", "name", "Alpha", "profile", "keep") // the record is gone already

	r.must(nil, "account.delete", "name", "Alpha")
	aside := slices.ContainsFunc(r.profileFiles(), func(name string) bool { return strings.Contains(name, ".removed-") })
	if !aside {
		t.Errorf("no profile was moved aside: %q", r.profileFiles())
	}
	if got := r.profile("Bravo").Friends; !slices.Equal(got, []string{"Charlie"}) {
		t.Errorf("Bravo's friends are %q", got)
	}
}
