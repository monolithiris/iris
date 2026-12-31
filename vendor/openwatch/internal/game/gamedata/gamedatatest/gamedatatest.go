// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package gamedatatest gives tests the graph data store made from the player's install,
// or, with no install, the graph data made from one earlier (a data pack in the cache folder). With neither they are skipped.
package gamedatatest

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/clientprofile"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/paths"
	"openwatch/internal/testutil"
)

// CacheEnv is the environment variable that names the folder of the made data when it is not the repository's local/cache.
// tools/go.py sets it to the main checkout's folder, so the worktrees of a clone and the tree the gate exports share one.
const CacheEnv = "OPENWATCH_CACHE"

// RepoRoot is the folder with go.mod above the test's working directory.
func RepoRoot(t testing.TB) string {
	t.Helper()
	return testutil.RepoRoot(t)
}

// Game returns the local install executable path configured via OW_CLIENT_EXE or local/game_path.txt,
// skipping the test if no local install is configured.
func Game(t testing.TB) string {
	t.Helper()
	return testutil.Game(t)
}

// GameIfAny returns the local install executable path if configured, or "" without skipping.
func GameIfAny(t testing.TB) string {
	t.Helper()
	return testutil.GameIfAny(t)
}

// Cache is the folder of the made data for tests: CacheEnv's, else the repository's local/cache.
func Cache(t testing.TB) string {
	t.Helper()
	if dir := os.Getenv(CacheEnv); dir != "" {
		return dir
	}
	return filepath.Join(RepoRoot(t), "local", "cache")
}

var (
	once        sync.Once
	store       *graph.Store
	err         error
	profileOnce sync.Once
	profileErr  error
)

func ensureProfile(t testing.TB, game string) {
	t.Helper()
	if game == "" {
		return
	}
	profilePath := clientprofile.DefaultPath(filepath.Join(RepoRoot(t), "local"))
	profileOnce.Do(func() {
		prof, perr := clientprofile.LoadOrPrepare(profilePath, game)
		if perr != nil {
			profileErr = perr
			return
		}
		profileErr = clientprofile.Apply(prof)
	})
	if profileErr != nil {
		t.Fatal(profileErr)
	}
}

// Graphs is the graph store of the player's install, loaded once per process; without an install, the newest graph data
// made from one in the cache folder (a data pack's), and skipped when there is neither.
func Graphs(t testing.TB) *graph.Store {
	t.Helper()
	game, cache := GameIfAny(t), Cache(t)
	ensureProfile(t, game)
	data, dataErr := paths.FindData()
	if dataErr != nil {
		t.Fatal(dataErr)
	}
	once.Do(func() { store, err = gamedata.Load(game, cache, data) })
	if errors.Is(err, gamedata.ErrNoInstall) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// Source is the player's install opened as graphmap reads it; the test is skipped when there is none.
func Source(t testing.TB) *gamedata.Source {
	t.Helper()
	game := Game(t)
	ensureProfile(t, game)
	root, err := casc.GameRoot(game)
	if err != nil {
		t.Fatal(err)
	}
	src, err := gamedata.OpenSource(root)
	if err != nil {
		t.Fatal(err)
	}
	return src
}
