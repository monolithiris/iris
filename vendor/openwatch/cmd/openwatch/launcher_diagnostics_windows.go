// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"openwatch/internal/version"
)

const (
	maxDiagnosticLogBytes  = 32 << 20
	maxDiagnosticDumpBytes = 256 << 20
)

type diagnosticBundleOptions struct {
	logsDir          string
	activity         string
	launcherCommit   string
	includeCrashDump bool
	now              time.Time
}

type diagnosticBundleSummary struct {
	files        []string
	includedDump string
	omittedDump  string
}

var (
	openLogsFolder     = launcherOpenFolder
	saveDiagnosticFile = launcherSaveFile
)

// launcherOpenFolder opens dir in Windows Explorer via ShellExecuteW without invoking a shell.
func launcherOpenFolder(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("no logs folder available")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", abs)
	}
	verb, err := syscall.UTF16PtrFromString("explore")
	if err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return err
	}
	proc := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	ret, _, callErr := proc.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 5)
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("could not open logs folder: %w", callErr)
		}
		return fmt.Errorf("could not open logs folder (ShellExecuteW returned %d)", ret)
	}
	return nil
}

// launcherSaveFile opens the Win32 GetSaveFileNameW dialog and returns the selected path, or "" if cancelled.
func launcherSaveFile(owner uintptr, title, label, pattern, defaultName, defaultExt string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	filter := utf16.Encode([]rune(label + "\x00" + pattern + "\x00\x00"))
	title16, _ := syscall.UTF16PtrFromString(title)
	defExt16, _ := syscall.UTF16PtrFromString(defaultExt)
	var path [32768]uint16
	if defaultName != "" {
		encoded := utf16.Encode([]rune(defaultName))
		n := min(len(encoded), len(path)-1)
		copy(path[:n], encoded[:n])
	}
	// OFN_EXPLORER | OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR
	const saveFlags = 0x00080000 | 0x00000002 | 0x00000800 | 0x00000008
	args := launcherOpenDialog{
		owner:      owner,
		filter:     &filter[0],
		title:      title16,
		file:       &path[0],
		fileSize:   uint32(len(path)),
		flags:      saveFlags,
		defaultExt: defExt16,
	}
	args.size = uint32(unsafe.Sizeof(args))
	proc := syscall.NewLazyDLL("comdlg32.dll").NewProc("GetSaveFileNameW")
	result, _, _ := proc.Call(uintptr(unsafe.Pointer(&args)))
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(path[:])
}

func isExcludedDiagnosticFile(name string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	switch base {
	case "", ".", "..", "saved-login.json", "settings.json", "integrity-consent.json", "servers.json", "update-feed.json", "synced-servers.json":
		return true
	}
	return false
}

func isCrashDumpName(name string) (kind string, ok bool) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "-crash-fatal.dmp"):
		return "crash", true
	case strings.HasSuffix(lower, "-hang.dmp"):
		return "hang", true
	default:
		return "", false
	}
}

// findRecentCrashDump looks in logsDir for the newest crash or hang minidump
// modified at or after since (with a small filesystem timestamp margin).
func findRecentCrashDump(logsDir string, since time.Time) (string, string) {
	if logsDir == "" {
		return "", ""
	}
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		return "", ""
	}
	cutoff := since.Add(-2 * time.Second)
	var bestPath, bestKind string
	var bestTime time.Time
	for _, entry := range entries {
		if entry.IsDir() || isExcludedDiagnosticFile(entry.Name()) {
			continue
		}
		kind, ok := isCrashDumpName(entry.Name())
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			continue
		}
		if bestPath == "" || info.ModTime().After(bestTime) {
			bestPath = filepath.Join(logsDir, entry.Name())
			bestKind = kind
			bestTime = info.ModTime()
		}
	}
	return bestPath, bestKind
}

