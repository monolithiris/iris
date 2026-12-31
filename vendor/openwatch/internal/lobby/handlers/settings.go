// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// What the client saves on the server and expects back at login: its settings (22204, sent back in 20802),
// interface states such as dialogs already seen (22207, sent back in 20812) and the competitive season intros it
// showed (36200).

// settingsBlocks: messages 22200-22203 each save one block of 20802. The value is the 20802 field it fills.
var settingsBlocks = []struct {
	id    uint32
	field string
}{{22200, "+0x78"}, {22201, "+0x108"}, {22202, "+0x10D"}, {22203, "+0x120"}}

// The +0x78 settings block holds hero controls (lobby.Server.PlayerHeroSettings); a mid-match save reaches the body in its next match.

// valuesField: message 22204 saves only the changed entries of the key/value settings list in this field.
const valuesField = "+0x130"

// maxSettingValues is how many setting ids a profile keeps in that list. The id of an entry is 32 bits the client chooses, so
// the list would grow with every message; an entry with a new id past this many is refused, one with a saved id is saved as before.
const maxSettingValues = 4096

func registerSettings(s *lobby.Server) {
	for _, b := range settingsBlocks {
		field := b.field
		add := s.Router.Add
		if field == "+0x10D" { // the leader's "Members can invite" goes to the party
			add = s.Router.AddFanOut
		}
		add(jamgroups.SocialOut, b.id, func(sess *lobby.Session, value jamcodec.Message) {
			saveBlock(sess, value, field)
		})
	}
	s.Router.Add(jamgroups.SocialOut, 22204, saveValues)
	s.Router.Add(jamgroups.SocialOut, 22207, saveUXState)
	s.Router.Add(jamgroups.RankedOut, 36200, seasonIntroSeen)
}

func saveBlock(sess *lobby.Session, value jamcodec.Message, field string) {
	profile := sess.Profile()
	if profile.Settings == nil {
		profile.Settings = map[string]any{}
	}
	old, _ := profile.Settings[field].(jamcodec.Message)
	profile.Settings[field] = value["+0x78"]
	sess.SaveLater()
	sess.Logf("[<<<] Settings %s saved%s", field, blockChanges(old, jamcodec.MessageAt(value, "+0x78")))
	if field == "+0x10D" {
		// "Members can invite" lives in this block; the members' party state shows it (+0x94).
		party := sess.Server.Social.PartyIfAny(sess.Account())
		if party != nil && party.Leader == sess.Account() && len(party.Members) > 1 {
			sess.Server.NotifyParty(party)
		}
	}
}

// blockChanges names the fields of a saved block whose values a save changed, for the log: which option is which byte
// of a block (the Social options of 22202 among them) is read from the game by changing one option. Empty for a first
// save or one that changes nothing.
func blockChanges(old, saved jamcodec.Message) string {
	if old == nil {
		return ""
	}
	var changes []string
	for _, key := range slices.Sorted(maps.Keys(saved)) {
		if before := fmt.Sprint(old[key]); before != fmt.Sprint(saved[key]) {
			changes = append(changes, fmt.Sprintf("%s %s -> %v", key, before, saved[key]))
		}
	}
	if len(changes) == 0 {
		return ""
	}
	return ": " + strings.Join(changes, ", ")
}

// saveValues merges the changed entries into the saved list, matching them by setting id. Entries with new ids stop at
// maxSettingValues ids; the ids the profile has are all kept.
func saveValues(sess *lobby.Session, value jamcodec.Message) {
	profile := sess.Profile()
	if profile.Settings == nil {
		profile.Settings = map[string]any{}
	}
	idOf := func(entry any) uint64 {
		m, _ := entry.(jamcodec.Message)
		return jamcodec.UintAt(m, "+0x8")
	}
	var order []uint64
	byID := map[uint64]any{}
	put := func(entry any) {
		id := idOf(entry)
		if _, seen := byID[id]; !seen {
			order = append(order, id)
		}
		byID[id] = entry
	}
	saved, _ := profile.Settings[valuesField].([]any)
	for _, entry := range saved {
		put(entry)
	}
	changed := jamcodec.ListAt(value, "+0x78")
	refused := 0
	for _, entry := range changed {
		if _, known := byID[idOf(entry)]; !known && len(order) >= maxSettingValues {
			refused++
			continue
		}
		put(entry)
	}
	note := ""
	if refused > 0 {
		note = fmt.Sprintf(", %d refused: the profile has %d ids already", refused, len(order))
	}
	if refused > 0 && refused == len(changed) {
		sess.Logf("[<<<] 0 setting values saved%s", note)
		return
	}
	merged := make([]any, len(order))
	for i, id := range order {
		merged[i] = byID[id]
	}
	profile.Settings[valuesField] = merged
	sess.SaveLater()
	sess.Logf("[<<<] %d setting values saved%s", len(changed)-refused, note)
}

