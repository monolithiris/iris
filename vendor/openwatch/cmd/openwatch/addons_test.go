// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/paths"
)

func addonFolder(t *testing.T) paths.Paths {
	t.Helper()
	root := t.TempDir()
	old := findRoot
	findRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { findRoot = old })
	return paths.New(root)
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func addonsCommand(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code = runAddons(args, &out, &errs)
	return code, out.String(), errs.String()
}

func TestAddonsCommandUse(t *testing.T) {
	p := addonFolder(t)
	for _, args := range [][]string{{"on"}, {"off", "a", "b"}, {"status"}, {"list"}, {"verify"}, {"prime"}, {"restore"}} {
		if code, out, errs := addonsCommand(t, args...); code != 2 || out != "" || !strings.HasPrefix(errs, "usage: ") {
			t.Errorf("%q: %d %q %.40q", args, code, out, errs)
		}
	}
	for _, args := range [][]string{{"on", "none"}, {"off", "none"}} {
		if code, out, errs := addonsCommand(t, args...); code != 1 || out != "" || !strings.Contains(errs, "openwatch addons: ") {
			t.Errorf("%q: %d %q %q", args, code, out, errs)
		}
	}
	if code, out, errs := addonsCommand(t); code != 0 || errs != "" || strings.Count(out, "\n") != 1 || !strings.Contains(out, p.Addons) || !strings.Contains(out, "addons/README.md") {
		t.Errorf("no add-on: %d %q %q", code, out, errs)
	}
	putFile(t, filepath.Join(p.Addons, "panel", "addon.json"), `{"name": "panel", "command": "p.exe"}`)
	putFile(t, filepath.Join(p.Addons, "panel", "p.exe"), "")
	for _, args := range [][]string{{"on", "panel"}, {"off", "panel"}} {
		if code, out, _ := addonsCommand(t, args...); code != 0 || !strings.HasSuffix(out, ".\n") || strings.Count(out, "\n") != 1 {
			t.Errorf("%q: %d %q", args, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(p.Logs, "addons.log")); err != nil {
		t.Error(err)
	}
}

func TestAddonsListingKeepsItsForm(t *testing.T) {
	p := addonFolder(t)
	putFile(t, filepath.Join(p.Addons, "panel", "addon.json"), `{"name": "panel", "description": "The panel", "command": "p.exe", "icon": "i.gif"}`)
	putFile(t, filepath.Join(p.Addons, "panel", "p.exe"), "")
	icon := "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x10\x00\x00\x00\x10"
	putFile(t, filepath.Join(p.Addons, "good", "i.png"), icon)
	putFile(t, filepath.Join(p.Addons, "good", "addon.json"), `{"name": "good", "description": "Good", "command": "g.exe", "icon": "i.png"}`)
	putFile(t, filepath.Join(p.Addons, "good", "g.exe"), "")
	putFile(t, p.AddonsFile, `{"enabled": [{"name": "good"}, {"name": "gone"}]}`)
	code, out, errs := addonsCommand(t)
	if code != 0 || errs != "" {
		t.Fatalf("%d %q", code, errs)
	}
	lines := strings.Split(out, "\n")
	want := []string{"on   gone             ", "     *", "on   good             Good", "     icon: i.png", "off  panel            The panel", "     icon dropped: *", ""}
	if len(lines) != len(want) {
		t.Fatalf("%q", lines)
	}
	for i, w := range want {
		if head, any := strings.CutSuffix(w, "*"); lines[i] != w && !(any && strings.HasPrefix(lines[i], head)) {
			t.Errorf("line %d is %q, want %q", i, lines[i], w)
		}
	}
}
