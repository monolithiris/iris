// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package handlers has the lobby's message handlers, one file per topic. Register adds them all to a server's
// router; a message that two handlers claim is a panic at start-up. Handlers run under the server's state lock,
// so they change profiles freely and never take the lock themselves.
package handlers

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math/bits"
	"math/rand/v2"
	"strings"
	"time"
	"unicode/utf16"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/signin"
	"openwatch/internal/tasks"
)

// Register adds every handler to the server's router.
func Register(s *lobby.Server, mm *matchmaker.Matchmaker) {
	registerLogin(s)
	registerChat(s)
	registerFriends(s)
	registerAvoids(s)
	registerGallery(s)
	registerLookups(s)
	registerSettings(s)
	registerLetters(s)
	registerClientNotes(s)
	registerLeaving(s)
	registerParty(s)
	registerVoice(s)
	registerReplays(s)
	registerReplayShare(s)
	registerEndorsements(s)
	registerMatchmaking(s, mm)
}

// Login: the first message of a session, and the follow-ups that need the main menu to exist.

// 55500 (account features, which gate chat) goes a few seconds after the login, once the main menu is up: the
// client drops it on the first login after the game starts. The presence of the friends the player sees offline goes
// with it, and then every offlineRefresh: the client counts an offline friend's time from its own clock only when a
// presence arrives. Each delay is the wait after the one before it.
var menuReadyDelays = []time.Duration{3 * time.Second, 7 * time.Second}

const offlineRefresh = 60 * time.Second

// menuWait and integrityWait wait between follow-ups after login; tests replace them with synthetic clocks.
var (
	menuWait      = sleep
	integrityWait = sleep
)

func registerLogin(s *lobby.Server) {
	s.Router.AddFanOut(jamgroups.OutConnect, lobby.LoginMessage, login) // the online friends are told
	s.LoginLookup = lookUpLogin
}

func login(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	account, ok := loginAccount(sess, value)
	if !ok {
		return
	}
	if err := takeOverAccount(sess, account, nil); err != nil {
		sess.Warnf("[!] Login failed: %v", err)
		return
	}
	sess.Logf("[<<<] Login as '%s' (account 0x%X)", account.Name, account.ID)

	c := s.Content
	profile := sess.Profile()
	if set := s.Settings.LoginSet; set != content.FullLogin {
		messages, err := c.LoginMessages(profile, sess.Ident(), set)
		if err != nil {
			sess.Warnf("[!] Could not build the login messages: %v", err)
			return
		}
		sent := sess.SendAll(messages)
		sess.SetLoggedIn(true)
		sess.Logf("[>>>] Sent %d/%d login messages of the %s set", sent, len(messages), set)
		return
	}
	earned := c.Celebrations.ClaimRewards(profile)
	greetings, gifts, giftBoxes := c.Celebrations.Greet(profile, sess.Ident().Patched)
	paired := s.Shop.AddMissingPairs(profile)
	achieved, achievementRewards := c.Achievements.Check(profile) // listed in the login's 28001, no notice
	if len(earned) > 0 || len(greetings) > 0 || len(paired) > 0 || len(achieved) > 0 {
		sess.SaveLater() // written once the lock is let go
	}
	resolveIntegrityConsent(sess, account.Name)
	granted := append(append(append(append([]uint64(nil), earned...), gifts...), paired...), achievementRewards...)
	messages, err := loginMessages(sess, granted)
	if err != nil {
		sess.Warnf("[!] Could not build the login messages: %v", err)
		return
	}
	if len(giftBoxes) > 0 { // the order at the first login of an event: box (24302), item (24301), 38901
		messages = append(messages, content.BoxesUpdate(giftBoxes))
	}
	messages = append(messages, greetings...)
	sent := sess.SendAll(messages)
	restoreAvoids(sess)
	sess.SetLoggedIn(true)
	sess.RefreshFriendGames()
	logLoginRewards(sess, earned, gifts, paired, len(greetings))
	logEarned(taken{s: s, sess: sess, account: account}, achieved, "in the login's 28001")
	logLoginSummary(sess, sent, len(messages))

	s.NotifyFriends(account)
	if s.Settings.SourceURL != "" {
		s.Notice(account.ID, "OpenWatch Snapshot License v1.0 | Server source: "+s.Settings.SourceURL)
	}
	wait := menuWait
	sess.GoOnce("menu refresh", func(ctx context.Context) error { return afterMenuReady(ctx, sess, wait) })
	if s.Settings.IntegrityEnabled() && s.Settings.IntegrityPollInterval > 0 && sess.IntegrityConsented() {
		if s.Settings.IntegrityStrictDLL && len(s.KnownModules) > 0 {
			snap := sess.IntegritySnapshot()
			if !snap.OwnDLLVerified {
				sess.RecordIntegrityAlert("integrityStrictDLL", "module", "unverified_own_dll", jamcodec.Message{
					"ownDLLSHA256": snap.OwnDLLSHA256,
				})
				if s.Settings.IntegrityMode == lobby.IntegrityEnforce {
					s.EnforceIntegrity(sess, "unverified_own_dll")
					return
				}
			}
		}
		iwait := integrityWait
		sess.GoOnce("integrity poll", func(ctx context.Context) error { return pollIntegrity(ctx, sess, iwait) })
	}
}

