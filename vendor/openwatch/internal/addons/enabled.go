// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"openwatch/internal/fileutil"
)

// Entry is one enabled add-on in addons.json. Args, when it has any, replace those of the manifest.
type Entry struct {
	Name string   `json:"name"`
	Args []string `json:"args,omitempty"`
}

type enabledFile struct {
	Enabled []Entry `json:"enabled"`
}

// readEnabled is the enabled add-ons in the file's order; a name that occurs again is left out.
func (l *Launcher) readEnabled() ([]Entry, error) {
	if l.cfg.File == "" {
		return nil, nil
	}
	raw, err := readLimited(l.cfg.File, maxConfigBytes)
	if errors.Is(err, os.ErrNotExist) || err == nil && strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the list of enabled add-ons: %w", err)
	}
	var file enabledFile
	if err := decodeStrict(raw, &file); err != nil {
		return nil, fmt.Errorf("the list of enabled add-ons, %s: %w", l.cfg.File, err)
	}
	var out []Entry
	for _, e := range file.Enabled {
		if !isEnabled(out, e.Name) {
			out = append(out, e)
		}
	}
	return out, nil
}

func isEnabled(list []Entry, name string) bool {
	return slices.ContainsFunc(list, func(e Entry) bool { return e.Name == name })
}

// CheckEnabled is the error addons.json is read with, nil when it is missing, blank or valid.
func (l *Launcher) CheckEnabled() error {
	_, err := l.readEnabled()
	return err
}

func (l *Launcher) setEnabled(name string, on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.setEnabledLocked(name, on)
}

// setEnabledLocked adds or removes one name in addons.json, which it reads just before; the other entries stay as they are.
func (l *Launcher) setEnabledLocked(name string, on bool) error {
	list, err := l.readEnabled()
	if err != nil {
		return err
	}
	if isEnabled(list, name) == on {
		return nil
	}
	if on {
		list = append(list, Entry{Name: name})
	} else {
		list = slices.DeleteFunc(list, func(e Entry) bool { return e.Name == name })
	}
	if l.cfg.File == "" {
		return errors.New("there is no file for the enabled add-ons")
	}
	raw, err := json.MarshalIndent(enabledFile{Enabled: append([]Entry{}, list...)}, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(l.cfg.File, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("the list of enabled add-ons is not written: %w", err)
	}
	return nil
}
