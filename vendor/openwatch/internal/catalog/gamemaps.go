// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// Maps the game server can host: every map of the client's map list (game_maplist_174.json, DataTool's list-maps: names and
// modes) whose entity chunk the player's install holds, with its spawn points and the placeables its loading waits for read from
// the install (Install, match.installMaps over the graph data). The lobby asks the same maps whether a queue card can be played
// at all; the game server takes the spawn points from them.

// Spawn is a spawn point.
type Spawn struct {
	Team     int // -1: any team (free for all)
	Position [3]float64
	Yaw      float64 // degrees
}

// GameMap is a map as it is played in one mode.
type GameMap struct {
	Name       string
	MapGUID    uint64 // 002; the type bits reversed: 0x0800...
	ModeGUID   uint64 // the 0C5 game mode it is played with
	Placeables []int  // map entities the server creates; the loading screen waits for them
	Spawns     []Spawn
	// Modes are the game modes the client's list plays the map in (its m_modes): Skirmish's graph asks whether the map is one of
	// the attack maps or a Control map (STUConfigVarIsGameModeSupportedByCurrentMap). After LeSqueed's vm-casc-parser commit 7d35ad25 (catalog GameMap.Modes).
	Modes      []uint64
	ModeName   string
	TeamSizes  [2]int // players per team, from the ruleset; the hero select team list shows the missing ones as empty
	FreeForAll bool   // one team, everyone against everyone (its one size, the first, is the player count)
	// Loose is a map loaded by .map without what a proper match needs (its mode's script, spawn points, collision):
	// both servers make it with GameMaps.Loose instead of Find.
	Loose bool
	// AI are the teams the match's queue card gives to the AI and Fill says to put a bot on every seat the players leave empty: both
	// are the lobby's choice for one match (gamehost.MapSpec), not a property of the map; the match fills the seats after its
	// first player has come (match.fillSeats).
	AI   []AITeam
	Fill bool
	// Roles are the seats of each hero role in a team (spec.Roles) the fill's bots take; empty: any role.
	Roles map[string]int
	// RulesCard sets the premade rules of an unqueued match.
	RulesCard uint64
	// PremadeRuleset is the ruleset selected for a custom match.
	PremadeRuleset uint64
}

// AITeam is a team the AI plays (0 the first team, 1 the second) and its difficulty level (1 to 3).
type AITeam struct{ Team, Level int }

// PracticeRange is the Practice Range (0688.002 with 0018.0C5): its four server-owned placeables, the ones the
// running client has, and the spawn point. Its mode has one player on the blue team and none on the red one. The placeables and
// the spawn point (a hand copy of placeable 0x234's) are kept for a server without the graph data: with it, the map is the
// install's as every other map is (GameMaps.Practice).
var PracticeRange = GameMap{
	Name: "Practice Range", MapGUID: guidname.MapPracticeRange, ModeGUID: guidname.ModePracticeRange,
	Placeables: []int{0x88, 0x22E, 0x234, 0x289},
	Spawns:     []Spawn{{Team: -1, Position: [3]float64{54.56507, 1.0, 42.14788}, Yaw: -170.3434}},
	ModeName:   "Practice Range", TeamSizes: [2]int{1, 0},
}

// Install is what the player's install says of a map (match.installMaps reads it from the graph data).
type Install interface {
	// Has says whether the install holds the map's entity chunk.
	Has(mapGUID uint64) bool
	// Entered are the placeables (by flat index, ascending) whose create the map's loading waits for in the mode.
	Entered(mapGUID, modeGUID uint64) []int
	// TeamSpawns are the spawn points of each team (Spawn.Team 0 or 1) in the mode's first phase, as the mode's spawn manager
	// finds them; FreeSpawns the free-for-all points (Team -1). Both in chunk order, facing their rotations' headings.
	TeamSpawns(mapGUID, modeGUID uint64) []Spawn
	FreeSpawns(mapGUID, modeGUID uint64) []Spawn
	// EventName is the name an event version of a map has of its own in the install ("Hanamura (Winter)"); "" for none.
	EventName(mapGUID uint64) string
	// FileName is the map's path in the game's sources, its header's m_mapName ("Maps\London\London - Kings Row -
	// Archives"); "" for none.
	FileName(mapGUID uint64) string
}

