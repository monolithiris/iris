// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedgenKeygenSignVerifyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "feed.key")
	zipPath := filepath.Join(dir, "OpenWatch-v1.0.0.zip")
	serversPath := filepath.Join(dir, "servers.json")
	outPath := filepath.Join(dir, "latest.json")

	if err := os.WriteFile(zipPath, []byte("release-archive-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(serversPath, []byte(`{"version":1,"servers":[{"address":"play.example:13726","label":"NA East"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"keygen", "--out", keyPath}, &out, &errBuf); code != 0 {
		t.Fatalf("keygen failed (%d): %s", code, errBuf.String())
	}
	var pubKey string
	for _, line := range strings.Split(out.String(), "\n") {
		if k, ok := strings.CutPrefix(strings.TrimSpace(line), "OW_UPDATE_KEY="); ok {
			pubKey = k
		}
	}
	if pubKey == "" {
		t.Fatalf("keygen did not print OW_UPDATE_KEY: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{
		"sign", "--key", keyPath, "--version", "v1.0.0",
		"--min-server-version", "v1.0.0",
		"--zip", zipPath, "--zip-url", "v1.0.0/OpenWatch-v1.0.0.zip",
		"--servers", serversPath, "--server", "eu.example:13726=EU West",
		"--out", outPath,
	}, &out, &errBuf); code != 0 {
		t.Fatalf("sign failed (%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"verify", "--pub", pubKey, "--in", outPath}, &out, &errBuf); code != 0 {
		t.Fatalf("verify failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"play.example:13726"`) || !strings.Contains(out.String(), `"eu.example:13726"`) || !strings.Contains(out.String(), `"v1.0.0"`) || !strings.Contains(out.String(), `"min_server_version"`) {
		t.Fatalf("verify output missing expected fields:\n%s", out.String())
	}
}
