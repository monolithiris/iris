// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"
	"sort"
	"strconv"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/playersettings"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// The player's own card, party, endorsements, settings and account features.

// accountFeatures are sent in message 55500 after the login. The client looks a feature up by id and treats it as
// enabled when it is present with a non-zero value: 0x948D allows sending chat and whispers, 0x55F9 the match
// history. 0x55ED and 0x55EE are read by no 1.74 code or graph, and 0x55EB only gates two of a custom game owner's
// buttons (graph 0xE01, with 0x56F3), so their names say only that.
var accountFeatures = []uint64{
	guidname.IdentifierAccountFeature55ED, guidname.IdentifierAccountFeature55EE, guidname.IdentifierFeatureCustomGameButtons, guidname.IdentifierFeatureShareLink,
	guidname.IdentifierFeatureMatchHistory, guidname.IdentifierFeatureCustomGameText, guidname.IdentifierFeatureCustomGameLinks, guidname.IdentifierFeatureChat,
}

const accountFeatureValue uint64 = 0xFF00000000000006

// savedSettings are the parts of 20802 the client saves on its own: 22200 saves +0x78, 22201 +0x108 (5
// flags), 22202 +0x10D (17 bytes), 22203 +0x120 and 22204 +0x130.
var savedSettings = []string{"+0x78", "+0x108", "+0x10D", "+0x120", "+0x130"}

const (
	// whispersFromEveryone: byte 5 of +0x10D says who may whisper: 0 nobody, 2 friends, anything else
	// everyone. The client hides incoming whispers while it is 0, which is the schema default.
	whispersFromEveryone = 1
	// membersCanInvite: byte 0 of +0x10D is "Members can invite to group". It starts on: at the schema default
	// (off) the first save of any Social option would quietly turn it off.
	membersCanInvite = true
	// BoxesOpenedKey: +0x130 holds values [{+0x0 value, +0x8 key}], a key being (type table << 16) |
	// identifier. While key B03A of table E0 is above 0, the login popups graph (01B/0C75) shows "N of your
	// containers were opened" (05A/07D9, the move to Overwatch 2) on the main menu, and Continue sets it to -1
	// (22204).
	BoxesOpenedKey = 0xE0<<16 | 0xB03A
	// CustomGameMembersCanInviteKey is the persisted setting key for the "Custom Game Members Can Invite" Social option
	// (nonzero means enabled).
	CustomGameMembersCanInviteKey = 0xE0<<16 | 0x614D
)

// SavedValue is one of the values in 20802 +0x130, and false while the client never saved it.
func SavedValue(p *accounts.Profile, key int) (int64, bool) {
	values, _ := p.Settings["+0x130"].([]any)
	for _, e := range values {
		entry, _ := e.(Message)
		if n, ok := jamcodec.Int(entry["+0x8"]); ok && n == int64(key) {
			return jamcodec.Int(entry["+0x0"])
		}
	}
	return 0, false
}

// SetSavedValue sets one of the values in 20802 +0x130.
func SetSavedValue(p *accounts.Profile, key, value int) {
	if p.Settings == nil {
		p.Settings = map[string]any{}
	}
	values := []any{}
	old, _ := p.Settings["+0x130"].([]any)
	for _, e := range old {
		entry, ok := e.(Message)
		if !ok {
			continue
		}
		if n, ok := jamcodec.Int(entry["+0x8"]); ok && n == int64(key) {
			continue
		}
		values = append(values, e)
	}
	p.Settings["+0x130"] = append(values, Message{"+0x0": value, "+0x8": key})
}

// SavedValues returns the profile's 20802 +0x130 persisted settings keyed by (group index << 16) | identifier index,
// where the value's low 32 bits hold the setting (float bits, bool, or int). Entries without a key are skipped.
func SavedValues(p *accounts.Profile) map[uint32]uint64 {
	if p == nil {
		return nil
	}
	list, _ := p.Settings["+0x130"].([]any)
	var out map[uint32]uint64
	for _, e := range list {
		entry, ok := e.(Message)
		if !ok {
			continue
		}
		key, ok := jamcodec.Int(entry["+0x8"])
		if !ok {
			continue
		}
		value, _ := jamcodec.Int(entry["+0x0"])
		if out == nil {
			out = map[uint32]uint64{}
		}
		out[uint32(key)] = uint64(value)
	}
	return out
}

