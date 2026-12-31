// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"openwatch/internal/addons"
	"openwatch/internal/app"
	"openwatch/internal/casc"
	"openwatch/internal/game/datapack"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/paths"
)

const dataUsage = `usage: openwatch data build [--game PATH] [--pack DIR]
       openwatch data info [--pack DIR]

  build   make the data pack from your game's install: the statescript graph data, every map's collision and the
          physics of the map objects' models. It holds no game file, only what the server reads of them, and it is
          yours: made from your install, on your PC. A few minutes the first time; what is made already is kept.
          Then the add-ons that addons.json enables put in what they need: one whose manifest has a "data" hook writes
          its own extract of the install to addons/NAME/ in the pack, so that it runs on a server with no install too
          (addons/README.md). Of an add-on with event_presets the pack also keeps the events and the package id, and a
          server without an install offers those events to the players whose game is patched. An add-on that fails is
          printed, and the rest of the pack is good all the same.
  info   what a data pack holds and what it was made from

  --game PATH   your compatible game client executable, or the folder that holds it (default: the one this PC remembers)
  --pack DIR    the pack's folder (default: the server's own, local/cache and local/collision). The add-ons' data goes
                into addons\ below it: a folder there that an earlier build made and marked is replaced, one without
                the mark is left alone. Refused are a folder in the game's install, one that is or holds OpenWatch's
                own, one whose addons\ is the folder of the installed add-ons, and one that has files but no pack.json

openwatch serve --pack DIR runs the server from a pack with no game install on the PC.
`

// runData makes and describes data packs (internal/game/datapack).
func runData(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "build" && args[0] != "info") {
		fmt.Fprint(stderr, dataUsage)
		return 2
	}
	fs := flag.NewFlagSet("openwatch data "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), dataUsage) }
	game := fs.String("game", "", "")
	dir := fs.String("pack", "", "")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "openwatch data: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	root, err := paths.FindRoot()
	if err != nil {
		fmt.Fprintln(stderr, "openwatch data:", err)
		return 1
	}
	p := paths.New(root)
	pack := datapack.Default(p)
	if *dir != "" {
		abs, err := filepath.Abs(*dir)
		if err != nil {
			fmt.Fprintln(stderr, "openwatch data:", err)
			return 1
		}
		pack = datapack.At(abs)
	}
	if args[0] == "info" {
		return dataInfo(pack, p, stdout, stderr)
	}
	exe, err := launcher.FindExecutable(*game, p.GamePathFile)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch data build:", err)
		return 1
	}
	if *dir != "" {
		if err := refusePack(pack, p, exe); err != nil {
			fmt.Fprintln(stderr, "openwatch data build:", err)
			return 1
		}
	}
	// Before anything is written: a list that is refused only afterwards would leave a pack.json that names other folders
	// than the pack holds.
	if err := addons.New(app.AddonConfig(exe, p, "", logx.New(io.Discard))).CheckEnabled(); err != nil {
		fmt.Fprintf(stderr, "openwatch data build: %v\nNothing was changed.\n", err)
		return 1
	}
	if _, err := ensureClientProfile(exe, p); err != nil {
		fmt.Fprintln(stderr, "openwatch data build:", err)
		return 1
	}
	log := logx.New(stdout)
	m, err := datapack.Build(exe, pack, p, log)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch data build:", err)
		return 1
	}
	fmt.Fprintf(stdout, "The data pack in %s is made from build %d: %d maps' collision, %d models' physics.\n", pack.Dir, m.Build, m.Maps, m.Rigs)
	for _, failed := range append(m.MapsFailed, m.RigsFailed...) {
		fmt.Fprintln(stdout, "  not made:", failed)
	}
	buildAddonData(exe, pack, p, stdout)
	return 0
}

// buildAddonData lets the enabled add-ons fill their part of the pack and lists them in pack.json. Whatever goes wrong here is
// printed only: the server's own part of the pack is made by then.
func buildAddonData(game string, pack datapack.Pack, p paths.Paths, stdout io.Writer) {
	log, err := logx.Open(stdout, filepath.Join(p.Logs, "addons.log"))
	if err != nil {
		log = logx.New(stdout)
	}
	defer log.Close()
	cfg := app.AddonConfig(game, p, "", log)
	cfg.PackAddons = pack.AddonsDir()
	if m, err := pack.ReadManifest(); err == nil {
		// The folders of a build from before addons.PackMarkerPrefix have no mark; only this list says whose they are.
		for _, a := range m.Addons {
			cfg.PackMade = append(cfg.PackMade, a.Name)
		}
	}
	results, err := addons.New(cfg).BuildData()
	if err != nil {
		fmt.Fprintln(stdout, "The add-ons' data was not made:", err)
		keepListed(pack, stdout)
		return
	}
	list := make([]datapack.AddonData, 0, len(results))
	good := 0
	for _, r := range results {
		list = append(list, datapack.AddonData{Name: r.Name, Made: r.Made, OK: r.Error == "", Error: r.Error})
		if r.Error == "" {
			good++
			continue
		}
		fmt.Fprintf(stdout, "  no data of the add-on %s: %s\n", r.Name, strings.ReplaceAll(r.Error, "\n", "\n    "))
	}
	if _, err := pack.WriteAddons(list); err != nil {
		fmt.Fprintln(stdout, "The add-ons could not be listed in pack.json:", err)
		return
	}
	if good > 0 {
		fmt.Fprintf(stdout, "The data of %d add-on(s) is in %s.\n", good, pack.AddonsDir())
	}
}

