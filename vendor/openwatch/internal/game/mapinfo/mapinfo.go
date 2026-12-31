// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package mapinfo describes a map to a person: its objects, routes and kill volumes, as the admin acts map.objects, map.routes and
// map.volumes answer them (docs/ADMIN-PROTOCOL.md). It reads the tables the matches are made of and computes nothing they use. The
// tables are shared with the running matches, so nothing that comes from them is written to.
package mapinfo

import (
	"errors"
	"fmt"
	"math"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/graph"
)

// ErrNoMap says that the data has nothing on the map.
var ErrNoMap = errors.New("mapinfo: no data for the map")

// Source is the tables a map is described from. Table and Modes may be nil.
type Source struct {
	Graphs *graph.Store
	Table  *mapobjs.Table
	Bots   *bots.Table
	Modes  func(mapGUID uint64) []uint64 // the game modes that list the map
}

// stands reports whether what carries the mode identifier is answered: with no mode asked for, everything is.
func (s Source) stands(mode *uint64, identifier uint64) bool {
	return mode == nil || identifier == 0 || s.Table.Lists(*mode, identifier)
}

// short is an identifier or a tag as the replies write it: hex digits without padding.
func short(id uint64) string { return fmt.Sprintf("0x%X", id) }

func round(v, parts float64) float64 { return math.Round(v*parts) / parts }

// place is a position or a half size, to the millimetre.
func place(v [3]float64) [3]float64 {
	return [3]float64{round(v[0], 1e3), round(v[1], 1e3), round(v[2], 1e3)}
}

// quat is a rotation, to the sixth decimal.
func quat(q [4]float64) [4]float64 {
	return [4]float64{round(q[0], 1e6), round(q[1], 1e6), round(q[2], 1e6), round(q[3], 1e6)}
}
