// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

// Region is an account region: the country the client is shown in its hello (20500) and the shop's currency (26400).
type Region struct {
	Code     string
	Country  string // ISO 3166 alpha-3
	Currency int    // ISO 4217 numeric
}

// Regions lists the regions a profile can have.
var Regions = []Region{
	{"US", "USA", 840},
	{"EU", "DEU", 978},
	{"GB", "GBR", 826},
	{"RU", "RUS", 643},
}

// DefaultRegion is the region of a profile that has none, or a code we do not know.
const DefaultRegion = "US"

// GameRegions are the servers a player plays on. The lobby sends the number in 20500 and the Top 500 boards are
// kept per game region.
var GameRegions = map[string]int{"americas": 1, "europe": 2, "asia": 3}

// DefaultGameRegion is the game region of a profile that has none.
const DefaultGameRegion = "americas"

// GameRegionNumber is the number the client is sent for a game region name.
func GameRegionNumber(name string) int {
	if n, ok := GameRegions[name]; ok {
		return n
	}
	return GameRegions[DefaultGameRegion]
}

// RegionOf returns the region with this code, or the default region.
func RegionOf(code string) Region {
	for _, r := range Regions {
		if r.Code == code {
			return r
		}
	}
	return RegionOf(DefaultRegion)
}
