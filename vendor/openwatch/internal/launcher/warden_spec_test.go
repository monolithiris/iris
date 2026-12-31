// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"encoding/hex"
	"strings"
	"testing"
)

func syntheticWardenSpec() WardenBuildSpec {
	w := WardenBuildSpec{
		SystemTable:   0x1000,
		ListenerTable: 0x1100,
		ListenerSlots: [5]uint32{0x3300, 0x3310, 0x3320, 0x3330, 0x3340},
		HandlerTable:  0x1200,
		HandlerSlots:  [4]uint32{0x3400, 0x3410, 0x3420, 0x3430},
		Receive:       0x3000,
		MessageID:     0x3100,
		WardenBlob:    0x3200,
		Systems:       0x2000,
		SystemsKey:    0x2013,
		SystemsMask:   0x1122334455667788,
		Group:         0x500,
		Blocked:       20820,
	}
	for i := range w.ReceiveCode {
		w.ReceiveCode[i] = byte(0x10 + i)
	}
	for i := range w.MessageIDCode {
		w.MessageIDCode[i] = byte(0x60 + i)
	}
	for i := range w.WardenBlobCode {
		w.WardenBlobCode[i] = byte(0x90 + i)
	}
	return w
}

func TestRequestSerializesWardenBuildAndRejectsPartial(t *testing.T) {
	w := syntheticWardenSpec()
	if !w.Valid() {
		t.Fatal("synthetic WardenBuildSpec should be valid")
	}
	req := Request{
		Log:         `C:\logs\ow.log`,
		Instance:    1,
		WardenBuild: w,
	}
	txt, err := req.Text()
	if err != nil {
		t.Fatalf("Request.Text(): %v", err)
	}
	for _, want := range []string{
		"warden-tables 1000 1100 1200\n",
		"warden-listener-slots 3300,3310,3320,3330,3340\n",
		"warden-handler-slots 3400,3410,3420,3430\n",
		"warden-funcs 3000 3100 3200\n",
		"warden-code " + hex.EncodeToString(w.ReceiveCode[:]) + " " + hex.EncodeToString(w.MessageIDCode[:]) + " " + hex.EncodeToString(w.WardenBlobCode[:]) + "\n",
		"warden-systems 2000 2013 1122334455667788 500 20820\n",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("serialized request missing %q\nfull:\n%s", want, txt)
		}
	}

	// Partial spec must fail closed instead of emitting partial directives.
	bad := req
	bad.WardenBuild.HandlerSlots[2] = 0
	if _, err := bad.Text(); err == nil {
		t.Fatal("partial WardenBuildSpec accepted by Request.Text()")
	}
	badBlocked := req
	badBlocked.WardenBuild.Blocked = 70000
	if _, err := badBlocked.Text(); err == nil {
		t.Fatal("out-of-range blocked message ID accepted by Request.Text()")
	}
}
