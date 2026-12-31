// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// Lobby events (celebrations) and hero challenges.
//
// An event is a record in message 38900. The fields the client needs:
//
//	+0x40        celebration id: picks the catalog of main menu maps
//	+0x70        celebration type: picks the event map variants and the event loot box
//	+0x30        encryption key name: 0 (20504 carries no key material)
//	+0x38        resource-key GUID: identifies the event's collection items
//	+0x0 map swaps, +0x58 login rewards, +0xB0 event loot box type
//
// The client collects +0x38 from active records and collection filters use this list.
// A zero identifier leaves the event's "New trophies" list empty even when its menu badge is visible.
// The start greeting shows the rewards of +0x58 one by one.

// The celebration types of the yearly events.
const (
	KindLunar       uint64 = 0x237C
	KindHalloween   uint64 = 0x212E
	KindWinter      uint64 = 0x2168
	KindSummer      uint64 = 0x212F
	KindArchives    uint64 = 0x2427
	KindAnniversary uint64 = 0x2428
)

// EventDef is one event the lobby can show.
type EventDef struct {
	Celebration uint64
	ResourceKey uint64 // index of the resource key; 0: none
	Kind        uint64
	Box         int // event loot box type; -1: none
	Rewards     []uint64
	Splash      bool // its start greeting shows a splash screen
	Patched     bool // retained for compatibility; always false for built-in 1.74 presets
}

func event(celebration, kind uint64, box int, splash bool, rewards ...uint64) EventDef {
	return EventDef{Celebration: celebration, Kind: kind, Box: box, Rewards: rewards, Splash: splash}
}

// EventPreset names an EventDef.
type EventPreset struct {
	Name string
	EventDef
}

// PresetRow is one event preset with its availability metadata.
type PresetRow struct {
	EventPreset
	Addon     string
	Available bool
	Why       string
}

// EventPresets are the events a profile can switch on by name. A resource key is the one that the event's unlocks name in the
// install (m_resourceKey); none was found that names one of the farewell lobby or of the first two remixes. The order counts:
// the first preset of a type is 1.74's edition of that event (Edition).
var EventPresets = []EventPreset{
	{"goodbye", event(0x128, 0, -1, false)}, // 1.74 farewell lobby
	{"lunar", EventDef{Celebration: 0x105, ResourceKey: 0x188, Kind: KindLunar, Box: 4, Rewards: []uint64{0x0D5A, 0x4F50}}},
	{"halloween", EventDef{Celebration: 0xFB, ResourceKey: 0x181, Kind: KindHalloween, Box: 2, Rewards: []uint64{0x0C23}}},
	{"winter", EventDef{Celebration: 0xFF, ResourceKey: 0x185, Kind: KindWinter, Box: 3, Rewards: []uint64{0x0D0B}}},
	{"anniversary", EventDef{Celebration: 0x118, ResourceKey: 0x198, Kind: KindAnniversary, Box: 6, Rewards: []uint64{0x0EC3}}}, // Remix vol 3
	// the same menu scene, earlier selectors
	{"anniversary_remix_1", event(0x10E, KindAnniversary, 6, false, 0x0EC3)},
	{"anniversary_remix_2", event(0x112, KindAnniversary, 6, false, 0x0EC3)},
	// Summer Games and Archives have no main menu scene in 1.74, but their type still picks the event loot box.
	{"summer", EventDef{Celebration: 0xEB, ResourceKey: 0x178, Kind: KindSummer, Box: 1, Rewards: []uint64{0x0B2F}}},
	{"archives", EventDef{Celebration: 0xA8, ResourceKey: 0x169, Kind: KindArchives, Box: 5, Rewards: []uint64{0x0EC2}}},
	// Reaper's Code of Violence has no loot box. Its rewards (the Dusk skin, icon and spray) show the "What's
	// new" banner; the Reaper challenge lists them as trophies.
	{"reaper", EventDef{Celebration: 0x104, ResourceKey: 0x189, Box: -1, Rewards: []uint64{0x4DC7, 0x4EF3, 0x4FCF}}},
	{"cassidy", EventDef{Celebration: 0xF7, ResourceKey: 0x17F, Box: -1}},
	{"malevento", event(0xFA, 0, -1, false)},
	{"owl", event(0x125, 0, -1, false)},
	// Promotional celebration scene preset (0x126).
	{"watchpoint", event(0x126, 0, -1, false)},
	// End-of-season credits notice splash preset (0x123): the one event splash 1.74 still wires.
	{"ow2_credits", event(0x123, 0, -1, true)},
}