// maxUXStates caps how many distinct interface-state keys one profile can retain.
const maxUXStates = 1024

// saveUXState saves one interface state (a dialog seen, "don't show again", ...), sent back in 20812 at login.
func saveUXState(sess *lobby.Session, value jamcodec.Message) {
	index, state := jamcodec.UintAt(value, "+0x78"), int(jamcodec.IntAt(value, "+0x7C"))
	profile := sess.Profile()
	if profile.UXStates == nil {
		profile.UXStates = map[string]int{}
	}
	key := strconv.FormatUint(index, 10)
	if current, ok := profile.UXStates[key]; ok {
		if current == state {
			return
		}
	} else if len(profile.UXStates) >= maxUXStates {
		sess.Logf("[<<<] Interface state %d refused: profile already holds %d states", index, len(profile.UXStates))
		return
	}
	profile.UXStates[key] = state
	if index == content.TutorialUXState && state != 0 {
		profile.TutorialOffered = true
	}
	sess.SaveLater()
	sess.Logf("[<<<] Interface state %d = %d saved", index, state)
}

// seasonIntroSeen: the player closed a competitive season's intro; the ranked state says so from now on (card
// +0x2C, set by the client itself when it sends this). A card the ranked state has no intro for is not kept.
func seasonIntroSeen(sess *lobby.Session, value jamcodec.Message) {
	card := jamcodec.UintAt(value, "+0x78")
	profile := sess.Profile()
	if !sess.Server.Content.Ranked.HasCard(profile, card, sess.Ident().Patched) {
		sess.Logf("[<<<] Season intro 0x%016X is no card of the ranked state, not saved", card)
		return
	}
	for _, seen := range profile.SeasonsSeen {
		if n, ok := jamcodec.Uint(seen); ok && n == card {
			return
		}
	}
	profile.SeasonsSeen = append(profile.SeasonsSeen, card)
	sess.SaveLater()
	sess.Logf("[<<<] Season intro 0x%016X seen", card)
}

// GameCameraSaved keeps a camera a spectator saved (gamehost.CameraSaved) in its account's profile, in place of the one of
// the same map and key: the account's next match on that map gives it back (gamehost.PlayerSpec.Cameras). The caller holds
// the state lock.
func GameCameraSaved(s *lobby.Server, ev gamehost.CameraSaved) {
	t := taken{s: s, sess: s.SessionOf(ev.Account)}
	if t.sess != nil {
		t.account = t.sess.Account()
	} else if s.Accounts != nil {
		account, err := s.Accounts.ByID(ev.Account)
		if err != nil {
			t.warnf("[!] The camera saved in %s for account %X is lost: its profile could not be read: %v", ev.Match.Label(), ev.Account, err)
			return
		}
		t.account = account
	}
	if t.account == nil || t.account.Virtual {
		return
	}
	c, profile := ev.Camera, t.account.Profile
	profile.SpectatorCameras = append(slices.DeleteFunc(profile.SpectatorCameras, func(k gamehost.SavedCamera) bool {
		return k.Map == c.Map && k.Index == c.Index
	}), c)
	if err := t.account.Save(); err != nil {
		t.warnf("[!] Could not save the profile: %v", err)
		return
	}
	t.logf("Saved spectator camera %d of map %#x", c.Index+1, c.Map)
}
