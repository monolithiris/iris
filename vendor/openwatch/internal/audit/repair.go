// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package audit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// tempMark follows the log's name in the name of the file a repair writes beside it.
const tempMark = ".repair-"

// Repair mends a log whose last line is half written, as a crash in the middle of an append leaves it. It writes the
// mended log, which is the sound lines and then an entry by actor with the act "repair" and the field bytes_cut, to
// a temporary file beside the log, syncs it and renames it over the log. A crash at any step leaves the old log or the
// mended one, and the next Repair removes the temporary file it finds. Repair refuses a log with any other fault, a
// sound one (ErrNothingToRepair) and one that another Open holds (ErrBusy). Where the system cannot rename over an open
// file (Windows), Repair lets go of the log just before the rename and renames only if the log is still the file it
// verified, of the same size and time; otherwise it fails and leaves the log as it was.
func Repair(path, actor string) (Entry, error) { return repair(path, actor) }

func repair(path, actor string, opts ...Option) (Entry, error) {
	m, err := startMending(path, actor, opts)
	if err != nil {
		return Entry{}, err
	}
	return m.finish()
}

// mending is a repair under way. Each of its steps leaves what a crash after it would leave; abandon stands for the
// crash.
type mending struct {
	path, actor string
	log         *Log        // the log as far as it is sound, to build the record from
	file        *os.File    // the log, held
	before      os.FileInfo // the log as it was verified
	st          state
	tmp         *os.File
	tmpName     string
	entry       Entry
	clock       time.Time
}

// startMending holds the log, checks that its only fault is a half-written last line, and removes the leftovers of
// earlier repairs.
func startMending(path, actor string, opts []Option) (*mending, error) {
	if err := check(actor, repairAct, nil); err != nil {
		return nil, err
	}
	l, err := newLog(opts)
	if err != nil {
		return nil, err
	}
	f, err := openLocked(path, true)
	if err != nil {
		return nil, err
	}
	m := &mending{path: path, actor: actor, file: f, log: l}
	st, err := verifyStream(f, nil)
	if err = mendable(err); err == nil {
		m.before, err = f.Stat()
	}
	if err != nil {
		m.abandon()
		return nil, err
	}
	m.st = st
	m.log.seq, m.log.hash, m.log.last = st.seq, st.hash, st.last
	m.sweep()
	return m, nil
}

// mendable turns the result of verifying a log into nil if its only fault is the one Repair mends, and into the reason
// Repair refuses it otherwise.
func mendable(err error) error {
	switch {
	case err == nil:
		return ErrNothingToRepair
	case errors.Is(err, ErrHalfWritten):
		return nil
	}
	return fmt.Errorf("audit: repair refused: %w", err)
}

// sweep removes the temporary files that a repair which crashed left beside the log.
func (m *mending) sweep() {
	dir, prefix := filepath.Dir(m.path), filepath.Base(m.path)+tempMark
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func (m *mending) createTemp() error {
	tmp, err := os.CreateTemp(filepath.Dir(m.path), filepath.Base(m.path)+tempMark+"*")
	if err != nil {
		return err
	}
	m.tmp, m.tmpName = tmp, tmp.Name()
	return nil
}

// copyPrefix copies the first n bytes of the log, which end at a line, into the temporary file.
func (m *mending) copyPrefix(n int64) error {
	_, err := io.Copy(m.tmp, io.NewSectionReader(m.file, 0, n))
	return err
}

// addRecord appends the record of the repair to the temporary file.
func (m *mending) addRecord() error {
	e, line, clock, err := m.log.next(m.actor, repairAct, map[string]string{"bytes_cut": strconv.Itoa(m.st.partial)})
	if err != nil {
		return err
	}
	if _, err := m.tmp.Write(line); err != nil {
		return err
	}
	m.entry, m.clock = e, clock
	return nil
}

// seal makes the temporary file durable and closes it.
func (m *mending) seal() error {
	if err := m.tmp.Sync(); err != nil {
		return err
	}
	err := m.tmp.Close()
	m.tmp = nil
	return err
}

// release lets go of the log where the system cannot replace a file that is open.
func (m *mending) release() {
	if releaseBeforeReplace {
		_ = m.file.Close()
		m.file = nil
	}
}

// replace renames the temporary file over the log, if the log is still the file that was verified.
func (m *mending) replace() error {
	now, err := os.Stat(m.path)
	if err != nil {
		return err
	}
	if !os.SameFile(m.before, now) || now.Size() != m.before.Size() || !now.ModTime().Equal(m.before.ModTime()) {
		return errors.New("audit: the log changed while it was being repaired")
	}
	if err := os.Rename(m.tmpName, m.path); err != nil {
		return err
	}
	m.tmpName = ""
	return syncDir(filepath.Dir(m.path))
}

// abandon closes what the repair holds and leaves every file as it is: what a crash leaves.
func (m *mending) abandon() {
	if m.tmp != nil {
		_ = m.tmp.Close()
		m.tmp = nil
	}
	if m.file != nil {
		_ = m.file.Close()
		m.file = nil
	}
}

// steps are the steps after startMending, in order.
func (m *mending) steps() []func() error {
	return []func() error{
		m.createTemp,
		func() error { return m.copyPrefix(m.st.size) },
		m.addRecord,
		m.seal,
		func() error { m.release(); return nil },
		m.replace,
	}
}

// finish runs the steps; a failure removes the temporary file.
func (m *mending) finish() (Entry, error) {
	for _, step := range m.steps() {
		if err := step(); err != nil {
			m.abandon()
			if m.tmpName != "" {
				_ = os.Remove(m.tmpName)
			}
			return Entry{}, err
		}
	}
	m.abandon()
	if m.log.onBehind != nil && !m.entry.Time.Equal(m.clock) {
		m.log.onBehind(m.clock, m.entry.Time)
	}
	return m.entry, nil
}
