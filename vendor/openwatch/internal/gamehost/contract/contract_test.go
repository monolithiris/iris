// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contract_test

import (
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/gamehost/contract"
	"openwatch/internal/gamehost/fake"
)

var where = gamehost.HostInfo{Host: "127.0.0.1", Port: 3730}

func TestFakeHost(t *testing.T) {
	contract.Run(t, func(t *testing.T) (gamehost.GameHost, contract.Driver) {
		h := fake.New(where)
		return h, h
	})
}