// GameMaps are every map the client has (game_maplist_174.json, DataTool's list-maps) and what the install says of them.
type GameMaps struct {
	install    Install           // nil: no graph data, and no map but the Practice Range is hosted
	names      map[uint64]string // each listed map's name (nameMaps)
	listed     map[uint64]listedMap
	lorder     []uint64
	modeLabels map[uint64]uint64
	// variants are the event variants of maps (lobby_mapswaps_174.json, the headers' m_celebrationOverrides), each with its base.
	variants map[uint64]uint64
	spawns   sync.Map // spawnKey to []Spawn for map and mode pairs in the install
}

type spawnKey struct {
	mapGUID, modeGUID uint64
	freeForAll        bool
}

// listedMap is a map of the client's whole list: its name and the modes it lists.
type listedMap struct {
	Name   string      `json:"name"`
	Type   string      `json:"type"`
	Status string      `json:"status"`
	Modes  [][2]string `json:"modes"` // [mode GUID, mode name]
	// Anchor is a place on the map's ground for a map without spawn points: its 0x7A4 (or 0x15C1) entity, which every
	// map has on its playable area (Junkenstein's Revenge: the castle gate the players hold).
	Anchor *[3]float64 `json:"anchor,omitempty"`
}

// LoadGameMaps reads the client's map list and hosts its maps as the install has them; a nil install hosts the Practice Range
// alone, with its hand data.
func LoadGameMaps(dataDir string, install Install) (*GameMaps, error) {
	m := &GameMaps{install: install}
	if err := m.loadList(filepath.Join(dataDir, "game_maplist_174.json")); err != nil {
		return nil, err
	}
	if err := m.loadModeLabels(filepath.Join(dataDir, "game_mode_names_174.json")); err != nil {
		return nil, err
	}
	swaps, err := LoadMapSwaps(dataDir)
	if err != nil {
		return nil, err
	}
	m.variants = map[uint64]uint64{}
	for _, list := range swaps {
		for _, s := range list {
			m.variants[s.Variant] = s.Base
		}
	}
	m.nameMaps()
	return m, nil
}

// CustomGameMap says whether a custom game room may offer the map (its 23301, matchmaker.CustomHostable). The client's editor
// lists every map of that list in each mode its header supports, under the header's m_overrideName, else its m_displayName
// (0x438520, 0x43C490), and checks nothing else of the map, so two kinds of map would show a second time: a menu scene, whose
// header's m_mapName names a lobby ("Maps\LobbyMaps\Paris_Lobby_Final", a "Paris" in Hybrid), and an event variant with no
// name of its own whose base is hosted (Numbani 0x751, a second "Numbani" beside 0x1D4). INFERRED: retail's list left them out.
func (m *GameMaps) CustomGameMap(mapGUID uint64) bool {
	if m.install == nil {
		return true
	}
	if strings.Contains(strings.ToLower(m.install.FileName(mapGUID)), "lobby") {
		return false
	}
	base, variant := m.variants[mapGUID]
	return !variant || m.install.EventName(mapGUID) != "" || !m.hosts(base)
}

// nameMaps gives each listed map its name. A map's own name is the client's list's, or the install's own name of an event version
// where the list names it by its base map (the list labels the menu scenes "Menu/..." itself, and those keep its label). Maps that
// share one are told apart by the install: the one the list plays in the most modes (the header's m_supportedGamemodes), the lowest
// GUID of those first, keeps it, and each other one takes its source path's label after it in brackets (fileLabel: "King's Row
// (Archives)", "Route 66 (Canyon_Lobby_Final)"); names still shared after that take the map's short id too ("Kanezaka (Lobby
// 0xDBC)").
func (m *GameMaps) nameMaps() {
	m.names = map[uint64]string{}
	groups := map[string][]uint64{}
	for _, g := range m.lorder {
		l := m.listed[g]
		name := l.Name
		if m.install != nil && !strings.HasPrefix(name, "Menu/") {
			if event := m.install.EventName(g); event != "" {
				name = event
			}
		}
		if name == "" {
			continue
		}
		m.names[g] = name
		groups[name] = append(groups[name], g)
	}
	m.split(func(g uint64, name string) string {
		if m.install == nil {
			return name
		}
		if label := fileLabel(m.install.FileName(g)); label != "" {
			return name + " (" + label + ")"
		}
		return name
	})
	m.split(func(g uint64, name string) string {
		short := fmt.Sprintf("0x%X", g&0xFFFFFFFF)
		if strings.HasSuffix(name, ")") {
			return strings.TrimSuffix(name, ")") + " " + short + ")"
		}
		return name + " (" + short + ")"
	})
}

