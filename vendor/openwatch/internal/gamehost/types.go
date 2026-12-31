// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package gamehost is the interface between the lobby and the game server, and the only thing the two
// share. The lobby depends on GameHost and never on the game server's own types; the game server
// implements it. Everything that crosses is plain data: ids, numbers, strings and opaque JSON. No live
// player or match objects, no callbacks, no shared locks.
package gamehost

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MatchID names a match. It is two 63-bit numbers; always decode them as integers, never as float64.
type MatchID [2]int64

// Label is the short name used in logs and messages, such as "match 04F2".
func (m MatchID) Label() string { return fmt.Sprintf("match %04X", uint64(m[0])&0xFFFF) }

// Key is a 32-byte session key. In JSON it is a hex string.
type Key [32]byte

// MarshalText writes the key as hex.
func (k Key) MarshalText() ([]byte, error) { return []byte(hex.EncodeToString(k[:])), nil }

// UnmarshalText reads a key written by MarshalText.
func (k *Key) UnmarshalText(text []byte) error {
	b, err := hex.DecodeString(string(text))
	if err != nil {
		return err
	}
	if len(b) != len(k) {
		return fmt.Errorf("gamehost: a key is %d bytes, got %d", len(k), len(b))
	}
	copy(k[:], b)
	return nil
}

// MapSpec says which map and mode a match is on. The game server rebuilds the rest (spawns, props) from its
// own data.
type MapSpec struct {
	MapGUID    uint64 `json:"map_guid"`
	ModeGUID   uint64 `json:"mode_guid"`
	ModeName   string `json:"mode_name"`
	FreeForAll bool   `json:"free_for_all"`
	TeamSizes  [2]int `json:"team_sizes"`
	Practice   bool   `json:"practice"` // the Practice Range
	// Priority: an admin asked for the match with .map. A full server cancels other matches to make room for it.
	Priority bool `json:"priority,omitempty"`
	// RulesCard sets the premade rules of an unqueued match.
	RulesCard uint64 `json:"rules_card,omitempty"`
	// PremadeRuleset is the ruleset selected for a custom match.
	PremadeRuleset uint64 `json:"premade_ruleset,omitempty"`
	// Loose is a map loaded by the .map command in a mode the data can't host properly (catalog.GameMaps.Loose).
	Loose bool `json:"loose,omitempty"`
	// AI are the teams the match's queue card gives to the AI (data/game_queue_ai_174.json): no player takes a seat of such a team,
	// and the match fills it with bots of the card's level. Fill is a bot on every seat still empty when the match starts
	// (the card's FillBots setting).
	AI   []AITeam `json:"ai,omitempty"`
	Fill bool     `json:"fill,omitempty"`
	// Roles are the seats of each hero role ("Tank", "Damage", "Support") in a team of the fill's bots (matchmaker.RoleMix); empty:
	// the bots take any role.
	Roles map[string]int `json:"roles,omitempty"`
	// Custom is a custom game room's match: assemble waits for both teams or Start Game Mode.
	Custom bool `json:"custom"`
	// Owner is a custom game's owner when it starts (the room's): the one player who may pause its match.
	Owner uint64 `json:"owner,omitempty"`
	// PauseOnDisconnect is a custom game's lobby setting Pause Game on Player Disconnect (CGTeamRules.pauseOnDisconnect):
	// a player whose game drops pauses the match.
	PauseOnDisconnect bool `json:"pause_on_disconnect,omitempty"`
	// MinimumLatencyNS is a custom game's lobby setting Minimum Latency (CGOptions.minimumLatencyNS): the round trip,
	// in nanoseconds, the game server makes every game's at least.
	MinimumLatencyNS int64 `json:"minimum_latency_ns,omitempty"`
	// HeroSettings are a custom game's hero settings, per team (0 and 1).
	HeroSettings [2]TeamSettings `json:"hero_settings"`
	// ModeRules are a custom game's mode settings (its mode entry's +0xD8), entries of the same form as HeroSetting:
	// the mode graph and the map's objects read them (Game Mode Start, Spawn Health Packs, ...).
	ModeRules []HeroSetting `json:"mode_rules,omitempty"`
	// CustomAI are a custom game's AI players (Add AI): heroes the game server plays.
	CustomAI []AISpec `json:"custom_ai,omitempty"`
	// Workshop is the legacy wire field. The match requires prepared rules in WorkshopNative.
	Workshop string `json:"workshop,omitempty"`
	// WorkshopNative is a complete Workshop upload or a program prepared on import.
	WorkshopNative json.RawMessage `json:"workshop_native,omitempty"`
}

// AISpec is a custom game's AI player: a hero the game server plays on a team, at a difficulty.
type AISpec struct {
	// ID is the room's id of the AI player (its row), which SetAI knows it by.
	ID         uint64 `json:"id"`
	Hero       uint64 `json:"hero"`
	Team       int    `json:"team"`       // 0 or 1
	Difficulty int    `json:"difficulty"` // 1 Easy, 2 Medium, 3 Hard (the room's 24003 +0xC)
}

