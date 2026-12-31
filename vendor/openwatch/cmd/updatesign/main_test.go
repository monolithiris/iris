// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/selfupdate"
)

// Catches: a key, public key and list of this tool that the launcher does not take.
func TestTheLauncherTakesWhatTheToolSigns(t *testing.T) {
	tool := func(secret string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, secret, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	secret := tool("", "keygen")
	zip := filepath.Join(t.TempDir(), "l.zip")
	if err := os.WriteFile(zip, []byte("the zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	list := tool(secret, "manifest", "v0.0.14", zip, "v0.0.14/l.zip")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(list)) }))
	defer s.Close()
	selfupdate.URL, selfupdate.Key = s.URL, strings.TrimSpace(tool(secret, "public"))
	defer func() { selfupdate.URL, selfupdate.Key = "", "" }()
	r, err := selfupdate.Check(context.Background(), "v0.0.13")
	if err != nil || r == nil || r.Version != "v0.0.14" || r.Zip != "v0.0.14/l.zip" || r.Size != 7 {
		t.Errorf("%+v, %v", r, err)
	}
	if err := run([]string{"public"}, "", &bytes.Buffer{}); err == nil {
		t.Error("no key was taken for one")
	}
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(list)) }))
	defer targetSrv.Close()
	redir := tool(secret, "redirect", "v0.0.13", targetSrv.URL)
	oldSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(redir)) }))
	defer oldSrv.Close()
	selfupdate.URL = oldSrv.URL
	r2, err := selfupdate.CheckFrom(context.Background(), "v0.0.13", t.TempDir())
	if err != nil || r2 == nil || r2.Version != "v0.0.14" {
		t.Errorf("redirect check: %+v, %v", r2, err)
	}
}