func latestDiagnosticFile(dir string, match func(name string) bool) string {
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var bestPath string
	var bestTime time.Time
	for _, entry := range entries {
		if entry.IsDir() || isExcludedDiagnosticFile(entry.Name()) || !match(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if bestPath == "" || info.ModTime().After(bestTime) {
			bestPath = filepath.Join(dir, entry.Name())
			bestTime = info.ModTime()
		}
	}
	return bestPath
}

// exportDiagnosticBundle creates a .zip archive containing recent launcher and
// DLL logs plus optional opt-in crash minidump. Private launcher files
// (saved-login.json, settings.json, integrity-consent.json) are strictly excluded.
func exportDiagnosticBundle(destZip string, opts diagnosticBundleOptions) (diagnosticBundleSummary, error) {
	var summary diagnosticBundleSummary
	destZip = strings.TrimSpace(destZip)
	if destZip == "" {
		return summary, errors.New("choose a destination file for the diagnostic bundle")
	}
	if opts.now.IsZero() {
		opts.now = time.Now().UTC()
	}
	commit := opts.launcherCommit
	if commit == "" {
		commit = version.Commit
	}
	dir := filepath.Dir(destZip)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return summary, err
	}
	tmp, err := os.CreateTemp(dir, ".openwatch-diag-*.zip")
	if err != nil {
		return summary, err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	addBytes := func(entryName string, data []byte) error {
		if isExcludedDiagnosticFile(entryName) {
			return fmt.Errorf("refusing to include excluded file %q", entryName)
		}
		hdr := &zip.FileHeader{
			Name:     entryName,
			Method:   zip.Deflate,
			Modified: opts.now.UTC(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		summary.files = append(summary.files, entryName)
		return nil
	}
	addFile := func(srcPath, entryName string, maxBytes int64) error {
		if srcPath == "" || isExcludedDiagnosticFile(srcPath) || isExcludedDiagnosticFile(entryName) {
			return nil
		}
		f, err := os.Open(srcPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		hdr := &zip.FileHeader{
			Name:     entryName,
			Method:   zip.Deflate,
			Modified: info.ModTime().UTC(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, io.LimitReader(f, maxBytes)); err != nil {
			return err
		}
		summary.files = append(summary.files, entryName)
		return nil
	}

	if strings.TrimSpace(opts.activity) != "" {
		if err := addBytes("activity.txt", []byte(opts.activity)); err != nil {
			return summary, err
		}
	}
	if opts.logsDir != "" {
		joinLog := filepath.Join(opts.logsDir, "openwatch-join.log")
		if err := addFile(joinLog, "openwatch-join.log", maxDiagnosticLogBytes); err != nil {
			return summary, err
		}
		dllLog := latestDiagnosticFile(opts.logsDir, func(name string) bool {
			lower := strings.ToLower(name)
			return strings.HasPrefix(lower, "dll-game") && strings.HasSuffix(lower, ".log")
		})
		if dllLog != "" {
			if err := addFile(dllLog, filepath.Base(dllLog), maxDiagnosticLogBytes); err != nil {
				return summary, err
			}
		}
		if opts.includeCrashDump {
			dumpFile := latestDiagnosticFile(opts.logsDir, func(name string) bool {
				_, ok := isCrashDumpName(name)
				return ok
			})
			if dumpFile != "" {
				if info, statErr := os.Stat(dumpFile); statErr == nil && info.Mode().IsRegular() {
					if info.Size() > maxDiagnosticDumpBytes {
						summary.omittedDump = fmt.Sprintf("%s (%d bytes exceeds %d-byte limit)", filepath.Base(dumpFile), info.Size(), maxDiagnosticDumpBytes)
					} else {
						if err := addFile(dumpFile, filepath.Base(dumpFile), maxDiagnosticDumpBytes); err != nil {
							return summary, err
						}
						summary.includedDump = filepath.Base(dumpFile)
					}
				}
			}
		}
	}

	var meta strings.Builder
	fmt.Fprintf(&meta, "OpenWatch Launcher Diagnostics\n")
	fmt.Fprintf(&meta, "Exported: %s\n", opts.now.UTC().Format(time.RFC3339))
	fmt.Fprintf(&meta, "Launcher commit: %s\n", commit)
	fmt.Fprintf(&meta, "Platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&meta, "Include crash minidump: %t\n", opts.includeCrashDump)
	if summary.includedDump != "" {
		fmt.Fprintf(&meta, "Included minidump: %s\n", summary.includedDump)
	}
	if summary.omittedDump != "" {
		fmt.Fprintf(&meta, "Omitted oversized minidump: %s\n", summary.omittedDump)
	}
	fmt.Fprintf(&meta, "Excluded private files: saved-login.json, settings.json, integrity-consent.json\n")
	fmt.Fprintf(&meta, "Included artifacts:\n")
	for _, name := range summary.files {
		fmt.Fprintf(&meta, "  - %s\n", name)
	}
	if err := addBytes("summary.txt", []byte(meta.String())); err != nil {
		return summary, err
	}

	if err := zw.Close(); err != nil {
		return summary, err
	}
	if err := tmp.Close(); err != nil {
		return summary, err
	}
	if err := os.Remove(destZip); err != nil && !errors.Is(err, os.ErrNotExist) {
		return summary, err
	}
	if err := os.Rename(tmpPath, destZip); err != nil {
		return summary, err
	}
	cleanupTmp = false
	return summary, nil
}

func (u *launcherUI) resolveLogsDir() string {
	if u.lastLogsDir != "" {
		return u.lastLogsDir
	}
	if game := u.settings().Game; game != "" {
		if in, err := launcherInstallFor(u.base, game); err == nil {
			return in.paths.Logs
		}
	}
	installsDir := filepath.Join(u.base, "installs")
	if entries, err := os.ReadDir(installsDir); err == nil {
		var bestDir string
		var bestTime time.Time
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			candidate := filepath.Join(installsDir, entry.Name(), "logs")
			info, err := os.Stat(candidate)
			if err != nil || !info.IsDir() {
				continue
			}
			if bestDir == "" || info.ModTime().After(bestTime) {
				bestDir = candidate
				bestTime = info.ModTime()
			}
		}
		if bestDir != "" {
			return bestDir
		}
	}
	return filepath.Join(u.base, "logs")
}

func (u *launcherUI) openCurrentLogsFolder() {
	dir := u.resolveLogsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		u.failStatus(fmt.Sprintf("Could not prepare logs folder: %v", err))
		return
	}
	if err := openLogsFolder(dir); err != nil {
		u.failStatus(err.Error())
		return
	}
	u.status = "Opened logs folder."
}

func (u *launcherUI) exportDiagnostics() {
	if u.busy {
		return
	}
	owner := u.hwnd
	logsDir := u.resolveLogsDir()
	activity := u.activity
	includeDump := u.includeCrashDump.Value
	defaultName := fmt.Sprintf("openwatch-diagnostics-%s.zip", time.Now().Format("20060102-150405"))
	u.runTask("export", "Exporting diagnostic bundle…", true, func(log io.Writer) (string, error) {
		dest := saveDiagnosticFile(owner, "Export diagnostic bundle", "ZIP archives", "*.zip", defaultName, "zip")
		if dest == "" {
			return "Diagnostic export cancelled.", nil
		}
		if !strings.HasSuffix(strings.ToLower(dest), ".zip") {
			dest += ".zip"
		}
		summary, err := exportDiagnosticBundle(dest, diagnosticBundleOptions{
			logsDir:          logsDir,
			activity:         activity,
			launcherCommit:   version.Commit,
			includeCrashDump: includeDump,
		})
		if err != nil {
			return "", fmt.Errorf("could not export diagnostic bundle: %w", err)
		}
		return fmt.Sprintf("Exported diagnostic bundle (%d files) to %s.", len(summary.files), filepath.Base(dest)), nil
	})
}
