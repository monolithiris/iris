// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package datapack makes, from the player's own install, everything the server reads of the game, and reads it back where
// no install is: a data pack. It holds no game file. What it holds is data extracted from the install (D7): the statescript
// graph data (internal/game/gamedata), each map's collision (internal/game/collision's cache files) and the physics of the
// map objects' models (props.Rig: their collision shapes and the nodes those hang on, not the models). Models for drawing,
// textures, sounds, strings and the archives themselves stay in the install.
//
// A pack is a folder:
//
//	pack.json                              what it was made from (Manifest)
//	graphs-<build>-d<decoder>-<inputs>.json.gz   the graph data, as gamedata names and reads it
//	models-<build>-r<RigVersion>.json.gz   the rigs, by definition
//	collision/<map>.col                    each map's collision, as the collision library names and reads it
//	collision/<map>.nav                    each map's navigation (nav.Grid.Encode: the cells' voxel trees), beside it
//	addons/<name>/                         what an add-on's data hook made from the install (internal/addons/data.go), in the
//	                                       add-on's own format, for a server with a pack and no install
//
// The server's own folders are a pack too: local/cache holds the graph data and the rigs, local/collision the maps
// (Default). `openwatch data build` fills one from an install; `openwatch serve --pack <folder>` reads one.
package datapack

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
	"openwatch/internal/settle"
)

// RigVersion is the version of what props.ModelRig reads of a model; raise it with a change to that reader that changes
// what comes out, or to the definitions the graph data gives a model, or a pack made earlier is read as it is.
const RigVersion = 8

// Format is the version of a pack's layout and of its manifest. It goes up when a file the server reads from a pack moves or changes
// its form. The add-ons' part (Manifest.Addons and the folder) did not raise it: the server needs neither, an older reader
// passes over both, and an older pack has none.
const Format = 1

// Pack is where a pack's files are.
type Pack struct {
	Dir       string // the graph data, the rigs and the manifest
	Collision string // the maps' collision cache files
}

// AddonsDir is the folder of the add-ons' data. The server's own pack (local/cache) has one too: a server with no install and no
// --pack then looks where `openwatch data build` writes.
func (p Pack) AddonsDir() string { return filepath.Join(p.Dir, "addons") }

// Default is the server's own pack: local/cache and local/collision.
func Default(p paths.Paths) Pack {
	return Pack{Dir: p.Cache, Collision: filepath.Join(p.Local, "collision")}
}

// At is a pack in one folder, its maps' collision in its collision folder.
func At(dir string) Pack {
	return Pack{Dir: dir, Collision: filepath.Join(dir, "collision")}
}

// Manifest is pack.json: what the pack was made from and what it holds.
type Manifest struct {
	Format         int       `json:"format"`
	Build          int       `json:"build"`
	DecoderVersion int       `json:"decoderVersion"`
	RigVersion     int       `json:"rigVersion"`
	CacheVersion   int       `json:"collisionVersion"`
	NavVersion     int       `json:"navigationVersion"`
	Made           time.Time `json:"made"`
	Graphs         string    `json:"graphs"` // the graph data's file name
	Models         string    `json:"models"` // the rigs' file name
	Maps           int       `json:"maps"`   // maps whose collision was made
	MapsFailed     []string  `json:"mapsFailed,omitempty"`
	Navigations    int       `json:"navigations"` // maps whose navigation was made (a map may have none)
	NavFailed      []string  `json:"navigationsFailed,omitempty"`
	Rigs           int       `json:"rigs"` // definitions with a rig
	RigsFailed     []string  `json:"rigsFailed,omitempty"`
	// Addons are the add-ons the core made a folder for, in the order they ran (WriteAddons); missing in an older pack and where no
	// add-on has a data hook or event presets. It tells of the folders that are there: Build keeps the list of the pack it makes
	// again, since the folders stay until the add-ons' step, which replaces the list when it ends.
	Addons []AddonData `json:"addons,omitempty"`
}

// AddonData is how the making of an add-on's data went. OK means that addons/<Name> has it.
type AddonData struct {
	Name  string    `json:"name"`
	Made  time.Time `json:"made"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"` // why it failed
}

func (p Pack) manifestPath() string { return filepath.Join(p.Dir, "pack.json") }

// ModelsFile is the name of a build's rigs in the pack.
func (p Pack) ModelsFile(build int) string {
	return filepath.Join(p.Dir, fmt.Sprintf("models-%d-r%d.json.gz", build, RigVersion))
}