// HeroSetting is one value of a custom game's hero settings, as the client's settings entry carries it:
// the setting's identifier index (0x0D80000000000000 | ID, also the body's entity variable that holds it),
// its kind and its 32 bits.
type HeroSetting struct {
	ID   uint16      `json:"id"`
	Kind SettingKind `json:"kind"`
	Bits uint32      `json:"bits"`
}

// SettingKind is how a HeroSetting's bits read; the values are the client's (entry +0x6).
type SettingKind uint8

// The kinds of a setting.
const (
	SettingBool  SettingKind = 0
	SettingInt   SettingKind = 1
	SettingFloat SettingKind = 2 // float32 bits
	SettingEnum  SettingKind = 3 // the low 32 bits of a 01C identifier
)

// TeamSettings are one team's hero settings: those for every hero (team +0x18), then those for one hero (team +0x0),
// which win.
type TeamSettings struct {
	General []HeroSetting            `json:"general,omitempty"`
	Heroes  map[uint64][]HeroSetting `json:"heroes,omitempty"`
	// Roster is the team's hero roster (team +0x48, hero GUIDs): with RosterEnabled (+0x62) the heroes the team may
	// play, else the heroes it may not. INFERRED from the client's check of a game setup: a team with +0x62
	// set must list a hero its mode allows, one without it may list none.
	Roster        []uint64 `json:"roster,omitempty"`
	RosterEnabled bool     `json:"roster_enabled,omitempty"`
}

// Allows reports whether the roster lets the team play the hero.
func (t TeamSettings) Allows(hero uint64) bool {
	return slices.Contains(t.Roster, hero) == t.RosterEnabled
}

// SpectatorTeam is the team of a custom game's spectator (PlayerSpec.Team): in the match with no team and no hero.
const SpectatorTeam = -1

// AITeam is a team of the AI (0 the first team, 1 the second) and the difficulty level of the card that gave it (1 to 3).
type AITeam struct {
	Team  int `json:"team"`
	Level int `json:"level"`
}

// Skin is the look a player has equipped for a hero.
type Skin struct {
	Theme  int  `json:"theme"`
	Golden bool `json:"golden"`
}

// Cosmetics are the sprays, emotes and voice lines a player has equipped for a hero, in the lobby's order: position i is
// the wheel's slot i (up, right, down, left; unverified).
type Cosmetics struct {
	Sprays     []uint64 `json:"sprays,omitempty"`
	Emotes     []uint64 `json:"emotes,omitempty"`
	VoiceLines []uint64 `json:"voice_lines,omitempty"`
}

// Rank is a player's competitive standing, shown on the loading screen.
type Rank struct {
	Rating int `json:"rating"`
	Place  int `json:"place"`
	Tier   int `json:"tier"`
}

// PlayerSpec is one player of a match as the lobby knows them.
type PlayerSpec struct {
	Account    uint64 `json:"account"`
	Name       string `json:"name"`
	Hero       uint64 `json:"hero"` // hero GUID; 0: the default hero
	Team       int    `json:"team"`
	Tournament bool   `json:"tournament"`
	Role       int    `json:"role"`
	Rank       *Rank  `json:"rank,omitempty"`
	// Admin: the account is an admin. A match it is in is never cancelled to make room for another admin's.
	Admin bool `json:"admin,omitempty"`
	// Card is the player's card as the lobby shows it, a JAM value the game server forwards to the
	// players' loading screens. It is opaque here, kept as JSON so large numbers survive.
	Card json.RawMessage `json:"card,omitempty"`
	// OwnTag is the BattleTag on the card the player's own game gets, an admin's in GM mode; empty: the card's.
	OwnTag string `json:"own_tag,omitempty"`
	// Skins holds the equipped skin of every hero, so the game server never asks the lobby while a match
	// runs. A hero that is missing has no skin.
	Skins map[uint64]Skin `json:"skins,omitempty"`
	// Cosmetics holds the equipped sprays, emotes and voice lines of every hero, the same way. A hero that is missing
	// has none.
	Cosmetics map[uint64]Cosmetics `json:"cosmetics,omitempty"`
	// Intros is the highlight intro (an STUUnlock_POTGAnimation GUID) the player wears on each hero, the hero's default
	// when none is chosen: the Play of the Game candidate names it (25012 +0x38, which the client's preload
	// resolves and IsA-tests against STUUnlock_POTGAnimation, token 0x2e0f3c8, before it loads the animation at +0xF8).
	Intros map[uint64]uint64 `json:"intros,omitempty"`
	// Side is the side the account's profile asks for. Once the mode has said which team attacks, the player goes to that side's
	// team unless it is full. "": the player stays on Team.
	Side Side `json:"side,omitempty"`
	// Settings are the account's persisted client settings (profile 20802 +0x130, saved by 22204) by key: (group asset
	// index << 16) | 0x0D8 identifier index -> value (content.SavedValues). The hero controls among them start the
	// player's bodies' control variables. nil: every control at its default.
	Settings map[uint32]uint64 `json:"settings,omitempty"`
	// Cameras are the cameras the account saved as a spectator (CameraSaved), of every map: the match gives its client those
	// of its map (20312) and flies its Static Camera keys to them.
	Cameras []SavedCamera `json:"cameras,omitempty"`
	// Untrained: the account has not completed the Practice Range's hero switch training.
	Untrained bool `json:"untrained,omitempty"`
	// Career is the player's career in the category the match counts in (content.CareerMessages.CareerCategory), as it stood
	// before the match: by owner (each hero's GUID, and the all-heroes 0x02E00000FFFFFFFF when the profile has it) then stored
	// stat GUID, as the profile keeps it. The end summary's career averages are made from it. nil: the match counts in no
	// category, or the player has nothing in it.
	Career map[uint64]map[uint64]float64 `json:"career,omitempty"`
}

