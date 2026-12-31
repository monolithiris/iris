// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/catalog"
	"openwatch/internal/game/aimsheet"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/breakables"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroptions"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/models"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// Deps is what every match shares: the game's data and the parts that are made once.
type Deps struct {
	// MoveTracePath is where OW174_MOVE_TRACE=on writes the owner's mover state of every command ("" none).
	MoveTracePath string
	// CrashLogPath is the file every match appends its recovered script panics to, one JSON line each (crashes.go; "" none).
	// It is never rotated.
	CrashLogPath string
	// InputsDir is where every match writes its input recording (inputrec.go; "" none).
	InputsDir string
	// AimReport, when set, takes every ended match's aim statistics (aimstats.go), on the match's goroutine: it must not wait.
	AimReport func(match string, all []aimstat.Summary)
	// ReplaysDir is where every match writes its whole recording for the Replays tab (replay.go; "" none), and ReplayMaxBytes
	// the most one may write (0: ReplayMaxBytes).
	ReplaysDir     string
	ReplayMaxBytes int64
	Heroes         *catalog.GameHeroes
	// Spawnable is Heroes and, after them, every NPC body of the install's hero records (graph.Body.NPC): what a bot can be.
	// The hero select and a player's own hero are Heroes alone.
	Spawnable *catalog.GameHeroes
	// BotSkins are the skins a hero bot may wear by hero GUID: the item table's Skin unlocks (data/lobby_items_174.json),
	// one entry per skin. A hero that is missing has none (an NPC) and its bots keep the hero's own look.
	BotSkins map[uint64][]gamehost.Skin
	// Encounter is the Archives mission's encounter script (archives.LoadEncounter, encounter.go); nil without its data.
	Encounter *archives.Encounter
	Maps      *catalog.GameMaps
	Movers    *mover.Movers
	Collision *collision.Library
	Graphs    *graph.Store
	// Models are the bodies' models (skeletons, the clips' first frames, hit volumes) read from the graph data (package models);
	// nil: none is known.
	Models *models.Library
	// AimSheets read the aim sheets a body's set poses its bones with from the install at run time (aimsheet; nil: none, the
	// held entities stay on the unaimed pose).
	AimSheets *aimsheet.Reader
	// RayFilters are the install's cast filter assets and RayReceivers its ray-cast receivers, read from the graph data
	// (graph.Store.RayFilters, RayReceivers): which category of the map a cast meets and which entities it counts.
	RayFilters   *rayfilter.Table
	RayReceivers *rayfilter.Receivers
	// Casts are the words the casts' entity stage tests an entity by (ReadCastNumbers).
	Casts CastNumbers
	// ClipBit is the category bit that marks, beside the team proxies, the clip geometry only characters meet (the client-constants
	// table's match.kill_floor.clip_bit: the kill floor, killvolumes.go).
	ClipBit int
	// MadeKind is the kind bits of the filter word of a made entity with a health component (the client-constants table's
	// entities.kind, entities.Config.Kind).
	MadeKind uint64
	// ClientLead is how far the client leads the packet frame at most, in command frames, which bounds how far past its clock a
	// player's command is taken (the client-constants table's commands.client_lead, commands.Pace).
	ClientLead int
	// Records are the client's numbers of a remote body's movement records, by which it poses the bots (bots_seen.go).
	Records RecordNumbers
	// Flights are the numbers of a training bot's flight after a push (botknock.go).
	Flights FlightNumbers
	// Names are the version tables' names every statescript the match runs reads (expr.NewNames, built in Load).
	Names   *expr.Names
	Encoder *statescript.Encoder
	// Messages is the game link's codec (the kill cam reel encodes its kill feed notices with it; nil: no kill cam).
	Messages *messages.Codec
	Bots     *bots.Table
	Objects  *mapobjs.Table
	// Breakables are the maps' props that break (nil: none).
	Breakables *breakables.Table
	Stats      *stats.Data
	Pools      *pools.Table
	// Comms are the communication wheel's options, the emotes' animations and the voice sets; nil: no wheel and no voice.
	Comms *comms.Tables
	// Fire is the On Fire scoring with the game's table; nil: the tracker's numbers alone (onfire.Default), under which
	// only the graphs' scored events earn fire.
	Fire *onfire.Rules
	// HeroOptions are the heroes' options with their defaults, the only variables a client's 21604 sets; nil: none is
	// set.
	HeroOptions *heroptions.Table
	Settings    Settings
	Log         logx.Logger
	// Workshop reads the Workshop's catalogue and display names once, for the matches that run a text export
	// (Settings.WorkshopFile); nil: no install to read the names from, a set export is refused with a warning.
	Workshop *WorkshopSource
	// Achievements are the game's achievements, whose statescript criteria a queue match reports (achievements.go); nil:
	// none.
	Achievements *catalog.Achievements
	// Rand is the random source of the statescript expressions; nil: the VM's own.
	Rand expr.Rand
}

