// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"bytes"
	"testing"

	"openwatch/internal/jamcodec"
)

func TestPresenceActivityUsesNativeLocalizationKey(t *testing.T) {
	p := Presence{AccountLo: 42, Status: StatusOnline, Activity: PresencePracticeRange}
	fields := jamcodec.ListAt(p.Records()[1].(Message), "+0x20")
	key := []byte{0x08, 0xce, 0x84, 0x01, 0x10, 0x02, 0x18, 0x08, 0x20, 0x00}
	// Variant.message_value holds RichPresenceLocalizationKey: fixed32 program ("Pro"),
	// fixed32 stream ("owp3") and the varint localization id for Practice Range.
	want := []byte{0x3a, 0x0c, 0x0d, 0x6f, 0x72, 0x50, 0x00, 0x15, 0x33, 0x70, 0x77, 0x6f, 0x18, 0x04}
	var got []byte
	for _, v := range fields {
		f := v.(Message)
		if b, _ := f["+0x8"].([]byte); bytes.Equal(b, key) {
			got, _ = f["+0x30"].([]byte)
		}
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("encoded activity = %x, want %x", got, want)
	}
	p.Status = StatusOffline
	for _, v := range jamcodec.ListAt(p.Records()[1].(Message), "+0x20") {
		if bytes.Equal(v.(Message)["+0x8"].([]byte), key) {
			t.Fatal("offline presence disclosed activity")
		}
	}
}
