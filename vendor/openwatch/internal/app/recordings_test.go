// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// TestRestedRecordingsArePacked: a recording that has rested becomes a gzip file with the same contents and time; one still fresh, one
// that cannot be packed and the folder's other files stay as they are.
func TestRestedRecordingsArePacked(t *testing.T) {
	dir := t.TempDir()
	old, before := time.Now().Add(-48*time.Hour).Truncate(time.Second), time.Now().Add(-24*time.Hour)
	text := strings.Repeat(`{"t":"tick","k":1}`+"\n", 5000)
	write := func(name string, at time.Time) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("a-inputs.jsonl", old)
	write("a-potg-inputs.jsonl", old)
	write("b-inputs.jsonl", time.Now())
	write("c-inputs.jsonl", old)
	write("telemetry.jsonl", old)
	write("d-inputs.jsonl.1234.gz.part", old)                                        // a crash left it
	write("e-inputs.jsonl.1234.gz.part", time.Now())                                 // another server writes it
	if err := os.Mkdir(filepath.Join(dir, "c-inputs.jsonl.gz"), 0o755); err != nil { // the packer cannot write c
		t.Fatal(err)
	}
	packRested(context.Background(), dir, before, logx.New(io.Discard))

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	want := []string{"a-inputs.jsonl.gz", "a-potg-inputs.jsonl.gz", "b-inputs.jsonl", "c-inputs.jsonl", "e-inputs.jsonl.1234.gz.part", "telemetry.jsonl"}
	if !slices.Equal(names, want) {
		t.Fatalf("the folder holds %v, want %v", names, want)
	}
	f, err := os.Open(filepath.Join(dir, "a-inputs.jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(z); err != nil || string(got) != text {
		t.Errorf("the packed recording reads back as %d bytes (%v), want %d", len(got), err, len(text))
	}
	if info, _ := f.Stat(); !info.ModTime().Equal(old) {
		t.Errorf("the packed recording's time is %v, want %v", info.ModTime(), old)
	}
}

// checked is a context that calls look each time it is asked whether it has ended.
type checked struct {
	context.Context
	look func() error
}

func (c checked) Err() error { return c.look() }

// restedRecording is a folder of the name with one recording in it.
func restedRecording(t *testing.T, folder string) (dir, path string, info os.FileInfo) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), folder)
	path = filepath.Join(dir, "a-inputs.jsonl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat(`{"t":"tick","k":1}`+"\n", 5000)), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return dir, path, info
}

// Catches: the packed file deleted because the recording could not be: another program had taken the recording away, so the packed file
// was the only copy.
func TestAPackedRecordingStaysWhenItsSourceIsGone(t *testing.T) {
	_, path, info := restedRecording(t, "logs")
	taken := checked{context.Background(), func() error { os.Remove(path); return nil }} // it goes as soon as the packer lets go of it
	if _, err := packRecording(taken, path, info); err != nil {
		t.Errorf("a recording another program took away is packed, and gave the error %v", err)
	}
	if n, err := gunzippedSize(context.Background(), path+".gz"); err != nil || n != info.Size() {
		t.Errorf("the packed file holds %d bytes (%v), want %d", n, err, info.Size())
	}
}

// Catches: a stop of the server that waits until a large recording is packed.
func TestAStopCutsThePackingShort(t *testing.T) {
	dir, path, info := restedRecording(t, "logs")
	asked := 0
	stops := checked{context.Background(), func() error {
		if asked++; asked > 1 { // within the copy
			return context.Canceled
		}
		return nil
	}}
	if _, err := packRecording(stops, path, info); !errors.Is(err, context.Canceled) {
		t.Errorf("the packing ended with %v, want %v", err, context.Canceled)
	}
	asked = 0
	if err := gzipFile(stops, path, path+".cut"); !errors.Is(err, context.Canceled) { // else the read back alone stops it
		t.Errorf("the copy ended with %v, want %v", err, context.Canceled)
	}
	os.Remove(path + ".cut")
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "a-inputs.jsonl" {
		t.Errorf("the folder holds %v, want the recording alone", entries)
	}
}

// Catches: the lines written to a recording while it is packed removed with it.
func TestARecordingWrittenToWhileItIsPackedStays(t *testing.T) {
	_, path, info := restedRecording(t, "logs")
	all := 0
	if _, err := packRecording(checked{context.Background(), func() error { all++; return nil }}, path, info); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		flags int
		at    time.Duration // the file's time after the write, past the one before
	}{{"a line more", os.O_APPEND, 0}, {"a line written over", 0, time.Second}} {
		dir, path, info := restedRecording(t, "logs")
		asked := 0
		writes := checked{context.Background(), func() error {
			if asked++; asked == all { // the last read back: the copy has all of it
				f, err := os.OpenFile(path, c.flags|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				f.WriteString("{}\n")
				f.Close()
				if err := os.Chtimes(path, info.ModTime().Add(c.at), info.ModTime().Add(c.at)); err != nil {
					t.Fatal(err)
				}
			}
			return nil
		}}
		if _, err := packRecording(writes, path, info); err == nil {
			t.Errorf("%s: it is packed without what was written meanwhile", c.name)
		}
		want := info.Size()
		if c.flags == os.O_APPEND {
			want += 3
		}
		if now, err := os.Stat(path); err != nil || now.Size() != want {
			t.Errorf("%s: the recording: %v, want it whole", c.name, err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("%s: the folder holds %v, want the recording alone", c.name, entries)
		}
	}
}

// Catches: a folder with a [ in its path read as a pattern, which packed nothing there or another folder's files.
func TestRecordingsArePackedInAFolderWithBrackets(t *testing.T) {
	dir, path, _ := restedRecording(t, "[OW] server")
	packRested(context.Background(), dir, time.Now().Add(time.Hour), logx.New(io.Discard))
	if _, err := os.Stat(path + ".gz"); err != nil {
		t.Error(err)
	}
}

// Catches: two servers that pack one folder at the same time writing the same file: the second, stopped at its start, had cut off what the
// first had written.
func TestTwoPackersOfOneRecordingKeepItWhole(t *testing.T) {
	dir, path, _ := restedRecording(t, "logs")
	noise := make([]byte, 1<<20) // gzip cannot shrink it, so that the first has written much of it when the second begins
	rand.NewChaCha8([32]byte{}).Read(noise)
	if err := os.WriteFile(path, noise, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	reads := 0
	first := checked{context.Background(), func() error {
		if reads++; reads == 20 { // within its copy
			if _, err := packRecording(stopped, path, info); !errors.Is(err, context.Canceled) {
				t.Errorf("the second packer ended with %v, want %v", err, context.Canceled)
			}
		}
		return nil
	}}
	if _, err := packRecording(first, path, info); err != nil {
		t.Error(err)
	}
	if n, err := gunzippedSize(context.Background(), path+".gz"); err != nil || n != info.Size() {
		t.Errorf("the packed file holds %d bytes (%v), want %d", n, err, info.Size())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the folder holds %v, want the packed file alone", entries)
	}
}