// EventKinds are the types of the EventPresets, each once, in the table's order.
func EventKinds() []uint64 {
	var kinds []uint64
	for _, p := range EventPresets {
		if p.Kind != 0 && !slices.Contains(kinds, p.Kind) {
			kinds = append(kinds, p.Kind)
		}
	}
	return kinds
}

// Presets returns all 15 built-in 1.74 event presets, all always available.
func Presets() []PresetRow {
	rows := make([]PresetRow, 0, len(EventPresets))
	for _, p := range EventPresets {
		rows = append(rows, PresetRow{EventPreset: p, Available: true})
	}
	return rows
}

// PresetByName is the built-in 1.74 event preset with this name.
func PresetByName(name string) (EventDef, bool) {
	for _, p := range EventPresets {
		if p.Name == name {
			return p.EventDef, true
		}
	}
	return EventDef{}, false
}

// ActiveEventName is the event a profile's list names: its first entry, the only one that is read. false: the list is empty.
func ActiveEventName(names []string) (string, bool) {
	if len(names) == 0 {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(names[0])), true
}

// ActiveEvent is the event a profile's names switch on: the first name, a built-in preset or a raw celebration id such as
// "0x105". The boolean parameter is retained for caller compatibility and ignored because only built-in 1.74 events run.
// false: no event, also for a name that is neither (a typo in a profile does not end a player's session).
func ActiveEvent(names []string, _ bool) (EventDef, bool) {
	name, _ := ActiveEventName(names)
	if name == "" {
		return EventDef{}, false
	}
	if def, ok := PresetByName(name); ok {
		return def, true
	}
	celebration, ok := celebrationID(name)
	if !ok {
		return EventDef{}, false
	}
	return EventDef{Celebration: celebration, Box: -1}, true
}

// celebrationID reads a celebration as hex text: its index, or its whole GUID.
func celebrationID(text string) (uint64, bool) {
	if !strings.HasPrefix(text, "0x") {
		return 0, false
	}
	n, err := guid.Parse(text)
	if n > 0xFFFF {
		n ^= guidname.TypeCelebration // over 0xFFFF still, unless it was a celebration's GUID
	}
	return n, err == nil && n != 0 && n <= 0xFFFF
}

// Edition is 1.74's own edition of the events of a type: the first of EventPresets that has it. Of the three of Anniversary
// that is the current one, the only one with a resource key and hero challenges.
func Edition(kind uint64) (EventPreset, bool) {
	for _, p := range EventPresets {
		if kind != 0 && p.Kind == kind {
			return p, true
		}
	}
	return EventPreset{}, false
}

// UnpatchedSees reports no install-addon fallback because only stock 1.74 events are offered.
func UnpatchedSees(_ []string) (addon string, edition EventPreset, ok bool) {
	return "", EventPreset{}, false
}

// Unavailable returns no unavailability reason because all built-in presets are always available.
func Unavailable(_ string) string {
	return ""
}

// MapSwap is a map and its event variant.
type MapSwap struct{ Base, Variant uint64 }