func resolveIntegrityConsent(sess *lobby.Session, account string) {
	if sess.IntegrityConsented() {
		return
	}
	s := sess.Server
	if s.IntegrityConsent != nil {
		if digest, dllHash, ok := s.IntegrityConsent(account, sess.SignIn()); ok && digest != "" {
			sess.SetIntegrityConsent(digest, dllHash)
		}
		return
	}
	if cs, ok := s.SignIns.(interface {
		IntegrityConsent(uint64) (signin.IntegrityConsent, bool)
	}); ok {
		if c, ok := cs.IntegrityConsent(sess.SignIn()); ok && c.Digest != "" {
			sess.SetIntegrityConsent(c.Digest, c.OwnDLLSHA256)
		}
	}
}

// loginAccount is the account of the connection's sign-in. The login's session key (+0xB8 +0x20) must be a live
// one of that same account; an account the login names (+0x78, or in its session key) is never taken. ok is false
// when the login is refused (it has been logged, and the client kicked).
func loginAccount(sess *lobby.Session, value jamcodec.Message) (account *accounts.Account, ok bool) {
	name, refused := loginName(sess, value)
	if refused != "" {
		sess.Logf("[<<<] %s", refused)
		sess.Kick(guidname.TextIncompatibleClient)
		return nil, false
	}
	account, err := sess.Server.Accounts.Get(name)
	if err != nil {
		sess.Warnf("[!] Login failed: %v", err)
		sess.Kick(guidname.TextIncompatibleClient)
		return nil, false
	}
	return account, true
}

// loginName is the account of the connection's sign-in, or why the login is refused.
func loginName(sess *lobby.Session, value jamcodec.Message) (name, refused string) {
	s := sess.Server
	name, signedIn := s.SignIns.Account(sess.SignIn())
	if !signedIn {
		return "", "Login after its sign-in ended, refused"
	}
	if want, registered := sess.RegisteredAccount(); registered && !accounts.SameName(want, name) {
		return "", "Login with the sign-in of another account than its game's, refused"
	}
	key := jamcodec.BytesAt(jamcodec.MessageAt(value, "+0xB8"), "+0x20")
	if keyAccount, valid := s.SignIns.CheckSessionKey(key); !valid || keyAccount != name {
		return "", "Login without the session key of its sign-in, refused"
	}
	return name, ""
}

// lookUpLogin readies the profile of a login that loginName takes, before the login waits for the state lock
// (lobby.Server.LoginLookup): Registry.Stage reads it, or makes a new one, on disk without that lock, and loginAccount's Get
// takes it under the lock. It logs nothing; what no Get took is dropped once the login is done.
func lookUpLogin(sess *lobby.Session, value jamcodec.Message) (after func()) {
	name, refused := loginName(sess, value)
	if refused != "" {
		return nil
	}
	accounts := sess.Server.Accounts
	accounts.Stage(name)
	return func() { accounts.Unstage(name) }
}