// Party member +0xE0, the membership: 0 stranger, 1 invitee (accept), 2-4 invitee (transfer info, ticket,
// owner), 5 member, 6-7 leaving.
const (
	partyInvitee = 1
	partyMember  = 5
)

// Endorsement is a player's endorsement record: the endorsements received by category (STUIdentifier 01C, the categories of
// 054/0x168), whose shares the ring around the level shows in their colors (grey with none), and the level.
func Endorsement(p *accounts.Profile) Message {
	counts := []any{}
	for _, c := range p.EndorsedCounts() {
		counts = append(counts, Message{"+0x0": c.Category, "+0x8": c.Count})
	}
	return Message{"+0x0": counts, "+0x18": p.EndorsementLevel()}
}

// PlayerMessages builds the player's own messages.
type PlayerMessages struct {
	schemas    *jamcodec.Schemas
	collection *Collection
	menuHero   *MenuHero
	ranked     *Ranked
	clock      Clock
}

// NewPlayerMessages wires the player's builders.
func NewPlayerMessages(schemas *jamcodec.Schemas, c *Collection, m *MenuHero, r *Ranked, clock Clock) *PlayerMessages {
	return &PlayerMessages{schemas: schemas, collection: c, menuHero: m, ranked: r, clock: clock}
}

// Record is the player card: ids, icon, portrait frame, level and name.
func (pm *PlayerMessages) Record(p *accounts.Profile, id Identity) Message {
	return Message{
		"+0x0":  id.Account(),
		"+0x10": id.Account(),
		"+0x20": uint64(p.IconGUID),
		"+0x28": pm.collection.PortraitFrame(p),
		"+0x30": int64(pm.clock()),
		"+0x38": p.Level,
		"+0x3C": 1,
		"+0x40": accounts.BattleTag(p.PlayerName, id.AccountLo),
	}
}

// FriendCard is a friend's card for the friends list (20809/20810). The client stores it in its card cache, so
// the friend shows an icon, level and endorsement; from presence alone it has only the BattleTag. The id, time
// and two flags after the endorsement are not known yet; empty, the card shows and no other tab lists the
// friend (tested in game).
func (pm *PlayerMessages) FriendCard(p *accounts.Profile, id Identity) Message {
	return Message{
		"+0x0":  pm.Record(p, id),
		"+0x68": Endorsement(p),
		"+0x88": jamcodec.ID16Hi(0, 0),
		"+0x98": 0,
		"+0xA0": false,
		"+0xA1": false,
	}
}

// Hello is 20500, the first message after the handshake.
func (pm *PlayerMessages) Hello(p *accounts.Profile, id Identity) Message {
	tag := accounts.BattleTag(p.PlayerName, id.AccountLo)
	region := catalog.GameRegionNumber(p.GameRegion)
	return Message{
		"+0x78":  id.Account(),
		"+0x88":  id.Account(),
		"+0x98":  Message{"+0x0": []any{id.Session[0], id.Session[1]}},
		"+0xA8":  tag,
		"+0xD0":  tag,
		"+0xF8":  catalog.RegionOf(p.Region).Country,
		"+0x120": "",
		"+0x14C": region,
		"+0x150": region,
	}
}

// PartyMember is a party member's record. leader is on only for the party leader; with it on everyone, all
// showed as leader.
func (pm *PlayerMessages) PartyMember(p *accounts.Profile, id Identity, hero uint64, leader bool) Message {
	var skin any = 0
	if hero != 0 {
		if v, ok := pm.collection.Loadout(p, hero)["+0x38"]; ok {
			skin = v
		}
	}
	return Message{
		"+0x0":  pm.Record(p, id),
		"+0x68": pm.ranked.PartyRatings(p),
		"+0x80": Endorsement(p),
		"+0xA0": []any{},
		"+0xB8": hero,
		"+0xC0": skin,
		"+0xC8": []any{},
		// Membership, not the away/busy status (that comes from presence). The client checks 5-7 and +0xE2
		// for "am I the leader" and turns it into MemberStatus for the party panel.
		"+0xE0": partyMember,
		"+0xE1": 0,
		"+0xE2": leader,
	}
}

// Invitee is a party member record for a player invited and not answered yet: the panel shows a pending tile
// with a green bar that runs down. +0xB8 is the time left in ms: the client adds its own clock to it when the
// party state arrives, and the bar shows the deadline minus that clock while under 25 s.
func (pm *PlayerMessages) Invitee(p *accounts.Profile, id Identity, remainingMS int) Message {
	record := pm.PartyMember(p, id, 0, false)
	record["+0xB8"] = remainingMS
	record["+0xE0"] = partyInvitee
	return record
}