// split renames every map that shares its name with others but the first of them: the one the client's list plays in the most
// modes, the lowest GUID of those.
func (m *GameMaps) split(rename func(g uint64, name string) string) {
	groups := map[string][]uint64{}
	for _, g := range m.lorder {
		if name, ok := m.names[g]; ok {
			groups[name] = append(groups[name], g)
		}
	}
	for name, maps := range groups {
		if len(maps) < 2 {
			continue
		}
		slices.SortFunc(maps, func(a, b uint64) int {
			if d := len(m.listed[b].Modes) - len(m.listed[a].Modes); d != 0 {
				return d
			}
			return cmp.Compare(a, b)
		})
		for _, g := range maps[1:] {
			m.names[g] = rename(g, name)
		}
	}
}

// fileLabel is the label a map's source path gives it: its last element's part after the last " - " ("London - Kings Row -
// Archives": "Archives"), or the whole element when it has none ("Canyon_Lobby_Final").
func fileLabel(file string) string {
	file = file[strings.LastIndexAny(file, "\\/")+1:]
	if i := strings.LastIndex(file, " - "); i >= 0 {
		file = file[i+3:]
	}
	return strings.TrimSpace(file)
}

// hosts says whether the install holds the map.
func (m *GameMaps) hosts(mapGUID uint64) bool { return m.install != nil && m.install.Has(mapGUID) }

// loadList reads the client's whole map list; a missing file leaves it empty.
func (m *GameMaps) loadList(path string) error {
	m.listed = map[uint64]listedMap{}
	var table jsonx.Object
	found, err := jsonx.ReadFile(path, &table)
	if err != nil || !found {
		return err
	}
	for _, item := range table {
		g, err := guid.Parse(item.Key)
		if err != nil {
			return fmt.Errorf("map list %s: %w", item.Key, err)
		}
		var e listedMap
		if err := json.Unmarshal(item.Value, &e); err != nil {
			return fmt.Errorf("map list %s: %w", item.Key, err)
		}
		if _, seen := m.listed[g]; !seen {
			m.lorder = append(m.lorder, g)
		}
		m.listed[g] = e
	}
	return nil
}

// MapChoice is a map as a map picker lists it.
type MapChoice struct {
	GUID string `json:"guid"`
	Name string `json:"name"`
}