// Side is what a player asks to play in a mode where one team attacks. No team number stands for a side: the running mode's own
// entity says which team attacks.
type Side string

const (
	SideNone   Side = ""
	SideAttack Side = "attack"
	SideDefend Side = "defend"
)

// ParseSide reads attack, defend or none, in any letter case; false for any other text.
func ParseSide(text string) (Side, bool) {
	side := Side(strings.ToLower(strings.TrimSpace(text)))
	if side == SideAttack || side == SideDefend {
		return side, true
	}
	return SideNone, side == "none"
}

// SideChoice is what ChooseSide came to.
type SideChoice struct {
	Team    int  `json:"team"`              // the team that plays the side, from 1
	Moved   bool `json:"moved"`             // false: the player was on it already
	Pending bool `json:"pending,omitempty"` // the mode has named no sides yet; the player is moved when it does
}

// Handoff is what the lobby puts in a player's "go to the game server" message (20600).
type Handoff struct {
	Conn   uint64  `json:"conn"`
	KeyIn  Key     `json:"key_in"`  // the client encrypts with it
	KeyOut Key     `json:"key_out"` // the server encrypts with it
	Match  MatchID `json:"match"`
}

// RoomInfo is a match that still has free places, as the matchmaker sees it.
type RoomInfo struct {
	Match    MatchID       `json:"match"`
	MapName  string        `json:"map_name"`
	MapGUID  uint64        `json:"map_guid,omitempty"` // the map's GUID (as 20300 +0x4A8); 0: the host does not say
	Waiting  bool          `json:"waiting"`            // still waiting for its players
	Free     []int         `json:"free"`               // free places per team (one entry for free for all)
	Roles    []map[int]int `json:"roles"`              // per team: role queue role to players playing it
	Accounts [][]uint64    `json:"accounts,omitempty"` // per team: the accounts playing on it (the matchmaker's avoids)
	Started  float64       `json:"started"`            // Unix seconds
}

// PlayerInfo is a player in a match they have not left.
type PlayerInfo struct {
	Account uint64  `json:"account"`
	Name    string  `json:"name"`
	Match   MatchID `json:"match"`
	// Waiting: the match is a queue card's, and the player's game has not connected to it yet.
	Waiting bool `json:"waiting,omitempty"`
}

// LineupEntry is one player still in a match, for the lobby's loading screen roster.
type LineupEntry struct {
	Account uint64          `json:"account"`
	Team    int             `json:"team"`
	Role    int             `json:"role"`
	Card    json.RawMessage `json:"card,omitempty"`
}

// HostInfo is where games are sent to for a match.
type HostInfo struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// MatchSnapshot is a match for the dashboard.
type MatchSnapshot struct {
	Label string  `json:"id"`
	Match MatchID `json:"match"`
	Card  uint64  `json:"card"` // the queue card the match is for; 0: none
	Map   string  `json:"map"`
	Mode  string  `json:"mode"`
	Ended bool    `json:"ended"`
	// Over: the mode graph has ended the match (the game over); its end sequence may still play with the players in it.
	Over    bool             `json:"over,omitempty"`
	Started float64          `json:"started"` // Unix seconds
	Players []SnapshotPlayer `json:"players"`
	// Bots are the hero bots that players asked for; Players does not have them.
	Bots []SnapshotBot `json:"bots"`
	// MapGUID and ModeGUID are the map and the mode by id; 0: not known.
	MapGUID  uint64 `json:"map_guid,omitempty"`
	ModeGUID uint64 `json:"mode_guid,omitempty"`
	Tick     int    `json:"tick,omitempty"` // the command frame now
	// Bodies are the bodies that have a place.
	Bodies []SnapshotBody `json:"bodies,omitempty"`
}

// The kinds of a SnapshotBody.
const (
	BodyPlayer = "player"
	BodyBot    = "bot"    // a training bot too
	BodyPet    = "pet"    // what a hero made: a deployable or a summon
	BodyObject = "object" // of the map: a door, a platform, the payload
)

