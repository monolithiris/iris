// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"sort"

	"openwatch/internal/catalog"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// installMaps is what the install says of a map (catalog.Install), read from the graph data, where the maps' spawn table
// data/game_maps_174.json (removed) said it, after commit c6a7e5c6 (catalog.GameMaps over that table).
type installMaps struct {
	store *graph.Store
	names *expr.Names
}

var _ catalog.Install = installMaps{}

// NewInstallMaps are the maps as the graph data has them, for catalog.LoadGameMaps (the lobby's and the match's).
func NewInstallMaps(store *graph.Store, names *expr.Names) catalog.Install {
	return installMaps{store, names}
}

func (i installMaps) Has(mapGUID uint64) bool {
	_, ok := i.store.FirstEntity(mapGUID)
	return ok
}

// Entered are the placeables whose definition puts them on the list the client's loading waits on (flag W: a component of type
// 58 or 94, the map load's functor), each with its identifier, and of those the client drops the ones whose identifier
// the mode does not list (compares an entry's identifiers with the mode's list and a second list that is not read here,
// and removes the entry when neither holds one; an entry with none stays): the placeables that do not run a graph, the ones that do
// and the tagged ones, by flat index. MEASURED (d38): this is the C++ server's entry list on all 95 maps of the removed data/game_maps_174.json
// (its "placeables") and on all 324 of their per-mode lists (its "placeables_by_mode").
func (i installMaps) Entered(mapGUID, modeGUID uint64) []int {
	first, ok := i.store.FirstEntity(mapGUID)
	if !ok {
		return nil
	}
	var identifiers []uint64
	if mode, ok := i.store.Mode(modeGUID); ok {
		identifiers = mode.Identifiers
	}
	seen := map[int]bool{}
	var out []int
	keep := func(index int, definition, identifier uint64) {
		if seen[index] || !i.waits(definition) || identifier != 0 && !slices.Contains(identifiers, identifier) {
			return
		}
		seen[index] = true
		out = append(out, index+first)
	}
	for _, p := range i.store.Placed(mapGUID) {
		keep(p.Index, p.Definition, p.Identifier)
	}
	for _, p := range i.store.Points(mapGUID) {
		keep(p.Index, p.Definition, p.Identifier)
	}
	for _, p := range i.store.Statics(mapGUID) {
		keep(p.Index, p.Definition, p.Identifier)
	}
	sort.Ints(out)
	return out
}

// waits says whether the client's loading waits for a placeable of the definition (graphmap's flag W).
func (i installMaps) waits(definition uint64) bool {
	return slices.Contains([]byte(i.store.Flags(definition)), 'W')
}

// TeamSpawns are the points the mode's spawn manager finds for each team in the first phase (modescript.FirstSpawns: the mode
// graph's first write of the team's spawn tag and the manager's all-of tags, or the searches the ball modes' 0x1005 adds to the
// manager's candidate lists). A team mode whose graphs say neither (none of the install's hosted ones: 0x59 is a free-for-all, 0x43
// loads by its script) takes the points whose STUECSpawnInstanceData lists the team alone, HYPOTHESIS (gap-match-rules): refuted by a
// recording of such a mode whose first bodies stand elsewhere.
func (i installMaps) TeamSpawns(mapGUID, modeGUID uint64) []catalog.Spawn {
	mode, ok := i.store.Mode(modeGUID)
	first, known := i.store.FirstEntity(mapGUID)
	if !ok || !known {
		return nil
	}
	var out []catalog.Spawn
	if byTeam, ok := modescript.FirstSpawns(i.store, i.names, mode, mapGUID, first); ok {
		for _, team := range []int{0, 1} {
			for _, p := range byTeam[team] {
				out = append(out, spawnAt(p, team))
			}
		}
		return out
	}
	for _, p := range modescript.MapPoints(i.store, mode, mapGUID, first) {
		if len(p.Teams) == 1 && (p.Teams[0] == 0 || p.Teams[0] == 1) {
			out = append(out, spawnAt(p, p.Teams[0]))
		}
	}
	return out
}

// FreeSpawns are the map's free-for-all points that stand in the mode (modescript.FreeSpawns).
func (i installMaps) FreeSpawns(mapGUID, modeGUID uint64) []catalog.Spawn {
	mode, ok := i.store.Mode(modeGUID)
	first, known := i.store.FirstEntity(mapGUID)
	if !ok || !known {
		return nil
	}
	var out []catalog.Spawn
	for _, p := range modescript.FreeSpawns(i.store, i.names, mode, mapGUID, first) {
		out = append(out, spawnAt(p, -1))
	}
	return out
}

func (i installMaps) EventName(mapGUID uint64) string {
	name, _ := i.store.MapName(mapGUID)
	return name
}

func (i installMaps) FileName(mapGUID uint64) string { return i.store.MapFile(mapGUID) }

// spawnAt is a point as a spawn of the team, facing its rotation's heading.
func spawnAt(p modescript.Point, team int) catalog.Spawn {
	return catalog.Spawn{Team: team, Position: [3]float64{p.Position.X, p.Position.Y, p.Position.Z}, Yaw: yawOfRotation(p.Rotation)}
}
