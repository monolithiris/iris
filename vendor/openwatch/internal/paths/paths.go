// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package paths says where things live on disk. Everything is relative to the repository folder,
// except writable/runtime state when OPENWATCH_CONFIG_DIR points to a separate persistent directory
// (for example /config inside a read-only container image).
package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// ConfigDirEnv overrides where writable state and configuration files live (local/, logs/, profiles/,
// addons/, profile.json, default_account.txt, matchmaking.json, addons.json) while keeping read-only
// repository assets (data/) under Root.
const ConfigDirEnv = "OPENWATCH_CONFIG_DIR"

// Paths holds every file and folder the server reads or writes. It is a plain value built once in
// cmd/ and passed down; tests build one over a temporary folder.
type Paths struct {
	Root string

	Data string // read-only game data (JSON)

	Local string // data made on this PC from the player's own game install; never tracked
	Cache string // the graph data, made once from the install and read by every start and every process

	BnetDescriptors string // optional local protobuf descriptors for the login RPC protocol

	Logs            string
	ReplaysIncoming string // each match's whole recording while it is written, until the lobby takes it into Replays
	LogFile         string // the server's rotating log
	GameLog         string // the game's own output

	Profiles       string // one JSON file per account
	Template       string // the profile new accounts start from
	DefaultAccount string // the account a started game logs in as
	Matchmaking    string // the settings per queue card
	Addons         string // the optional add-ons, a folder each
	AddonsFile     string // which add-ons are enabled, with their arguments if any
	AddonsLegacy   string // where the record of an install (app.InstallRecordDir) was before; read once, to move it

	Operator        string // what the operator chose: the forced map, the players that start a match, the settings
	Passwords       string // the password records: verifiers, bans, admins, and the secret the fakes are made from
	SignOnSessions  string // the password sign-in's live sessions while the server is stopped (D45)
	BarredAddresses string // the addresses of banned accounts (signon.Config.BarredPath)
	AuditLog        string // the hash-chained log of the admin acts
	AuditHead       string // the audit log's head after the last act, kept apart from the log
	AdminDir        string // where the running server leaves the admin surface's address and token

	GamePathFile string // the local game client executable picked on the first start

	Voice string // the voice server config and what the game may reach for it; none: no voice chat

	Replays string // the whole-match replays of the Replays tab and their index
}

// New returns the default layout under root, redirecting writable state to OPENWATCH_CONFIG_DIR when set.
func New(root string) Paths {
	state := root
	if dir := strings.TrimSpace(os.Getenv(ConfigDirEnv)); dir != "" {
		state = filepath.Clean(dir)
	}
	return NewWithState(root, state)
}

// NewWithState returns the layout with read-only assets under root and writable state under stateRoot.
func NewWithState(root, stateRoot string) Paths {
	joinRoot := func(parts ...string) string { return filepath.Join(append([]string{root}, parts...)...) }
	joinState := func(parts ...string) string { return filepath.Join(append([]string{stateRoot}, parts...)...) }
	logs := joinState("logs")
	local := joinState("local")
	return Paths{
		Root: root,

		Data: joinRoot("data"),

		Local: local,
		Cache: filepath.Join(local, "cache"),

		BnetDescriptors: joinRoot("data", "bnet_descriptors.pb"),

		Logs:            logs,
		ReplaysIncoming: filepath.Join(local, "replays", "incoming"),
		LogFile:         filepath.Join(logs, "openwatch.log"),
		GameLog:         filepath.Join(logs, "game.log"),

		Profiles:       joinState("profiles"),
		Template:       joinState("profile.json"),
		DefaultAccount: joinState("default_account.txt"),
		Matchmaking:    joinState("matchmaking.json"),
		Addons:         joinState("addons"),
		AddonsFile:     joinState("addons.json"),
		AddonsLegacy:   filepath.Join(local, "addons"),

		Operator:        filepath.Join(local, "operator.json"),
		Passwords:       filepath.Join(local, "passwords.json"),
		SignOnSessions:  filepath.Join(local, "signon_sessions.json"),
		BarredAddresses: filepath.Join(local, "barred_addresses.json"),
		AuditLog:        filepath.Join(local, "audit.log"),
		AuditHead:       filepath.Join(local, "audit_head.txt"),
		AdminDir:        local,

		GamePathFile: filepath.Join(local, "game_path.txt"),

		Voice: filepath.Join(local, "voice.json"),

		Replays: filepath.Join(local, "replays"),
	}
}

// WithDataDir keeps profiles and logs in dir instead (the tests and --data-dir use it). The
// template and the read-only data stay where they were.
func (p Paths) WithDataDir(dir string) Paths {
	p.Profiles = filepath.Join(dir, "profiles")
	p.LogFile = filepath.Join(dir, "openwatch.log")
	return p
}

// WithTemplate uses template as the profile new accounts start from.
func (p Paths) WithTemplate(template string) Paths {
	p.Template = template
	return p
}
