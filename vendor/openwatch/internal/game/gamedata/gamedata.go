// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package gamedata makes the statescript graph data from the player's own install and keeps it on this PC (decision D7). It opens
// the install's content manifests with internal/game/stu, and stu/graphmap turns the assets into the records the runtime reads.
// That takes seconds and about 1 GB of memory, so it happens once: the result goes into a cache file, which later starts and
// the other processes read.
//
// The cache file is named by what decides its content: the install's build number, DecoderVersion, the version of the
// code that reads the install (casc, stu, stu/schema, stu/graphmap), and a digest of the data file the build starts from
// (graphmap.ExtraBodiesFile). A change to the code that changes what comes out must raise DecoderVersion, or the old file
// is read and nothing fails; graphmap's package comment says so. The name says all of it, so the file is found without
// the install: a server on a PC without the game, given the files made from the player's install (openwatch data build,
// internal/game/datapack), reads a compatible file with the same input digest.
//
// The cache folder is paths.Paths.Cache (local/cache, untracked). It lies outside the tree the gate exports and cleans on every run,
// and the worktrees of a clone can share one: tools/go.py points every test run at the main checkout's.
//
// Several processes can want a missing file at once, as the test binaries of one run do, and they make it one at a
// time: the first locks a file beside it, the others wait for it and read what it wrote; the lock is the
// system's, which lets it go when its process ends however it ends. The file appears whole or not at all (written to a name of its own, then
// renamed).
package gamedata

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// DecoderVersion is the version of the code that makes the graph data from an install (see the package comment: a change of what
// comes out raises it).
const DecoderVersion = 130 // Has the voice set of the narrator of Junkenstein's Revenge; 129 has the entity variables of a placeable that runs no graph.

// ErrNoInstall is wrapped by the errors for a game path that leads to no install with its data.
var ErrNoInstall = errors.New("gamedata: no game install")

const (
	// lockWait is how long a process waits for the build of another before it gives up.
	lockWait = 15 * time.Minute
	// lockPoll is the pause between two tries for the lock.
	lockPoll = 200 * time.Millisecond
)

// ReadGamePath reads the file with the game's path, one line: the Overwatch.exe picked on the first start.
func ReadGamePath(file string) (string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrNoInstall, err)
	}
	return strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF")), nil
}

// Made says where the graph data a process reads came from.
type Made struct {
	File        string // the cache file
	Build       int    // the install's build number
	FromInstall bool   // the install was there (and the file was made from it if it was missing); false: the file alone
}

// Load is the graph store of the install the game path names (an Overwatch.exe), made once and kept in cacheDir; with no
// game path, or one that names no install with its data, the store of the newest file made earlier (Find). The data folder
// holds the extra bodies' file the build starts from.
func Load(game, cacheDir, dataDir string) (*graph.Store, error) {
	store, _, err := Open(game, cacheDir, dataDir)
	return store, err
}

// Open is Load, and says which file it read.
func Open(game, cacheDir, dataDir string) (*graph.Store, Made, error) {
	raw, made, err := graphs(game, cacheDir, dataDir)
	if err != nil {
		return nil, made, err
	}
	store, err := graph.Parse(raw)
	return store, made, err
}

// Graphs is the JSON graph.Parse reads, for the install the game path names, or from the newest file made earlier when
// there is no install. It is read from the cache file (built first when the file is not there and the install is); nothing
// is kept here, but the store Parse makes keeps the bytes (about 56 MB) for its graphs, which it decodes when one is asked
// for: a process holds the bytes and the graphs it used, not all the graphs decoded (over 300 MB, which every test binary
// that loaded the data used to hold).
func Graphs(game, cacheDir, dataDir string) ([]byte, error) {
	raw, _, err := graphs(game, cacheDir, dataDir)
	return raw, err
}

func graphs(game, cacheDir, dataDir string) ([]byte, Made, error) {
	inputs, err := inputsDigest(dataDir)
	if err != nil {
		return nil, Made{}, err
	}
	root, build, installErr := installBuild(game)
	if installErr != nil {
		made, err := Find(cacheDir, dataDir)
		if err != nil {
			return nil, made, fmt.Errorf("%w: %v; %v", ErrNoInstall, installErr, err)
		}
		raw, err := readGzip(made.File)
		return raw, made, err
	}
	made := Made{File: CacheFile(cacheDir, build, inputs), Build: build, FromInstall: true}
	raw, err := cached(made.File, func() ([]byte, error) { return buildFrom(root, dataDir) })
	return raw, made, err
}

// installBuild is the install folder and build number of the game path's install.
func installBuild(game string) (string, int, error) {
	if game == "" {
		return "", 0, errors.New("no game path")
	}
	root, err := casc.GameRoot(game)
	if err != nil {
		return "", 0, err
	}
	build, err := casc.BuildNumber(root)
	if err != nil {
		return "", 0, err
	}
	return root, int(build), nil
}

