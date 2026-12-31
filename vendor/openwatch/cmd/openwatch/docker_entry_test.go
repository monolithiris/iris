// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"openwatch/internal/fileutil"
	"openwatch/internal/paths"
)

// minimalPE64 returns a tiny valid 64-bit PE header accepted by launcher.FindExecutable.
func minimalPE64() []byte {
	buf := make([]byte, 0x100)
	copy(buf[0:2], "MZ")
	binary.LittleEndian.PutUint32(buf[0x3C:0x40], 0x80)
	copy(buf[0x80:0x84], "PE\x00\x00")
	binary.LittleEndian.PutUint16(buf[0x84:0x86], 0x8664) // IMAGE_FILE_MACHINE_AMD64
	binary.LittleEndian.PutUint16(buf[0x98:0x9A], 0x020B) // PE32+
	return buf
}

func TestDockerInitBuildsHostArgsAndResolvesGameDirectory(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "app")
	cfgDir := filepath.Join(t.TempDir(), "config")
	gameDir := filepath.Join(t.TempDir(), "game")
	retailDir := filepath.Join(gameDir, "_retail_")
	for _, d := range []string{appDir, cfgDir, retailDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wantExe := filepath.Join(retailDir, "GameClient.exe")
	if err := os.WriteFile(wantExe, minimalPE64(), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	env := map[string]string{
		"SOURCE_URL": "https://git.example/OpenWatch",
		"ACCOUNT":    "admin",
		"BIND":       "0.0.0.0",
		"GAME":       gameDir,
	}
	setEnv := map[string]string{}
	var got []string
	var errBuf bytes.Buffer
	code := dockerInit(context.Background(), appDir, cfgDir, func(k string) string { return env[k] }, func(k, v string) error {
		setEnv[k] = v
		return nil
	}, nil, func(args []string) int {
		got = append([]string(nil), args...)
		return 0
	}, &errBuf)
	if code != 0 {
		t.Fatalf("unexpected code %d: %s", code, errBuf.String())
	}
	want := []string{"host", "--source-url", "https://git.example/OpenWatch", "--account", "admin", "--bind", "0.0.0.0", "--game", wantExe}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	if setEnv[paths.ConfigDirEnv] != cfgDir {
		t.Fatalf("%s = %q, want %q", paths.ConfigDirEnv, setEnv[paths.ConfigDirEnv], cfgDir)
	}
	for _, d := range dockerStateDirs {
		if info, err := os.Stat(filepath.Join(cfgDir, d)); err != nil || !info.IsDir() {
			t.Fatalf("config subdir %s missing: %v", d, err)
		}
	}
}

func TestDockerInitSupportsPackWithoutGame(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "app")
	cfgDir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	env := map[string]string{
		"SOURCE_URL": "https://git.example/OpenWatch",
		"PACK":       "/pack",
	}
	var got []string
	var errBuf bytes.Buffer
	code := dockerInit(context.Background(), appDir, cfgDir, func(k string) string { return env[k] }, func(string, string) error { return nil }, nil, func(args []string) int {
		got = append([]string(nil), args...)
		return 0
	}, &errBuf)
	if code != 0 {
		t.Fatalf("unexpected code %d: %s", code, errBuf.String())
	}
	want := []string{"host", "--source-url", "https://git.example/OpenWatch", "--account", "host", "--pack", "/pack"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
}

func TestDockerInitRequiresSourceURL(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "app")
	cfgDir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	var errBuf bytes.Buffer
	code := dockerInit(context.Background(), appDir, cfgDir, func(string) string { return "" }, func(string, string) error { return nil }, nil, func([]string) int { return 0 }, &errBuf)
	if code != 2 || !strings.Contains(errBuf.String(), "SOURCE_URL") {
		t.Fatalf("code=%d stderr=%q", code, errBuf.String())
	}
}

// Verifies --read-only /app works even when config files exist in /config and atomic writes persist in /config.
func TestDockerInitWorksWithReadOnlyAppDirAndPersistsAtomicWrites(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 read-only directories require POSIX permissions")
	}
	appDir := filepath.Join(t.TempDir(), "app")
	cfgDir := filepath.Join(t.TempDir(), "config")
	for _, d := range []string{filepath.Join(appDir, "data"), cfgDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"profile.json", "default_account.txt", "matchmaking.json", "addons.json"} {
		if err := os.WriteFile(filepath.Join(cfgDir, name), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(appDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(appDir, 0o755)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	t.Setenv(paths.ConfigDirEnv, "")
	var errBuf bytes.Buffer
	code := dockerInit(context.Background(), appDir, cfgDir, os.Getenv, os.Setenv, []string{"version"}, func(args []string) int {
		p := paths.New(appDir)
		if p.Data != filepath.Join(appDir, "data") {
			t.Errorf("p.Data = %q, want under appDir", p.Data)
		}
		if p.Matchmaking != filepath.Join(cfgDir, "matchmaking.json") {
			t.Errorf("p.Matchmaking = %q, want under cfgDir", p.Matchmaking)
		}
		if err := fileutil.WriteAtomic(p.Matchmaking, []byte(`{"persisted":true}`), 0o644); err != nil {
			t.Errorf("WriteAtomic(p.Matchmaking) failed on read-only appDir: %v", err)
		}
		return 0
	}, &errBuf)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errBuf.String())
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "matchmaking.json"))
	if err != nil || string(raw) != `{"persisted":true}` {
		t.Fatalf("persisted matchmaking.json = (%q, %v)", raw, err)
	}
}

func TestCLILicenseAndVersionNotices(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"license"}, &out, &errBuf); code != 0 {
		t.Fatalf("license code=%d stderr=%q", code, errBuf.String())
	}
	for _, want := range []string{"Copyright (C) 2026 OpenWatch Team", "LicenseRef-OpenWatch-Snapshot-1.0", "WITHOUT WARRANTY OF ANY KIND", "Blizzard Entertainment"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("license output missing %q: %s", want, out.String())
		}
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"version"}, &out, &errBuf); code != 0 {
		t.Fatalf("version code=%d stderr=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "LicenseRef-OpenWatch-Snapshot-1.0") {
		t.Fatalf("version output missing license tag: %s", out.String())
	}
}
