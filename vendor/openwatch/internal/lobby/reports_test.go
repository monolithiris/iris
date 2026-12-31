// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math/bits"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"openwatch/internal/jamcodec"
)

func encrypt38201ForTest(seed uint32, typ, sub byte, payload []byte) []byte {
	buf := make([]byte, 10+len(payload))
	binary.LittleEndian.PutUint32(buf[0:4], seed)
	buf[4] = typ
	buf[5] = sub
	binary.LittleEndian.PutUint32(buf[6:10], uint32(len(payload)))
	copy(buf[10:], payload)

	state := seed
	for off := 4; off+4 <= len(buf); off += 4 {
		state = bits.RotateLeft32(state, 1)
		pt := binary.LittleEndian.Uint32(buf[off : off+4])
		ct := pt ^ state
		binary.LittleEndian.PutUint32(buf[off:off+4], ct)
		state ^= bits.RotateLeft32(ct, 5)
	}
	return buf
}

func encodeUTF16LENul(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, (len(units)+1)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], u)
	}
	return out
}

func asBytesAny(b []byte) []any {
	out := make([]any, len(b))
	for i, v := range b {
		out[i] = uint64(v)
	}
	return out
}

func makeModulePayloadForTest() []byte {
	var b bytes.Buffer
	b.WriteByte(2)  // sectionsCount
	b.WriteByte(14) // majorLinker
	b.WriteByte(30) // minorLinker
	_ = binary.Write(&b, binary.LittleEndian, uint16(0x8664))
	_ = binary.Write(&b, binary.LittleEndian, uint16(0x0011))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x65001234))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x00020000))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x11223344))
	_ = binary.Write(&b, binary.LittleEndian, uint64(0xCAFEBABE12345678))
	entry := make([]byte, 32)
	for i := range entry {
		entry[i] = byte(i + 1)
	}
	b.Write(entry)

	dll := encodeUTF16LENul(`C:\Example\bin\sample.dll`)
	pdb := append([]byte(`C:\Example\sym\sample.pdb`), 0)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(dll)))
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pdb)))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0)) // reserved
	b.WriteByte(1)                                       // pdbCheckStatus

	var s1, s2 [8]byte
	copy(s1[:], ".text")
	copy(s2[:], ".rdata")
	b.Write(s1[:])
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x1200))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x60000020))
	b.Write(s2[:])
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x0800))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0x40000040))

	b.Write(dll)
	b.Write(pdb)
	b.Write(make([]byte, 7)) // odd-length zero pad matching trailing unmasked bytes
	return b.Bytes()
}

func TestReportNameAndIntegrityIDs(t *testing.T) {
	name, got := reportName(58400, jamcodec.Message{
		"+0x78": []any{
			jamcodec.Message{"+0x0": uint64(10), "+0x8": uint64(20), "+0x10": int32(3)},
		},
	})
	if name != "screenTime" {
		t.Fatalf("58400 name = %q, want screenTime", name)
	}
	entries := got.(jamcodec.Message)["screens"].([]any)
	entry := entries[0].(jamcodec.Message)
	if entry["start"] != uint64(10) || entry["end"] != uint64(20) || entry["screen"] != int32(3) {
		t.Fatalf("58400 entry = %#v", entry)
	}

	for _, id := range []uint32{38201, 38202, 38203} {
		if !integrityReport(id) {
			t.Errorf("integrityReport(%d) = false, want true", id)
		}
	}
	for _, id := range []uint32{38200, 39200, 35600, 58400} {
		if integrityReport(id) {
			t.Errorf("integrityReport(%d) = true, want false", id)
		}
	}
}

func TestDecode38201Module(t *testing.T) {
	wire := encrypt38201ForTest(0x12345678, 1, 3, makeModulePayloadForTest())
	name, gotAny := reportName(38201, jamcodec.Message{"+0x78": asBytesAny(wire)})
	if name != "integrityBlob" {
		t.Fatalf("name = %q, want integrityBlob", name)
	}
	got := gotAny.(jamcodec.Message)
	if got["kind"] != "module" || got["dllPath"] != `C:\Example\bin\sample.dll` || got["pdbPath"] != `C:\Example\sym\sample.pdb` {
		t.Fatalf("unexpected decoded module: %#v", got)
	}
	if got["entryHash"] != uint64(0xCAFEBABE12345678) || got["pdbCheckStatus"] != uint8(1) {
		t.Fatalf("unexpected header fields: %#v", got)
	}
	secs := got["sections"].([]jamcodec.Message)
	if len(secs) != 2 || secs[0]["name"] != ".text" || secs[1]["characteristics"] != uint32(0x40000040) {
		t.Fatalf("unexpected sections: %#v", secs)
	}
}

