// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package accounts holds the players: every account name the sign-in gives is an account with its own saved
// profile and a stable account id.
package accounts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/catalog"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/logx"
	"openwatch/internal/skill"
)

// GUID is a 64-bit content id. In a profile it is hex text such as "0x02500000000002F7"; a plain number is
// read too.
type GUID uint64

// MarshalJSON writes the GUID as 0x followed by 16 hex digits.
func (g GUID) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(`"0x%016X"`, uint64(g))), nil
}

// UnmarshalJSON reads hex text (any base prefix) or a number.
func (g *GUID) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	value, err := strconv.ParseUint(text, 0, 64)
	if err != nil {
		return fmt.Errorf("accounts: %q is not a GUID", text)
	}
	*g = GUID(value)
	return nil
}

// Profile is a player's saved progress: currencies, unlocks, loot boxes, loadouts and settings. Fields are in
// the order the file holds them. The maps and lists hold what the client sends us in the shapes
// the content package knows; here they are kept as they are.
type Profile struct {
	PlayerName       string                    `json:"player_name"`
	Region           string                    `json:"region"`      // shop currency and country
	GameRegion       string                    `json:"game_region"` // the game servers: americas, europe or asia
	Level            int                       `json:"level"`
	Experience       int                       `json:"experience"`              // the experience held within the level, below LevelCost(Level)
	FirstWinDay      int                       `json:"first_win_day"`           // the UTC day number (since 1970) of the last first-win bonus; 0 never
	CustomXPDay      int                       `json:"custom_xp_day,omitempty"` // the UTC day CustomXP counts
	CustomXP         int                       `json:"custom_xp,omitempty"`     // experience custom games paid on CustomXPDay
	LeftGames        uint64                    `json:"left_games,omitempty"`    // the last LeaverWindow queue matches, newest at bit 0: 1 left early
	Credits          int                       `json:"credits"`
	CompPoints       int                       `json:"comp_points"`
	LeagueTokens     int                       `json:"league_tokens"`
	IconGUID         GUID                      `json:"icon_guid"`
	FrameGUID        GUID                      `json:"frame_guid"` // 0: the frame follows the level
	NextBoxID        int                       `json:"next_box_id"`
	LootBoxes        []catalog.Box             `json:"loot_boxes"`
	UnlockedItems    []any                     `json:"unlocked_items"` // GUIDs as hex text
	UnlockAll        bool                      `json:"unlock_all"`
	SilencedUntil    int64                     `json:"silenced_until,omitempty"`  // Unix time the player's silence ends (Silenced); Forever: it does not
	SilenceReason    string                    `json:"silence_reason,omitempty"`  // the admin's reason, which the player is shown
	Letters          []Letter                  `json:"letters,omitempty"`         // the client's letters not yet read, oldest first (AddLetter)
	Avoids           []Avoid                   `json:"avoids,omitempty"`          // the players this one avoids as a teammate (AddAvoid)
	AvoidedBy        []Avoid                   `json:"avoided_by,omitempty"`      // the players who avoided this one lately (NoteAvoidedBy)
	Met              []Avoid                   `json:"met,omitempty"`             // the players met in a match lately, whom this one may avoid (NoteMet)
	AvoidLetterAt    int64                     `json:"avoid_letter_at,omitempty"` // Unix time the avoid letter was last given (NoteAvoidedBy)
	GMMode           bool                      `json:"gm_mode,omitempty"`         // an admin's name in chat is red, with the Overwatch logo (.gmmode)
	BotChat          bool                      `json:"bot_chat"`
	Side             string                    `json:"side"`            // the side the player asks for where one team attacks (gamehost.ParseSide); "": none
	Friends          []string                  `json:"friends"`         // login names of accepted friends
	FriendRequests   []string                  `json:"friend_requests"` // login names that asked to be friends
	Ignored          []uint64                  `json:"ignored,omitempty"`
	LastOnline       int64                     `json:"last_online"` // Unix time of the last login or logout
	LobbyHero        string                    `json:"lobby_hero"`  // "random", "none", a hero name or a PvE character
	Events           []string                  `json:"events"`
	GreetedEvents    []int                     `json:"greeted_events"`
	ServerDate       string                    `json:"server_date"` // the clock sent to the client; empty: now
	Challenge        string                    `json:"challenge"`
	ChallengeWins    int                       `json:"challenge_wins"`
	EndorsementScore float64                   `json:"endorsement_score"`
	Ratings          map[string]int            `json:"ratings"` // competitive rating per queue
	Matches          map[string]int            `json:"matches"` // competitive matches played this season
	Wins             map[string]int            `json:"wins"`
	CompSeason       int                       `json:"comp_season,omitempty"`     // the competitive season CompLeaves and CompCompleted count (CompetitiveLeave)
	CompLeaves       int                       `json:"comp_leaves,omitempty"`     // competitive matches left early in CompSeason, less those forgiven
	CompCompleted    int                       `json:"comp_completed,omitempty"`  // competitive matches played to their result since the last leave counted or forgiven
	CompSuspended    int64                     `json:"comp_suspended,omitempty"`  // Unix time the player's competitive suspension ends
	CompBanSeason    int                       `json:"comp_ban_season,omitempty"` // the competitive season the player is banned from; 0: none
	SMSProtect       bool                      `json:"sms_protect"`
	SeasonsSeen      []any                     `json:"seasons_seen"`
	PriorityPasses   map[string]int            `json:"priority_passes"`
	Loadouts         map[string]map[string]any `json:"loadouts"` // hero GUID hex to slot key to unlock hex or list
	Settings         map[string]any            `json:"settings"` // settings the client saves (22200-22204)
	UXStates         map[string]int            `json:"ux_states"`
	Stats            map[string]int            `json:"stats"`
	UnlocksResetV2   bool                      `json:"unlocks_reset_v2"` // profiles saved before this had their unlocks reset once
	// CustomPresets are the custom game settings the player saved; LastCustom is the last settings Start uploaded,
	// a 40901 the lobby encoded (handlers' custompreset.go). Encoded bytes keep the settings' 64-bit ids exact.
	CustomPresets []CustomPreset `json:"custom_presets"`
	// SettingsCodes are the Game Settings Codes the player shared (Share Code), which anyone may import.
	SettingsCodes []SettingsCode `json:"settings_codes"`
	// RecentCodes are the codes the player last played or imported, the newest first, with when (Unix seconds);
	// FavoriteCodes the codes the player marked, which the game browser's Recent and Favorites list.
	RecentCodes   []RecentCode `json:"recent_codes"`
	FavoriteCodes []string     `json:"favorite_codes"`
	LastCustom    []byte       `json:"last_custom"`
	// LastCustomQueue: LastCustom was saved since new rooms let queued players in. Before, off was only the default.
	LastCustomQueue bool `json:"last_custom_queue,omitempty"`
	// SpectatorCameras are the cameras the player saved as a spectator, one a map and Static Camera key (gamehost.CameraSaved).
	SpectatorCameras []gamehost.SavedCamera `json:"spectator_cameras,omitempty"`
	// LastCustomRules are LastCustom's Workshop rules, each an encoded 40905.
	LastCustomRules    [][]byte       `json:"last_custom_rules,omitempty"`
	LastCustomWorkshop *SavedWorkshop `json:"last_custom_workshop,omitempty"`
	// The two tutorial flags of the progression record (24300 +0x78, +0x79; "prompted" and "trained" in Gibraltar's names):
	// the tutorial was offered (the player went into it) and the player finished it.
	TutorialOffered        bool `json:"tutorial_offered"`
	TutorialDone           bool `json:"tutorial_done"`
	HeroSwitchTrainingDone bool `json:"hero_switch_training_done"`
	// Career is the career profile's numbers from the matches played: by stat category (its key in decimal: 1 Quick Play, 2
	// Play vs A.I., 4 Arcade, a competitive season's (season << 16) | 3), owner GUID (a hero's, or a map's for the map's own
	// lines) and stat GUID (both as guid.Format writes them). Category 0 (All modes) is never written: the client adds the
	// categories up itself.
	Career map[string]map[string]map[string]float64 `json:"career"`
	// Older profiles saved the raw graph inputs for some ratio bests. Keep them out of the active career.
	CareerBestRatiosV3     bool                                     `json:"career_best_ratios_v3"`
	CareerLegacyBestRatios map[string]map[string]map[string]float64 `json:"career_legacy_best_ratios,omitempty"`
	// Achievements are the achievements earned, by GUID (as guid.Format writes it), with when: the Unix seconds of the lobby's
	// clock to the client (content/achievements.go). What earns them is read from the career and the level, not kept here.
	Achievements map[string]int64 `json:"achievements"`
	// Reported are the last match reports the profile took (progression.Apply), the newest last, at most ReportsKept: a
	// report taken again (the same result sent twice, a restart that sends it once more) changes nothing.
	Reported []string `json:"reported,omitempty"`
	// Endorsed are the endorsements the player received, by category GUID (as guid.Format writes it); EndorsementsGiven
	// keeps gifts whose cooldown or match can still affect another endorsement. EndorsementMatches and LastEndorsementReward track completed
	// queue games and the Unix time of the last periodic endorsement streak reward (0CA/0x168 m_streakData).
	Endorsed              map[string]int     `json:"endorsed,omitempty"`
	EndorsementsGiven     []EndorsementGiven `json:"endorsements_given,omitempty"`
	EndorsementMatches    int                `json:"endorsement_matches,omitempty"`
	LastEndorsementReward int64              `json:"last_endorsement_reward,omitempty"`

	// Skill is the hidden rating per skill key (content.SkillKey); a season never resets it.
	Skill map[string]skill.Rating `json:"skill,omitempty"`
	// Placements are this season's placement results per queue, in play order (content.PlacementWin and others).
	Placements map[string][]int `json:"placements,omitempty"`
	SeasonHigh map[string]int   `json:"season_high,omitempty"`
	// RatedSeason is the season of Ratings, Matches, Wins, Placements and SeasonHigh; 0 on an older profile.
	RatedSeason int `json:"rated_season,omitempty"`
	// TierHold is a queue's demotion protection (content.ShownTier).
	TierHold map[string]TierHold `json:"tier_hold,omitempty"`
}

