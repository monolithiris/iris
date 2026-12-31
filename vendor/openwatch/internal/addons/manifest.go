// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ManifestFile is the file in an add-on's folder that describes it.
const ManifestFile = "addon.json"

// Manifest is addon.json for a server add-on.
type Manifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	Admin       *bool    `json:"admin,omitempty"` // false: the program is not given --admin
	Data        *Hook    `json:"data,omitempty"`
	Icon        string   `json:"icon,omitempty"`
}

// Hook is a program the core runs to its end (e.g. an add-on's data-pack builder).
type Hook struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Timeout string   `json:"timeout,omitempty"`
}

const (
	defaultHookTime = 10 * time.Minute
	maxHookTime     = 2 * time.Hour
)

func (h *Hook) timeout() (time.Duration, error) {
	if h.Timeout == "" {
		return defaultHookTime, nil
	}
	d, err := time.ParseDuration(h.Timeout)
	if err != nil {
		return 0, fmt.Errorf("timeout %q is not a duration such as 90s or 15m", h.Timeout)
	}
	if d <= 0 || d > maxHookTime {
		return 0, fmt.Errorf("timeout %q is not more than 0 and at most %v", h.Timeout, maxHookTime)
	}
	return d, nil
}

func (h *Hook) check(kind string) error {
	if h == nil {
		return fmt.Errorf("the hook %s is missing", kind)
	}
	if !filepath.IsLocal(h.Command) {
		return fmt.Errorf("the hook %s: the command %q is not a path inside the add-on's folder", kind, h.Command)
	}
	if _, err := h.timeout(); err != nil {
		return fmt.Errorf("the hook %s: %w", kind, err)
	}
	return nil
}

// decodeStrict reads one JSON value with no unknown field and nothing but white space after it.
func decodeStrict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("there is text after the JSON object")
	}
	return nil
}

// check applies the rules a manifest must follow, those about files aside.
func (m *Manifest) check(name string) error {
	if m.Name != name {
		return fmt.Errorf("its name is %q, not that of its folder", m.Name)
	}
	if m.Data != nil {
		if err := m.Data.check("data"); err != nil {
			return err
		}
	}
	if m.Command == "" {
		return errors.New("it names no command")
	}
	return nil
}

// addon is an accepted add-on.
type addon struct {
	Manifest
	dir string // its folder, links followed
	exe string // its program, links followed
}

// base is the folder an add-on's program runs in: the one that holds the program.
// The data hook and the icon go by the add-on's folder.
func (a *addon) base() string {
	if a.exe != "" {
		return filepath.Dir(a.exe)
	}
	return a.dir
}

// accept reads the manifest of an add-on and checks it, its folder and its program.
func (l *Launcher) accept(name string) (*addon, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	dir, err := finalPath(filepath.Join(l.cfg.Dir, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("the add-on %s is not installed: %s has no folder %s: %w", name, l.cfg.Dir, name, os.ErrNotExist)
		}
		return nil, fmt.Errorf("the add-on %s: its folder: %w", name, err)
	}
	if !strictlyInside(dir, l.cfg.Dir) {
		return nil, fmt.Errorf("the add-on %s: its folder leads out of %s", name, l.cfg.Dir)
	}
	raw, err := readLimited(filepath.Join(dir, ManifestFile), maxConfigBytes)
	if err != nil {
		return nil, fmt.Errorf("the add-on %s: its manifest: %w", name, err)
	}
	a := &addon{dir: dir}
	if err := decodeStrict(raw, &a.Manifest); err != nil {
		return nil, fmt.Errorf("the add-on %s: %s: %w", name, ManifestFile, err)
	}
	if err := a.check(name); err != nil {
		return nil, fmt.Errorf("the add-on %s: %s: %w", name, ManifestFile, err)
	}
	if a.exe, err = fileIn(dir, a.Command); err != nil {
		return nil, fmt.Errorf("the add-on %s: its command: %w", name, err)
	}
	return a, nil
}