// keepListed takes the add-ons whose folder is gone out of pack.json, after a build that broke off.
func keepListed(pack datapack.Pack, stdout io.Writer) {
	m, err := pack.ReadManifest()
	if err != nil {
		return
	}
	var there []datapack.AddonData
	for _, a := range m.Addons {
		if info, err := os.Lstat(filepath.Join(pack.AddonsDir(), a.Name)); err == nil && info.IsDir() {
			there = append(there, a)
		}
	}
	if len(there) == len(m.Addons) {
		return
	}
	if _, err := pack.WriteAddons(there); err != nil {
		fmt.Fprintln(stdout, "The add-ons could not be listed in pack.json:", err)
	}
}

// refusePack says why a folder the user named cannot take a pack; nil: it can.
func refusePack(pack datapack.Pack, p paths.Paths, game string) error {
	const wayOut = "name a folder of the pack's own: an empty one, or one that holds a pack already"
	if within(p.Root, pack.Dir) {
		return fmt.Errorf("%s is or holds OpenWatch's own folder; %s", pack.Dir, wayOut)
	}
	for _, installed := range []string{p.Addons, p.AddonsLegacy} {
		if within(pack.Dir, installed) || sameFolder(pack.AddonsDir(), installed) {
			return fmt.Errorf("the add-ons' data of a pack in %s would go into %s, where the installed add-ons are; %s", pack.Dir, installed, wayOut)
		}
	}
	if root, err := casc.GameRoot(game); err == nil && (within(root, pack.Dir) || within(pack.Dir, root)) {
		return fmt.Errorf("%s is in the game's install %s, or holds it; %s", pack.Dir, root, wayOut)
	}
	return pack.CheckFolder()
}

// within reports whether path is dir or lies in it, wherever links lead.
func within(path, dir string) bool {
	path, dir = resolvedPath(path), resolvedPath(dir)
	if runtime.GOOS == "windows" {
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sameFolder(a, b string) bool { return within(a, b) && within(b, a) }

// resolvedPath is the absolute path with its links followed. A pack's folder may not exist yet: then its nearest parent that
// does is resolved.
func resolvedPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	rest := ""
	for at := abs; ; {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(at)
		if parent == at {
			return abs
		}
		at, rest = parent, filepath.Join(filepath.Base(at), rest)
	}
}

func dataInfo(pack datapack.Pack, p paths.Paths, stdout, stderr io.Writer) int {
	made, err := gamedata.Find(pack.Dir, p.Data)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch data info:", err)
		return 1
	}
	fmt.Fprintf(stdout, "graph data: build %d, %s\n", made.Build, filepath.Base(made.File))
	if m, err := pack.ReadManifest(); err == nil {
		fmt.Fprintf(stdout, "made %s by openwatch data build: %d maps' collision, %d models' physics (decoder %d, rigs %d, collision %d)\n",
			m.Made.Format("2006-01-02 15:04 UTC"), m.Maps, m.Rigs, m.DecoderVersion, m.RigVersion, m.CacheVersion)
		if len(m.MapsFailed)+len(m.RigsFailed) > 0 {
			fmt.Fprintf(stdout, "not made: %s\n", strings.Join(append(m.MapsFailed, m.RigsFailed...), "; "))
		}
		for _, a := range m.Addons {
			if a.OK {
				fmt.Fprintf(stdout, "add-on %s: made %s, in %s\n", a.Name, a.Made.UTC().Format("2006-01-02 15:04 UTC"), filepath.Join(pack.AddonsDir(), a.Name))
			} else {
				fmt.Fprintf(stdout, "add-on %s: not made: %s\n", a.Name, strings.Join(strings.Fields(a.Error), " "))
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "openwatch data info:", err)
		return 1
	} else {
		fmt.Fprintln(stdout, "no pack.json: the folder was filled by the server one map at a time, not by openwatch data build")
	}
	rigs, err := pack.Rigs(made.Build)
	if err != nil {
		fmt.Fprintln(stderr, "openwatch data info:", err)
		return 1
	}
	maps, _ := filepath.Glob(filepath.Join(pack.Collision, "*.col"))
	fmt.Fprintf(stdout, "on disk: %d maps' collision in %s, %d models' physics\n", len(maps), pack.Collision, len(rigs))
	return 0
}
