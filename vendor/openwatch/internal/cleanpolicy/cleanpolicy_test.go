// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package cleanpolicy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openwatch/internal/casc"
)

const buildInfo = "Branch!STRING:0|Active!DEC:1|Build Key!HEX:16|Version!STRING:0|Product!STRING:0\n" +
	"eu|1|00000000000000000000000000000001|1.0.0.1|app\n"

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sum(text string) string {
	s := sha256.Sum256([]byte(text))
	return hex.EncodeToString(s[:])
}

// install writes a small synthetic clean install: metadata at its top, the exe and DLLs in _retail_, inert files,
// UI resources, and a data archive and index under data/.
func install(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, ".build.info", buildInfo)
	write(t, root, "Launcher.db", "db")
	write(t, root, "_retail_/app.exe", "exe")
	write(t, root, "_retail_/media.dll", "media")
	write(t, root, "_retail_/app.lnk", "shortcut")
	write(t, root, "_retail_/GPUCompute.bundle", "inert")
	write(t, root, "_retail_/ui/browser.dll", "browser")
	write(t, root, "_retail_/ui/browser.pak", "ui resource")
	write(t, root, "_retail_/cache/casc/0000000001.idx", "runtime")
	write(t, root, "_retail_/Logs/x.txt", "log")
	write(t, root, "data/casc/data/data.000", "0123456789")
	write(t, root, "data/casc/data/0000000001.idx", "idx")
	write(t, root, "data/casc/data/shmem", "shm")
	write(t, root, "data/casc/config/aa/bb/cfg", "cfg")
	return root
}

// TestGenerateNamesOnlyCodeAndHashesData: Generate hashes every *.exe/*.dll in the install (and nothing else — not the
// shortcut, the bundle, the UI resource, the logs or the records), hashes the storage's archives and indexes
// ("data":"hash"), leaves optional empty unless specified, sets no_stray_executables, and allows nothing extra.
func TestGenerateNamesOnlyCodeAndHashesData(t *testing.T) {
	root := install(t)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 3 || p.Build != "1.0.0.1" || p.Data != DataHash || !p.NoStrayExecutables || p.AllowExtra == nil || len(p.AllowExtra) != 0 || len(p.Optional) != 0 {
		t.Fatalf("head %+v", p)
	}
	wantCode := []File{
		{"_retail_/app.exe", 3, sum("exe")},
		{"_retail_/media.dll", 5, sum("media")},
		{"_retail_/ui/browser.dll", 7, sum("browser")},
	}
	if len(p.Code) != len(wantCode) {
		t.Fatalf("code %+v", p.Code)
	}
	for i, f := range wantCode {
		if p.Code[i] != f {
			t.Fatalf("code %d: %+v, want %+v", i, p.Code[i], f)
		}
	}
	wantData := []DataFile{{"data/casc/data/0000000001.idx", 3, sum("idx")}, {"data/casc/data/data.000", 10, sum("0123456789")}}
	if len(p.DataFiles) != 2 || p.DataFiles[0] != wantData[0] || p.DataFiles[1] != wantData[1] {
		t.Fatalf("data files %+v", p.DataFiles)
	}
	raw, _ := json.Marshal(p)
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil || back["code"] == nil || back["data_files"] == nil || back["no_stray_executables"] != true {
		t.Fatalf("JSON %s", raw)
	}
	if _, ok := back["files"]; ok {
		t.Fatalf("version 3 JSON carries a \"files\": %s", raw)
	}
}

