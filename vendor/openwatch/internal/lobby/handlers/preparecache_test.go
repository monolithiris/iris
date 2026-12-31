// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/lobby/matchmaker"
)

// Catches (PR #382 review): a preset's Save prepared its Workshop text again on every Save when the result was too large for the
// profile (accounts.MaxSavedWorkshopBytes) or the prepare failed, under the lobby's lock.
func TestAPresetSavePreparesItsWorkshopOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		data json.RawMessage
		err  error
	}{
		{"too large for the profile", strings.Replace(nativeExport, "Prueba", "Grande", 1),
			json.RawMessage(`"` + string(bytes.Repeat([]byte("x"), accounts.MaxSavedWorkshopBytes+1)) + `"`), nil},
		{"failed", strings.Replace(nativeExport, "Prueba", "Falla", 1), nil, errors.New("cannot prepare")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{})
			var prepared atomic.Int32
			f.h.Server.PrepareWorkshop = func(json.RawMessage, string) (json.RawMessage, error) {
				prepared.Add(1)
				return tc.data, tc.err
			}
			a := f.login("Alpha")
			createRoom(a, "Presets")
			a.Flush()
			for range 3 {
				sendNativeUpload(f, a, 0, tc.text) // kind 0: a preset's Save
				a.Flush()
			}
			if got := prepared.Load(); got != 1 {
				t.Fatalf("three Saves of one preset prepared its Workshop %d times, want 1", got)
			}
		})
	}
}
