// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openwatch/internal/logx"
)

const (
	// recordingRest is how long after its last line a recording is packed: the newest stay plain for the tools.
	recordingRest = 24 * time.Hour
	// recordingRound is the time between two looks for recordings to pack.
	recordingRound = time.Hour
	// partEnd ends the name of a packed file that is still being written.
	partEnd = ".gz.part"
)

// packRecordings packs the matches' input recordings in dir (match/inputrec.go) that have rested, now and once a round, until ctx
// ends. A match leaves about 40 MB, which gzip makes about 13 times smaller, and nothing deletes them.
func packRecordings(ctx context.Context, dir string, log logx.Logger) {
	for {
		packRested(ctx, dir, time.Now().Add(-recordingRest), log)
		select {
		case <-ctx.Done():
			return
		case <-time.After(recordingRound):
		}
	}
}

// packRested packs the recordings of dir last written before the time given, one at a time with a pause as long as each took, so
// that a first run over many leaves the matches the disk and the processor.
func packRested(ctx context.Context, dir string, before time.Time, log logx.Logger) {
	entries, _ := os.ReadDir(dir) // not Glob, which reads a [ in the folder's own path as a pattern
	packed, was, is := 0, int64(0), int64(0)
	for _, e := range entries {
		if ctx.Err() != nil {
			break
		}
		path := filepath.Join(dir, e.Name())
		if strings.HasSuffix(e.Name(), partEnd) && strings.Contains(e.Name(), "-inputs.jsonl.") {
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.ModTime().Before(before) {
				os.Remove(path) // a server that ended while it packed left it
			}
			continue
		}
		if !strings.HasSuffix(e.Name(), "-inputs.jsonl") {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(before) {
			continue
		}
		start := time.Now()
		size, err := packRecording(ctx, path, info)
		if ctx.Err() != nil && err != nil {
			break
		}
		if err != nil {
			log.Warnf("[recordings] %s stays as it is: %v", filepath.Base(path), err)
			continue
		}
		packed, was, is = packed+1, was+info.Size(), is+size
		select {
		case <-ctx.Done():
		case <-time.After(time.Since(start)):
		}
	}
	if packed > 0 {
		log.Infof("[recordings] packed %d input recordings in %s: %d MB, now %d MB", packed, dir, was>>20, is>>20)
	}
}

// packRecording writes path's contents to path.gz with its time, reads them back, and only then removes path. After an error path is
// still there, or path.gz with the whole of it: when the remove fails path.gz stays, for it is the only copy if another program took
// path away. It answers the packed size. An end of ctx cuts it short.
func packRecording(ctx context.Context, path string, info os.FileInfo) (size int64, err error) {
	part := fmt.Sprintf("%s.%08x%s", path, rand.Uint32(), partEnd) // a name of its own: another server may pack the folder too
	defer func() {
		if err != nil {
			os.Remove(part)
		}
	}()
	if err := gzipFile(ctx, path, part); err != nil {
		return 0, err
	}
	n, err := gunzippedSize(ctx, part)
	if err != nil {
		return 0, err
	}
	if n != info.Size() {
		return 0, fmt.Errorf("%d bytes read back of %d", n, info.Size())
	}
	now, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err // nothing says it is still what was packed
	}
	if err == nil && (now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime())) {
		return 0, errors.New("it was written to while it was packed")
	}
	done, err := os.Stat(part)
	if err != nil {
		return 0, err
	}
	if err := os.Rename(part, path+".gz"); err != nil {
		return 0, err
	}
	if err := os.Chtimes(path+".gz", info.ModTime(), info.ModTime()); err != nil { // not before: an old part is one a crash left
		return 0, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err // both stay: the next round packs it again
	}
	return done.Size(), nil
}

// untilDone reads until ctx ends: a copy of a large file does not hold up the server's stop.
type untilDone struct {
	ctx context.Context
	io.Reader
}

func (u untilDone) Read(p []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.Reader.Read(p)
}

func gzipFile(ctx context.Context, from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(out)
	_, err = io.Copy(z, untilDone{ctx, in})
	return errors.Join(err, z.Close(), out.Sync(), out.Close())
}

// gunzippedSize reads the whole of a gzip file, whose end holds the checksum of what was written, and answers the length.
func gunzippedSize(ctx context.Context, path string) (int64, error) {
	in, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		return 0, err
	}
	return io.Copy(io.Discard, untilDone{ctx, z})
}