func TestDecode38201Window(t *testing.T) {
	s1 := encodeUTF16LENul("SampleClass")
	s2 := encodeUTF16LENul("Sample Overlay")
	var p bytes.Buffer
	_ = binary.Write(&p, binary.LittleEndian, uint32(len(s1)))
	_ = binary.Write(&p, binary.LittleEndian, uint32(len(s2)))
	p.Write(s1)
	p.Write(s2)

	wire := encrypt38201ForTest(0xA1B2C3D4, 2, 1, p.Bytes())
	_, gotAny := reportName(38201, jamcodec.Message{"+0x78": wire})
	got := gotAny.(jamcodec.Message)
	if got["kind"] != "window" || got["class"] != "SampleClass" || got["title"] != "Sample Overlay" {
		t.Fatalf("unexpected window report: %#v", got)
	}
}

func TestDecode38201File(t *testing.T) {
	t.Run("region", func(t *testing.T) {
		var p bytes.Buffer
		p.WriteByte(1)
		p.WriteByte(2)
		_ = binary.Write(&p, binary.LittleEndian, uint16(0x0042))
		p.WriteByte(0)
		p.WriteByte(0)
		_ = binary.Write(&p, binary.LittleEndian, uint16(28))

		runs := make([]byte, 32)
		copy(runs[0:], "\x02\xcc\x90\x01\xc3")
		p.Write(runs)

		_ = binary.Write(&p, binary.LittleEndian, uint32(10))
		_ = binary.Write(&p, binary.LittleEndian, uint32(20))
		_ = binary.Write(&p, binary.LittleEndian, uint32(30))
		p.Write(bytes.Repeat([]byte{0xAB}, 16))

		wire := encrypt38201ForTest(0x01020304, 3, 1, p.Bytes())
		_, gotAny := reportName(38201, jamcodec.Message{"+0x78": wire})
		got := gotAny.(jamcodec.Message)
		if got["kind"] != "file" || got["hasEmbeddedModule"] != false || got["allocationStart"] != "abababababababababababababababab" {
			t.Fatalf("unexpected file report: %#v", got)
		}
		if got["followedRuns"] != byte(1) || got["plainRuns"] != byte(2) || got["differingBytes"] != uint16(0x42) || got["targetRegions"] != byte(0) {
			t.Fatalf("head = %#v", got)
		}
		if !reflect.DeepEqual(got["plainRunBytes"], []string{"cc90", "c3"}) {
			t.Fatalf("plainRunBytes = %#v", got["plainRunBytes"])
		}
		if got["regionSize"] != uint32(10) || got["regionProtect"] != uint32(20) || got["regionAllocationProtect"] != uint32(30) {
			t.Fatalf("region = %#v", got)
		}
	})

	t.Run("embeddedModule", func(t *testing.T) {
		mod := makeModulePayloadForTest()
		emb := make([]byte, 10+len(mod))
		emb[4], emb[5] = 1, 3
		binary.LittleEndian.PutUint32(emb[6:10], uint32(len(mod)))
		copy(emb[10:], mod)

		var p bytes.Buffer
		p.WriteByte(1)
		p.WriteByte(1)
		_ = binary.Write(&p, binary.LittleEndian, uint16(0))
		p.WriteByte(0)
		p.WriteByte(1)
		_ = binary.Write(&p, binary.LittleEndian, uint16(len(emb)))
		p.Write(make([]byte, 32))
		p.Write(emb)

		wire := encrypt38201ForTest(0x55667788, 3, 1, p.Bytes())
		_, gotAny := reportName(38201, jamcodec.Message{"+0x78": wire})
		got := gotAny.(jamcodec.Message)
		sub, ok := got["module"].(jamcodec.Message)
		if !ok || sub["dllPath"] != `C:\Example\bin\sample.dll` {
			t.Fatalf("unexpected embedded module: %#v", got)
		}
	})
}

