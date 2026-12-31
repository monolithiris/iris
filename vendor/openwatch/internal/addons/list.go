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
)

// Row is one add-on of the list, as the admin surface sends it.
type Row struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Command     string `json:"command,omitempty"`
	Enabled     bool   `json:"enabled"`
	Running     bool   `json:"running"`
	PID         int    `json:"pid,omitempty"`
	Note        string `json:"note,omitempty"`
	Icon        string `json:"icon,omitempty"`
	IconNote    string `json:"icon_note,omitempty"`
}

// names are the folders of the add-ons folder and the enabled names, sorted. A link to a folder is not a folder here, so it
// counts only when it is enabled.
func (l *Launcher) names(enabled []Entry) []string {
	var out []string
	if l.cfg.Dir != "" {
		entries, err := os.ReadDir(l.cfg.Dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			l.cfg.Log.Warnf("[addons] the add-ons folder cannot be read whole: %v", err)
		}
		for _, e := range entries {
			if e.IsDir() {
				out = append(out, e.Name())
			}
		}
	}
	for _, e := range enabled {
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// List is one row per add-on that is installed or enabled. It starts nothing and does not fail: what is wrong is in the notes.
func (l *Launcher) List() []Row {
	enabled, listErr := l.readEnabled()
	rows := []Row{}
	for _, name := range l.names(enabled) {
		row := Row{Name: name, Enabled: isEnabled(enabled, name)}
		var notes []string
		if listErr != nil {
			notes = append(notes, listErr.Error())
		}
		a, err := l.accept(name)
		switch {
		case err == nil:
			row.Description, row.Command = a.Description, a.Command
			row.Icon, row.IconNote = a.icon()
		case row.Enabled && errors.Is(err, os.ErrNotExist) && !realFolder(filepath.Join(l.cfg.Dir, name)):
			notes = append(notes, fmt.Sprintf("it is enabled but not installed: %s has no folder %s", l.cfg.Dir, name))
		default:
			notes = append(notes, err.Error())
		}
		l.mu.Lock()
		p := l.programs[name]
		l.mu.Unlock()
		if p != nil {
			p.mu.Lock()
			if p.ended == "" {
				row.Running, row.PID = true, p.cmd.Process.Pid
			} else {
				notes = append(notes, "its program ended: "+p.ended)
			}
			p.mu.Unlock()
		}
		row.Note = strings.Join(notes, "; ")
		rows = append(rows, row)
	}
	return rows
}
