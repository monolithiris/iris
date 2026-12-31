// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func pbVarint(num uint64, val uint64) []byte {
	var out []byte
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], (num<<3)|0)
	out = append(out, tmp[:n]...)
	n = binary.PutUvarint(tmp[:], val)
	out = append(out, tmp[:n]...)
	return out
}

func pbBytes(num uint64, data []byte) []byte {
	var out []byte
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], (num<<3)|2)
	out = append(out, tmp[:n]...)
	n = binary.PutUvarint(tmp[:], uint64(len(data)))
	out = append(out, tmp[:n]...)
	out = append(out, data...)
	return out
}

func pbFixed64(num uint64, val uint64) []byte {
	var out []byte
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], (num<<3)|1)
	out = append(out, tmp[:n]...)
	out = binary.LittleEndian.AppendUint64(out, val)
	return out
}

func TestDecodeHeaderStatusAndResponseFrameStatus(t *testing.T) {
	body := []byte{0x08, 0x01}
	frame := ResponseFrameStatus(77, 12, body)
	h, status, gotBody, err := DecodeHeaderStatus(frame)
	if err != nil {
		t.Fatalf("DecodeHeaderStatus: %v", err)
	}
	if h.ServiceID != ResponseServiceID || h.Token != 77 || status != 12 || !bytes.Equal(gotBody, body) {
		t.Fatalf("got h=%+v status=%d body=%x", h, status, gotBody)
	}
	if _, _, _, err := DecodeHeaderStatus([]byte{0x00}); err == nil {
		t.Fatal("expected short frame error")
	}
	if _, _, _, err := DecodeHeaderStatus([]byte{0x00, 0x0A, 0x08, 0x01}); err == nil {
		t.Fatal("expected truncated header error")
	}
}

func TestSanitizeLogonRequestStrictAllowlist(t *testing.T) {
	var body []byte
	// Allowed benign fields: 1, 2, 3, 5, 6, 7, 10
	body = append(body, pbBytes(LogonRequestProgram, []byte("Pro"))...)
	body = append(body, pbBytes(LogonRequestPlatform, []byte("Wn64"))...)
	body = append(body, pbBytes(LogonRequestLocale, []byte("enUS"))...)
	body = append(body, pbBytes(LogonRequestVersion, []byte("1.74"))...)
	body = append(body, pbVarint(LogonRequestApplicationVersion, 98841)...)
	body = append(body, pbVarint(LogonRequestPublicComputer, 1)...)
	body = append(body, pbVarint(LogonRequestAllowLogonQueueNotifications, 1)...)
	// Sensitive & unknown fields that MUST be stripped: 4, 8, 12, 14, 15, 16, 99
	body = append(body, pbBytes(LogonRequestEmail, []byte("player@example.invalid"))...)
	body = append(body, pbBytes(8, []byte("SSO-SECRET-TOKEN"))...)
	body = append(body, pbBytes(12, []byte("WEB-CRED-SECRET"))...)
	body = append(body, pbBytes(14, []byte("SecretUserAgent/9.9"))...)
	body = append(body, pbBytes(15, []byte("DEVICE-ID-SECRET"))...)
	body = append(body, pbBytes(16, []byte("+15550001111"))...)
	body = append(body, pbBytes(99, []byte("UNKNOWN-FIELD-DATA"))...)

	clean, err := SanitizeLogonRequest(body)
	if err != nil {
		t.Fatalf("SanitizeLogonRequest: %v", err)
	}
	for _, kept := range []string{"Pro", "Wn64", "enUS", "1.74"} {
		if !bytes.Contains(clean, []byte(kept)) {
			t.Errorf("allowed field %q was stripped", kept)
		}
	}
	for _, forbidden := range []string{
		"player@example.invalid",
		"SSO-SECRET-TOKEN",
		"WEB-CRED-SECRET",
		"SecretUserAgent/9.9",
		"DEVICE-ID-SECRET",
		"+15550001111",
		"UNKNOWN-FIELD-DATA",
	} {
		if bytes.Contains(clean, []byte(forbidden)) {
			t.Fatalf("sensitive/unknown field %q leaked through SanitizeLogonRequest", forbidden)
		}
	}
}

