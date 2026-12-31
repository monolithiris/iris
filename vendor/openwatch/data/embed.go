// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

// Package data embeds the version tables the code reads at start-up; the other files of this folder are read from disk
// by their loaders.
package data

import _ "embed"

// StatescriptIDs is statescript_ids_174.json: the graphs, node positions, states, variables, game messages, parameters and
// asset GUIDs the code names (package script/ids).
//
//go:embed statescript_ids_174.json
var StatescriptIDs []byte

// StatescriptRoles is statescript_roles_174.json: which class and field plays each role of the statescript VM
// (package script/roles).
//
//go:embed statescript_roles_174.json
var StatescriptRoles []byte

// ClientConstants is client_constants_174.json: gameplay and simulation constants (timings, lags, margins, windows,
// thresholds, flag words), each with its value, unit, and behavioral note (package clientconst).
//
//go:embed client_constants_174.json
var ClientConstants []byte

// PlayerSettings is player_settings_174.json: the player settings table 0x0C880000000000E0 with each setting's Default, the
// value the client reads for a key the player has not saved (package script/expr, STUConfigVarGetLocalPPlayerSetting).
//
//go:embed player_settings_174.json
var PlayerSettings []byte

// BotHeroes is bot_heroes.json: the vs-AI fillers' play per hero, the server's own hand-tuned design (package match, botheroes.go).
//
//go:embed bot_heroes.json
var BotHeroes []byte
