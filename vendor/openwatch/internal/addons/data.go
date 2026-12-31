// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// PackMarkerPrefix and an add-on's name make the file beside the add-on's folder in a data pack that says the core made
	// that folder and may remove it.
	PackMarkerPrefix = ".openwatch-made-"
)

// DataResult is what the data step of one add-on came to. Error is empty when it went well.
type DataResult struct {
	Name  string
	Made  time.Time
	Error string
}

func (l *Launcher) packFolder(name string) string { return filepath.Join(l.cfg.PackAddons, name) }

// gameData is the value of {gamedata}: where an add-on reads what it needs of the game, "" when that is nowhere.
func (l *Launcher) gameData(a *addon) string {
	install := l.cfg.Values["gamedata"]
	if a.Data == nil || l.cfg.PackAddons == "" || install != "" && !l.cfg.PackAlone || !realFolder(l.packFolder(a.Name)) {
		return install
	}
	folder, err := filepath.Abs(l.packFolder(a.Name))
	if err != nil {
		return install
	}
	return folder
}

// BuildData makes the add-ons' part of a data pack anew: it removes the folders an earlier build made and lets each enabled
// add-on fill its own. An add-on that fails is a result, not an error.
func (l *Launcher) BuildData() ([]DataResult, error) {
	dir := l.cfg.PackAddons
	if dir == "" {
		return nil, errors.New("there is no folder for the add-ons' data")
	}
	enabled, err := l.readEnabled()
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(dir); err == nil && !realFolder(dir) {
		return nil, fmt.Errorf("%s is not a folder but a link or a file", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := l.cleanPack(); err != nil {
		return nil, fmt.Errorf("removing the add-ons' data of the last build: %w", err)
	}
	var results []DataResult
	for _, e := range enabled {
		a, err := l.accept(e.Name)
		if err != nil {
			l.cfg.Log.Warnf("[addons] no data is made: %v", err)
			continue
		}
		if a.Data == nil {
			continue
		}
		result := DataResult{Name: a.Name, Made: time.Now().UTC()}
		if err := l.packData(a); err != nil {
			result.Error = err.Error()
		}
		results = append(results, result)
	}
	return results, nil
}

func (l *Launcher) packMark(name string) string {
	return filepath.Join(l.cfg.PackAddons, PackMarkerPrefix+name)
}

// cleanPack removes the folders the core made. The marks go last, so that after a failure they still say whose the folders are.
func (l *Launcher) cleanPack() error {
	entries, err := os.ReadDir(l.cfg.PackAddons)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var marks []string
	for _, e := range entries {
		if name, ok := strings.CutPrefix(e.Name(), PackMarkerPrefix); ok && nameRule.MatchString(name) && e.Type().IsRegular() {
			marks = append(marks, name)
		}
	}
	for _, e := range entries {
		if e.IsDir() && nameRule.MatchString(e.Name()) && (slices.Contains(marks, e.Name()) || slices.Contains(l.cfg.PackMade, e.Name())) {
			if err := os.RemoveAll(l.packFolder(e.Name())); err != nil {
				return err
			}
		}
	}
	for _, name := range marks {
		if err := os.Remove(l.packMark(name)); err != nil {
			return err
		}
	}
	return nil
}

// packData fills an add-on's folder in the pack. After an error neither the folder nor its mark is left.
func (l *Launcher) packData(a *addon) (err error) {
	folder := l.packFolder(a.Name)
	if _, err := os.Lstat(folder); err == nil {
		return fmt.Errorf("%s is there already and was not made by a build: it is left as it is", folder)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(l.cfg.PackAddons, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(l.packMark(a.Name), []byte("made by openwatch data build\n"), 0o644); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(folder), os.Remove(l.packMark(a.Name)))
		}
	}()
	if err := os.Mkdir(folder, 0o755); err != nil {
		return err
	}
	install := l.cfg.Install
	if install == "" {
		return errors.New("no game install is known to read from: give it with --game PATH")
	}
	out, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	said, err := l.runHook(a.Name, "data", a.Data, a.dir, map[string]string{"game": install, "out": out})
	if err != nil {
		if text := said.stderr.text(hookTailData); text != "" {
			err = fmt.Errorf("%w\n%s", err, text)
		}
		return err
	}
	return nil
}