// SnapshotBody is one body of a match, for the map view and test tools.
type SnapshotBody struct {
	Entity  uint32 `json:"entity"`
	Kind    string `json:"kind"`
	Account uint64 `json:"account,omitempty"` // a player's
	Name    string `json:"name,omitempty"`
	Team    int    `json:"team"`           // from 0; -1: none
	Hero    uint64 `json:"hero,omitempty"` // the hero's GUID
	// Position is in metres in the game's world frame (y up); Yaw is degrees about +Y, Pitch a player's view pitch in degrees.
	Position [3]float64 `json:"position"`
	Yaw      float64    `json:"yaw"`
	Pitch    float64    `json:"pitch,omitempty"`
	Alive    bool       `json:"alive"`
	// Health is what its pools hold now (health, armour and shields), for a body combat keeps them for; nil: none kept. Test
	// tools read it to tell a hit that landed from one that did not.
	Health *float64 `json:"health,omitempty"`
	// Route is how far along its route a routed object (a cart, a lift) is, in metres, and Ahead the route's unit tangent there
	// (zero where it stands still on the curve); Routed says the two are set. Test tools place and aim relative to the cart with them.
	Routed bool       `json:"routed,omitempty"`
	Route  float64    `json:"route,omitempty"`
	Ahead  [3]float64 `json:"ahead,omitempty"`
}

// SnapshotBot is one hero bot in a MatchSnapshot.
type SnapshotBot struct {
	Owner  uint64 `json:"owner"` // the account that asked for it
	Name   string `json:"name"`
	Hero   string `json:"hero"`
	Team   int    `json:"team"`   // 1-based
	Entity uint32 `json:"entity"` // its body now; each new body is another entity
}

// SnapshotPlayer is one player in a MatchSnapshot.
type SnapshotPlayer struct {
	Account uint64 `json:"account"`
	Name    string `json:"name"`
	Hero    string `json:"hero"`
	Team    int    `json:"team"`  // 1-based
	State   string `json:"state"` // "playing", "loading" or "waiting"
}

// MaxBots is the most admin test bots a match holds at once (every account's together; fillers, mission units and dummies
// are not counted). Eight: Antipode (Moira, 0x1007 n60) needs seven bodies other than hers in one beam, and the eighth
// leaves a second tester one bot of their own; with two testers that is ten of a match's twelve places. The bots take the
// slots from 100 on (match.botSlotFirst), so a player's slot is never one of theirs.
const MaxBots = 8

// Ultimate is a hero's ultimate charge after a test command set it, in the points of its cost.
type Ultimate struct {
	Hero   string  `json:"hero"`
	Charge float64 `json:"charge"`
	Cost   float64 `json:"cost"`
}

// Health is what a heal test command left the account's hero with: its pools (health, armour and shields together) and their
// maximum, and what the heal gave.
type Health struct {
	Hero  string  `json:"hero"`
	Total float64 `json:"total"`
	Most  float64 `json:"most"`
	Given float64 `json:"given"`
}

// Boost is an effect a test command keeps on a player's hero.
type Boost string

const (
	BoostNano        Boost = "nano"        // Ana's Nano Boost
	BoostDamage      Boost = "dmgboost"    // Mercy's damage boost
	BoostSupercharge Boost = "supercharge" // Orisa's Supercharger
	BoostLamp        Boost = "lamp"        // shots as through Baptiste's Amplification Matrix
	BoostNoCooldown  Boost = "nocd"        // no ability cools down
	BoostUltimate    Boost = "infult"      // the ultimate does not run out
	BoostAmmo        Boost = "infammo"     // the weapon uses no ammunition
)

// Boosts are the boosts, in the order a body gets them.
var Boosts = []Boost{BoostNano, BoostDamage, BoostSupercharge, BoostLamp, BoostNoCooldown, BoostUltimate, BoostAmmo}

// Boosted is whose boost a test command switched, and whether it is on now.
type Boosted struct {
	Player string `json:"player"`
	On     bool   `json:"on"`
}

// Cooldowns is what a cooldown test command cleared on the account's hero: the logical buttons of the abilities whose cooldown
// was running (none when nothing was cooling).
type Cooldowns struct {
	Hero    string `json:"hero"`
	Cleared []int  `json:"cleared"`
}

// ParseAbilityButton reads a cooldown test command's button: "" or "all" (0, every ability), "lmb" or "fire" (logical button
// 20), "rmb" (29), "shift" or "ability1" (35), "e" or "ability2" (36), "q" or "ultimate" (37), or a logical button number
// (hex with 0x, or decimal).
func ParseAbilityButton(text string) (int, error) {
	switch t := strings.ToLower(strings.TrimSpace(text)); t {
	case "", "all":
		return 0, nil
	case "lmb", "fire":
		return 20, nil
	case "rmb":
		return 29, nil
	case "shift", "ability1":
		return 35, nil
	case "e", "ability2":
		return 36, nil
	case "q", "ult", "ultimate":
		return 37, nil
	default:
		n, err := strconv.ParseUint(t, 0, 16)
		if err != nil || n == 0 {
			return 0, fmt.Errorf("button is %q, not all, lmb, rmb, shift, e, q or a logical button number", text)
		}
		return int(n), nil
	}
}