// CacheFile is the name of the graph data of a build in cacheDir, for this decoder and this data folder's inputs.
func CacheFile(cacheDir string, build int, inputs string) string {
	return filepath.Join(cacheDir, fmt.Sprintf("graphs-%d-d%d-%s.json.gz", build, DecoderVersion, inputs))
}

// Find reads the newest build for the current decoder and inputs, then tries older released packs.
func Find(cacheDir, dataDir string) (Made, error) {
	inputs, err := inputsDigest(dataDir)
	if err != nil {
		return Made{}, err
	}
	for _, version := range [...]int{DecoderVersion, 129, 128, 127, 126, 125, 123, 122, 120, 119} {
		pattern := filepath.Join(cacheDir, fmt.Sprintf("graphs-*-d%d-%s.json.gz", version, inputs))
		files, _ := filepath.Glob(pattern)
		best := Made{}
		for _, file := range files {
			var build int
			if _, err := fmt.Sscanf(filepath.Base(file), "graphs-%d-", &build); err != nil {
				continue
			}
			if best.File == "" || build > best.Build {
				best = Made{File: file, Build: build}
			}
		}
		if best.File != "" {
			return best, nil
		}
	}
	others, _ := filepath.Glob(filepath.Join(cacheDir, "graphs-*.json.gz"))
	if len(others) > 0 {
		return Made{}, fmt.Errorf("no graph data in %s for decoder version %d and inputs %s (found %d file(s) made by another version: make it again with openwatch data build)",
			cacheDir, DecoderVersion, inputs, len(others))
	}
	return Made{}, fmt.Errorf("no graph data in %s: make it from an install with openwatch data build --game <Overwatch.exe>", cacheDir)
}

// inputsDigest is the first eight hex digits of the SHA-256 of the data file the build starts from.
func inputsDigest(dataDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, graphmap.ExtraBodiesFile))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:4]), nil
}

// cached is the content of a cache file. When the file is missing or does not read, one process fills it, under a lock on the
// file, and the others wait for that.
func cached(file string, fill func() ([]byte, error)) ([]byte, error) {
	if raw, err := readGzip(file); err == nil {
		return raw, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return nil, err
	}
	unlock, err := lock(file + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	// whoever held the lock before may have written the file by now
	if raw, err := readGzip(file); err == nil {
		return raw, nil
	}
	raw, err := fill()
	if err != nil {
		return nil, err
	}
	if err := writeGzip(file, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// errHeld is lockFile's error for a lock another process holds.
var errHeld = errors.New("gamedata: the lock is held")

// lock takes the lock on the file at path (lockFile) and waits for a held one. A lock file nobody holds, as a killed server
// leaves one, is free: not judged by the process id in it, which a container's next server has too (#183). The returned
// function releases it.
func lock(path string) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		unlock, err := lockFile(path)
		if err == nil {
			return unlock, nil
		}
		if !errors.Is(err, errHeld) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("gamedata: %s is held by another process for more than %v", path, lockWait)
		}
		time.Sleep(lockPoll)
	}
}

// buildFrom reads the install at root and maps its graphs: the JSON that goes into the cache file.
func buildFrom(root, dataDir string) ([]byte, error) {
	extra, err := graphmap.ReadExtraBodies(dataDir)
	if err != nil {
		return nil, err
	}
	res, err := OpenSource(root)
	if err != nil {
		return nil, err
	}
	reg, err := schema.Builtin()
	if err != nil {
		return nil, err
	}
	m := graphmap.NewMapper(reg)
	roster, err := m.Roster(res, extra)
	if err != nil {
		return nil, err
	}
	// every other hero record of the install (a training or mission character) is a body a bot can be, kept as an NPC
	spawnable, err := m.SpawnRoster(res)
	if err != nil {
		return nil, err
	}
	known := map[uint64]bool{}
	for _, h := range roster {
		known[h.Body] = true
	}
	for _, h := range spawnable {
		if !known[h.Body] {
			h.NPC = true
			roster = append(roster, h)
			known[h.Body] = true
		}
	}
	collected, err := m.Collect(res, roster)
	if err != nil {
		return nil, err
	}
	return collected.JSON()
}

func readGzip(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// A gzip file ends with its inflated size. With it the content goes into one buffer of the right length; a buffer that doubles as
	// it grows leaves up to twice the data as garbage in every process.
	var size uint32
	if info, err := f.Stat(); err == nil && info.Size() >= 4 {
		var tail [4]byte
		if _, err := f.ReadAt(tail[:], info.Size()-4); err == nil {
			size = binary.LittleEndian.Uint32(tail[:])
		}
	}
	zr, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return nil, err
	}
	buf := bytes.NewBuffer(make([]byte, 0, int(size)+bytes.MinRead))
	if _, err := buf.ReadFrom(zr); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeGzip writes a file compressed, whole or not at all: under a name of its own first, then renamed to path.
func writeGzip(path string, raw []byte) error {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
