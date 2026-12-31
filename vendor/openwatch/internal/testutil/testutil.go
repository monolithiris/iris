// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package testutil holds what the tests share: where the data and the golden vectors are, how to read a vector
// file, and how to wait for something another goroutine does. It imports "testing", so only test files use it.
package testutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/clientprofile"
	"openwatch/internal/paths"
)

// DataDir is the repository's data folder, found from the test's working directory.
func DataDir(t testing.TB) string {
	t.Helper()
	dir, err := paths.FindData()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// VectorFile is the path of testdata/<name>.json in the package under test.
func VectorFile(t testing.TB, name string) string {
	t.Helper()
	return filepath.Join("testdata", name+".json")
}

// LoadJSON reads testdata/<name>.json into v; numbers decode as float64.
func LoadJSON(t testing.TB, name string, v any) {
	t.Helper()
	raw, err := os.ReadFile(VectorFile(t, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatal(err)
	}
}

// LoadJSONNumbers is LoadJSON with numbers kept as json.Number, for vectors that hold 64-bit values.
func LoadJSONNumbers(t testing.TB, name string, v any) {
	t.Helper()
	raw, err := os.ReadFile(VectorFile(t, name))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		t.Fatal(err)
	}
}

// WaitFor polls ok every 25 ms for up to 30 seconds (a busy computer reads a map for longer than five) and fails the test, naming what, if it never holds.
func WaitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 1200; i++ {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// RepoRoot is the folder with go.mod above the test's working directory.
func RepoRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the working directory")
		}
		dir = parent
	}
}

func findGame(t testing.TB) (string, error) {
	t.Helper()
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		raw, err := os.ReadFile(filepath.Join(RepoRoot(t), "local", "game_path.txt"))
		if err != nil {
			return "", errors.New("no OW_CLIENT_EXE and no local/game_path.txt")
		}
		exe = strings.TrimSpace(string(raw))
	}
	if _, err := casc.GameRoot(exe); err != nil {
		return "", err
	}
	profileOnce.Do(func() { profileErr = applyProfile(exe) })
	if profileErr != nil {
		t.Fatal(profileErr)
	}
	return exe, nil
}

var (
	profileOnce sync.Once
	profileErr  error
)

// applyProfile derives the client profile of the install, without which its storage cannot be read. Nothing is saved.
func applyProfile(exe string) error {
	prof, err := clientprofile.Prepare(exe)
	if err != nil {
		return err
	}
	return clientprofile.Apply(prof)
}

// Game returns the local install executable path configured via OW_CLIENT_EXE or local/game_path.txt,
// skipping the test if no local install is configured.
func Game(t testing.TB) string {
	t.Helper()
	exe, err := findGame(t)
	if err != nil {
		t.Skip(err)
	}
	return exe
}

// GameIfAny returns the local install executable path if configured, or "" without skipping.
func GameIfAny(t testing.TB) string {
	t.Helper()
	exe, _ := findGame(t)
	return exe
}