// Catalog lists every map of the client's list the install holds (plus the Practice Range), sorted by name.
func (m *GameMaps) Catalog() []MapChoice {
	out := []MapChoice{{GUID: fmt.Sprintf("0x%016X", uint64(guidname.MapPracticeRange)), Name: PracticeRange.Name}}
	for _, guid := range m.lorder {
		if guid == guidname.MapPracticeRange || !m.hosts(guid) {
			continue
		}
		name, _ := m.Name(guid)
		if name == "" {
			name = fmt.Sprintf("0x%X", guid)
		}
		out = append(out, MapChoice{GUID: fmt.Sprintf("0x%016X", guid), Name: name})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Match finds the map a person names: its id (0x...), its whole name, or else a part of one name, whatever the case.
// Several maps can share a whole name (a list without the install's labels: nameMaps tells them apart with it), and
// a part can fit several names. Then the maps the game plays in no mode (played) drop out, unless none would be left; if there is
// still more than one, the answer is an error that lists them, with their ids where the names are equal, so a short word never picks
// a map by chance. An id picks any map, played or not. With played nil every map counts as played. The Practice Range is a map like
// the others.
func (m *GameMaps) Match(query string, played func(uint64) bool) (uint64, string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return 0, "", errors.New("no map is named")
	}
	if id, err := guid.Parse(query); err == nil {
		if name, ok := m.Name(id); ok {
			return id, name, nil
		}
	}
	wanted := strings.ToLower(query)
	var exact, partial []MapChoice
	for _, c := range m.Catalog() {
		name := strings.ToLower(c.Name)
		if name == wanted {
			exact = append(exact, c)
		} else if strings.Contains(name, wanted) {
			partial = append(partial, c)
		}
	}
	list, verb, advice := exact, "names", ": give a GUID"
	if len(exact) == 0 {
		list, verb, advice = partial, "fits", ""
	}
	if len(list) == 0 {
		return 0, "", fmt.Errorf("no map is called %q", query)
	}
	ids := make([]uint64, len(list))
	for i, c := range list {
		ids[i], _ = guid.Parse(c.GUID)
	}
	kept := PlayedOnly(ids, played)
	if len(kept) == 1 {
		for i, id := range ids {
			if id == kept[0] {
				return id, list[i].Name, nil
			}
		}
	}
	labels := make([]string, 0, len(kept))
	for _, id := range kept {
		name, _ := m.Name(id)
		same := 0
		for _, c := range list {
			if c.Name == name {
				same++
			}
		}
		if same > 1 {
			name += " (" + guid.Format(id) + ")"
		}
		labels = append(labels, name)
	}
	only := ""
	if len(kept) < len(list) {
		only = " the game plays"
	}
	return 0, "", fmt.Errorf("%q %s %d maps%s: %s%s", query, verb, len(kept), only, strings.Join(labels, ", "), advice)
}

// PlayedOnly are the maps the game plays, in their order. When it plays none of them they all come back, so that the caller can say
// what is wrong with the map instead of not knowing it.
func PlayedOnly(maps []uint64, played func(uint64) bool) []uint64 {
	if played == nil {
		return maps
	}
	var out []uint64
	for _, g := range maps {
		if played(g) {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return maps
	}
	return out
}

// Name is a map's name (nameMaps); false when the client's list does not name the map.
func (m *GameMaps) Name(guid uint64) (string, bool) {
	if guid == guidname.MapPracticeRange {
		return PracticeRange.Name, true
	}
	name, ok := m.names[guid]
	return name, ok
}

// Practice is the Practice Range as the install has it: its placeables and its spawn points, where the install holds the map;
// else the hand PracticeRange.
func (m *GameMaps) Practice() GameMap {
	game := PracticeRange
	if !m.hosts(guidname.MapPracticeRange) {
		return game
	}
	if entered := m.install.Entered(guidname.MapPracticeRange, guidname.ModePracticeRange); len(entered) > 0 {
		game.Placeables = entered
	}
	if spawns := m.install.TeamSpawns(guidname.MapPracticeRange, guidname.ModePracticeRange); len(spawns) > 0 {
		game.Spawns = spawns
	}
	return game
}

// spawnsOf are the points a match on the map in the mode starts at: each team's of the first phase, the free-for-all points in a
// free-for-all mode, and those too, half for each team, in a team mode that spawns at them (teamArenaModes).
func (m *GameMaps) spawnsOf(mapGUID, modeGUID uint64, freeForAll bool) []Spawn {
	switch {
	case !m.hosts(mapGUID):
		return nil
	case freeForAll:
		return m.install.FreeSpawns(mapGUID, modeGUID)
	case teamArenaModes[modeGUID]:
		return arenaSpawns(m.install.FreeSpawns(mapGUID, modeGUID))
	}
	spawns := m.install.TeamSpawns(mapGUID, modeGUID)
	if len(spawns) == 0 && modeGUID == guidname.ModeSkirmish && m.listsMode(mapGUID, guidname.ModeControl) {
		// D76 n24 starts the Control spawn manager without tag 42C. Use
		// the first Control rooms until the Skirmish graph selects a section.
		return m.install.TeamSpawns(mapGUID, guidname.ModeControl)
	}
	return spawns
}

// modesOf are the game modes the client's list plays the map in, in its order.
func (m *GameMaps) modesOf(mapGUID uint64) []uint64 {
	var out []uint64
	for _, mode := range m.listed[mapGUID].Modes {
		if g, err := guid.Parse(mode[0]); err == nil {
			out = append(out, g)
		}
	}
	return out
}

// listsMode says whether the client's list plays the map in the mode.
func (m *GameMaps) listsMode(mapGUID, modeGUID uint64) bool {
	return slices.ContainsFunc(m.listed[mapGUID].Modes, func(mode [2]string) bool {
		g, err := guid.Parse(mode[0])
		return err == nil && g == modeGUID
	})
}

// Find is the map as it is played in that mode with that many players per team, or false when the server can't
// host it: the install does not hold the map, the client's list does not play it in the mode, or it has no spawn points there.
// The spawn points are spawnsOf's.
func (m *GameMaps) Find(mapGUID, modeGUID uint64, modeName string, freeForAll bool, teamSizes []int) (GameMap, bool) {
	if mapGUID == guidname.MapPracticeRange {
		game := m.Practice()
		if modeGUID == guidname.ModeRecorded {
			// 05A.0C5 uses the range's map and takes six blue players and no red players.
			game.ModeGUID = modeGUID
			game.TeamSizes = [2]int{6, 0}
			if len(teamSizes) > 0 {
				game.TeamSizes[0] = min(teamSizes[0], game.TeamSizes[0])
			}
		}
		return game, true
	}
	if !m.hosts(mapGUID) || !m.listsMode(mapGUID, modeGUID) {
		return GameMap{}, false
	}
	key := spawnKey{mapGUID, modeGUID, freeForAll}
	cached, ok := m.spawns.Load(key)
	if !ok {
		cached, _ = m.spawns.LoadOrStore(key, slices.Clone(m.spawnsOf(mapGUID, modeGUID, freeForAll)))
	}
	spawns := cached.([]Spawn)
	if len(spawns) == 0 {
		return GameMap{}, false
	}
	name, _ := m.Name(mapGUID)
	var sizes [2]int
	copy(sizes[:], teamSizes)
	return GameMap{
		Name: name, MapGUID: mapGUID, ModeGUID: modeGUID, Placeables: m.install.Entered(mapGUID, modeGUID), Spawns: slices.Clone(spawns),
		Modes: m.modesOf(mapGUID), ModeName: modeName, TeamSizes: sizes, FreeForAll: freeForAll,
	}, true
}

// WhyNotHosted is why no map can host a mode under this ruleset, "" for a mode that some map can: no map of the client's list the
// install holds lists the mode, or the maps that list it have no spawn points for it. It is the reason Find refuses the mode on
// every map.
func (m *GameMaps) WhyNotHosted(modeGUID uint64, modeName string, freeForAll bool, teamSizes []int) string {
	listing := 0
	for _, g := range m.lorder {
		if g == guidname.MapPracticeRange || !m.hosts(g) || !m.listsMode(g, modeGUID) {
			continue
		}
		listing++
		if _, ok := m.Find(g, modeGUID, modeName, freeForAll, teamSizes); ok {
			return ""
		}
	}
	switch listing {
	case 0:
		return "no map of the data lists the mode"
	case 1:
		return "the one map that lists the mode has no spawn points for it"
	}
	return fmt.Sprintf("the %d maps that list the mode have no spawn points for it", listing)
}

// MapMatch is a map a typed name or id names.
type MapMatch struct {
	GUID uint64
	Name string
}

// mapAll are the Practice Range and the client's list's maps, in the list's order.
func (m *GameMaps) mapAll() []MapMatch {
	out := []MapMatch{{guidname.MapPracticeRange, PracticeRange.Name}}
	for _, g := range m.lorder {
		if g == guidname.MapPracticeRange {
			continue
		}
		name, _ := m.Name(g)
		if name == "" {
			name = fmt.Sprintf("0x%X", g)
		}
		out = append(out, MapMatch{g, name})
	}
	return out
}

// mapInitials are the first letters of a name's words ("Watchpoint: Gibraltar" is "wg", "King's Row" "kr").
func mapInitials(name string) string {
	var b strings.Builder
	for _, word := range strings.FieldsFunc(strings.ToLower(name), func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '\'' || c == 'ö' || c == 'á' || c == 'â' || c == 'ã')
	}) {
		if p := plain(word); p != "" && p[0] >= '0' && p[0] <= '9' {
			b.WriteString(p) // "Route 66" is "r66"
		} else if p != "" {
			b.WriteByte(p[0])
		}
	}
	return b.String()
}