// PartyState is 20700 for a player alone in their own party.
func (pm *PlayerMessages) PartyState(p *accounts.Profile, id Identity, hero uint64) Message {
	return pm.PartyStateFor([]PartyPlayer{{p, id}}, id.PartyID, id.PartyEntity, &hero)
}

// PartyPlayer is a party member's profile and identity.
type PartyPlayer struct {
	Profile  *accounts.Profile
	Identity Identity
}

// PartyStateFor is 20700 for the members, leader first. Without a hero, each member shows their own menu hero.
func (pm *PlayerMessages) PartyStateFor(members []PartyPlayer, partyID, entity [2]uint64, hero *uint64) Message {
	records := make([]any, len(members))
	for i, m := range members {
		var memberHero uint64
		if hero != nil {
			memberHero = *hero
		} else {
			memberHero = pm.menuHero.Choose(m.Profile)
		}
		records[i] = pm.PartyMember(m.Profile, m.Identity, memberHero, i == 0)
	}
	return Message{
		"+0x78": Message{
			"+0x0":  records,
			"+0x18": []any{},
			"+0x30": []any{},
			"+0x48": []any{},
			"+0x60": jamcodec.ID16Hi(partyID[0], partyID[1]),
			"+0x70": jamcodec.ID16Hi(entity[0], entity[1]),
			"+0x80": Message{"+0x0": []any{0, 0}},
			"+0x90": 15959616,
			"+0x94": true, // members can invite
			"+0x95": 1,
			"+0x96": true,
			"+0x98": true,
		},
	}
}

// Endorsements sends the player's own record (52002) and restores given-endorsement history and cooldowns (52006).
// 52005 is ignored by clients; 52006 restores target, match, category, Unix time, and platform.
func (pm *PlayerMessages) Endorsements(p *accounts.Profile, id Identity) []Msg {
	given := make([]any, 0, len(p.EndorsementsGiven))
	for _, g := range p.EndorsementsGiven {
		if g.Account == 0 {
			continue
		}
		given = append(given, Message{
			"+0x0":  jamcodec.ID16(g.Account),
			"+0x10": jamcodec.ID16Hi(uint64(g.Match[0]), uint64(g.Match[1])),
			"+0x20": uint64(g.Category),
			"+0x28": uint64(g.Time),
			"+0x30": 0,
		})
	}
	return []Msg{
		{jamgroups.Endorsements, 52002, EndorsementRecord(p, id)},
		{jamgroups.Endorsements, 52006, Message{"+0x78": given}},
	}
}

// EndorsementRecord builds 52002 to update the client's own player cache and endorsement state.
func EndorsementRecord(p *accounts.Profile, id Identity) Message {
	return Message{
		"+0x78": id.Account(), "+0x88": Endorsement(p), "+0xA8": 1, "+0xAC": float32(p.EndorsementScore), "+0xB0": 1, "+0xB4": 0,
	}
}

// EndorsementAnswer builds 52000 in reply to 52100, echoing target, platform, match, category, timestamp, and acceptance.
// An accepted endorsement counts against the match limit and per-target cooldown and updates the target's cached card.
func EndorsementAnswer(endorse Message, at int64, taken bool) Message {
	return Message{
		"+0x78": endorse["+0x78"], "+0x88": endorse["+0x98"], "+0x90": endorse["+0xA0"], "+0xA0": endorse["+0xB0"],
		"+0xA8": at, "+0xB0": taken,
	}
}

// EndorsementReceived builds 52003 to notify the client that another player endorsed it in a category.
func EndorsementReceived(giver jamcodec.Message, category uint64) Message {
	return Message{"+0x78": giver, "+0x88": category}
}

// EndorsementLevel builds 52004 with the client's endorsement level; increases trigger a level-up animation and
// decreases display the demotion notice.
func EndorsementLevel(p *accounts.Profile) Message { return Message{"+0x78": p.EndorsementLevel()} }

// EndorsementRewards builds 52007 with pending endorsement reward unlock GUIDs ({+0x78 show, +0x7C u32, +0x80 []uint64}).
func EndorsementRewards(show bool, unlockGUIDs []uint64) Message {
	unlocks := make([]any, 0, len(unlockGUIDs))
	for _, g := range unlockGUIDs {
		unlocks = append(unlocks, g)
	}
	return Message{"+0x78": show, "+0x7C": 0, "+0x80": unlocks}
}

