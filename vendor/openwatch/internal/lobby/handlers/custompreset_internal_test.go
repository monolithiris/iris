// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"testing"

	"openwatch/internal/accounts"
)

func TestLastCustomCountsReplacementAndRules(t *testing.T) {
	chunk := make([]byte, maxStoredPresetBytes)
	p := &accounts.Profile{LastCustom: chunk}
	for i := 1; i < maxProfilePresetsBytes/maxStoredPresetBytes; i++ {
		p.CustomPresets = append(p.CustomPresets, accounts.CustomPreset{Data: chunk})
	}
	if !fitsLastCustom(p, chunk, nil) {
		t.Fatal("same-size replacement refused at limit")
	}
	p.LastCustom = chunk[:1]
	if !fitsLastCustom(p, chunk[:len(chunk)-1], [][]byte{{1}}) {
		t.Fatal("exact fit refused")
	}
	p.SettingsCodes = append(p.SettingsCodes, accounts.SettingsCode{Data: []byte{1}})
	if fitsLastCustom(p, chunk[:len(chunk)-1], [][]byte{{1}}) {
		t.Fatal("aggregate limit ignored")
	}
	if fitsLastCustom(&accounts.Profile{}, chunk, [][]byte{{1}}) {
		t.Fatal("single upload limit ignored")
	}
}

func TestProfileCustomBytesCountsPreparedWorkshopPayloads(t *testing.T) {
	p := &accounts.Profile{
		LastCustom: make([]byte, 100),
		LastCustomWorkshop: &accounts.SavedWorkshop{
			Prepared: make([]byte, 4096),
		},
		CustomPresets: []accounts.CustomPreset{
			{Data: make([]byte, 50), Workshop: &accounts.SavedWorkshop{Prepared: make([]byte, 2048)}},
		},
		SettingsCodes: []accounts.SettingsCode{
			{Data: make([]byte, 25), Workshop: &accounts.SavedWorkshop{Prepared: make([]byte, 1024)}},
		},
	}
	want := 100 + 4096 + 50 + 2048 + 25 + 1024
	if got := profileCustomBytes(p); got != want {
		t.Fatalf("profileCustomBytes = %d, want %d (must include SavedWorkshop.Prepared)", got, want)
	}
}