// logLoginRewards logs what the login gave: the challenge rewards, the event greetings, the event login rewards and
// the partners of bought team skins.
func logLoginRewards(sess *lobby.Session, earned, gifts, paired []uint64, greetings int) {
	items := sess.Server.Items
	for _, guid := range earned {
		sess.Logf("[>>>] Challenge reward: %s", items.Describe(guid))
	}
	if greetings > 0 {
		sess.Logf("[>>>] Event greeting for %d new event(s)", greetings)
	}
	for _, guid := range gifts {
		sess.Logf("[>>>] Event login reward: %s", items.Describe(guid))
	}
	for _, guid := range paired {
		sess.Logf("[>>>] Partner of a bought team skin: %s", items.Describe(guid))
	}
}

// takeOverAccount binds the account to this session and disconnects any older session that had it. It fails, with
// the account untouched, when the session's ids cannot be drawn from random (nil: the system's).
func takeOverAccount(sess *lobby.Session, account *accounts.Account, random io.Reader) error {
	s := sess.Server
	ident, err := content.NewIdentity(account.ID, sess.Seq, random)
	if err != nil {
		return fmt.Errorf("handlers: session ids: %w", err)
	}
	ident.Patched = sess.Patched()
	account.Status = content.StatusOnline // the client's dropdown starts at Online on a fresh login
	sess.Bind(account, ident)
	// Not saved here: handlers hold the lobby's one state lock, and a wave of logins would queue every player behind the disk. The logout saves it.
	account.Profile.LastOnline = s.Now().Unix()
	if previous := s.SessionOf(account.ID); previous != nil && previous != sess {
		// The old session's logout skips the account, so its search ends here; the new client does not know of it.
		endPartySearch(sess, s.Social.PartyIfAny(account))
		previous.Logf("[>>>] Replaced by a new login")
		previous.Kick(guidname.TextSignedInElsewhere)
	}
	s.Social.Register(account, sess)
	return nil
}

func loginMessages(sess *lobby.Session, granted []uint64) ([]content.Msg, error) {
	s := sess.Server
	c := s.Content
	profile := sess.Profile()
	login, err := c.LoginMessages(profile, sess.Ident(), content.FullLogin)
	if err != nil {
		return nil, err
	}
	messages := lobby.WithoutPartyState(login)
	if s.Matchmaker != nil {
		for i := range messages {
			if messages[i].CRC == jamgroups.Arcade && messages[i].ID == 39803 {
				messages[i].Value = content.Message{"+0x78": s.Matchmaker.WaitingRoomCards()}
				break
			}
		}
	}
	messages = append(messages, sess.PartyMessages()...)
	settings, err := c.Player.Settings(profile)
	if err != nil {
		return nil, err
	}
	messages = append(messages, content.Msg{CRC: jamgroups.Lobby, ID: 20802, Value: settings})
	friends, err := s.Social.FriendsState(sess.Account())
	if err != nil {
		return nil, err
	}
	messages = append(messages, content.Msg{CRC: jamgroups.Friends, ID: 27100, Value: friends})
	cards, err := s.Social.FriendCards(sess.Account())
	if err != nil {
		return nil, err
	}
	messages = append(messages, content.Msg{CRC: jamgroups.Lobby, ID: lobby.FriendCards, Value: content.Message{"+0x78": cards}})
	if s.Social.MatchChatOf(sess.Account()) == nil {
		messages = append(messages, content.Msg{CRC: jamgroups.ChatIn, ID: 20402, Value: content.Message{"+0x78": s.Social.General}})
	}
	if isStaff(s, sess.Account()) {
		messages = append(messages, content.Msg{CRC: jamgroups.ChatIn, ID: 20402, Value: content.Message{"+0x78": s.Social.Staff}})
		if s.Social.OwnTag(sess.Account()) != "" {
			messages = append(messages, sess.OwnCard()...)
		}
	}
	for _, guid := range granted {
		messages = append(messages, c.Collection.UnlockGranted(guid))
	}
	if s.Settings.IntegrityEnabled() && sess.IntegrityConsented() {
		messages = append(messages, content.Msg{CRC: jamgroups.Data, ID: 38300, Value: content.Message{"+0x78": []any{}}})
	}
	return withReplayLists(sess, messages), nil
}

func logLoginSummary(sess *lobby.Session, sent, total int) {
	profile := sess.Profile()
	var online []string
	for _, a := range sess.Server.Social.Online() {
		online = append(online, a.Name)
	}
	sess.Logf("[>>>] Sent %d/%d login messages (Level %d, Credits %d, Boxes %d, Extra unlocks %d, online: %s)",
		sent, total, profile.Level, profile.Credits, len(profile.LootBoxes), len(profile.UnlockedItems), strings.Join(online, ", "))
}

