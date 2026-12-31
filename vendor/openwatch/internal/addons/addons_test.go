// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// TestAddonHelperProcess acts as a stand-in add-on executable or data hook when
// invoked with "-test.run=^TestAddonHelperProcess$ -- <mode> ...".
func TestAddonHelperProcess(t *testing.T) {
	sep := -1
	for i, arg := range os.Args {
		if arg == "--" {
			sep = i
			break
		}
	}
	if sep < 0 || sep+1 >= len(os.Args) {
		return
	}
	mode := os.Args[sep+1]
	rest := os.Args[sep+2:]
	switch mode {
	case "wait":
		// Record arguments to a file if requested, then wait until stdin closes.
		if len(rest) > 0 && strings.HasPrefix(rest[0], "out=") {
			_ = os.WriteFile(strings.TrimPrefix(rest[0], "out="), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "databuild":
		// Expect args: <gameDir> <outDir>
		if len(rest) < 2 {
			_, _ = os.Stderr.WriteString("missing game/out args\n")
			os.Exit(2)
		}
		if err := os.WriteFile(filepath.Join(rest[1], "built.txt"), []byte("from="+rest[0]), 0o600); err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func copySelfToAddon(t *testing.T, addonDir string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "helper"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dst := filepath.Join(addonDir, name)
	src, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

func writeManifest(t *testing.T, dir string, m any) {
	t.Helper()
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSquarePNG(t *testing.T, path string, size int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPureServerAddonLifecycleAndIconValidation(t *testing.T) {
	root := t.TempDir()
	addonsDir := filepath.Join(root, "addons")
	addonDir := filepath.Join(addonsDir, "sample")
	if err := os.MkdirAll(addonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdName := copySelfToAddon(t, addonDir)
	writeSquarePNG(t, filepath.Join(addonDir, "icon.png"), 64)

	argsOut := filepath.Join(root, "args.txt")
	adminFile := filepath.Join(root, "admin.json")
	falseVal := false
	_ = falseVal
	writeManifest(t, addonDir, Manifest{
		Name:        "sample",
		Description: "Sample server add-on",
		Command:     cmdName,
		Args:        []string{"-test.run=^TestAddonHelperProcess$", "--", "wait", "out=" + argsOut, "{data}"},
		Admin:       &falseVal,
		Icon:        "icon.png",
	})

	l := New(Config{
		Dir:       addonsDir,
		File:      filepath.Join(root, "addons.json"),
		AdminFile: adminFile,
		Values:    map[string]string{"data": filepath.Join(root, "data")},
		Log:       logx.New(io.Discard),
	})

	rows := l.List()
	if len(rows) != 1 || rows[0].Name != "sample" || rows[0].Enabled || rows[0].Running || rows[0].Icon != "icon.png" || rows[0].Note != "" {
		t.Fatalf("initial List = %+v", rows)
	}

	if _, err := l.Enable("sample"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if _, err := l.Disable("sample"); err != nil {
		t.Fatalf("Disable: %v", err)
	}

	if _, err := l.On("sample"); err != nil {
		t.Fatalf("On: %v", err)
	}
	defer l.Stop()

	rows = l.List()
	if len(rows) != 1 || !rows[0].Enabled || !rows[0].Running || rows[0].PID == 0 {
		t.Fatalf("running List = %+v", rows)
	}

	// Wait briefly for helper to write its expanded args.
	deadline := time.Now().Add(3 * time.Second)
	var recorded string
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(argsOut); err == nil && len(raw) > 0 {
			recorded = string(raw)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(recorded, filepath.Join(root, "data")) {
		t.Fatalf("expanded args = %q, want data path", recorded)
	}

	if _, err := l.Off("sample"); err != nil {
		t.Fatalf("Off: %v", err)
	}
	rows = l.List()
	if len(rows) != 1 || rows[0].Enabled || rows[0].Running {
		t.Fatalf("stopped List = %+v", rows)
	}
}

func TestManifestRejectsLegacyInstallPatchFieldsAndTraversal(t *testing.T) {
	root := t.TempDir()
	addonsDir := filepath.Join(root, "addons")

	legacyDir := filepath.Join(addonsDir, "legacy-install")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, legacyDir, map[string]any{
		"name":            "legacy-install",
		"description":     "rejected",
		"touches_install": map[string]any{"modifies": []string{"data/example.dat"}},
	})

	traversalDir := filepath.Join(addonsDir, "escape")
	if err := os.MkdirAll(traversalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, traversalDir, Manifest{
		Name:    "escape",
		Command: "../outside.exe",
	})

	l := New(Config{
		Dir:  addonsDir,
		File: filepath.Join(root, "addons.json"),
		Log:  logx.New(io.Discard),
	})
	if _, err := l.Enable("legacy-install"); err == nil {
		t.Fatal("expected legacy install-patching manifest to be rejected")
	}
	if _, err := l.Enable("escape"); err == nil {
		t.Fatal("expected path traversal command to be rejected")
	}
}

func TestBuildDataHookAndPackAloneResolution(t *testing.T) {
	root := t.TempDir()
	addonsDir := filepath.Join(root, "addons")
	addonDir := filepath.Join(addonsDir, "builder")
	if err := os.MkdirAll(addonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdName := copySelfToAddon(t, addonDir)
	installDir := filepath.Join(root, "install")
	packAddons := filepath.Join(root, "pack", "addons")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}

	falseVal := false
	writeManifest(t, addonDir, Manifest{
		Name:        "builder",
		Description: "Data hook add-on",
		Command:     cmdName,
		Args:        []string{"-test.run=^TestAddonHelperProcess$", "--", "wait", "{gamedata}"},
		Admin:       &falseVal,
		Data: &Hook{
			Command: cmdName,
			Args:    []string{"-test.run=^TestAddonHelperProcess$", "--", "databuild", "{game}", "{out}"},
			Timeout: "30s",
		},
	})

	addonsFile := filepath.Join(root, "addons.json")
	l := New(Config{
		Dir:        addonsDir,
		File:       addonsFile,
		Install:    installDir,
		PackAddons: packAddons,
		PackAlone:  true,
		Values:     map[string]string{"gamedata": installDir},
		Log:        logx.New(io.Discard),
	})
	if _, err := l.Enable("builder"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if err := l.CheckEnabled(); err != nil {
		t.Fatalf("CheckEnabled: %v", err)
	}

	results, err := l.BuildData()
	if err != nil {
		t.Fatalf("BuildData: %v", err)
	}
	if len(results) != 1 || results[0].Name != "builder" || results[0].Error != "" {
		t.Fatalf("BuildData results = %+v", results)
	}
	built, err := os.ReadFile(filepath.Join(packAddons, "builder", "built.txt"))
	if err != nil {
		t.Fatalf("built.txt missing: %v", err)
	}
	if string(built) != "from="+installDir {
		t.Fatalf("built.txt = %q, want %q", built, "from="+installDir)
	}

	// Verify PackAlone resolves {gamedata} to the pack's folder instead of installDir.
	a, err := l.accept("builder")
	if err != nil {
		t.Fatal(err)
	}
	gotGameData := l.gameData(a)
	wantPackDir := filepath.Join(packAddons, "builder")
	if !sameInstall(gotGameData, wantPackDir) {
		t.Fatalf("gameData = %q, want %q", gotGameData, wantPackDir)
	}
}