func TestSanitizeConnectResponseEnforcesBindlessAndServerID(t *testing.T) {
	// Missing server_id label/epoch must fail.
	incompleteServerID := pbBytes(ConnectResponseServerID, pbVarint(ProcessIDLabel, 1))
	if _, err := SanitizeConnectResponse(incompleteServerID); err == nil {
		t.Fatal("expected missing server_id.epoch to be rejected")
	}

	// Explicit use_bindless_rpc = false (bound-RPC downgrade) must be rejected.
	downgrade := (&ConnectResponse{ServerEpoch: 5, ServerTime: 100, UseBindlessRPC: false}).Marshal()
	downgrade = append(downgrade, pbVarint(ConnectResponseUseBindlessRPC, 0)...)
	if _, err := SanitizeConnectResponse(downgrade); err == nil {
		t.Fatal("expected use_bindless_rpc=false downgrade to be rejected")
	}

	// Even when use_bindless_rpc is omitted and BindResponse + content handles + ciid are present,
	// SanitizeConnectResponse must force use_bindless_rpc=true and omit BindResponse and all stripped fields.
	var raw []byte
	raw = append(raw, pbBytes(ConnectResponseServerID, append(pbVarint(ProcessIDLabel, 1), pbVarint(ProcessIDEpoch, 2)...))...)
	raw = append(raw, pbBytes(ConnectResponseClientID, append(pbVarint(ProcessIDLabel, 3), pbVarint(ProcessIDEpoch, 4)...))...)
	raw = append(raw, pbVarint(ConnectResponseBindResult, 0)...)
	raw = append(raw, pbBytes(ConnectResponseBindResponse, pbVarint(BindResponseImportedServiceID, 1))...)
	raw = append(raw, pbBytes(ConnectResponseContentHandleArray, []byte("HANDLE-A"))...)
	raw = append(raw, pbVarint(ConnectResponseServerTime, 123456)...)
	raw = append(raw, pbBytes(ConnectResponseBinaryContentHandleArray, []byte("HANDLE-B"))...)
	raw = append(raw, pbBytes(ConnectResponseCiid, []byte("CIID-SECRET"))...)
	raw = append(raw, pbBytes(42, []byte("UNKNOWN-BLOB"))...)

	clean, err := SanitizeConnectResponse(raw)
	if err != nil {
		t.Fatalf("SanitizeConnectResponse valid: %v", err)
	}
	for _, stripped := range []string{"HANDLE-A", "HANDLE-B", "CIID-SECRET", "UNKNOWN-BLOB"} {
		if bytes.Contains(clean, []byte(stripped)) {
			t.Fatalf("ConnectResponse leaked stripped value %q", stripped)
		}
	}
	var gotBindless, gotBindResp bool
	fields(clean, func(f *field) {
		if f.number == ConnectResponseUseBindlessRPC && f.wire == wireVarint && f.value == 1 {
			gotBindless = true
		}
		if f.number == ConnectResponseBindResponse {
			gotBindResp = true
		}
	})
	if !gotBindless {
		t.Fatal("SanitizeConnectResponse did not force use_bindless_rpc=true")
	}
	if gotBindResp {
		t.Fatal("SanitizeConnectResponse did not strip BindResponse")
	}
}