// afterMenuReady sends the account features (55500), the offline friends' presence and a Rejoin Match offer
// (offerRejoin) once the main menu is up, and a silenced player the reason of its silence once (silenceAtLogin), then
// the presence (the avoid list when an avoid ended, endAvoids, and the chat when a silence did, endSilence) every
// untilRefresh, until ctx ends (the connection closed). wait is how it waits.
func afterMenuReady(ctx context.Context, sess *lobby.Session, wait func(context.Context, time.Duration) bool) error {
	for i, delay := range menuReadyDelays {
		if !wait(ctx, delay) || !sess.LoggedIn() {
			return nil
		}
		sess.Send(jamgroups.Permissions, 55500, sess.Server.Content.Player.Features())
		refreshOfflineFriends(ctx, sess)
		offerRejoinLater(ctx, sess)
		if i == 0 {
			silenceAtLogin(ctx, sess)
			cancelNoticeAtLogin(ctx, sess)
			endorsementRewardsAtLogin(ctx, sess)
		}
	}
	for wait(ctx, untilRefresh(sess)) && sess.LoggedIn() {
		refreshOfflineFriends(ctx, sess)
	}
	return nil
}

func endorsementRewardsAtLogin(ctx context.Context, sess *lobby.Session) {
	s := sess.Server
	tasks.Contain(sess, "the endorsement rewards", func() {
		s.LockState()
		defer s.UnlockState()
		if ctx.Err() != nil || !sess.LoggedIn() {
			return
		}
		p := sess.Profile()
		// Claim only updates the streak fields and appends boxes, so a shallow copy can restore the profile on save failure.
		before := *p
		boxes, unlocks := p.ClaimEndorsementReward(s.Now().Unix())
		if len(unlocks) == 0 {
			return
		}
		if err := sess.Account().Save(); err != nil {
			*p = before
			sess.Warnf("[!] Could not save the endorsement streak reward: %v", err)
			return
		}
		sess.Send(jamgroups.ProgressionIn, 24302, content.BoxesUpdate(boxes).Value)
		sess.Send(jamgroups.Endorsements, 52007, content.EndorsementRewards(true, unlocks))
		sess.Logf("[>>>] Endorsement streak reward (level %d): %d boxes (24302, 52007)", p.EndorsementLevel(), len(boxes))
	})
}

// pollIntegrity arms the client's integrity scanners (38300 commands 4, 1, 2, 3), then repeats about every
// IntegrityPollInterval until ctx ends. Only consented sessions are polled. It never sends 20819: the client acts on it (docs/INTEGRITY.md).
func pollIntegrity(ctx context.Context, sess *lobby.Session, wait func(context.Context, time.Duration) bool) error {
	if !wait(ctx, menuReadyDelays[0]) || !sess.LoggedIn() || !sess.IntegrityConsented() {
		return nil
	}
	interval := sess.Server.Settings.IntegrityPollInterval
	if !sess.Server.Settings.IntegrityEnabled() || interval <= 0 {
		return nil
	}
	sendIntegrityProbes(sess)
	sess.Logf("[>>>] Integrity check armed (%s)", describeIntegrityProbes(sess.Server.Settings))
	for wait(ctx, jittered(interval)) && sess.LoggedIn() && sess.IntegrityConsented() {
		sendIntegrityProbes(sess)
	}
	return nil
}

// jittered moves interval by up to a third either way so a client cannot predict exact probe timing.
func jittered(interval time.Duration) time.Duration {
	third := int64(interval / 3)
	if third <= 0 {
		return interval
	}
	return interval - time.Duration(third) + time.Duration(rand.Int64N(2*third+1))
}

func describeIntegrityProbes(s lobby.Settings) string {
	parts := []string{"38300 [4]"}
	if s.IntegrityHandles && len(s.IntegrityDenylist) > 0 {
		parts = append(parts, "[1]")
	}
	if len(s.IntegrityModules) > 0 {
		parts = append(parts, fmt.Sprintf("[2 x%d]", len(s.IntegrityModules)))
	}
	if _, ok := IntegrityCmdWindowRules(s.IntegrityWindowRules); ok {
		parts = append(parts, fmt.Sprintf("[3 x%d hash-only]", min(len(s.IntegrityWindowRules), 10)))
	}
	return strings.Join(parts, " ")
}