// LoadMapSwaps reads, per celebration type index, the maps that have an event variant, from
// data/lobby_mapswaps_174.json.
func LoadMapSwaps(dataDir string) (map[uint64][]MapSwap, error) {
	var file struct {
		Swaps [][3]json.RawMessage `json:"map_swaps"`
	}
	swaps := map[uint64][]MapSwap{}
	if _, err := jsonx.ReadFile(filepath.Join(dataDir, "lobby_mapswaps_174.json"), &file); err != nil {
		return nil, err
	}
	for i, row := range file.Swaps {
		var kind uint64
		var base, variant string
		if err := json.Unmarshal(row[0], &kind); err != nil {
			return nil, fmt.Errorf("catalog: map swap %d: %w", i, err)
		}
		if json.Unmarshal(row[1], &base) != nil || json.Unmarshal(row[2], &variant) != nil {
			return nil, fmt.Errorf("catalog: map swap %d: not two GUIDs", i)
		}
		b, err := guid.Parse(base)
		if err != nil {
			return nil, fmt.Errorf("catalog: map swap %d: %w", i, err)
		}
		v, err := guid.Parse(variant)
		if err != nil {
			return nil, fmt.Errorf("catalog: map swap %d: %w", i, err)
		}
		swaps[kind] = append(swaps[kind], MapSwap{Base: b, Variant: v})
	}
	return swaps, nil
}

// Hero challenges. A challenge is also a record in the event list, with reward tiers and the stat that counts
// toward them (guidname.StatChallengeWins).

// ChallengeTierWins is the wins each reward tier of a challenge takes.
const ChallengeTierWins = 9

// Challenge is a hero challenge: the name the admin surface picks it by, its title (what a profile keeps), its event
// record, its reward unlocks and the preset of the event it runs in (Of).
type Challenge struct {
	Name, Title string
	Event       EventDef
	Rewards     []uint64 // unlock indexes: participation icon, spray and skin, in that order
	Of          string
}

// Challenges are the only ones 1.74's Play menu has a banner for: celebrations 0x119, 0x11A and 0x11B, weeks
// 1-3 of Anniversary Remix 3.
var Challenges = []Challenge{
	{"remix_tracer", "Tracer's Comic Challenge", event(0x119, 0, -1, false), []uint64{0x4AEA, 0x4AEB, 0x4AEC}, "anniversary"},
	{"remix_symmetra", "Symmetra's Restoration Challenge", event(0x11A, 0, -1, false), []uint64{0x4B10, 0x4B11, 0x4B08}, "anniversary"},
	{"remix_kanezaka", "Kanezaka Challenge", event(0x11B, 0, -1, false), []uint64{0x4BB2, 0x4BB1, 0x4AA4}, "anniversary"}, // Hanzo's, week 3
}

// ChallengeByName is one of the Challenges by its name.
func ChallengeByName(name string) (Challenge, bool) {
	for _, c := range Challenges {
		if c.Name == name {
			return c, true
		}
	}
	return Challenge{}, false
}

// ChallengeByTitle is one of the Challenges by its title, the one a profile keeps.
func ChallengeByTitle(title string) (Challenge, bool) {
	for _, c := range Challenges {
		if c.Title == title {
			return c, true
		}
	}
	return Challenge{}, false
}

// EventChallenges are the Challenges that run in an event, its weeks in order.
func EventChallenges(event string) []Challenge {
	var out []Challenge
	for _, c := range Challenges {
		if c.Of == event {
			out = append(out, c)
		}
	}
	return out
}

// ChallengeEvent returns the event record of one of the Challenges.
func ChallengeEvent(title string) (EventDef, bool) {
	for _, c := range Challenges {
		if c.Title == title {
			return c.Event, true
		}
	}
	return EventDef{}, false
}

// ChallengeRewardIDs returns the unlock GUIDs of a challenge's rewards; false when the title is not one of
// the Challenges.
func ChallengeRewardIDs(title string) ([]uint64, bool) {
	for _, c := range Challenges {
		if c.Title == title {
			out := make([]uint64, len(c.Rewards))
			for i, index := range c.Rewards {
				out[i] = guidname.TypeUnlock | index
			}
			return out, true
		}
	}
	return nil, false
}
