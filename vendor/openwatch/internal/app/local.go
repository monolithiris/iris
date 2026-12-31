// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"os"
	"path/filepath"

	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/datapack"
	"openwatch/internal/paths"
)

// The data made on this PC from the player's own install (D7) lives in the local folder: the maps' collision caches,
// the install's location. The install itself is only read.

// collisionCache is the folder of the maps' collision caches.
func collisionCache(p paths.Paths) string { return datapack.Default(p).Collision }

// packOf is the data pack the server reads: the configuration's, else its own folders.
func packOf(cfg Config, p paths.Paths) datapack.Pack {
	if cfg.Pack != "" {
		return datapack.At(cfg.Pack)
	}
	return datapack.Default(p)
}

// keepGame writes the game's path where the collision library reads it, unless it is there already.
func keepGame(file, game string) error {
	if kept, err := keptText(file); err == nil && kept == game {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return fileutil.WriteAtomic(file, []byte(game+"\n"), 0o644)
}

// installRoot is the install folder of the game, when its executable sits in one that holds the game's data.
func installRoot(game string) (string, bool) {
	root, err := casc.GameRoot(game)
	return root, err == nil
}