// TutorialUXState is the interface state of the Tutorial offer: the menu's popup graph 0C75 launches the prompt graph 0C73
// while the player is in the main menu (its n4 switches on IsInMainMenu, 0x9BA), and 0C73's root switch n12 shows the Tutorial
// prompt (presenter 0x053C, PlayCommand / NoThanksCommand) while this state is 0 (opcodes: config 0, 0, ==); the prompt's No
// Thanks sets it to 1 (STUStatescriptActionUXSetNewPlayerTutorialState), as the training-menu card reads it (0B7F, STUConfigVarGetNewPlayerFlowState enum 0). Nothing in either graph
// reads the progression record's tutorial flags (24300 +0x78, +0x79).
const TutorialUXState = 0

// UXStates builds 20812 with saved client UI state flags (dialog dismissals, prompts). Missing indices default to 0,
// and 20812 replaces the full table. TutorialUXState is driven from the profile's tutorial flags (1 once offered or
// completed, 0 before).
func (pm *PlayerMessages) UXStates(p *accounts.Profile) Message {
	states := map[int]int{}
	for index, value := range p.UXStates {
		if n, err := strconv.Atoi(index); err == nil {
			states[n] = value
		}
	}
	states[TutorialUXState] = 0
	if p.TutorialOffered || p.TutorialDone {
		states[TutorialUXState] = 1
	}
	indexes := make([]int, 0, len(states))
	for i := range states {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	entries := make([]any, len(indexes))
	for i, index := range indexes {
		entries[i] = Message{"+0x0": states[index], "+0x4": index}
	}
	return Message{"+0x78": entries}
}

// Settings is 20802: the player's saved settings, with defaults for the parts never saved.
func (pm *PlayerMessages) Settings(p *accounts.Profile) (Message, error) {
	value, err := pm.schemas.Empty(jamgroups.Lobby, 20802)
	if err != nil {
		return nil, err
	}
	for _, key := range savedSettings {
		if saved, ok := p.Settings[key]; ok {
			value[key] = saved
		}
	}
	// The client copies this list at login. A change updates only existing keys.
	// Without a row for SubtitleMode, for example, the first change is lost until the next login.
	values := slices.Clone(jamcodec.ListAt(value, "+0x130"))
	saved := SavedValues(p)
	for _, setting := range playersettings.Defaults() {
		if _, ok := saved[setting.Key]; !ok {
			values = append(values, Message{"+0x0": setting.Default, "+0x8": setting.Key})
		}
	}
	value["+0x130"] = values
	if _, ok := p.Settings["+0x10D"]; !ok {
		social := value["+0x10D"].(Message)
		social["+0x0"] = membersCanInvite
		social["+0x5"] = uint64(whispersFromEveryone)
	}
	if _, ok := p.Settings["+0x108"]; !ok {
		// The game's own defaults (its Restore Defaults): team and group voice on and joined on their own. The client joins
		// a voice channel only with these on.
		voice := value["+0x108"].(Message)
		for _, flag := range []string{"+0x0", "+0x1", "+0x2", "+0x3", "+0x4"} {
			voice[flag] = true
		}
	}
	if _, ok := p.Settings["+0x120"]; !ok {
		// Byte 4 of +0x120 is the option that shows the kill feed (the one the client saved as true when it was turned on
		// in a profile that had never saved it). At the schema default (off) a new profile had no kill feed at all.
		value["+0x120"].(Message)["+0x4"] = true
	}
	return value, nil
}

// Features is 55500: the account features list.
func (pm *PlayerMessages) Features() Message {
	features := make([]any, len(accountFeatures))
	for i, f := range accountFeatures {
		features[i] = Message{"+0x0": f, "+0x8": 0, "+0x10": accountFeatureValue}
	}
	return Message{"+0x78": Message{"+0x0": features}}
}

// Summary is 39002: the card other players see (name, icon, frame, level, endorsement).
func (pm *PlayerMessages) Summary(p *accounts.Profile, id Identity) Message {
	return Message{
		"+0x78": id.Account(),
		"+0x88": Message{
			"+0x0":  pm.Record(p, id),
			"+0x68": Message{},
			"+0x80": Endorsement(p),
			"+0xA0": []any{},
			"+0xB8": 0.0,
			"+0xC0": []any{},
			"+0xD8": []any{},
		},
	}
}
