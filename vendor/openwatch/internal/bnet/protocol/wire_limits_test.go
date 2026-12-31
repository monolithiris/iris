// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import "testing"

func TestSkipGroupRespectsTightDepthLimit(t *testing.T) {
	if maxGroupDepth > 64 {
		t.Fatalf("maxGroupDepth = %d, want <= 64", maxGroupDepth)
	}
	var payload []byte
	for i := 0; i < maxGroupDepth+2; i++ {
		payload = appendVarint(payload, (99<<3)|wireStartGroup)
	}
	for i := 0; i < maxGroupDepth+2; i++ {
		payload = appendVarint(payload, (99<<3)|wireEndGroup)
	}
	if err := CheckLogonRequest(payload); err == nil {
		t.Fatal("expected deeply nested protobuf groups to be rejected")
	}
}