// TierHold is a tier kept under its floor (Tier) and the matches in a row ended under it (Below).
type TierHold struct {
	Tier  int `json:"tier"`
	Below int `json:"below"`
}

// SettingsCode is a shared Game Settings Code: the code and the settings it imports, as an encoded 40901 of kind 2.
type SettingsCode struct {
	Code string `json:"code"`
	Data []byte `json:"data"`
	// Script is the shared room's Workshop script (a text export), which an import of the code gives the room again.
	Script string `json:"script,omitempty"`
	// Rules are the upload's Workshop rules, each an encoded 40905 (the editor's rule list, handlers.customLaunchRule).
	Rules    [][]byte       `json:"rules,omitempty"`
	Workshop *SavedWorkshop `json:"saved_workshop,omitempty"`
}

// RecentCode is a code the player played or imported, and when.
type RecentCode struct {
	Code string `json:"code"`
	Time int64  `json:"time"`
}

// CustomPreset is a saved custom game preset: the id the client chose (0 to 199), its name, and its settings as an
// encoded 40901 (nil until the upload arrived).
type CustomPreset struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
	Data []byte `json:"data"`
	// Rules are the saved settings' Workshop rules, each an encoded 40905.
	Rules    [][]byte       `json:"rules,omitempty"`
	Workshop *SavedWorkshop `json:"saved_workshop,omitempty"`
}

