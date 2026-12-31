// Package gameload opens the game data the Go helpers under tools/ read: the parsed graph store (the one the server
// loads) and the install's asset source, both found the way tools/go.py and the tests find them.
//
// The install is OW_CLIENT_EXE (the client executable), OW_INSTALL, or OW174_INSTALL (the folder that holds _retail_); the graph
// store's cache folder is OPENWATCH_CACHE, else local/cache of the main checkout. The repository's data folder is found
// above the working directory, so a helper runs from the repository root: python tools/go.py run ./tools/NAME ARGS.
package gameload

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/paths"
)

// Game is the game path the environment names: OW_CLIENT_EXE, else OW_INSTALL, else OW174_INSTALL, else "".
func Game() string {
	if exe := os.Getenv("OW_CLIENT_EXE"); exe != "" {
		return exe
	}
	if dir := os.Getenv("OW_INSTALL"); dir != "" {
		return dir
	}
	return os.Getenv("OW174_INSTALL")
}

// mainCheckout is the main checkout of a linked worktree (its .git is a file naming <main>/.git/worktrees/<name>), else
// root itself.
func mainCheckout(root string) string {
	raw, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil {
		return root
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, "gitdir:") {
		return root
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(root, gitdir)
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(filepath.Clean(gitdir))))
}

// Cache is the graph store's cache folder: OPENWATCH_CACHE, else local/cache of the main checkout above dataDir.
func Cache(dataDir string) string {
	if dir := os.Getenv("OPENWATCH_CACHE"); dir != "" {
		return dir
	}
	return filepath.Join(mainCheckout(filepath.Dir(dataDir)), "local", "cache")
}

// Store is the parsed graph store: made from the install (and kept in the cache folder), or, with no install, the
// newest graph data made earlier that this program can read.
func Store() (*graph.Store, error) {
	dir, err := paths.FindData()
	if err != nil {
		return nil, err
	}
	game := Game()
	if game != "" {
		if info, err := os.Stat(game); err == nil && info.IsDir() {
			game = filepath.Join(game, "data")
		}
	}
	return gamedata.Load(game, Cache(dir), dir)
}

// Root is the install folder (the one with .build.info) the environment names.
func Root() (string, error) {
	game := Game()
	if game == "" {
		return "", errors.New("no install: set OW_INSTALL (the folder that holds _retail_) or OW_CLIENT_EXE")
	}
	if info, err := os.Stat(game); err == nil && info.IsDir() {
		if _, err := os.Stat(filepath.Join(game, ".build.info")); err == nil {
			return game, nil
		}
		game = filepath.Join(game, "data")
	}
	return casc.GameRoot(game)
}

// Source is the install's asset source.
func Source() (*gamedata.Source, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return gamedata.OpenSource(root)
}

// ParseHex is a hex number with or without 0x.
func ParseHex(s string) (uint64, error) {
	return strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X"), 16, 64)
}

// ResolveGUID is the GUID an argument names: a hex GUID with or without 0x, or TTT:IDX (file type and index in hex, such
// as 003:12E0), looked up in the install.
func ResolveGUID(src *gamedata.Source, a string) (uint64, error) {
	if t, idx, ok := strings.Cut(a, ":"); ok {
		tt, e1 := strconv.ParseUint(t, 16, 16)
		ii, e2 := strconv.ParseUint(idx, 16, 32)
		if e1 != nil || e2 != nil {
			return 0, fmt.Errorf("bad TTT:IDX %q (want hex type and hex index, e.g. 003:12E0)", a)
		}
		for _, c := range src.All() {
			if uint64(casc.AssetType(c)) == tt && c&0xFFFFFFFF == ii {
				return c, nil
			}
		}
		return 0, fmt.Errorf("no asset of type %03X with index %X in the install", tt, ii)
	}
	g, err := ParseHex(a)
	if err != nil {
		return 0, fmt.Errorf("bad GUID %q (hex with or without 0x, or TTT:IDX)", a)
	}
	return g, nil
}
