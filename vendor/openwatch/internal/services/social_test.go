// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/services"
)

func BenchmarkFriendsOfEmptyList(b *testing.B) {
	dir := b.TempDir()
	registry, err := accounts.NewRegistry(dir, filepath.Join(dir, "template"), nil)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 1000 {
		path := filepath.Join(dir, fmt.Sprintf("Player%04d.json", i))
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	social := services.NewSocial(registry, nil, nil, nil)
	me := &accounts.Account{Profile: accounts.Default()}
	registry.AllSaved()
	b.ReportAllocs()
	for b.Loop() {
		friends, err := social.FriendsOf(me)
		if err != nil || len(friends) != 0 {
			b.Fatalf("friends = %v, error = %v, want none", friends, err)
		}
	}
}