// SavedWorkshop binds prepared rules to the complete preset and its Workshop source.
type SavedWorkshop struct {
	Input    [2][32]byte `json:"input"`
	Prepared []byte      `json:"prepared,omitempty"`
	Digest   string      `json:"digest"`
}

// MaxSavedWorkshopBytes limits the prepared cache per preset. The source remains in the preset.
const MaxSavedWorkshopBytes = 64 << 10

func (saved *SavedWorkshop) DigestFor(header []byte, rules [][]byte) string {
	digest := sha256.New()
	sum := sha256.Sum256(header)
	digest.Write(sum[:])
	for _, rule := range rules {
		sum = sha256.Sum256(rule)
		digest.Write(sum[:])
	}
	digest.Write(saved.Input[0][:])
	digest.Write(saved.Input[1][:])
	sum = sha256.Sum256(saved.Prepared)
	digest.Write(sum[:])
	return hex.EncodeToString(digest.Sum(nil))
}

func (saved *SavedWorkshop) ValidFor(header []byte, rules [][]byte) bool {
	return saved != nil && saved.Digest == saved.DigestFor(header, rules)
}

func (saved *SavedWorkshop) dropOversizedCache(header []byte, rules [][]byte) {
	if saved == nil || len(saved.Prepared) <= MaxSavedWorkshopBytes {
		return
	}
	valid := saved.ValidFor(header, rules)
	saved.Prepared = nil
	if valid {
		saved.Digest = saved.DigestFor(header, rules)
	}
}