// ReadManifest is the pack's manifest; os.ErrNotExist when the pack was never built (the server's own folders filled one
// map and one model at a time hold none).
func (p Pack) ReadManifest() (Manifest, error) {
	raw, err := os.ReadFile(p.manifestPath())
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", p.manifestPath(), err)
	}
	return m, nil
}

// Rigs are the rigs of a build in the pack, by definition; none (and no error) when the pack holds none for the build.
func (p Pack) Rigs(build int) (map[uint64]props.Rig, error) {
	raw, err := readGzip(p.ModelsFile(build))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var byText map[string]props.Rig
	if err := json.Unmarshal(raw, &byText); err != nil {
		return nil, fmt.Errorf("%s: %w", p.ModelsFile(build), err)
	}
	out := make(map[uint64]props.Rig, len(byText))
	for text, rig := range byText {
		definition, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: definition %q: %w", p.ModelsFile(build), text, err)
		}
		out[definition] = rig
	}
	return settle.Data(out), nil
}

// CheckFolder reports whether a build may write to the pack's folder: nil for one that is not there, is empty, has a pack.json or
// has only what a build that was stopped leaves. Any other folder may be somebody's own and is refused.
func (p Pack) CheckFolder() error {
	entries, err := os.ReadDir(p.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	strange := ""
	for _, e := range entries {
		name := e.Name()
		if name == "pack.json" {
			return nil
		}
		ours := strings.HasPrefix(name, "graphs-") || strings.HasPrefix(name, "models-") || strings.HasPrefix(name, "pack.json.") ||
			e.IsDir() && (name == "collision" || name == "addons")
		if !ours && strange == "" {
			strange = name
		}
	}
	if strange == "" {
		return nil
	}
	return fmt.Errorf("%s is not a data pack: it has %q and no pack.json. A build would write graphs-*, models-*, pack.json and the folders collision and addons there. "+
		"Name a new folder, an empty one or an older pack's", p.Dir, strange)
}

// Build makes the pack from the install the game path names (an Overwatch.exe): the graph data, the collision of every
// map the data folder knows a chunk for, and the rigs of every model the collision library reads (the definitions of the
// graph data with a model, and the props of the maps' collision data). Files already made for this build and these
// versions are kept, not made again. A map or a model that fails is listed in the manifest and the rest go on.
func Build(game string, pack Pack, p paths.Paths, log logx.Logger) (Manifest, error) {
	root, err := casc.GameRoot(game)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", gamedata.ErrNoInstall, err)
	}
	for _, dir := range []string{pack.Dir, pack.Collision} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Manifest{}, err
		}
	}
	started := time.Now()
	graphs, made, err := gamedata.Open(game, pack.Dir, p.Data)
	if err != nil {
		return Manifest{}, err
	}
	if !made.FromInstall {
		return Manifest{}, fmt.Errorf("the graph data was not made from %s", game)
	}
	log.Infof("[data] graph data: %s (%.1f s)", filepath.Base(made.File), time.Since(started).Seconds())
	m := Manifest{Format: Format, Build: made.Build, DecoderVersion: gamedata.DecoderVersion, RigVersion: RigVersion,
		CacheVersion: collision.CacheVersion, NavVersion: nav.Version, Graphs: filepath.Base(made.File), Models: filepath.Base(pack.ModelsFile(made.Build))}

	// No game path file: the library builds what Build asks and nothing behind its back.
	library, err := collision.NewLibrary(p.Data, pack.Collision, "", graphs, log)
	if err != nil {
		return Manifest{}, err
	}
	storage, err := casc.Open(root)
	if err != nil {
		return Manifest{}, err
	}
	started = time.Now()
	for _, guid := range library.Maps() {
		if _, err := library.Cache(guid, ""); err == nil {
			m.Maps++
			continue
		}
		if _, err := library.Build(guid, storage, ""); err != nil {
			m.MapsFailed = append(m.MapsFailed, fmt.Sprintf("%#x: %v", guid, err))
			continue
		}
		m.Maps++
	}
	log.Infof("[data] collision: %d maps, %d failed (%.1f s)", m.Maps, len(m.MapsFailed), time.Since(started).Seconds())

	started = time.Now()
	install, err := casc.OpenInstall(root)
	if err != nil {
		return Manifest{}, err
	}
	for _, guid := range library.Maps() {
		err := library.BuildNavigation(guid, install)
		switch {
		case err == nil:
			m.Navigations++
		case !errors.Is(err, collision.ErrNoNavigation):
			m.NavFailed = append(m.NavFailed, fmt.Sprintf("%#x: %v", guid, err))
		}
	}
	log.Infof("[data] navigation: %d maps, %d failed (%.1f s)", m.Navigations, len(m.NavFailed), time.Since(started).Seconds())

	started = time.Now()
	rigs, failed, err := makeRigs(install, storage, graphs, p.Data)
	if err != nil {
		return Manifest{}, err
	}
	m.Rigs, m.RigsFailed = len(rigs), failed
	if err := writeRigs(pack.ModelsFile(made.Build), rigs); err != nil {
		return Manifest{}, err
	}
	log.Infof("[data] models' physics: %d definitions, %d failed (%.1f s)", m.Rigs, len(m.RigsFailed), time.Since(started).Seconds())

	m.Made = time.Now().UTC()
	if old, err := pack.ReadManifest(); err == nil {
		m.Addons = old.Addons // their folders are still there
	}
	return m, pack.writeManifest(m)
}

