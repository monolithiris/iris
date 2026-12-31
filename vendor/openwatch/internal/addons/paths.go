// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// strictlyInside says whether path lies below dir, once the links of both are followed. A path that cannot be followed is
// taken as it is written.
func strictlyInside(path, dir string) bool {
	path, dir = resolved(path), resolved(dir)
	if runtime.GOOS == "windows" {
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// resolved is path made absolute with its links followed as far as it exists.
func resolved(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	rest := ""
	for at := abs; ; at = filepath.Dir(at) {
		if real, err := finalPath(at); err == nil {
			return filepath.Join(real, rest)
		} else if !errors.Is(err, os.ErrNotExist) || filepath.Dir(at) == at {
			return abs
		}
		rest = filepath.Join(filepath.Base(at), rest)
	}
}

// sameInstall says whether two paths are one install, whatever link or letter case they are written with.
func sameInstall(a, b string) bool { return strings.EqualFold(resolved(a), resolved(b)) }

// fileIn is the regular file rel names inside folder, its links followed. It must not lead out of the folder.
func fileIn(folder, rel string) (string, error) {
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%q is not a path inside the add-on's folder", rel)
	}
	file, err := finalPath(filepath.Join(folder, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("%q: %w", rel, err)
	}
	if !strictlyInside(file, folder) {
		return "", fmt.Errorf("%q leads out of the add-on's folder", rel)
	}
	if info, err := os.Lstat(file); err != nil {
		return "", err
	} else if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", rel)
	}
	return file, nil
}

// realFolder says whether path is a folder and not a link to one.
func realFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}