// Default returns a profile with every field at its default.
func Default() *Profile {
	return &Profile{
		PlayerName: "Researcher", Region: "US", GameRegion: "americas",
		Level: 100, Credits: 50000, CompPoints: 6000, LeagueTokens: 1000,
		IconGUID: guidname.UnlockDefaultIcon, NextBoxID: 1,
		LootBoxes: []catalog.Box{}, UnlockedItems: []any{},
		Friends: []string{}, FriendRequests: []string{},
		LobbyHero: "random", Events: []string{}, GreetedEvents: []int{},
		EndorsementScore: EndorsementBaseScore, Ratings: map[string]int{},
		Matches: map[string]int{}, Wins: map[string]int{},
		SMSProtect: true, SeasonsSeen: []any{}, PriorityPasses: map[string]int{},
		Loadouts: map[string]map[string]any{}, Settings: map[string]any{}, UXStates: map[string]int{},
		CustomPresets: []CustomPreset{}, SettingsCodes: []SettingsCode{},
		Stats: map[string]int{"boxes_opened": 0, "legendaries_dropped": 0, "credits_earned_from_duplicates": 0},
		// A profile saved before the flags were kept had them both set, as the server sent them.
		TutorialOffered: true, TutorialDone: true, HeroSwitchTrainingDone: true,
		CareerBestRatiosV3: true,
	}
}

// New returns a fresh profile with a new player's loot boxes.
func New() *Profile {
	p := Default()
	p.LootBoxes, p.NextBoxID = catalog.StarterBoxes(1)
	p.TutorialOffered, p.TutorialDone = false, false // a new account has not been offered or done the tutorial
	p.HeroSwitchTrainingDone = false
	return p
}

// Clone returns a deep copy of the profile, for changes that may be thrown away (a refused purchase must not touch
// the live profile).
func (p *Profile) Clone() *Profile {
	raw, err := json.Marshal(p)
	if err != nil {
		panic(err) // a profile always marshals
	}
	var out Profile
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return &out
}