// Lookup is the maps a text names, best first: the exact name, the map's short hex id ("165" for Hanamura) or full
// GUID, then an unambiguous name prefix, a part of the name, or the initials ("kr" for King's Row). Maps of the
// same name all come back (the caller plays the first it can host). More than one name back means the text is
// ambiguous: ok is false and the names are the candidates.
func (m *GameMaps) Lookup(text string) (found []MapMatch, ok bool) {
	wanted := plain(text)
	if wanted == "" {
		return nil, false
	}
	all := m.mapAll()
	pick := func(test func(MapMatch) bool) []MapMatch {
		var out []MapMatch
		for _, x := range all {
			if test(x) {
				out = append(out, x)
			}
		}
		return out
	}
	// one decides a list: a single name (maybe on several GUIDs), or a base name all the others extend
	// ("Hanamura" before "Hanamura (Winter)"), and the "Menu/" maps only when nothing else matches.
	one := func(list []MapMatch) ([]MapMatch, bool) {
		if len(list) == 0 {
			return nil, false
		}
		var real []MapMatch
		for _, x := range list {
			if !strings.HasPrefix(x.Name, "Menu/") {
				real = append(real, x)
			}
		}
		if len(real) > 0 {
			list = real
		}
		shortest := list[0]
		for _, x := range list {
			if len(plain(x.Name)) < len(plain(shortest.Name)) {
				shortest = x
			}
		}
		base := plain(shortest.Name)
		for _, x := range list {
			if !strings.HasPrefix(plain(x.Name), base) {
				return list, false
			}
		}
		return pick(func(x MapMatch) bool { return plain(x.Name) == base }), true
	}
	if exact := pick(func(x MapMatch) bool { return plain(x.Name) == wanted }); len(exact) > 0 {
		return exact, true
	}
	if id, err := guid.Parse(strings.TrimSpace(text)); err == nil {
		if id < 1<<48 {
			id |= guidname.TypeMap
		}
		if byID := pick(func(x MapMatch) bool { return x.GUID == id }); len(byID) > 0 {
			return byID, true
		}
	}
	tests := []func(MapMatch) bool{
		func(x MapMatch) bool { return strings.HasPrefix(plain(x.Name), wanted) },
		func(x MapMatch) bool { return strings.Contains(plain(x.Name), wanted) },
		func(x MapMatch) bool { return mapInitials(x.Name) == wanted },
		func(x MapMatch) bool { return strings.HasPrefix(mapInitials(x.Name), wanted) },
	}
	for _, test := range tests {
		if list := pick(test); len(list) > 0 {
			return one(list)
		}
	}
	return nil, false
}