func TestReadStrictReferralRejectsMalformedAttributes(t *testing.T) {
	var keys [4][64]byte
	for i := range keys {
		for j := range keys[i] {
			keys[i][j] = byte(i*64 + j + 1)
		}
	}
	valid := Referral(keys, 0x123456789ABCDEF0, "198.51.100.10:13724")
	gotKeys, gotCID, gotHost, err := ReadStrictReferral(valid)
	if err != nil || gotKeys != keys || gotCID != 0x123456789ABCDEF0 || gotHost != "198.51.100.10:13724" {
		t.Fatalf("ReadStrictReferral valid: cid=%x host=%q err=%v", gotCID, gotHost, err)
	}

	makeAttr := func(name string, val []byte) []byte {
		return pbBytes(ProcessTaskResponseResult, append(pbBytes(AttributeName, []byte(name)), pbBytes(AttributeValue, val)...))
	}

	// Extra attribute must fail.
	extra := append(append([]byte(nil), valid...), makeAttr("extra", pbBytes(VariantStringValue, []byte("x")))...)
	if _, _, _, err := ReadStrictReferral(extra); err == nil {
		t.Fatal("expected extra attribute to be rejected")
	}

	// Duplicate attribute must fail.
	dup := append(append([]byte(nil), valid...), makeAttr("hostv4", pbBytes(VariantStringValue, []byte("198.51.100.10:13724")))...)
	if _, _, _, err := ReadStrictReferral(dup); err == nil {
		t.Fatal("expected duplicate attribute to be rejected")
	}

	// cid == 0 must fail.
	zeroCID := Referral(keys, 0, "198.51.100.10:13724")
	if _, _, _, err := ReadStrictReferral(zeroCID); err == nil {
		t.Fatal("expected cid==0 to be rejected")
	}

	// NUL byte in hostv4 must fail.
	nulHost := Referral(keys, 1, "198.51.100.10:13724\x00evil")
	if _, _, _, err := ReadStrictReferral(nulHost); err == nil {
		t.Fatal("expected NUL in hostv4 to be rejected")
	}

	// 63-byte key must fail.
	var shortKeyBody []byte
	shortKeyBody = append(shortKeyBody, makeAttr("response_type", pbBytes(VariantStringValue, []byte("ReferralInfo")))...)
	shortKeyBody = append(shortKeyBody, makeAttr("k0", pbBytes(VariantBlobValue, bytes.Repeat([]byte{1}, 63)))...)
	shortKeyBody = append(shortKeyBody, makeAttr("k1", pbBytes(VariantBlobValue, keys[1][:]))...)
	shortKeyBody = append(shortKeyBody, makeAttr("k2", pbBytes(VariantBlobValue, keys[2][:]))...)
	shortKeyBody = append(shortKeyBody, makeAttr("k3", pbBytes(VariantBlobValue, keys[3][:]))...)
	shortKeyBody = append(shortKeyBody, makeAttr("cid", pbVarint(VariantUintValue, 42))...)
	shortKeyBody = append(shortKeyBody, makeAttr("hostv4", pbBytes(VariantStringValue, []byte("198.51.100.10:13724")))...)
	if _, _, _, err := ReadStrictReferral(shortKeyBody); err == nil {
		t.Fatal("expected 63-byte referral key to be rejected")
	}
}

func TestSanitizeDisconnectNotificationAndLogonQueueUpdate(t *testing.T) {
	dc := DisconnectNotification(42, "server restart")
	if clean, err := SanitizeDisconnectNotification(dc); err != nil || !bytes.Contains(clean, []byte("server restart")) {
		t.Fatalf("valid DisconnectNotification failed: %v", err)
	}
	if _, err := SanitizeDisconnectNotification(pbBytes(DisconnectNotificationReason, []byte("no code"))); err == nil {
		t.Fatal("expected missing error_code to be rejected")
	}
	if _, err := SanitizeDisconnectNotification(DisconnectNotification(1, "bad\x00nul")); err == nil {
		t.Fatal("expected NUL in disconnect reason to be rejected")
	}
	if _, err := SanitizeDisconnectNotification(append(dc, pbVarint(99, 1)...)); err == nil {
		t.Fatal("expected unknown field in DisconnectNotification to be rejected")
	}

	qu := LogonQueueUpdate(5, 123456789, 10)
	if clean, err := SanitizeLogonQueueUpdate(qu); err != nil || len(clean) == 0 {
		t.Fatalf("valid LogonQueueUpdate failed: %v", err)
	}
	if _, err := SanitizeLogonQueueUpdate(pbVarint(LogonQueueUpdateRequestEstimatedTime, 100)); err == nil {
		t.Fatal("expected missing queue position to be rejected")
	}
	if _, err := SanitizeLogonQueueUpdate(append(qu, pbVarint(99, 1)...)); err == nil {
		t.Fatal("expected unknown field in LogonQueueUpdate to be rejected")
	}
}

