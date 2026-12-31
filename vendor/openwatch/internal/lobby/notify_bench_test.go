// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/services"
)

func BenchmarkPushProfileOffline(b *testing.B) {
	s := &Server{Social: services.NewSocial(nil, nil, nil, nil), sessions: make(map[*Session]bool)}
	for range 256 {
		s.sessions[&Session{}] = true
	}
	account := &accounts.Account{ID: 1}
	b.ReportAllocs()
	for b.Loop() {
		s.PushProfile(account, nil)
	}
}