// UnmarshalJSON reads a saved profile. A field the file does not have keeps its default, a field it has
// replaces the default as a whole (a saved map is not merged into the default one), and unknown keys are
// ignored, so old files still load. Numbers inside free-form values keep their exact digits.
func (p *Profile) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*p = *Default()
	p.CareerBestRatiosV3 = false
	v := reflect.ValueOf(p).Elem()
	for i := 0; i < v.NumField(); i++ {
		key := strings.Split(v.Type().Field(i).Tag.Get("json"), ",")[0]
		saved, ok := raw[key]
		if !ok {
			continue
		}
		field := reflect.New(v.Field(i).Type())
		dec := json.NewDecoder(bytes.NewReader(saved))
		dec.UseNumber()
		if err := dec.Decode(field.Interface()); err != nil {
			return fmt.Errorf("accounts: %s: %w", key, err)
		}
		v.Field(i).Set(field.Elem())
	}
	for i, item := range p.UnlockedItems {
		p.UnlockedItems[i] = sharedUnlock(item)
	}
	p.LastCustomWorkshop.dropOversizedCache(p.LastCustom, p.LastCustomRules)
	for _, preset := range p.CustomPresets {
		preset.Workshop.dropOversizedCache(preset.Data, preset.Rules)
	}
	for _, code := range p.SettingsCodes {
		code.Workshop.dropOversizedCache(code.Data, code.Rules)
	}
	if _, saved := raw["hero_switch_training_done"]; !saved {
		p.HeroSwitchTrainingDone = p.TutorialDone
	}
	if !p.CareerBestRatiosV3 {
		var migratedV2 bool
		if saved, ok := raw["career_best_ratios_v2"]; ok {
			if err := json.Unmarshal(saved, &migratedV2); err != nil {
				return fmt.Errorf("accounts: career_best_ratios_v2: %w", err)
			}
		}
		p.archiveLegacyBestRatios(migratedV2)
		p.CareerBestRatiosV3 = true
	}
	p.EndorsementScore = normalizeEndorsementScore(max(p.EndorsementScore, EndorsementBaseScore))
	return nil
}

// AddBoxes gives the player count boxes of a type, with ids never used before even if NextBoxID fell
// behind, and returns them.
func (p *Profile) AddBoxes(boxType, count int) []catalog.Box {
	highest := 0
	for _, box := range p.LootBoxes {
		highest = max(highest, box.ID)
	}
	first := max(p.NextBoxID, highest+1)
	added := make([]catalog.Box, count)
	for i := range added {
		added[i] = catalog.Box{ID: first + i, Type: boxType, Name: catalog.BoxName(boxType)}
	}
	p.LootBoxes = append(p.LootBoxes, added...)
	p.NextBoxID = first + count
	return added
}

// unlockTexts are the unlocks' texts, one of each for every profile: an account with everything holds some 6,800, and as texts of its
// own they are two objects each that every garbage collection walks.
var unlockTexts sync.Map

// sharedUnlock is an entry of UnlockedItems with its text shared; an entry that is no text stays as it is.
func sharedUnlock(item any) any {
	if _, ok := item.(string); ok {
		item, _ = unlockTexts.LoadOrStore(item, item)
	}
	return item
}

// UnlockedGUIDs returns the extra unlocks as numbers; entries that are not numbers are ignored.
func (p *Profile) UnlockedGUIDs() map[uint64]bool {
	guids := map[uint64]bool{}
	for _, item := range p.UnlockedItems {
		switch v := item.(type) {
		case string:
			if n, err := strconv.ParseUint(v, 0, 64); err == nil {
				guids[n] = true
			}
		case json.Number:
			if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
				guids[n] = true
			}
		}
	}
	return guids
}

// Save writes the profile to path atomically, so a crash never leaves half a file.
func (p *Profile) Save(path string) error {
	data, err := p.encode()
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(path, data, 0o644)
}

