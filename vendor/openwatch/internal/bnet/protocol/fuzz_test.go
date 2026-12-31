// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import "testing"

func FuzzDecodeFrame(f *testing.F) {
	f.Add([]byte{})
	f.Add(RequestFrame(1, 2, 3, []byte{1, 2, 3}))
	f.Add([]byte{0xff, 0xff, 1, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		h, body, err := DecodeFrame(data)
		if err == nil && len(body) > len(data) {
			t.Fatalf("body %d bytes from %d", len(body), len(data))
		}
		_ = h
		_, _ = DecodeConnectRequest(data)
		_ = CheckLogonRequest(data)
		_ = CheckProcessTaskRequest(data)
	})
}
