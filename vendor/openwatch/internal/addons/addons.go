// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package addons runs the optional add-ons of OpenWatch. An add-on is a program that runs beside the server and
// talks to it through the admin surface; it never modifies the game installation.
package addons

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sync"

	"openwatch/internal/logx"
)

// Config says where a Launcher works. Every field but Log may be zero: what is not known stays empty.
type Config struct {
	Dir       string            // the add-ons folder, one folder per add-on
	File      string            // addons.json, the enabled add-ons
	AdminFile string            // the running server's admin address file, given to a program as --admin
	Values    map[string]string // the words an argument may hold in braces: game, data, gamedata

	PackAddons string   // the folder with one folder of add-on data each, in the data pack
	PackAlone  bool     // the server reads that pack and not the install (--pack)
	PackMade   []string // the add-ons pack.json lists: their folders are the core's even without a mark

	Log logx.Logger

	Install string // the game's read-only install folder, passed as {game} to a data hook
}

// Launcher does everything with the add-ons of one OpenWatch folder. Its methods may be called from
// several goroutines.
type Launcher struct {
	cfg Config

	mu       sync.Mutex // held while programs start and stop and while addons.json is changed, never during a hook
	programs map[string]*program
	stopped  bool
	job      *jobObject // what ends the programs with this process; nil before the first start or when there is none
	jobTried bool
}

// New returns a Launcher. It starts and reads nothing.
func New(cfg Config) *Launcher {
	return &Launcher{cfg: cfg, programs: map[string]*program{}}
}

// PackAlone says whether this server reads a data pack and not the install.
func (l *Launcher) PackAlone() bool { return l.cfg.PackAlone }

const maxConfigBytes = 64 << 10 // addon.json and addons.json

var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func checkName(name string) error {
	if !nameRule.MatchString(name) {
		return fmt.Errorf("%q is not an add-on's name: 1 to 32 lower-case letters, digits, - and _, starting with a letter or a digit", name)
	}
	return nil
}

// readLimited reads a regular file of at most limit bytes.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	} else if info.Size() > limit {
		return nil, fmt.Errorf("%s has %d bytes, more than %d", path, info.Size(), limit)
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1)) // the size alone may be old: the file can grow
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, limit)
	}
	return raw, nil
}

var errStopped = errors.New("the server is stopping: no add-on is switched any more")