// TestVerifyFlagsAStrayExecutableAndIgnoresInertFiles: an install that matches the policy is clean; a dropped-in DLL
// (or EXE) is flagged as stray wherever it sits, while a dropped-in text file or shortcut is ignored; allow_extra lets
// an operator permit a named stray.
func TestVerifyFlagsAStrayExecutableAndIgnoresInertFiles(t *testing.T) {
	root := install(t)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("clean install: %v, %v", d, err)
	}
	// Inert files are ignored: a text file and a shortcut dropped in change nothing.
	write(t, root, "_retail_/readme.txt", "hi")
	write(t, root, "_retail_/app2.lnk", "shortcut")
	write(t, root, "notes.md", "notes")
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("inert files flagged: %v, %v", d, err)
	}
	// A planted DLL and EXE are flagged as stray, each reported, wherever they sit.
	write(t, root, "_retail_/relay.dll", "MZ hook")
	write(t, root, "cheat.exe", "MZ cheat")
	d, err := Verify(root, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 2 {
		t.Fatalf("stray executables: %v", d)
	}
	for _, want := range []string{"stray executable, not part of the game: _retail_/relay.dll", "stray executable, not part of the game: cheat.exe"} {
		found := false
		for _, line := range d {
			if line == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("want %q in %v", want, d)
		}
	}
	// allow_extra lets an operator permit a known stray by glob.
	p.AllowExtra = []string{"_retail_/relay.dll", "*.exe"}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("allow_extra did not permit the strays: %v, %v", d, err)
	}
}

// TestVerifyCatchesChangedAndMissingCodeAndDataSizes: a changed or missing code file, a wrong build and a wrong data
// size are all differences.
func TestVerifyCatchesChangedAndMissingCodeAndDataSizes(t *testing.T) {
	root := install(t)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "_retail_/app.exe", "EXE")              // same size, changed bytes
	write(t, root, "data/casc/data/data.000", "012345678") // wrong size
	if err := os.Remove(filepath.Join(root, "_retail_/media.dll")); err != nil {
		t.Fatal(err)
	}
	p.Build = "1.0.0.0"
	d, err := Verify(root, p)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"build 1.0.0.1, the policy plays 1.0.0.0",
		"changed: _retail_/app.exe",
		"changed: data/casc/data/data.000 (9 bytes, should be 10)",
		"missing: _retail_/media.dll",
	}
	if len(d) != len(want) {
		t.Fatalf("differences %v, want %v", d, want)
	}
	for i := range want {
		if d[i] != want[i] {
			t.Fatalf("difference %d: %q, want %q", i, d[i], want[i])
		}
	}
}

// TestTheOperatorsFileReplacesTheGeneratedPolicy: a source with an operator's file sends it (checked), else the install's.
func TestTheOperatorsFileReplacesTheGeneratedPolicy(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".build.info", buildInfo)
	write(t, root, "_retail_/app.exe", "x")
	write(t, root, "data/casc/data/data.000", "x")
	local := t.TempDir()
	op := filepath.Join(local, FileName)
	if got, err := NewSource(op, root).Bytes(); err != nil || !json.Valid(got) {
		t.Fatalf("generated %s, %v", got, err)
	}
	write(t, local, FileName, `{"version":2,"build":"op","code":[{"path":"_retail_/app.exe","size":1,"sha256":"`+sum("x")+`"}],"allow_extra":[],"data":"index","data_files":[],"no_stray_executables":true}`)
	got, err := NewSource(op, root).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var p Policy
	if err := json.Unmarshal(got, &p); err != nil || p.Build != "op" || len(p.Code) != 1 {
		t.Fatalf("operator's %s, %v", got, err)
	}
	write(t, local, FileName, `{"version":4}`)
	if _, err := NewSource(op, root).Bytes(); err == nil {
		t.Fatal("a version 4 operator's file was taken")
	}
	if NewSource(filepath.Join(local, "none.json"), "").Available() {
		t.Fatal("a source with neither is available")
	}
}

// TestAVersion1PolicyIsStillRead: a version-1 file (its code under "files") parses and validates, and its executables
// are the ones Verify checks.
func TestAVersion1PolicyIsStillRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".build.info", buildInfo)
	write(t, root, "_retail_/app.exe", "exe")
	local := t.TempDir()
	write(t, local, FileName, `{"version":1,"build":"1.0.0.1","files":[{"path":"_retail_/app.exe","size":3,"sha256":"`+sum("exe")+`"}],"allow_extra":["_retail_/Logs/**"],"data":"index","data_files":[]}`)
	p, err := Read(filepath.Join(local, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.code()) != 1 || p.code()[0].Path != "_retail_/app.exe" {
		t.Fatalf("version-1 code %+v", p.code())
	}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("version-1 verify: %v, %v", d, err)
	}
}