// FaceAim is what a facing test command turns the account's view to: Yaw and Pitch in degrees (yaw 0 is +Z and 90 is +X,
// atan2(dx, dz), as the bot press's face; pitch up is positive, held to 89 either way), or, with At, the point the eyes look at.
type FaceAim struct {
	Yaw, Pitch float64
	At         *[3]float64
}

// Facing is what a facing test command sent: the angles in degrees (Yaw -180..180, Pitch up positive) and in the command's
// units (1/65536 turn; the command's pitch is positive down), and the body whose view it turns.
type Facing struct {
	Hero       string  `json:"hero"`
	Entity     uint32  `json:"entity"`
	Yaw        float64 `json:"yaw"`
	Pitch      float64 `json:"pitch"`
	YawUnits   int     `json:"yaw_units"`
	PitchUnits int     `json:"pitch_units"`
}

// MaxPhaseSeconds is the most SetRemainingTime takes: an hour.
const MaxPhaseSeconds = 3600

// ModeState is a lesson jump a test command made: a state of a graph the game mode entity runs (Graph, Node its position) begun,
// the states before it ended (Ended) and the actions they would have run on the way run (Ran), by node position.
type ModeState struct {
	Graph int   `json:"graph"`
	Node  int   `json:"node"`
	Ended []int `json:"ended"`
	Ran   []int `json:"ran"`
	// Var is the mode variable a pass played on to its next value (mode-pass): its id and its value before and after.
	Var *ModeVar `json:"var,omitempty"`
}

// ModeVar is a variable of the game mode entity after a test command wrote it: its id and its value before and after.
type ModeVar struct {
	ID  int `json:"id"`
	Was any `json:"was"`
	Now any `json:"now"`
}

// PhaseTime is what the running phase has left after a test command set it. The players' round timer follows it.
type PhaseTime struct {
	Seconds float64 `json:"seconds"`
}

// PhaseOptions narrow SetRemainingTime: Assemble sets the timer only while the phase is the assemble one (the mode's graph
// holds its assemble message), so a cut meant for the assemble countdown never shortens a round or the match.
type PhaseOptions struct {
	Assemble bool
}

// GameEnd is how a test command ends a match for the team of the player who asks (EndGame).
type GameEnd string

const (
	GameVictory GameEnd = "victory"
	GameDefeat  GameEnd = "defeat"
	GameDraw    GameEnd = "draw"
)

// ParseGameEnd reads "victory", "defeat" or "draw" (any case); an empty text is a draw. False for anything else.
func ParseGameEnd(text string) (GameEnd, bool) {
	switch end := GameEnd(strings.ToLower(text)); end {
	case "":
		return GameDraw, true
	case GameVictory, GameDefeat, GameDraw:
		return end, true
	}
	return "", false
}

// Bot is a bot a test command put in a match.
type Bot struct {
	Entity   uint32     `json:"entity"` // its controller entity; it names the bot when hero names repeat
	Name     string     `json:"name"`
	Hero     string     `json:"hero"`
	Team     int        `json:"team"` // 1-based, as in SnapshotPlayer
	Match    MatchID    `json:"match"`
	Position [3]float64 `json:"position"` // where it stands, in the map's metres
}

// Difficulty is a mission's difficulty, by which an NPC has its stats: 1 Normal to 4 Legendary; 0: none asked for.
type Difficulty int

var difficulties = [...]string{"Normal", "Hard", "Expert", "Legendary"}

// ParseDifficulty reads a difficulty's name (any case); false for anything else.
func ParseDifficulty(text string) (Difficulty, bool) {
	for i, name := range difficulties {
		if strings.EqualFold(text, name) {
			return Difficulty(i + 1), true
		}
	}
	return 0, false
}

func (d Difficulty) String() string {
	if d < 1 || int(d) > len(difficulties) {
		return ""
	}
	return difficulties[d-1]
}

// BotTeam is a bot's team relative to the player who asks for it. The zero value is the team .bot always made: the other.
type BotTeam int

const (
	BotEnemy BotTeam = iota
	BotSelf
)

// BotOptions are what a request for a bot adds to its hero: its team, and whether the player steers it from the start.
type BotOptions struct {
	Team   BotTeam
	Puppet bool
	// Passive: the bot gets no AI controller: it stands where it was put and neither walks nor fires (a target for a test).
	Passive bool
	// Place puts the bot at a chosen spot instead of the first free one ahead of the player (a test row's layout): At (its
	// feet, metres) when set, else Ahead metres along the player's facing and Right metres to its right. The spot is put on
	// the floor below it; the bot faces the player.
	Place *BotPlace
	// Follow: the bot walks after the player who asked for it, to followArrive metres of them (inside the reach of a revive),
	// whenever its AI asks for no move of its own; it still fights what it engages and comes back (a test row's escort).
	Follow bool
	// Pocket: the bot is the player's bodyguard: an ally that follows the player and plays as the best AI players do. A support
	// heals the player first.
	Pocket bool
	// Ally: the bot plays for the player as a bodyguard does, but goes its own way: to the mode's objective and to the foes. A support
	// heals its team first.
	Ally bool
	// Difficulty is the one an NPC bot has its stats of, in any match.
	Difficulty Difficulty `json:",omitempty"`
}