func TestDecode38201Handles(t *testing.T) {
	var p bytes.Buffer
	_ = binary.Write(&p, binary.LittleEndian, uint32(4242))
	_ = binary.Write(&p, binary.LittleEndian, int64(1500))
	_ = binary.Write(&p, binary.LittleEndian, int64(-250))
	_ = binary.Write(&p, binary.LittleEndian, uint32(0x1FFFFF))
	_ = binary.Write(&p, binary.LittleEndian, uint32(2))
	_ = binary.Write(&p, binary.LittleEndian, uint32(3))
	p.Write(encodeUTF16LENul("helper.exe"))
	p.Write(encodeUTF16LENul(`C:\Tools\helper.exe`))
	p.Write(encodeUTF16LENul("module.dll"))

	wire := encrypt38201ForTest(0x99887766, 4, 1, p.Bytes())
	_, gotAny := reportName(38201, jamcodec.Message{"+0x78": wire})
	got := gotAny.(jamcodec.Message)
	if got["kind"] != "handles" || got["pid"] != uint32(4242) || got["delta2Us"] != int64(-250) {
		t.Fatalf("unexpected handles header: %#v", got)
	}
	wantStrings := []string{"helper.exe", `C:\Tools\helper.exe`, "module.dll"}
	if !reflect.DeepEqual(got["strings"], wantStrings) {
		t.Fatalf("strings = %#v, want %#v", got["strings"], wantStrings)
	}
}

func TestDecode38201FallbackAndNeutralCheckKinds(t *testing.T) {
	wire := encrypt38201ForTest(0x11223344, 9, 9, []byte{1, 2, 3, 4})
	name, gotAny := reportName(38201, jamcodec.Message{"+0x78": wire})
	got := gotAny.(jamcodec.Message)
	if name != "integrityBlob" || got["error"] != "unknown type" || got["raw"] != "01020304" {
		t.Fatalf("unexpected unknown fallback: name=%q got=%#v", name, got)
	}

	_, shortAny := reportName(38201, jamcodec.Message{"+0x78": []byte{1, 2, 3}})
	if short := shortAny.(jamcodec.Message); short["error"] != "short blob" || short["raw"] != "010203" {
		t.Fatalf("unexpected short fallback: %#v", short)
	}

	sess := &Session{Server: &Server{Settings: Settings{IntegrityMode: IntegrityLog}}}
	for checkID, wantKind := range map[uint64]string{
		3:   "memoryScan",
		7:   "memoryScan",
		171: "moduleCompare",
		172: "regionClone",
		301: "moduleCompare",
	} {
		checkName, checkVal := sess.decodeTelemetryReport(38202, jamcodec.Message{
			"+0x78": checkID,
			"+0x7C": uint64(0x94),
			"+0x80": int64(1),
		})
		if checkName != "integrityCheck" {
			t.Fatalf("38202 name = %q", checkName)
		}
		cm := checkVal.(jamcodec.Message)
		if cm["check"] != checkID || cm["checkKind"] != wantKind {
			t.Fatalf("check %d -> %#v, want checkKind %q", checkID, cm, wantKind)
		}
	}
}