func TestAllowedAndExecutablePatterns(t *testing.T) {
	for _, c := range []struct {
		rel  string
		want bool
	}{
		{"_retail_/relay.dll", true}, {"_RETAIL_/Relay.DLL", true}, {"_retail_/sub/relay.dll", false},
		{"cheat.exe", true}, {"_retail_/app.exe", false},
	} {
		if got := Allowed([]string{"_retail_/relay.dll", "cheat.exe"}, c.rel); got != c.want {
			t.Errorf("Allowed %s: %v, want %v", c.rel, got, c.want)
		}
	}
	for _, c := range []struct {
		rel  string
		want bool
	}{
		{"_retail_/app.exe", true}, {"a/b/x.DLL", true}, {"data/casc/data/data.000", false},
		{"_retail_/ui/browser.pak", false}, {"notes.md", false},
	} {
		if got := IsExecutable(c.rel); got != c.want {
			t.Errorf("IsExecutable %s: %v, want %v", c.rel, got, c.want)
		}
	}
}

// TestGenerateFromTheInstall makes the policy of a local install (OW_CLIENT_EXE, else local/game_path.txt) and, with
// CLEANPOLICY_OUT set, writes it there; skipped without an install.
func TestGenerateFromTheInstall(t *testing.T) {
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		raw, err := os.ReadFile(filepath.Join("..", "..", "local", "game_path.txt"))
		if err != nil {
			t.Skip("no install: set OW_CLIENT_EXE or local/game_path.txt")
		}
		exe = string(bytes.TrimSpace(raw))
	}
	root, err := casc.GameRoot(exe)
	if err != nil {
		t.Skip(err)
	}
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Code) == 0 || len(p.DataFiles) == 0 || p.Build == "" {
		t.Fatalf("policy of %s: build %q, %d code, %d data files", root, p.Build, len(p.Code), len(p.DataFiles))
	}
	raw, _ := json.Marshal(p)
	t.Logf("policy of %s: build %s, %d code, %d data files, %d bytes", root, p.Build, len(p.Code), len(p.DataFiles), len(raw))
	if out := os.Getenv("CLEANPOLICY_OUT"); out != "" {
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestVerifyChecksDataByHash: with "data":"hash" a data file changed in place (same size) is a difference, and a
// version-3 policy whose data file has no sha256 is refused.
func TestVerifyChecksDataByHash(t *testing.T) {
	root := install(t)
	const archive = "data/casc/data/data.000"
	data := string(bytes.Repeat([]byte{'a'}, 2*hashBufferSize+17))
	write(t, root, archive, data)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("clean install: %v, %v", d, err)
	}
	write(t, root, archive, data[:len(data)-1]+"b") // Same size, one byte changed in the final read.
	d, err := Verify(root, p)
	if err != nil || !slices.Equal(d, []string{"changed: " + archive}) {
		t.Fatalf("changed data: %v, %v", d, err)
	}
	p.DataFiles[0].SHA256 = ""
	if err := p.Check(); err == nil {
		t.Fatal("a version-3 hash policy with a data file without sha256 passed Check")
	}
}

// TestOptionalFilesAbsentMatchOrMismatch: an optional file may be absent; present it must match an entry of its path
// (any of several) and is then not stray; a different copy is a difference. Generate(root, optional...) hashes the
// named optional files from the install into "optional" rather than "code".
func TestOptionalFilesAbsentMatchOrMismatch(t *testing.T) {
	root := install(t)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	p.Optional = []File{{"helper.exe", 3, sum("old")}, {"helper.exe", 6, sum("helper")}}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("optional absent: %v, %v", d, err)
	}
	write(t, root, "helper.exe", "helper")
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("optional present and matching: %v, %v", d, err)
	}
	write(t, root, "helper.exe", "tamper")
	d, err := Verify(root, p)
	if err != nil || !slices.Equal(d, []string{"changed: helper.exe (an optional file, but not the game's copy)"}) {
		t.Fatalf("optional mismatching: %v, %v", d, err)
	}

	// Generate with explicit optional path puts helper.exe into Optional instead of Code.
	write(t, root, "helper.exe", "helper")
	p, err = Generate(root, "helper.exe")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Code {
		if f.Path == "helper.exe" {
			t.Fatalf("optional file went into code: %+v", p.Code)
		}
	}
	wantOpt := []File{{Path: "helper.exe", Size: 6, SHA256: sum("helper")}}
	if !slices.Equal(p.Optional, wantOpt) {
		t.Fatalf("optional %+v, want %+v", p.Optional, wantOpt)
	}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("install with generated optional present: %v, %v", d, err)
	}
	if err := os.Remove(filepath.Join(root, "helper.exe")); err != nil {
		t.Fatal(err)
	}
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("install with generated optional absent: %v, %v", d, err)
	}
	if _, err := Generate(root, `bad\path.exe`); err == nil {
		t.Fatal("invalid optional path was accepted")
	}
}