// BotPlace is a chosen spot for a bot (BotOptions.Place).
type BotPlace struct {
	At           *[3]float64
	Ahead, Right float64
}

// Puppeting is the result of taking or giving back the control of a hero bot: Active says the player steers Bot now.
type Puppeting struct {
	Active bool
	Bot    Bot
}

// Event is something the game server tells the lobby: one of Joined, TeamChanged, Left, Cancelled, Finished, Result, Progress,
// ReplaySaved and CameraSaved.
type Event interface{ isEvent() }

// Joined is sent once per seat when the player's game connects.
type Joined struct {
	Account uint64  `json:"account"`
	Name    string  `json:"name"`
	Match   MatchID `json:"match"`
	Ranked  bool    `json:"ranked"`
	Card    uint64  `json:"card"`             // the queue card the match is for; 0: none
	Map     uint64  `json:"map,omitempty"`    // the active map GUID
	Mode    uint64  `json:"mode,omitempty"`   // the active game mode GUID
	Custom  bool    `json:"custom,omitempty"` // the game is hosted by a custom room
	Team    int     `json:"team"`             // the team the match has the player on now (SpectatorTeam: none)
}

// TeamChanged is sent each time a match sets the team of one of its players: when it seats the player and at every
// change after (a side the mode applies, a team command, a custom room's move, a restart in place). The game server is
// the authority on teams: the lobby's team chat and team voice go by these. A change not yet sent is replaced by a later
// one of the same player, so the lobby gets the latest team, in order with the player's other events.
type TeamChanged struct {
	Account uint64  `json:"account"`
	Match   MatchID `json:"match"`
	Team    int     `json:"team"` // SpectatorTeam: on no team
}

// Left is sent when a seat in the match is vacated.
type Left struct {
	Account uint64  `json:"account"`
	Name    string  `json:"name"`
	Match   MatchID `json:"match"`
	Ranked  bool    `json:"ranked"`
	Card    uint64  `json:"card"`
	// Team and Role are the player's in the match, for a rejoin.
	Team int `json:"team"`
	Role int `json:"role"`
	// Dropped: the player's game dropped (its link closed or went silent) while it played, or the match booted it for
	// inactivity from a ranked match (for a rejoin); not sent home otherwise and not leaving.
	Dropped bool `json:"dropped"`
	// Cancelled: the match was cancelled (CancelMatch, an admin's match that got its room, a ranked match a player left at its start, or
	// one a team left empty) and this player sent home, or the player left a ranked match whose other team was gone: no leave and no
	// rating for it.
	Cancelled bool `json:"cancelled,omitempty"`
	// NoShow: the player's game never connected in the time the game server keeps its seat.
	NoShow bool `json:"no_show,omitempty"`
	// Conn is the Handoff.Conn of the seat, as a player whose game went silent may have another in the match by now; 0 when it is not known.
	Conn uint64 `json:"conn,omitempty"`
}

// Cancelled is sent once when CancelMatch cancelled a match, or CreateMatch did for an admin's, before the Left of the players
// it sends home. It ends the match's rejoins with no leave.
type Cancelled struct {
	Match    MatchID  `json:"match"`
	Cheater  uint64   `json:"cheater"`  // 0: none, the match made room for an admin's (MapSpec.Priority)
	Accounts []uint64 `json:"accounts"` // the players still in it
}

// Finished tells the lobby when a custom game's end sequence is over or when a competitive match closes rejoin.
type Finished struct {
	Match         MatchID `json:"match"`
	RejoinsClosed bool    `json:"rejoins_closed,omitempty"`
}

func (Joined) isEvent() {}

// SavedCamera is a camera a spectator saved (21620, match.SaveCamera): on the map Map (its GUID) at the Static Camera key
// Index (0 for Static Camera 1), standing at Position and looking by Yaw and Pitch (the wire's s16 units, 65536 a turn)
// with the field of view FOV in degrees.
type SavedCamera struct {
	Map      uint64     `json:"map"`
	Index    int        `json:"index"`
	Position [3]float64 `json:"position"`
	Yaw      int        `json:"yaw"`
	Pitch    int        `json:"pitch"`
	FOV      float64    `json:"fov"`
}

// CameraSaved is sent each time a spectator saves a camera: the lobby keeps it in the account's profile in place of the one
// of the same map and key, and the account's next match on that map has it (PlayerSpec.Cameras). INFERRED that the original
// servers kept them past the match: the client's entries (20312) carry the map as their key, which one match's would not need.
type CameraSaved struct {
	Account uint64      `json:"account"`
	Match   MatchID     `json:"match"`
	Camera  SavedCamera `json:"camera"`
}