func makeSyntheticPE64ForTest(entry []byte, commit string) []byte {
	buf := make([]byte, 0x600)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3C:0x40], 0x80)
	copy(buf[0x80:0x84], []byte{'P', 'E', 0, 0})

	binary.LittleEndian.PutUint16(buf[0x84:0x86], 0x8664)
	binary.LittleEndian.PutUint16(buf[0x86:0x88], 2)
	binary.LittleEndian.PutUint32(buf[0x88:0x8C], 0x65001234)
	binary.LittleEndian.PutUint16(buf[0x94:0x96], 0xF0)

	opt := 0x98
	binary.LittleEndian.PutUint16(buf[opt:opt+2], 0x20B)
	buf[opt+2], buf[opt+3] = 14, 30
	binary.LittleEndian.PutUint32(buf[opt+16:opt+20], 0x1000)
	binary.LittleEndian.PutUint32(buf[opt+56:opt+60], 0x3000)
	binary.LittleEndian.PutUint32(buf[opt+60:opt+64], 0x200)
	binary.LittleEndian.PutUint32(buf[opt+64:opt+68], 0x11223344)
	binary.LittleEndian.PutUint32(buf[opt+108:opt+112], 16)
	binary.LittleEndian.PutUint32(buf[opt+112:opt+116], 0x2000)
	binary.LittleEndian.PutUint32(buf[opt+116:opt+120], 0x100)

	sec := 0x188
	copy(buf[sec:sec+8], ".text")
	binary.LittleEndian.PutUint32(buf[sec+8:sec+12], 0x200)
	binary.LittleEndian.PutUint32(buf[sec+12:sec+16], 0x1000)
	binary.LittleEndian.PutUint32(buf[sec+16:sec+20], 0x200)
	binary.LittleEndian.PutUint32(buf[sec+20:sec+24], 0x200)
	binary.LittleEndian.PutUint32(buf[sec+36:sec+40], 0x60000020)

	sec2 := sec + 40
	copy(buf[sec2:sec2+8], ".rdata")
	binary.LittleEndian.PutUint32(buf[sec2+8:sec2+12], 0x200)
	binary.LittleEndian.PutUint32(buf[sec2+12:sec2+16], 0x2000)
	binary.LittleEndian.PutUint32(buf[sec2+16:sec2+20], 0x200)
	binary.LittleEndian.PutUint32(buf[sec2+20:sec2+24], 0x400)
	binary.LittleEndian.PutUint32(buf[sec2+36:sec2+40], 0x40000040)

	copy(buf[0x200:0x220], entry)
	buf[0x240], buf[0x241], buf[0x242] = 0x48, 0x8D, 0x05
	binary.LittleEndian.PutUint32(buf[0x243:0x247], 0x1039)
	buf[0x247] = 0xC3

	binary.LittleEndian.PutUint32(buf[0x418:0x41C], 1)
	binary.LittleEndian.PutUint32(buf[0x41C:0x420], 0x2040)
	binary.LittleEndian.PutUint32(buf[0x420:0x424], 0x2044)
	binary.LittleEndian.PutUint32(buf[0x424:0x428], 0x2048)
	binary.LittleEndian.PutUint32(buf[0x440:0x444], 0x1040)
	binary.LittleEndian.PutUint32(buf[0x444:0x448], 0x2060)
	binary.LittleEndian.PutUint16(buf[0x448:0x44A], 0)
	copy(buf[0x460:], append([]byte("OwCommit"), 0))
	copy(buf[0x480:], append([]byte(commit), 0))
	return buf
}

