// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package testutil

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UpdateGoldenEnv is the environment variable that makes CheckGolden rewrite its file instead of comparing with it.
const UpdateGoldenEnv = "OPENWATCH_UPDATE_GOLDEN"

// CheckGolden compares got with testdata/<name> (a file name with its extension) and fails on the first differing
// line. With OPENWATCH_UPDATE_GOLDEN=1 it writes the file instead. A refactor must not change any golden byte.
func CheckGolden(t testing.TB, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv(UpdateGoldenEnv) == "1" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (%d bytes)", path, len(got))
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (create it with %s=1)", err, UpdateGoldenEnv)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if bytes.Equal(want, got) {
		return
	}
	t.Fatalf("%s differs from the code's output (%s=1 rewrites it if the change is meant):\n%s",
		name, UpdateGoldenEnv, firstDifference(string(want), string(got)))
}

// firstDifference names the first line where the two texts differ.
func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < max(len(w), len(g)); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return fmt.Sprintf("line %d\n  golden: %s\n  actual: %s\n(%d lines golden, %d actual)", i+1, clip(a), clip(b), len(w), len(g))
		}
	}
	return "no differing line"
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}
