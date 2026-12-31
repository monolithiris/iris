// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"net/netip"
	"strings"
	"testing"
)

func TestRequestAllowPortRangeFormattingAndValidation(t *testing.T) {
	addr := netip.MustParseAddr("203.0.113.20")
	req := Request{
		Log:      `C:\openwatch\dll.log`,
		Instance: 1,
		Allow: []Allow{
			{Addr: addr, Port: 5222},
			{Addr: addr, Port: 13729, PortEnd: 13729},
			{Addr: addr, Port: 3850, PortEnd: 4105},
		},
	}
	text, err := req.Text()
	if err != nil {
		t.Fatalf("Text() valid range: %v", err)
	}
	for _, want := range []string{
		"allow 203.0.113.20 5222\n",
		"allow 203.0.113.20 13729\n",
		"allow 203.0.113.20 3850-4105\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}

	for _, bad := range []Allow{
		{Addr: addr, Port: 0, PortEnd: 4000},
		{Addr: addr, Port: 4000, PortEnd: 3999},
		{Addr: addr, Port: 4000, PortEnd: 65536},
		{Addr: addr, Port: 4000, PortEnd: -1},
	} {
		r := Request{Log: `C:\openwatch\dll.log`, Instance: 1, Allow: []Allow{bad}}
		if _, err := r.Text(); err == nil {
			t.Errorf("expected error for invalid Allow %+v", bad)
		}
	}
}