// WriteAddons replaces the manifest's list of add-ons and returns the manifest. The pack must have been built.
func (p Pack) WriteAddons(addons []AddonData) (Manifest, error) {
	m, err := p.ReadManifest()
	if err != nil {
		return Manifest{}, err
	}
	m.Addons = addons
	return m, p.writeManifest(m)
}

func (p Pack) writeManifest(m Manifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(p.manifestPath(), append(raw, '\n'), 0o644)
}

// MakeRigs makes a build's rigs from the install the game path names and writes them to the pack (ModelsFile), as Build
// does: a server whose graph data it made itself from the install reads its models once here, at the start, and from the pack
// after, instead of the collision library opening the install (~230 MB kept) when a match places a made entity (pf2). The
// install is released when this returns. A model that fails is logged and left out (the library then gives it no shapes).
func MakeRigs(game string, pack Pack, build int, graphs *graph.Store, dataDir string, log logx.Logger) (map[uint64]props.Rig, error) {
	root, err := casc.GameRoot(game)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", gamedata.ErrNoInstall, err)
	}
	started := time.Now()
	storage, err := casc.Open(root)
	if err != nil {
		return nil, err
	}
	install, err := casc.OpenInstall(root)
	if err != nil {
		return nil, err
	}
	rigs, failed, err := makeRigs(install, storage, graphs, dataDir)
	if err != nil {
		return nil, err
	}
	if err := writeRigs(pack.ModelsFile(build), rigs); err != nil {
		return nil, err
	}
	for _, f := range failed {
		log.Warnf("[data] model's physics: %s", f)
	}
	log.Infof("[data] models' physics: %d definitions, %d failed (%.1f s): %s", len(rigs), len(failed), time.Since(started).Seconds(), pack.ModelsFile(build))
	return rigs, nil
}

// makeRigs reads the rig of every model the collision library may ask for: what collision.Library.ObjectShapes reads.
func makeRigs(install *casc.Install, storage *casc.Storage, graphs *graph.Store, dataDir string) (map[uint64]props.Rig, []string, error) {
	rigs := map[uint64]props.Rig{}
	var failed []string
	for _, definition := range graphs.ModelDefinitions() {
		model, _ := graphs.ModelOf(definition)
		data, err := install.Read(model.Key)
		if err == nil {
			rigs[definition], err = props.ModelRig(data, collision.Kept)
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf("%#x: %v", definition, err))
		}
	}
	collisionProps, err := props.LoadData(filepath.Join(dataDir, "collision_props_174.json"))
	if err != nil {
		return nil, nil, err
	}
	for text := range collisionProps.Defs {
		definition, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			continue
		}
		if _, done := rigs[definition]; done {
			continue
		}
		if model, ok := graphs.ModelOf(definition); ok && model.HasKey {
			continue // read above (or failed there)
		}
		key, ok := collisionProps.ModelKey(definition)
		if !ok {
			continue
		}
		data, err := collision.ReadKey(storage, key)
		if err == nil {
			rigs[definition], err = props.ModelRig(data, collision.Kept)
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf("%#x: %v", definition, err))
		}
	}
	return rigs, failed, nil
}

func writeRigs(path string, rigs map[uint64]props.Rig) error {
	byText := make(map[string]props.Rig, len(rigs))
	for definition, rig := range rigs {
		byText[fmt.Sprintf("0x%016X", definition)] = rig
	}
	raw, err := json.Marshal(byText)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return fileutil.WriteAtomic(path, buf.Bytes(), 0o644)
}

func readGzip(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return io.ReadAll(zr)
}
