// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Custom game rule enum values for post-match room behavior. 0 is unset and rejected by the client.

package handlers

// CGPerformTeamShuffleRule
const (
	EveryMatchPerformRule  = 1
	OnMapFinishPerformRule = 2
	NeverPerformRule       = 3
)

// CGNextMapRule
const (
	InOrderNextMapRule   = 1
	RandomNextMapRule    = 2
	CalculateNextMapRule = 3
)

// CGMapChangeRule
const (
	EveryMapChangeRule       = 1
	OnMapFinishMapChangeRule = 2
	NeverMapChangeRule       = 3
)

// CGBackToLobbyRule
const (
	EveryMatchBackToLobbyRule  = 1
	OnMapFinishBackToLobbyRule = 2
	NeverBackToLobbyRule       = 3
)
