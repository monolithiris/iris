// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"gioui.org/app"

	"openwatch/internal/selfupdate"
	"openwatch/internal/version"
)

// The launcher in a release's zip, and the argument the updated one is started with, which skips reinstalling the same
// target version: a release that reports the wrong version then updates once and does not loop forever.
const (
	launcherPackFolder = "windows-gui"
	launcherProgram    = "OpenWatchLauncher.exe"
	launcherUpdated    = "--updated"
	feedSyncInterval   = 60 * time.Second
)

// checkForUpdate asks once, beside the window, for a newer release and updated server list.
func (u *launcherUI) checkForUpdate() {
	u.syncFeed(true, false)
}

// pollFeedLoop periodically checks the signed feed while the launcher stays open across all tabs.
func (u *launcherUI) pollFeedLoop(ctx context.Context) {
	ticker := time.NewTicker(feedSyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			u.post(func() {
				if u.windowMode == app.Minimized || u.feedSyncing {
					return
				}
				if time.Since(u.lastFeedSync) >= feedSyncInterval {
					u.syncFeed(true, false)
				}
			})
		}
	}
}

// syncFeed polls the signed remote feed for server-list updates and (when allowUpdate is true) newer launcher releases.
func (u *launcherUI) syncFeed(allowUpdate, showStatus bool) {
	if !selfupdate.Configured() || u.feedSyncing {
		return
	}
	if showStatus {
		u.failedUpdateSHA = ""
	}
	u.feedSyncing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := selfupdate.SyncFrom(ctx, version.Release, u.base)
		u.post(func() {
			u.feedSyncing = false
			u.lastFeedSync = time.Now()
			if err != nil {
				if showStatus {
					u.status = "Could not reach the update feed: " + err.Error() + "."
				}
				return
			}
			if res == nil {
				return
			}
			if allowUpdate {
				switch {
				case res.Release == nil:
					u.update = nil
				case u.skipUpdateVersion != "" && res.Release.Version == u.skipUpdateVersion:
					u.update = nil
				case u.failedUpdateSHA != "" && res.Release.SHA256 == u.failedUpdateSHA:
					// Skip automatic retry of the exact same failed package until manual Refresh or a new package arrives.
				default:
					u.update = res.Release
				}
			}
			if res.MinServerVersion != "" {
				u.minServerVersion = res.MinServerVersion
			}
			if res.HasServers {
				added, updated, removed := u.applySyncedServers(res.Servers, res.ClearServers)
				if added > 0 || updated > 0 || removed > 0 {
					u.appendActivity(fmt.Sprintf("[feed] Synced server list (%d added, %d updated, %d retired).\n", added, updated, removed))
				}
			}
		})
	}()
}

// updateWhenIdle installs a found update and starts the new launcher, once nothing of the player's would be lost: not while
// they are signed in, in a game, reviewing consent, editing server or settings forms, or typing a password.
func (u *launcherUI) updateWhenIdle() {
	r := u.update
	if r == nil || u.busy || u.gameRunning || u.session != nil || u.authModalOpen || u.noIntegrityOpen || u.consentOpen ||
		u.registering || u.addingServer || u.editingServer != nil || u.hasUnsavedSettings() || u.password.Text() != "" {
		return
	}
	u.installUpdate(*r)
}

// applyPendingUpdateNow closes an idle sign-in session (when not in a game or modal) and installs the pending update.
func (u *launcherUI) applyPendingUpdateNow() {
	r := u.update
	if r == nil || u.busy || u.gameRunning || u.authModalOpen || u.noIntegrityOpen || u.consentOpen ||
		u.addingServer || u.editingServer != nil || u.hasUnsavedSettings() {
		return
	}
	if u.session != nil {
		u.signOutSession()
	}
	u.installUpdate(*r)
}

func (u *launcherUI) installUpdate(r selfupdate.Release) {
	u.update = nil
	dir := filepath.Dir(u.self)
	u.runTask("update", "Updating the launcher to "+r.Version+"…", false, func(io.Writer) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		shown := -1
		err := selfupdate.Install(ctx, r, launcherPackFolder, dir, func(share float64) {
			if percent := int(100 * share); percent != shown {
				shown = percent
				u.post(func() {
					u.showProgress, u.progress = true, float32(share)
					u.status = fmt.Sprintf("Updating the launcher to %s · %d%%", r.Version, percent)
				})
			}
		})
		if err != nil {
			u.post(func() { u.failedUpdateSHA = r.SHA256 })
			return "", fmt.Errorf("the launcher was not updated: %w; you can play with this version", err)
		}
		if err := u.restart(filepath.Join(dir, launcherProgram), r.Version); err != nil {
			u.post(func() { u.failedUpdateSHA = r.SHA256 })
			return "", fmt.Errorf("the launcher is updated to %s: close it and open it again (%w)", r.Version, err)
		}
		return "", nil
	})
}

// startUpdated starts the updated launcher at path, recording targetVersion so a mis-versioned zip cannot loop.
func startUpdated(path, targetVersion string) error {
	arg := launcherUpdated
	if targetVersion != "" {
		arg = launcherUpdated + "=" + targetVersion
	}
	cmd := exec.Command(path, arg)
	cmd.Dir = filepath.Dir(path)
	return cmd.Start()
}