func (CameraSaved) isEvent() {}

// Result is sent once per player per match whose mode graph ended it (the game over), while the end sequence plays: the lobby
// pays the match's experience and sends the progression rows (24304) before the summary step draws them.
type Result struct {
	Account uint64  `json:"account"`
	Match   MatchID `json:"match"`
	Team    int     `json:"team,omitempty"` // 1-based, 0 for no team, -1 for a spectator
	// Outcome: 0 a loss, 1 a win, 2 a draw (accounts.Outcome).
	Outcome int     `json:"outcome"`
	Played  float64 `json:"played"` // seconds played after loading the map
	// Tutorial: the match was the Tutorial and its graph has finished it: the player has done the Tutorial. Such a result has no
	// outcome: no experience, no match in the leave history (user decision 2026-11-03).
	Tutorial bool `json:"tutorial,omitempty"`
	// Ranked: the match was on a competitive card; VersusAI: its card gave a team to the AI (a Play vs AI card); Card: the queue
	// card the match was for (0: none, a custom game or the Practice Range); Map: the map's GUID (0x080...). The lobby files the
	// career by them: its category (Quick Play, Arcade, Play vs A.I., the season) and the map's own lines.
	Ranked   bool   `json:"ranked,omitempty"`
	VersusAI bool   `json:"versus_ai,omitempty"`
	Card     uint64 `json:"card,omitempty"`
	Map      uint64 `json:"map,omitempty"`
	// RulesCard is the card whose rules a match without a card plays (MapSpec.RulesCard: a While You Wait room); 0: none.
	RulesCard uint64 `json:"rules_card,omitempty"`
	// Left: the player left before the game over (not dropped: a dropped player may rejoin). Such a result carries only the
	// career numbers up to the leave, the game played and no win; it pays no experience.
	Left bool `json:"left,omitempty"`
	// NoXP is a completed result whose combat inactivity rule withheld experience.
	NoXP bool `json:"no_xp,omitempty"`
	// Heroes are the player's career numbers per hero played, in the order first played.
	Heroes []HeroResult `json:"heroes,omitempty"`
}

// Progress is sent when the Practice Range's guide ends or when a queue match graph names an achievement's
// statescript criterion for a player (a Criteria action whose identifier is an STUCriteria_Statescript's, its target the
// player's body, own entity or made entity): the lobby earns the achievement at once and shows its notice (28002). The
// achievements a match's numbers earn (a stat of one game, the career's counts) are judged from the player's Result.
type Progress struct {
	Account                uint64   `json:"account"`
	Match                  MatchID  `json:"match"`
	Criteria               []uint64 `json:"criteria"` // statescript identifiers (0D8)
	HeroSwitchTrainingDone bool     `json:"hero_switch_training_done,omitempty"`
	// Card, Ranked and VersusAI are the match's, as a Result's: the lobby counts an achievement limited to some queue modes
	// ("in Quick or Competitive Play") only in a match of one of them.
	Card     uint64 `json:"card,omitempty"`
	Ranked   bool   `json:"ranked,omitempty"`
	VersusAI bool   `json:"versus_ai,omitempty"`
}

// HeroResult is what a player did on one hero in a match, by the career's stored stats (062 GUIDs, each with its install's update
// type and time frame, STUStat m_updateType/m_timeframe): Totals are the lifetime counters (update Sum), which the career adds up;
// Bests the highest of one life, one game or one run (update Maximum), which the career keeps when higher; Lowest the lowest
// (update Minimum), kept when lower. The game played, won or tied is in Totals on the hero played longest. Stats the client
// derives (ratios, averages, the all-heroes totals) are never in a result.
type HeroResult struct {
	Hero   uint64             `json:"hero"`
	Totals map[uint64]float64 `json:"totals,omitempty"`
	Bests  map[uint64]float64 `json:"bests,omitempty"`
	Lowest map[uint64]float64 `json:"lowest,omitempty"`
}

// ReplaySaved is sent once per match whose whole recording ended (the match was over or given up), after its reel file is
// finished on disk off the match's tick: the lobby files it for its players' Replays tab, and from then on the file is the
// lobby's. Broken: the recording was given up while the match played (its writer fell behind or failed); File is then empty.
type ReplaySaved struct {
	Match MatchID `json:"match"`
	Card  uint64  `json:"card"` // the queue card the match was for; 0: none
	// Map and Mode are the GUIDs the reel's file header names (reel.World).
	Map  uint64 `json:"map"`
	Mode uint64 `json:"mode"`
	// File is the finished reel file ("prp", reel.Write's layout with a snapshot frame at every key tick), Bytes its size.
	File  string `json:"file"`
	Bytes int64  `json:"bytes"`
	// Start is the wall clock of the first recorded tick, Seconds the recorded length.
	Start   time.Time `json:"start"`
	Seconds float64   `json:"seconds"`
	// Winner is the team that won (1 or 2), 0 a draw, -1 when the mode graph never ended the match (a match given up or
	// ended by a command): the Replays tab shows such a match as undecided.
	Winner  int            `json:"winner"`
	Players []ReplayPlayer `json:"players"`
	Broken  bool           `json:"broken,omitempty"`
}