// encode is the profile as Save writes it.
func (p *Profile) encode() ([]byte, error) {
	p.UnlocksResetV2 = true
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func infof(l logx.Logger, format string, args ...any) {
	if l != nil {
		l.Infof(format, args...)
	}
}

func warnf(l logx.Logger, format string, args ...any) {
	if l != nil {
		l.Warnf(format, args...)
	}
}

// errUnreadable marks a profile file that cannot be read or is not a profile; a new one takes its place and the old file
// is kept.
var errUnreadable = errors.New("unreadable profile")

// rename is os.Rename; the tests replace it.
var rename = os.Rename

// maxKept is how many unreadable copies of one profile are kept; past it a profile that goes bad again is left as it is.
const maxKept = 1000

// keepUnreadable renames a profile file that cannot be read to a name beside it and returns that name. The name ends in
// ".unreadable" and a count, and an account's file name has no dot in it, so no account's file can have it; a copy kept
// earlier is never replaced.
func keepUnreadable(path string) (string, error) {
	for n := 1; n <= maxKept; n++ {
		kept := path + ".unreadable"
		if n > 1 {
			kept += "-" + strconv.Itoa(n)
		}
		if _, err := os.Lstat(kept); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return kept, rename(path, kept)
	}
	return "", fmt.Errorf("%d unreadable copies are kept already", maxKept)
}

// load reads a profile file. One saved before the unlocks-reset marker had its unlocks cleared once.
func load(path string, log logx.Logger) (*Profile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errUnreadable, err)
	}
	p := &Profile{}
	if err := json.Unmarshal(raw, p); err != nil {
		return nil, fmt.Errorf("%w: %v", errUnreadable, err)
	}
	if !p.UnlocksResetV2 {
		p.UnlockedItems = []any{}
		if err := p.Save(path); err != nil {
			return nil, err
		}
	}
	held := holdBalances(p)
	infof(log, "%s%s", loadedNote(p, path), held)
	return p, nil
}

// loadedNote is the line load logs for a profile it read from path.
func loadedNote(p *Profile, path string) string {
	return fmt.Sprintf("Loaded profile '%s' from %s (level %d, boxes %d, credits %d, unlocks %d, events %v)",
		p.PlayerName, filepath.Base(path), p.Level, len(p.LootBoxes), p.Credits, len(p.UnlockedItems), p.Events)
}

// createdNote is the line LoadOrCreate logs for a new profile it made at path.
func createdNote(p *Profile, path string) string {
	return fmt.Sprintf("Created a new profile with %d loot boxes in %s", len(p.LootBoxes), filepath.Base(path))
}

// LoadOrCreate loads a profile, or creates and saves a fresh one when the file is missing or unreadable. An unreadable file
// is kept beside the new one, and a file that cannot be kept is not replaced.
func LoadOrCreate(path string, log logx.Logger) (*Profile, error) {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		p, err := load(path, log)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, errUnreadable) {
			return nil, err
		}
		kept, keepErr := keepUnreadable(path)
		if keepErr != nil {
			return nil, fmt.Errorf("the profile %s cannot be read (%v) and cannot be set aside, so it is left as it is: %w", filepath.Base(path), err, keepErr)
		}
		warnf(log, "Could not read %s (%v): it is kept as %s, and a new profile is created", path, err, filepath.Base(kept))
	}
	p := New()
	if err := p.Save(path); err != nil {
		return nil, err
	}
	infof(log, "%s", createdNote(p, path))
	return p, nil
}

