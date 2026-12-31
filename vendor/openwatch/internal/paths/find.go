// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// schemasFile marks the repository's data folder: nothing else has it.
const schemasFile = "schemas_174.json"

// FindUp returns the first folder, from start upwards, that holds the file or folder marker (a slash path
// relative to it). ok is false when no folder up to the drive root has it.
func FindUp(start, marker string) (dir string, ok bool) {
	dir = start
	for {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(marker))); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// FindRoot is the repository folder: the first folder from the working directory and from the program's own folder
// upwards that has the data files.
func FindRoot() (string, error) {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, start := range starts {
		if dir, ok := FindUp(start, "data/"+schemasFile); ok {
			return dir, nil
		}
	}
	return "", fmt.Errorf("cannot find the repository folder (data/%s): start openwatch from inside it", schemasFile)
}

// FindData is the repository's data folder: the first one above the working directory that has the schemas.
func FindData() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root, ok := FindUp(wd, "data/"+schemasFile)
	if !ok {
		return "", errors.New("no data folder above the working directory")
	}
	return filepath.Join(root, "data"), nil
}
