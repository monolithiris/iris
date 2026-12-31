// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openwatch/data"
	"openwatch/internal/casc"
	"openwatch/internal/fileutil"
	"openwatch/internal/launcher"
	"openwatch/internal/paths"
)

func launcherDLL(base, self string) (string, error) {
	if len(data.LauncherDLL) == 0 {
		return filepath.Join(filepath.Dir(self), "openwatch.dll"), nil
	}
	digest := sha256.Sum256(data.LauncherDLL)
	folder := filepath.Join(base, "runtime", fmt.Sprintf("%x", digest))
	path := filepath.Join(folder, "openwatch.dll")
	if raw, err := os.ReadFile(path); err == nil && bytes.Equal(raw, data.LauncherDLL) {
		return path, nil
	}
	if err := os.MkdirAll(folder, 0700); err != nil {
		return "", err
	}
	if err := fileutil.WriteAtomic(path, data.LauncherDLL, 0700); err != nil {
		return "", fmt.Errorf("installing the embedded DLL: %w", err)
	}
	return path, nil
}

type launcherInstall struct {
	exe, game string
	paths     paths.Paths
}

func launcherInstallKey(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return strings.ToLower(filepath.Clean(abs)), nil
}

func launcherInstallFor(base, selected string) (launcherInstall, error) {
	var in launcherInstall
	var err error
	in.exe, err = launcher.FindExecutable(selected, "")
	if err != nil {
		return in, err
	}
	if err = launcher.CheckExecutable(in.exe, clientIdentity()); err != nil {
		return in, err
	}
	in.game, err = casc.GameRoot(in.exe)
	if err != nil {
		return in, err
	}
	canonical, err := launcherInstallKey(in.game)
	if err != nil {
		return in, err
	}
	root := filepath.Join(base, "installs", fmt.Sprintf("%x", sha256.Sum256([]byte(canonical))))
	if casc.InGameFolder(in.exe, root) != "" {
		return in, errors.New("the launcher workspace must be outside the game folder")
	}
	in.paths = paths.New(root)
	if err := launcher.Remember(in.paths.GamePathFile, in.exe); err != nil {
		return in, err
	}
	return in, nil
}