// Modes are the 0C5 game modes the client's list plays the map in, its main mode first.
func (m *GameMaps) Modes(mapGUID uint64) []uint64 {
	if mapGUID == guidname.MapPracticeRange {
		return []uint64{guidname.ModePracticeRange}
	}
	var out []uint64
	for _, mode := range m.listed[mapGUID].Modes {
		if g, err := guid.Parse(mode[0]); err == nil && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// loadModeLabels reads m_displayName from the install's STUGameMode assets (0C5).
func (m *GameMaps) loadModeLabels(path string) error {
	var raw map[string]string
	if _, err := jsonx.ReadFile(path, &raw); err != nil {
		return err
	}
	m.modeLabels = make(map[uint64]uint64, len(raw))
	for key, value := range raw {
		mode, err := guid.Parse(key)
		if err != nil {
			return fmt.Errorf("mode label %q: %w", key, err)
		}
		label, err := guid.Parse(value)
		if err != nil {
			return fmt.Errorf("mode label %q: %w", value, err)
		}
		m.modeLabels[mode] = label
	}
	return nil
}

// ModeNameGUID is the client's localized display string GUID for a game mode, or zero.
func (m *GameMaps) ModeNameGUID(modeGUID uint64) uint64 { return m.modeLabels[modeGUID] }

// ModeName is the name the client's map list gives a mode ("" when no map lists it).
func (m *GameMaps) ModeName(modeGUID uint64) string {
	for _, l := range m.listed {
		for _, mode := range l.Modes {
			if g, err := guid.Parse(mode[0]); err == nil && g == modeGUID && mode[1] != "N/A" {
				return mode[1]
			}
		}
	}
	return ""
}

// Known says whether the map is in the client's map list.
func (m *GameMaps) Known(mapGUID uint64) bool {
	_, listed := m.listed[mapGUID]
	return listed || mapGUID == guidname.MapPracticeRange
}

// Loose is any map the client has in any mode, for .map: the install's placeables and spawn points when it has them (the other
// kind of points when the mode's kind has none), else its anchor, else the spawn points of the map it shares its world with, else
// one at the origin (the server's bodies then walk on a flat floor at that height when it has no collision for the map either).
// Nothing checks that the client loads it.
func (m *GameMaps) Loose(mapGUID, modeGUID uint64, modeName string, freeForAll bool, teamSizes []int) GameMap {
	name, _ := m.Name(mapGUID)
	var placeables []int
	if m.hosts(mapGUID) {
		placeables = m.install.Entered(mapGUID, modeGUID)
	}
	spawns := m.anySpawns(mapGUID, modeGUID, freeForAll)
	if a := m.listed[mapGUID].Anchor; len(spawns) == 0 && a != nil {
		spawns = []Spawn{{Team: -1, Position: [3]float64{a[0], a[1] + 0.5, a[2]}}}
	}
	if len(spawns) == 0 {
		if base, ok := m.baseMap(mapGUID, name, modeGUID, freeForAll); ok {
			spawns = m.anySpawns(base, modeGUID, freeForAll)
		}
	}
	if len(spawns) == 0 {
		spawns = []Spawn{{Team: -1}}
	}
	var sizes [2]int
	copy(sizes[:], teamSizes)
	return GameMap{
		Name: name, MapGUID: mapGUID, ModeGUID: modeGUID, Placeables: placeables, Spawns: spawns, Modes: m.modesOf(mapGUID),
		ModeName: modeName, TeamSizes: sizes, FreeForAll: freeForAll, Loose: true,
	}
}

// anySpawns are spawnsOf's points, or the other kind's (free-for-all for a team mode, the teams' for a free-for-all) when the
// map has none of the mode's kind.
func (m *GameMaps) anySpawns(mapGUID, modeGUID uint64, freeForAll bool) []Spawn {
	if spawns := m.spawnsOf(mapGUID, modeGUID, freeForAll); len(spawns) > 0 {
		return spawns
	}
	return m.spawnsOf(mapGUID, modeGUID, !freeForAll)
}

// baseOf names the map whose world a map without spawn points is built on, where its name does not tell.
var baseOf = map[uint64]uint64{
	guidname.MapJunkensteinsRevenge: guidname.MapEichenwalde, // Junkenstein's Revenge: Eichenwalde
}

// baseMap is the map with spawn points that a map without them shares its world with: an event, seasonal, PvE or menu
// version of it has the same coordinates (Havana (Storm Rising) has Havana's spawn points). By the table, else by name:
// the name without "Menu/" and its parenthesised parts, equal to a map's or part of it.
func (m *GameMaps) baseMap(mapGUID uint64, name string, modeGUID uint64, freeForAll bool) (uint64, bool) {
	if g, ok := baseOf[mapGUID]; ok {
		return g, len(m.anySpawns(g, modeGUID, freeForAll)) > 0
	}
	base := strings.TrimPrefix(name, "Menu/")
	if i := strings.Index(base, "("); i >= 0 {
		base = base[:i]
	}
	wanted := plain(base)
	if wanted == "" {
		return 0, false
	}
	for _, test := range []func(string) bool{
		func(n string) bool { return n == wanted },
		func(n string) bool { return strings.Contains(n, wanted) },
	} {
		for _, g := range m.lorder {
			other, _ := m.Name(g)
			if g != mapGUID && !strings.HasPrefix(other, "Menu/") && test(plain(other)) && len(m.anySpawns(g, modeGUID, freeForAll)) > 0 {
				return g, true
			}
		}
	}
	return 0, false
}