// ChangeUnlocks gives the items, or takes them back when revoke is set, and rewrites the unlock list sorted. It
// returns the items that were not owned before a grant, and how many unlocks the profile holds now.
func (p *Profile) ChangeUnlocks(guids []uint64, revoke bool) (granted []uint64, total int) {
	owned := p.UnlockedGUIDs()
	granted = []uint64{}
	for _, id := range guids {
		if !revoke && !owned[id] {
			granted = append(granted, id)
		}
	}
	for _, id := range guids {
		if revoke {
			delete(owned, id)
		} else {
			owned[id] = true
		}
	}
	sorted := make([]uint64, 0, len(owned))
	for id := range owned {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	p.UnlockedItems = make([]any, len(sorted))
	for i, id := range sorted {
		p.UnlockedItems[i] = sharedUnlock(guid.Format(id))
	}
	return granted, len(owned)
}

// CareerLine is a hero's numbers in one career category: stat GUID text (as guid.Format writes it) to value.
type CareerLine map[string]float64

// CareerLine is the hero's line of a career category, made when the profile has none yet.
func (p *Profile) CareerLine(category, hero uint64) CareerLine {
	if p.Career == nil {
		p.Career = map[string]map[string]map[string]float64{}
	}
	key := strconv.FormatUint(category, 10)
	heroes := p.Career[key]
	if heroes == nil {
		heroes = map[string]map[string]float64{}
		p.Career[key] = heroes
	}
	h := guidText(hero)
	if heroes[h] == nil {
		heroes[h] = map[string]float64{}
	}
	return heroes[h]
}

// usable is a match's value the line may take: above 0 and finite (an infinite one would make the profile unwritable,
// json.Marshal refuses it).
func usable(value float64) bool { return value > 0 && !math.IsInf(value, 1) }

// Add adds a match's value of a lifetime counter to the line; a value of 0 or less, or not finite, changes nothing.
func (l CareerLine) Add(stat uint64, value float64) {
	if usable(value) {
		l[guidText(stat)] += value
	}
}

// Max keeps the higher of the line's best and a match's (a best of one life, one game or one run).
func (l CareerLine) Max(stat uint64, value float64) {
	if s := guidText(stat); usable(value) && value > l[s] {
		l[s] = value
	}
}

// Min keeps the lower of the line's lowest and a match's; 0 is no value, on either side.
func (l CareerLine) Min(stat uint64, value float64) {
	if s := guidText(stat); usable(value) && (l[s] == 0 || value < l[s]) {
		l[s] = value
	}
}

// archiveLegacyBestRatios preserves raw TrackStat inputs that cannot give historical match ratios.
func (p *Profile) archiveLegacyBestRatios(migratedV2 bool) {
	const secondaryBeamAccuracyBest = 0x08600000000005B6
	for category, heroes := range p.Career {
		for hero, line := range heroes {
			for key, value := range line {
				stat, _ := guid.Parse(key)
				// V2 omitted the beam stat. A value within the ratio range may be a valid V2 result.
				if migratedV2 && (stat != secondaryBeamAccuracyBest || value <= 1) {
					continue
				}
				switch stat {
				case 0x0860000000000377, 0x0860000000000378, 0x0860000000000379, 0x086000000000037A,
					0x0860000000000415, secondaryBeamAccuracyBest, 0x0860000000000696:
					if p.CareerLegacyBestRatios == nil {
						p.CareerLegacyBestRatios = map[string]map[string]map[string]float64{}
					}
					archived := p.CareerLegacyBestRatios[category]
					if archived == nil {
						archived = map[string]map[string]float64{}
						p.CareerLegacyBestRatios[category] = archived
					}
					if archived[hero] == nil {
						archived[hero] = map[string]float64{}
					}
					archived[hero][key] = value
					delete(line, key)
				}
			}
		}
	}
}

// EachCareer calls fn with every value of the career, each key read once; a key that is not a number or a GUID is skipped.
func (p *Profile) EachCareer(fn func(category, hero, stat uint64, value float64)) {
	p.eachCareer(nil, fn)
}

// EachCareerIn calls fn with the values of one career category.
func (p *Profile) EachCareerIn(category uint64, fn func(hero, stat uint64, value float64)) {
	p.eachCareer(&category, func(_, hero, stat uint64, value float64) {
		fn(hero, stat, value)
	})
}

func (p *Profile) eachCareer(only *uint64, fn func(category, hero, stat uint64, value float64)) {
	for key, heroes := range p.Career {
		category, err := strconv.ParseUint(key, 10, 64)
		if err != nil || only != nil && category != *only {
			continue
		}
		for h, stats := range heroes {
			hero, err := guid.Parse(h)
			if err != nil {
				continue
			}
			for s, value := range stats {
				if stat, err := guid.Parse(s); err == nil {
					fn(category, hero, stat, value)
				}
			}
		}
	}
}

// guidText is guid.Format without fmt: the career writes one a stat of every hero played at each match result.
func guidText(id uint64) string {
	const digits = "0123456789ABCDEF"
	var b [18]byte
	b[0], b[1] = '0', 'x'
	for i := len(b) - 1; i >= 2; i-- {
		b[i] = digits[id&0xF]
		id >>= 4
	}
	return string(b[:])
}
