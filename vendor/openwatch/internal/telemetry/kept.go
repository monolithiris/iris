// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package telemetry

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openwatch/internal/fileutil"
)

// Kept bounds the files of an OpenKept log.
type Kept struct {
	MaxAge   time.Duration // a day's file older than this is deleted
	MaxBytes int64         // past this the oldest days go first, the current day last
	// Full is told once a day when that day reaches MaxBytes alone; nil: nobody is told.
	Full func(day string)
}

// detectionReserve is how far past MaxBytes a full day still takes detections (Report.Detection): a flood of ordinary
// reports cannot crowd out what was found.
func (k Kept) detectionReserve() int64 { return k.MaxBytes / 4 }

// OpenKept starts a Log that writes one file a day, dir/<prefix>-YYYY-MM-DD.jsonl, readable by the server's user only
// (mode 0600), and deletes the days that are past kept.MaxAge or that take the files past kept.MaxBytes. The reports
// it is for (integrity checks of players' PCs) are kept no longer than they are needed.
func OpenKept(dir, prefix string, kept Kept, now func() time.Time) (*Log, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // a folder made before by another version
		return nil, err
	}
	if err := fileutil.MakePrivate(dir); err != nil {
		return nil, err
	}
	d := &daily{dir: dir, prefix: prefix, kept: kept, now: now}
	if err := d.openDay(); err != nil {
		return nil, err
	}
	return start(d), nil
}

type daily struct {
	dir, prefix string
	kept        Kept
	now         func() time.Time
	day         string
	file        *os.File
	written     int64 // since the last prune
	full        bool  // the day is at MaxBytes alone: its new ordinary lines are dropped until the next day
	dayBytes    int64 // the current day's file size
}

func (d *daily) name(day string) string { return filepath.Join(d.dir, d.prefix+"-"+day+".jsonl") }

func (d *daily) openDay() error {
	day := d.now().UTC().Format(time.DateOnly)
	file, err := os.OpenFile(d.name(day), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_ = file.Chmod(0o600) // a file made before by another version
	d.dayBytes = 0
	if info, err := file.Stat(); err == nil {
		d.dayBytes = info.Size()
	}
	if d.file != nil {
		_ = d.file.Close()
	}
	d.file, d.day, d.full = file, day, false
	d.prune()
	return nil
}

func (d *daily) Write(p []byte) (int, error) { return d.write(p, false) }

// WriteDetection writes a detection, which a full day still takes up to its reserve.
func (d *daily) WriteDetection(p []byte) (int, error) { return d.write(p, true) }

func (d *daily) write(p []byte, detection bool) (int, error) {
	if d.now().UTC().Format(time.DateOnly) != d.day || d.file == nil {
		if err := d.openDay(); err != nil {
			return 0, err
		}
	}
	if d.full && (!detection || d.dayBytes+int64(len(p)) > d.kept.MaxBytes+d.kept.detectionReserve()) {
		return len(p), nil // dropped: the day's first reports are kept, a flood cannot push them out
	}
	n, err := d.file.Write(p)
	d.written += int64(n)
	d.dayBytes += int64(n)
	if d.kept.MaxBytes > 0 && d.written > d.kept.MaxBytes/16 {
		d.prune()
	}
	return n, err
}

func (d *daily) Close() error {
	if d.file == nil {
		return nil
	}
	return d.file.Close()
}

// prune deletes the days past MaxAge and any day after the current one (a clock set back), then the oldest days while
// the files take more than MaxBytes. When the current day alone is over it, its new lines are dropped (full) and what
// it has is kept, so the files never pass MaxBytes by more than a part of it.
func (d *daily) prune() {
	d.written = 0
	matches, _ := filepath.Glob(filepath.Join(d.dir, d.prefix+"-????-??-??.jsonl"))
	slices.Sort(matches) // the names sort by day
	oldest := ""
	if d.kept.MaxAge > 0 {
		oldest = d.now().UTC().Add(-d.kept.MaxAge).Format(time.DateOnly)
	}
	var total int64
	sizes := map[string]int64{}
	var left []string
	for _, m := range matches {
		day := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), d.prefix+"-"), ".jsonl")
		if day != d.day && (day > d.day || oldest != "" && day < oldest) {
			_ = os.Remove(m)
			continue
		}
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		sizes[m] = info.Size()
		total += info.Size()
		left = append(left, m)
	}
	if d.kept.MaxBytes <= 0 {
		return
	}
	for _, m := range left {
		if total <= d.kept.MaxBytes {
			return
		}
		if m == d.name(d.day) {
			if !d.full && d.kept.Full != nil {
				d.kept.Full(d.day)
			}
			d.full = true
			return
		}
		if os.Remove(m) == nil {
			total -= sizes[m]
		}
	}
}
