// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"fmt"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamgroups"
)

// The messages of the login that are built from the client's own lists, the server's settings and the clock, or
// sent empty.

// Preload is 20505: every hero (+0x78), skin theme (+0x90) and map header (+0xA8) of the client's registry, in its
// order. The client preloads the heroes and the map headers, and the loading step waits for them.
func Preload(lists *catalog.Preload) Message {
	return Message{
		"+0x78": guids(lists.Heroes), "+0x90": guids(lists.SkinThemes), "+0xA8": guids(lists.MapHeaders), "+0xC0": []any{},
	}
}

// CustomGameMaps is 23301: the map of every map header of the registry, and no training map.
func CustomGameMaps(lists *catalog.Preload) Message {
	maps := make([]any, len(lists.MapHeaders))
	for i, header := range lists.MapHeaders {
		maps[i] = guidname.TypeMap | header&0xFFFFFFFF
	}
	return Message{"+0x78": maps, "+0x90": []any{}}
}

func guids(list []uint64) []any {
	out := make([]any, len(list))
	for i, g := range list {
		out[i] = g
	}
	return out
}

// LeaverMeter is 20813: the profile's leave history (a bit per queue match left early, accounts.Profile.LeftGames), the window,
// and the rates that penalize (+0x88) and warn (+0x90). The client divides the bits set by the window, so a missing message
// shows a penalty (accounts.LeaverWindow). It is sent at login and again after each queue match's result or early leave.
func LeaverMeter(p *accounts.Profile) Message {
	return Message{"+0x78": p.LeftGames, "+0x80": uint64(accounts.LeaverWindow), "+0x88": accounts.LeaverPenaltyRate,
		"+0x90": accounts.LeaverWarnRate}
}

// MenuConfig is 36600, the dynamic configuration: only the keys the server sets, so every other key keeps the
// client's default. The keys are the Subtitles switch and, when the profile picked one, the menu hero. The client
// applies it while connected, so a change shows without a new login.
func MenuConfig(menuHero uint64) Message {
	entries := []any{
		Message{"+0x0": uint64(subtitlesKey), "+0x8": "true"},
	}
	if menuHero != 0 {
		entries = append(entries, Message{"+0x0": uint64(MenuHeroKey), "+0x8": fmt.Sprintf("0x%016x", menuHero)})
	}
	return Message{"+0x78": entries}
}

// ServerClock is 36602: the time the client is told, in Unix seconds.
func ServerClock(p *accounts.Profile, clock Clock) Message {
	return Message{"+0x78": int64(ServerTime(p, clock))}
}

// afterTheCatalogs are the login's messages after the hero catalog, in order: the ones LoginMessages builds, and the
// rest with every field at its default. The competitive state, the restrictions (41604) and the data centers (35500)
// follow them.
var afterTheCatalogs = []struct{ crc, id uint32 }{
	{jamgroups.Lobby, 20814},
	{jamgroups.Lobby, 20806},
	{jamgroups.Lobby, 20812},
	{jamgroups.Lobby, 20821},
	{jamgroups.Passes, 58501},
	{jamgroups.CustomPresets, 40900},
	{jamgroups.CustomPresets, 40914},
	{jamgroups.OWLLive, 43200},
	{jamgroups.Arcade, 39800},
	{jamgroups.Arcade, 39801},
	{jamgroups.Arcade, 39802},
	{jamgroups.Arcade, 39803},
	{jamgroups.Arcade, 39810},
	{jamgroups.Arcade, 39806},
	{jamgroups.Arcade, 39807},
	{jamgroups.Arcade, 39804},
	{jamgroups.Achievements, 28001},
	{jamgroups.Config, 36600},
	{jamgroups.Config, 36603},
	{jamgroups.Config, 36602},
	{jamgroups.Replays, 51804},
	{jamgroups.Replays, 51807},
	{jamgroups.Replays, 51810},
	{jamgroups.Replays, 51817},
	{jamgroups.Replays, 51812},
	{jamgroups.Store, 26404},
	{jamgroups.Lobby, 20805},
	{jamgroups.CustomGames, 23301},
}

// CustomPresets is 40900 {+0x78 [{+0x0 id, +0x8 name}]}: the custom game presets the player saved. The client keeps
// the list (lobby +4424) and asks for each one's settings when it shows them (handlers' custompreset.go).
func CustomPresets(p *accounts.Profile) Message {
	list := make([]any, len(p.CustomPresets))
	for i, preset := range p.CustomPresets {
		list[i] = Message{"+0x0": uint64(preset.ID), "+0x8": preset.Name}
	}
	return Message{"+0x78": list}
}

// noDataCenters is 35500 with no data center: the client counts its latency as known, which the group finder
// waits for.
func noDataCenters() Message { return Message{"+0x78": 0, "+0x7C": 0, "+0x80": []any{}} }