func sendIntegrityProbes(sess *lobby.Session) {
	s := sess.Server.Settings
	sess.Send(jamgroups.Data, 38300, content.Message{"+0x78": []any{uint32(4)}})
	if s.IntegrityHandles && len(s.IntegrityDenylist) > 0 {
		sess.Send(jamgroups.Data, 38300, IntegrityCmdHandles(true))
	}
	for _, mod := range s.IntegrityModules {
		if msg, ok := IntegrityCmdFile(mod); ok {
			sess.Send(jamgroups.Data, 38300, msg)
		}
	}
	if msg, ok := IntegrityCmdWindowRules(s.IntegrityWindowRules); ok {
		sess.Send(jamgroups.Data, 38300, msg)
	}
	sess.RecordIntegrityScan()
}

// IntegrityCmdHandles builds a 38300 command 1 message to enumerate external handles open to the client.
func IntegrityCmdHandles(includeDetails bool) content.Message {
	var details uint32
	if includeDetails {
		details = 1
	}
	return content.Message{"+0x78": []any{uint32(1), details}}
}

// IntegrityCmdFile builds a 38300 command 2 message to compare a loaded module matching substring against its on-disk file.
func IntegrityCmdFile(substring string) (content.Message, bool) {
	words := []any{uint32(2)}
	for i := 0; i < len(substring); i++ {
		b := substring[i]
		if b > 0 && b < 0x80 {
			words = append(words, uint32(b))
		}
	}
	if len(words) < 2 {
		return nil, false
	}
	return content.Message{"+0x78": words}, true
}

// WindowHash computes the client's UTF-16LE lowercase rolling rol32(h^(b|0x20), 3) hash and byte length for s.
func WindowHash(s string) (uint32, uint16) {
	if s == "" {
		return 0, 0
	}
	units := utf16.Encode([]rune(s))
	if len(units) > 255 {
		units = units[:255]
	}
	var h uint32
	var buf [2]byte
	for _, u := range units {
		binary.LittleEndian.PutUint16(buf[:], u)
		for _, b := range buf {
			if b != 0 {
				h = bits.RotateLeft32(h^uint32(b|0x20), 3)
			}
		}
	}
	return h, uint16(len(units) * 2)
}

// IntegrityCmdWindowRules builds a 38300 command 3 message (up to 10 rules) for the client's window scanner.
// Hash-only reporting (flag = 1) is unconditionally hardcoded so raw window titles are never requested.
func IntegrityCmdWindowRules(rules []lobby.WindowRule) (content.Message, bool) {
	var encoded [][]any
	for _, r := range rules {
		if r.Class == "" && r.Title == "" {
			continue
		}
		h1, l1 := WindowHash(r.Class)
		h2, l2 := WindowHash(r.Title)
		hits := r.MaxHits
		if hits == 0 {
			hits = 1
		}
		encoded = append(encoded, []any{h1, uint32(l1), h2, uint32(l2), uint32(hits)})
		if len(encoded) == 10 {
			break
		}
	}
	if len(encoded) == 0 {
		return nil, false
	}
	const hashOnlyFlag uint32 = 1
	words := make([]any, 0, 3+5*len(encoded))
	words = append(words, uint32(3), uint32(len(encoded)), hashOnlyFlag)
	for _, e := range encoded {
		words = append(words, e...)
	}
	return content.Message{"+0x78": words}, true
}

// refreshOfflineFriends is one send of the offline friends' presence, under the state lock. A panic in it is logged and
// ends only that send.
func refreshOfflineFriends(ctx context.Context, sess *lobby.Session) {
	s := sess.Server
	tasks.Contain(sess, "the offline friends' presence", func() {
		s.LockState()
		defer s.UnlockState()
		if ctx.Err() != nil {
			return
		}
		if n := s.RefreshOfflineFriends(sess); n > 0 {
			sess.Logf("[friends] Offline friends' presence again (%d records)", n)
		}
		endAvoids(sess)
		endSilence(sess)
	})
}

// sleep waits d and reports true, or reports false as soon as ctx ends.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
