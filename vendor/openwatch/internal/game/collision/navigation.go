// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"weak"

	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/tasks"
)

// A map's navigation (package nav, the client's "AI cells") is its chunk 0x12, beside the collision's 0x11. The library keeps
// it packed beside the map's collision cache (NavigationPath: nav.Grid.Encode, the cells' voxel trees, not the chunk), built
// from the player's install when it is missing or of another nav.Version, and reads it off the match's tick (Navigation).

// navigationChunkType is the map chunk of the navigation data.
const navigationChunkType = 0x12

// NavigationChunkGUID is the navigation chunk of a map.
func NavigationChunkGUID(mapGUID uint64) uint64 {
	return guidname.TypeMapChunk | navigationChunkType<<32 | (mapGUID & 0xFFFFFFFF)
}

// NavigationPath is the packed navigation of a map.
func (l *Library) NavigationPath(mapGUID uint64) string {
	return filepath.Join(l.navDir, fmt.Sprintf("%04X-v%d.nav", mapGUID&0xFFFFFFFF, nav.Version))
}

// ErrNoNavigation is a map whose install has no navigation chunk.
var ErrNoNavigation = errors.New("the map has no navigation chunk")

// BuildNavigation reads the map's navigation chunk from the install and writes its packed grid; ErrNoNavigation, and no
// file, for a map the install has none of.
func (l *Library) BuildNavigation(mapGUID uint64, install *casc.Install) error {
	raw, err := install.AssetBytes(NavigationChunkGUID(mapGUID), "")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoNavigation, err)
	}
	grid, err := nav.Parse(raw)
	if err != nil {
		return err
	}
	if grid.HasTactical() { // the volumes' visibility: the supplemental asset whose CRC is the map's (nav.Grid.JoinVisibility)
		if m, err := install.Manifest(casc.RootManifest); err == nil {
			for _, guid := range m.Assets(nav.SupplementalType) {
				if file, err := install.AssetBytes(guid, ""); err == nil && grid.JoinVisibility(file) {
					break
				}
			}
		}
	}
	packed, err := grid.Encode()
	if err != nil {
		return err
	}
	path := l.NavigationPath(mapGUID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return fileutil.WriteAtomic(path, packed, 0o644)
}

// readNavigation is a map's packed navigation.
func readNavigation(path string) (*nav.Grid, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return nav.Decode(raw)
}

// Navigation is the map's navigation if it is loaded; else it starts loading it in the background (from its packed file, built
// from the install first when that is missing or unreadable), with its islands found, and returns nil for now, so a match never
// waits for it. nil for good for a map that has none or whose load failed (reported once).
func (l *Library) Navigation(mapGUID uint64) *nav.Grid {
	l.mu.Lock()
	if grid, ok := l.navs[mapGUID]; ok {
		l.mu.Unlock()
		return grid
	}
	if l.navPending[mapGUID] {
		l.mu.Unlock()
		return nil
	}
	if grid := l.heldNavs[mapGUID].Value(); grid != nil { // a running match holds it
		l.keepNav(mapGUID, grid)
		l.mu.Unlock()
		return grid
	}
	if l.navPending == nil {
		l.navPending = map[uint64]bool{}
	}
	l.navPending[mapGUID] = true
	l.loading.Add(1)
	l.mu.Unlock()
	go func() {
		defer l.loading.Done()
		grid := l.loadNavigation(mapGUID)
		if grid != nil {
			grid.FindIslands() // here, not on the tick of the first match that asks (120 ms on Lijiang Tower)
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.navPending, mapGUID)
		l.keepNav(mapGUID, grid)
	}()
	return nil
}

// keepNav keeps the grid of a map, among the last few (a match keeps its own grid, and heldNavs finds it). Called with l.mu held.
func (l *Library) keepNav(mapGUID uint64, grid *nav.Grid) {
	if l.navs == nil {
		l.navs = map[uint64]*nav.Grid{}
		l.heldNavs = map[uint64]weak.Pointer[nav.Grid]{}
	}
	if len(l.navs) >= keepWorlds {
		for guid := range l.navs {
			delete(l.navs, guid)
			break
		}
	}
	l.navs[mapGUID] = grid
	if grid != nil {
		l.heldNavs[mapGUID] = weak.Make(grid)
	}
}

// NavigationNow is Navigation waited for: the map's grid, nil when it has none.
func (l *Library) NavigationNow(mapGUID uint64) *nav.Grid {
	if grid := l.Navigation(mapGUID); grid != nil {
		return grid
	}
	l.Wait()
	return l.Navigation(mapGUID)
}

// loadNavigation reads the map's packed navigation, building it from the install when it is missing or unreadable.
func (l *Library) loadNavigation(mapGUID uint64) (grid *nav.Grid) {
	defer func() {
		if failure := recover(); failure != nil {
			l.log.Warnf("[game] no navigation for map %#x: its load failed: %v\n%s", mapGUID, failure, tasks.Stack())
			grid = nil
		}
	}()
	path := l.NavigationPath(mapGUID)
	grid, err := readNavigation(path)
	if err == nil {
		return grid
	}
	// the install the models' read keeps open, else one opened for this build alone and released after it (not kept: ~230 MB
	// the collector would carry for the server's life, pf2)
	l.objectMu.Lock()
	install := l.install
	l.objectMu.Unlock()
	installed := install != nil
	if !installed {
		if root, ok := l.installedGame(); ok {
			var openErr error
			if install, openErr = casc.OpenInstall(root); openErr != nil {
				l.log.Warnf("[game] navigation of map %#x: %v", mapGUID, openErr)
			}
			installed = openErr == nil
		}
	}
	if !installed {
		if !errors.Is(err, os.ErrNotExist) {
			l.log.Warnf("[game] no navigation for map %#x: %v", mapGUID, err)
		}
		return nil
	}
	started := time.Now()
	l.building.Lock()
	if grid, again := readNavigation(path); again == nil { // a library Beside this one built it while this one waited
		l.building.Unlock()
		return grid
	}
	err = l.BuildNavigation(mapGUID, install)
	l.building.Unlock()
	switch {
	case errors.Is(err, ErrNoNavigation):
		return nil
	case err != nil:
		l.log.Warnf("[game] no navigation for map %#x: %v", mapGUID, err)
		return nil
	}
	l.log.Infof("[game] built the navigation of map %#x in %.1f s", mapGUID, time.Since(started).Seconds())
	if grid, err = readNavigation(path); err != nil {
		l.log.Warnf("[game] no navigation for map %#x: %v", mapGUID, err)
		return nil
	}
	return grid
}