func TestReadModuleStampVerifyOwnDLLAndTagModule(t *testing.T) {
	entry := make([]byte, 32)
	for i := range entry {
		entry[i] = byte(i + 1)
	}
	dir := t.TempDir()
	dllRaw := makeSyntheticPE64ForTest(entry, "abc123def")
	dllPath := filepath.Join(dir, "openwatch.dll")
	if err := os.WriteFile(dllPath, dllRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	gameEntry := bytes.Repeat([]byte{0x90}, 32)
	gameRaw := makeSyntheticPE64ForTest(gameEntry, "")
	gamePath := filepath.Join(dir, "client.exe")
	if err := os.WriteFile(gamePath, gameRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	stamp, err := ReadModuleStamp(dllPath, RoleOwnDLL)
	if err != nil {
		t.Fatalf("ReadModuleStamp: %v", err)
	}
	wantSum := sha256.Sum256(dllRaw)
	wantHex := hex.EncodeToString(wantSum[:])
	if stamp.Name != "openwatch.dll" || stamp.Role != RoleOwnDLL || stamp.Commit != "abc123def" || stamp.SHA256 != wantHex || len(stamp.SHA256) != 64 {
		t.Fatalf("unexpected stamp: %+v", stamp)
	}

	known := DefaultKnownModules([]string{dllPath, dllPath}, gamePath)
	if len(known) != 2 {
		t.Fatalf("DefaultKnownModules len = %d, want 2 (%+v)", len(known), known)
	}
	if !VerifyOwnDLLHash(known, wantHex) || !VerifyOwnDLLHash(known, strings.ToUpper(wantHex)) {
		t.Fatal("VerifyOwnDLLHash rejected genuine own-dll SHA-256")
	}
	gameSum := sha256.Sum256(gameRaw)
	if VerifyOwnDLLHash(known, hex.EncodeToString(gameSum[:])) {
		t.Fatal("VerifyOwnDLLHash accepted game-exe hash as own-dll")
	}
	if VerifyOwnDLLHash(known, strings.Repeat("0", 64)) || VerifyOwnDLLHash(known, "short") {
		t.Fatal("VerifyOwnDLLHash accepted bogus hash")
	}

	release := func() jamcodec.Message {
		return jamcodec.Message{
			"kind":          "module",
			"machine":       uint16(0x8664),
			"timeDateStamp": uint32(0x65001234),
			"sizeOfImage":   uint32(0x3000),
			"checkSum":      uint32(0x11223344),
			"majorLinker":   uint8(14),
			"minorLinker":   uint8(30),
			"sectionsCount": uint8(2),
			"entryBytes":    stamp.EntryBytes,
			"entryHash":     uint64(1),
			"sections": []jamcodec.Message{
				{"name": ".text", "virtualSize": uint32(0x200), "characteristics": uint32(0x60000020)},
				{"name": ".rdata", "virtualSize": uint32(0x200), "characteristics": uint32(0x40000040)},
			},
			"dllFile": "renamed.dll",
		}
	}

	mod := release()
	if tag, imp := tagReleaseModule(known, mod); imp || tag["build"] != stamp.SHA256 || tag["commit"] != "abc123def" || tag["role"] != RoleOwnDLL {
		t.Fatalf("exact PE match = (%#v, %v)", tag, imp)
	}

	for field, value := range map[string]any{
		"checkSum": uint32(1), "entryBytes": strings.Repeat("00", 32), "minorLinker": uint8(1), "sectionsCount": uint8(3),
		"sections": []jamcodec.Message{
			{"name": ".text", "virtualSize": uint32(0x201), "characteristics": uint32(0x60000020)},
			{"name": ".rdata", "virtualSize": uint32(0x200), "characteristics": uint32(0x40000040)},
		},
	} {
		mod := release()
		mod[field] = value
		mod["dllFile"] = "openwatch.dll"
		if tag, imp := tagReleaseModule(known, mod); tag != nil || !imp || mod["impersonation"] != true || mod["release"] != nil {
			t.Fatalf("%s off: (%#v, %v) %#v", field, tag, imp, mod)
		}
	}

	unrelated := jamcodec.Message{"kind": "module", "machine": uint16(0x8664), "timeDateStamp": uint32(1), "sizeOfImage": uint32(0x1000), "dllFile": "ntdll.dll"}
	if tag, imp := tagReleaseModule(known, unrelated); tag != nil || imp || unrelated["release"] != nil || unrelated["impersonation"] != nil {
		t.Fatalf("unrelated module unexpectedly labelled: (%#v, %v)", tag, imp)
	}
}

func TestIntegrityBlobsAreCutDown(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	st := Settings{
		IntegrityMode:        IntegrityLog,
		IntegrityKey:         []byte("k1"),
		IntegrityDenylist:    []string{"cheatengine-x86_64.exe"},
		IntegrityWindowRules: []WindowRule{{Class: "Other"}, {Title: "cheat engine"}},
	}

	handles := jamcodec.Message{"kind": "handles", "pid": uint32(4242), "delta1Us": int64(5), "strings": []string{
		`D:\Users\Someone\Desktop\CheatEngine-x86_64.exe`, `C:\Program Files\Discord\Discord.exe`, `D:\x\discord.exe`, `C:\Windows\explorer.exe`, "",
	}}
	st.sanitizeIntegrityBlob(handles, nil, now)
	if !reflect.DeepEqual(handles["detections"], []string{"cheatengine-x86_64.exe"}) || handles["others"] != 2 || handles["pid"] != nil || handles["strings"] != nil {
		t.Fatalf("handles = %#v", handles)
	}
	ids := handles["otherIds"].([]string)
	if len(ids) != 2 || len(ids[0]) != 16 || ids[0] != integrityID(st.IntegrityKey, now, "discord.exe") {
		t.Fatalf("other ids = %v", ids)
	}
	if integrityID(st.IntegrityKey, now.AddDate(0, 1, 0), "discord.exe") == ids[0] || integrityID([]byte("k2"), now, "discord.exe") == ids[0] {
		t.Fatal("id links across months or keys")
	}

	// Window reports always drop class & title and never emit a plaintext rule match.
	window := jamcodec.Message{"kind": "window", "class": "Window", "title": "Private Title"}
	st.sanitizeIntegrityBlob(window, nil, now)
	if _, hasRule := window["rule"]; hasRule || window["class"] != nil || window["title"] != nil || window["id"] == "" {
		t.Fatalf("window = %#v", window)
	}

	file := jamcodec.Message{"kind": "file", "tail": "beef", "plainRunBytes": []string{"cc90"}, "module": jamcodec.Message{"dllPath": `D:\Users\Someone\AppData\x.dll`, "pdbPath": `C:\build\Someone\openwatch.pdb`}}
	st.sanitizeIntegrityBlob(file, []string{"openwatch.dll", "openwatch.pdb"}, now)
	mod := file["module"].(jamcodec.Message)
	if mod["dllId"] != integrityID(st.IntegrityKey, now, "x.dll") || mod["dllFile"] != nil || mod["dllLocation"] != "user-profile" || mod["pdbFile"] != "openwatch.pdb" || mod["dllPath"] != nil || mod["pdbPath"] != nil || file["tail"] != nil {
		t.Fatalf("file = %#v", file)
	}
	if !reflect.DeepEqual(file["plainRunBytes"], []string{"cc90"}) {
		t.Fatalf("patched bytes lost: %#v", file)
	}

	for path, want := range map[string]string{
		`C:\WINDOWS\SYSTEM32\XInput1_4.dll`:          "windows",
		`C:\Program Files (x86)\Game\_retail_\x.dll`: "game-dir",
		`C:\Program Files (x86)\Vendor\x.dll`:        "program-files",
		`D:\Users\alice\x.dll`:                       "user-profile",
		`D:\Tools\x.dll`:                             "other",
		"":                                           "",
	} {
		if got := moduleLocation(path); got != want {
			t.Errorf("moduleLocation(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestIntegrityDetectionsAndBudget(t *testing.T) {
	st := Settings{IntegrityMode: IntegrityLog, IntegrityPollInterval: time.Minute, IntegrityWindowRules: []WindowRule{{Title: "x"}}}
	for _, c := range []struct {
		id    uint32
		value any
		want  bool
	}{
		{38202, jamcodec.Message{"check": uint64(4)}, true},
		{38202, jamcodec.Message{"check": uint64(115), "code": uint64(0), "value": int64(992)}, false},
		{38202, jamcodec.Message{"check": uint64(115), "code": uint64(2), "value": int64(17)}, false},
		{38202, jamcodec.Message{"check": uint64(115), "code": uint64(1), "value": int64(1)}, true},
		{38201, jamcodec.Message{"kind": "window", "id": "x"}, true},
		{38201, jamcodec.Message{"kind": "handles", "detections": []string{"x.exe"}}, true},
		{38201, jamcodec.Message{"kind": "module", "impersonation": true}, true},
		{38201, jamcodec.Message{"kind": "file", "module": jamcodec.Message{"impersonation": true}}, true},
		{38201, jamcodec.Message{"kind": "file", "differingBytes": uint16(5)}, true},
		{38201, jamcodec.Message{"kind": "handles", "detections": []string{}, "others": 3}, false},
		{38201, jamcodec.Message{"kind": "module", "dllId": "ab"}, false},
		{38203, jamcodec.Message{"+0x78": 0}, false},
	} {
		if got := integrityDetection(c.id, c.value, st); got != c.want {
			t.Errorf("integrityDetection(%d, %v) = %v, want %v", c.id, c.value, got, c.want)
		}
	}
	if integrityDetection(38202, jamcodec.Message{"check": uint64(4)}, Settings{IntegrityMode: IntegrityOff}) {
		t.Error("38202 treated as detection when integrity is off")
	}

	s := &Server{}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	if s.takeIntegrityLine("", false, now) {
		t.Fatal("report without account kept")
	}
	for i := range MaxIntegrityDetectionsPerDay {
		if !s.takeIntegrityLine("Alpha", true, now) {
			t.Fatalf("detection %d refused", i)
		}
	}
	if s.takeIntegrityLine("Alpha", true, now) {
		t.Fatal("detection past daily bound kept")
	}
	if !s.takeIntegrityLine("Alpha", false, now) || !s.takeIntegrityLine("Bravo", true, now) {
		t.Fatal("per-account/kind budget leaked")
	}
	if !s.takeIntegrityLine("Alpha", true, now.Add(24*time.Hour)) {
		t.Fatal("budget did not reset next UTC day")
	}
}