// TestAVersion2PolicyIsStillRead: a version-2 policy ("data":"index", sizes only) reads, and Verify checks its data by
// size only: a data file changed in place passes, a wrong size does not.
func TestAVersion2PolicyIsStillRead(t *testing.T) {
	root := install(t)
	local := t.TempDir()
	write(t, local, FileName, `{"version":2,"build":"1.0.0.1","code":[{"path":"_retail_/app.exe","size":3,"sha256":"`+sum("exe")+`"},`+
		`{"path":"_retail_/media.dll","size":5,"sha256":"`+sum("media")+`"},{"path":"_retail_/ui/browser.dll","size":7,"sha256":"`+sum("browser")+`"}],`+
		`"data":"index","data_files":[{"path":"data/casc/data/0000000001.idx","size":3},{"path":"data/casc/data/data.000","size":10}],"no_stray_executables":true,"allow_extra":["helper.exe"]}`)
	p, err := Read(filepath.Join(local, FileName))
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "data/casc/data/data.000", "0123456780")
	if d, err := Verify(root, p); err != nil || len(d) != 0 {
		t.Fatalf("version-2 verify: %v, %v", d, err)
	}
	write(t, root, "data/casc/data/data.000", "01234")
	if d, err := Verify(root, p); err != nil || !slices.Equal(d, []string{"changed: data/casc/data/data.000 (5 bytes, should be 10)"}) {
		t.Fatalf("version-2 size: %v, %v", d, err)
	}
}

// TestVerifyFlagsAnExtraDataFile: an archive or index in data/casc/data that data_files does not name is a difference
// in either data mode; the storage's other files there (shmem) are not.
func TestVerifyFlagsAnExtraDataFile(t *testing.T) {
	root := install(t)
	p, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "data/casc/data/data.033", "added")
	write(t, root, "data/casc/data/0F00000041.IDX", "added")
	write(t, root, "data/casc/data/shmem.tmp", "x")
	want := []string{"not part of the game (extra data file): data/casc/data/0F00000041.IDX", "not part of the game (extra data file): data/casc/data/data.033"}
	for _, mode := range []string{DataHash, DataIndex} {
		p.Data = mode
		if d, err := Verify(root, p); err != nil || !slices.Equal(d, want) {
			t.Fatalf("%s: %v, %v", mode, d, err)
		}
	}
}

func TestSourceWaitBytesPendingUntilReady(t *testing.T) {
	root := install(t)
	release := make(chan struct{})
	src := NewSource(filepath.Join(t.TempDir(), FileName), root)
	src.generate = func(r string) (Policy, error) {
		<-release
		return Generate(r)
	}

	shortCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := src.WaitBytes(shortCtx); !errors.Is(err, ErrPolicyPending) {
		t.Fatalf("WaitBytes while hashing: got %v, want ErrPolicyPending", err)
	}

	close(release)
	readyCtx, readyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readyCancel()
	raw, err := src.WaitBytes(readyCtx)
	if err != nil {
		t.Fatalf("WaitBytes after release: %v", err)
	}
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil || p.Build != "1.0.0.1" {
		t.Fatalf("WaitBytes policy: %s, %v", raw, err)
	}
	// Once ready, even an already-canceled context returns the finished policy immediately.
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if raw2, err := src.WaitBytes(canceledCtx); err != nil || !bytes.Equal(raw2, raw) {
		t.Fatalf("WaitBytes once ready with canceled ctx: %q, %v", raw2, err)
	}
}