// spawnable is the table a bot's hero is taken from: Spawnable, else the playable heroes (a Deps made by hand).
func (m *Match) spawnable() *catalog.GameHeroes {
	if m.deps.Spawnable != nil {
		return m.deps.Spawnable
	}
	return m.deps.Heroes
}

// pickable is a hero the player may take: a playable one, or the NPC it plays or SwitchHero (.hero) gave it. A client can send any hero as
// its hero select's pick, so an NPC is never one by the pick alone.
func (m *Match) pickable(p *Player, guid uint64) (catalog.GameHero, bool) {
	if hero, ok := m.deps.Heroes.Get(guid); ok {
		return hero, true
	}
	hero, ok := m.spawnable().Get(guid)
	return hero, ok && p != nil && (guid == p.hero.GUID || guid == p.given)
}

// spawnableHeroes is the playable heroes and, after them, the bodies of the graph data that are no playable hero's (the NPCs, the
// Practice Range's and the tutorial's robots) as heroes of their own: the hero record's GUID, the name of its text (a record with
// none is named by its GUID), the body.
func spawnableHeroes(playable *catalog.GameHeroes, store *graph.Store) *catalog.GameHeroes {
	var records []catalog.GameHero
	for _, guid := range store.BodyGUIDs() {
		b := store.Bodies()[guid]
		if _, known := playable.Get(b.Hero); !known {
			_, moves := b.ComponentFields[stuname.STUCharacterMoverComponent]
			profile, err := store.AIDifficultyProfile(b.GUID, guidname.IdentifierDifficultyNormal)
			pools := slices.ContainsFunc(b.Graphs, func(g graph.BodyGraph) bool { return g.Graph == talonPoolsGraph })
			records = append(records, catalog.GameHero{GUID: b.Hero, Name: b.Name, Body: b.GUID, NoMover: !moves,
				ByDifficulty: err == nil && len(profile) > 0 || pools})
		}
	}
	return playable.WithSpawnable(records)
}

// castCategory is the category of the map a cast with the filter asset meets: the asset's m_category folded
// , else the shots' category (HYPOTHESIS for an asset that leaves
// m_category out, gap-probe-filter), as driver.BodyWorld.castCategory gives the body scripts' casts.
func (d *Deps) castCategory(filter uint64) int {
	if c, ok := d.RayFilters.Category(filter); ok {
		return int(c)
	}
	return collision.Shots
}

// speedsOf is a bot body's walking numbers.
// A body with no mover cannot walk: all of them are zero.
func (d *Deps) speedsOf(body uint64) bots.Speeds {
	v, ok := d.Movers.Find(body, d.Log)
	if !ok {
		return bots.Speeds{}
	}
	return bots.Speeds{Run: v.RunForward, Accel: v.AccelGround * v.RunForward, Brake: v.DecelGroundBase * v.RunForward}
}

// restOf is the spring's offset at rest, in the steps a movement record counts in; 0 for a definition with no mover, which
// has no spring.
func (d *Deps) restOf(definition uint64) int {
	v, ok := d.Movers.Find(definition, d.Log)
	if !ok {
		return 0
	}
	return d.Movers.RestSteps(v)
}

// gravityOf is the gravity scale a body of the definition carries in its movement records (state +24, which the client's
// getter reads at +0x458 and its step multiplies by the world's 10 m/s^2, mover.world_gravity): its mover record's
// gravity_scale (MEASURED 1.75 in every body of the 1.74 graph data with a mover, mover.Movers.Default), or Movers.Default's
// where the definition has no mover record.
func (d *Deps) gravityOf(definition uint64) float64 {
	if v, ok := d.Movers.Find(definition, d.Log); ok {
		return v.GravityScale
	}
	return d.Movers.Default().GravityScale
}

// nodes is the node classes the match's scripts run: every generic class.
func (d *Deps) nodes() *runtime.Registry { return nodes.Shared() }