// ReplayPlayer is one player of a recorded match, as its Replays tab row names the players.
type ReplayPlayer struct {
	Account uint64 `json:"account"`
	Name    string `json:"name"`
	Team    int    `json:"team"`
	Hero    uint64 `json:"hero"` // the hero GUID the player played last; 0: none
	Bot     bool   `json:"bot,omitempty"`
}

func (Result) isEvent()      {}
func (Progress) isEvent()    {}
func (Left) isEvent()        {}
func (Cancelled) isEvent()   {}
func (Finished) isEvent()    {}
func (TeamChanged) isEvent() {}
func (ReplaySaved) isEvent() {}

// BotWhich picks one of the bots an account spawned for a test command: the last one it spawned (the zero value), the last of
// the other team (WhichEnemy), the last of its own team (WhichAlly), the one whose entity is Entity, or, for HurtBots and HealBots only, the
// account's own hero (WhichSelf). With All it picks every one of them (of Team's side, or of both with WhichLast) instead of
// the last.
type BotWhich struct {
	Team   BotWhichTeam
	Entity uint32 // when not 0: the bot whose body is this entity, of any team
	All    bool   // every bot the team picks, not only the last (a press or an ult of several bots in one command)
}

// BotWhichTeam narrows BotWhich to a team relative to the account.
type BotWhichTeam int

const (
	WhichLast BotWhichTeam = iota
	WhichEnemy
	WhichAlly
	WhichSelf
)

// BotPress is a test command's press of a bot's buttons (a player's command's button bits, as the autotest lines and the DLL
// press them: 0x01 primary fire, 0x02 secondary, 0x08 ability 1, 0x10 ability 2, 0x20 ultimate, 0x40 jump, 0x80 crouch,
// 0x800 melee) for Ticks ticks through the bot's own command, so its body's statescript takes them as a player's.
type BotPress struct {
	Which   BotWhich
	Buttons int
	Ticks   int
	// Keep: the bot keeps facing the way it faces (Yaw when set) instead of aiming at the account's hero (the default: its
	// eyes at the hero's middle, every tick of the press).
	Keep bool
	// Yaw, with Keep: the facing to turn to first, in degrees (0 is +Z, as the mover's yaw: (sin, cos) forward).
	Yaw *float64
	// Forward and Right are the command's throttles for the press, -127 to 127: a target that really moves.
	Forward, Right int
}

// BotTester is the optional surface of a GameHost whose matches take the bot test commands: a bot's press of buttons and the
// filling of a bot's ultimate. ErrNoBot when the account spawned no living bot that BotWhich picks.
type BotTester interface {
	PressBot(ctx context.Context, account uint64, press BotPress) (Bot, error)
	FillBotUltimate(ctx context.Context, account uint64, which BotWhich, share float64) (Ultimate, error)
	// HurtBots: the account's living bots that BotWhich picks (every one of the team, or all, without an entity) go down to
	// share of their maximum pools, as a hit with no attacker takes them.
	HurtBots(ctx context.Context, account uint64, which BotWhich, share float64) ([]Bot, error)
	// HealBots: the account's living bots that BotWhich picks go up to share of their maximum pools by a health pack's heal
	// (no healer credited); pools already at or above it take nothing.
	HealBots(ctx context.Context, account uint64, which BotWhich, share float64) ([]Bot, error)
	// TeleportBots: the account's living bots that BotWhich picks (the last one, or every one of the team or both with All) are put
	// at position, at rest. A test tool: it moves bodies and nothing else.
	TeleportBots(ctx context.Context, account uint64, which BotWhich, position [3]float64) ([]Bot, error)
}

// ParseBotWhich reads a test command's choice of bot: "" or "last", "enemy", "ally", "me", "all", "enemies", "allies" (every
// bot of both sides, of the other team, of the account's own), or an entity id (hex with 0x, or decimal).
func ParseBotWhich(text string) (BotWhich, error) {
	switch t := strings.ToLower(strings.TrimSpace(text)); t {
	case "", "last":
		return BotWhich{}, nil
	case "enemy":
		return BotWhich{Team: WhichEnemy}, nil
	case "ally":
		return BotWhich{Team: WhichAlly}, nil
	case "me":
		return BotWhich{Team: WhichSelf}, nil
	case "all":
		return BotWhich{All: true}, nil
	case "enemies":
		return BotWhich{Team: WhichEnemy, All: true}, nil
	case "allies":
		return BotWhich{Team: WhichAlly, All: true}, nil
	default:
		id, err := strconv.ParseUint(t, 0, 32)
		if err != nil || id == 0 {
			return BotWhich{}, fmt.Errorf("bot is %q, not last, enemy, ally, me, all, enemies, allies or an entity id", text)
		}
		return BotWhich{Entity: uint32(id)}, nil
	}
}