func TestSanitizeLogonResultBlocksVerificationCodesAndField11(t *testing.T) {
	base := (&LogonResult{
		AccountID:     EntityID{High: 1, Low: 2},
		GameAccountID: EntityID{High: 3, Low: 4},
		Email:         "player@localhost",
		Region:        1,
		BattleTag:     "Alpha#1234",
		GeoipCountry:  "US",
		SessionKey:    bytes.Repeat([]byte{0x33}, 64),
	}).Marshal()

	clean, err := SanitizeLogonResult(base)
	if err != nil {
		t.Fatalf("valid LogonResult failed: %v", err)
	}
	if code, r, err := ReadLogonResult(clean); err != nil || code != 0 || r.BattleTag != "Alpha#1234" {
		t.Fatalf("ReadLogonResult(clean): code=%d r=%+v err=%v", code, r, err)
	}

	// Field 11 (client_id) must be rejected.
	withField11 := append(append([]byte(nil), base...), pbBytes(11, []byte("evil-client-id"))...)
	if _, err := SanitizeLogonResult(withField11); err == nil {
		t.Fatal("expected field 11 (client_id) in LogonResult to be rejected")
	}

	// Packed available_region (field 5 as wireBytes) must be accepted and decoded cleanly.
	var packed []byte
	packed = append(packed, pbVarint(LogonResultErrorCode, 0)...)
	packed = append(packed, pbBytes(LogonResultAccountID, append(pbFixed64(EntityIDHigh, 1), pbFixed64(EntityIDLow, 2)...))...)
	packed = append(packed, pbBytes(LogonResultGameAccountID, append(pbFixed64(EntityIDHigh, 3), pbFixed64(EntityIDLow, 4)...))...)
	packed = append(packed, pbBytes(LogonResultAvailableRegion, []byte{1, 2})...)
	packed = append(packed, pbVarint(LogonResultConnectedRegion, 1)...)
	packed = append(packed, pbBytes(LogonResultBattleTag, []byte("Alpha#1234"))...)
	packed = append(packed, pbBytes(LogonResultSessionKey, bytes.Repeat([]byte{0x44}, 64))...)
	if _, err := SanitizeLogonResult(packed); err != nil {
		t.Fatalf("packed available_region rejected: %v", err)
	}

	// Retail web/authenticator verification flow codes MUST be blocked.
	for _, blocked := range []uint32{18021, 18022, 40014} {
		if _, err := SanitizeLogonResult(LogonRefusal(blocked)); err == nil {
			t.Fatalf("expected verification flow error code %d to be blocked", blocked)
		}
	}

	// Standard refusal (e.g. banned) must return a stripped LogonRefusal without extra payloads.
	refusalWithJunk := append(LogonRefusal(ErrorAccountBanned), pbBytes(LogonResultBattleTag, []byte("ShouldNotPass"))...)
	refClean, err := SanitizeLogonResult(refusalWithJunk)
	if err != nil {
		t.Fatalf("standard refusal failed: %v", err)
	}
	if bytes.Contains(refClean, []byte("ShouldNotPass")) {
		t.Fatal("refusal leaked extra fields")
	}
	if code, _, err := ReadLogonResult(refClean); err != nil || code != ErrorAccountBanned {
		t.Fatalf("refusal code=%d err=%v", code, err)
	}
}
