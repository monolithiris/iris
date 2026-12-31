// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func syntheticRelayBuild() RelayBuildSpec {
	var s RelayBuildSpec
	s.TimeDateStamp = 0x12345678
	s.SizeOfImage = 0x10000
	s.CheckSum = 0xABCDEF
	s.StreamTable = 0x1000
	for i := range s.StreamSlots {
		s.StreamSlots[i] = 0x4000 + uint32(i)*0x10
	}
	s.SSLTable = 0x2000
	for i := range s.SSLSlots {
		s.SSLSlots[i] = 0x5000 + uint32(i)*0x10
	}
	s.SSLPtr = 0x48
	s.Host = 0x80
	s.Port = 0xA8
	s.Flag = 0x88
	s.SockSet = 0x8
	s.Sock = 0x18
	s.StateVFunc = 0x28
	return s
}

// makeSyntheticDLL builds a minimal 64-bit PE DLL on disk exporting OwStart at RVA 0x1000.
func makeSyntheticDLL(t *testing.T, path string) {
	t.Helper()
	const (
		peOff      = 0x80
		optSize    = 240 // IMAGE_OPTIONAL_HEADER64 with 16 data directories
		secHdrOff  = peOff + 4 + 20 + optSize
		rawOff     = 0x400
		secRVA     = 0x2000
		expDirRVA  = secRVA
		funcTabRVA = secRVA + 0x40
		nameTabRVA = secRVA + 0x50
		ordTabRVA  = secRVA + 0x60
		nameStrRVA = secRVA + 0x70
	)
	buf := make([]byte, rawOff+0x200)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[60:64], peOff)
	copy(buf[peOff:], "PE\x00\x00")
	// COFF header
	coff := buf[peOff+4:]
	binary.LittleEndian.PutUint16(coff[0:], pe.IMAGE_FILE_MACHINE_AMD64)
	binary.LittleEndian.PutUint16(coff[2:], 1) // NumberOfSections
	binary.LittleEndian.PutUint16(coff[16:], optSize)
	binary.LittleEndian.PutUint16(coff[18:], imageFileDLL)
	// OptionalHeader64
	opt := buf[peOff+24:]
	binary.LittleEndian.PutUint16(opt[0:], 0x20b)
	binary.LittleEndian.PutUint32(opt[108:], 16) // NumberOfRvaAndSizes
	// Export directory entry (DataDirectory[0] starts at offset 112 in OptionalHeader64)
	binary.LittleEndian.PutUint32(opt[112:], expDirRVA)
	binary.LittleEndian.PutUint32(opt[116:], 0x100)
	// Section header (.rdata)
	sec := buf[secHdrOff:]
	copy(sec[0:8], ".rdata\x00\x00")
	binary.LittleEndian.PutUint32(sec[8:], 0x200)   // VirtualSize
	binary.LittleEndian.PutUint32(sec[12:], secRVA) // VirtualAddress
	binary.LittleEndian.PutUint32(sec[16:], 0x200)  // SizeOfRawData
	binary.LittleEndian.PutUint32(sec[20:], rawOff) // PointerToRawData
	// Export directory table inside section
	exp := buf[rawOff:]
	binary.LittleEndian.PutUint32(exp[20:], 1)          // NumberOfFunctions
	binary.LittleEndian.PutUint32(exp[24:], 1)          // NumberOfNames
	binary.LittleEndian.PutUint32(exp[28:], funcTabRVA) // AddressOfFunctions
	binary.LittleEndian.PutUint32(exp[32:], nameTabRVA) // AddressOfNames
	binary.LittleEndian.PutUint32(exp[36:], ordTabRVA)  // AddressOfNameOrdinals
	binary.LittleEndian.PutUint32(exp[0x40:], 0x1000)   // OwStart RVA
	binary.LittleEndian.PutUint32(exp[0x50:], nameStrRVA)
	binary.LittleEndian.PutUint16(exp[0x60:], 0)
	copy(exp[0x70:], "OwStart\x00")
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

type fakeProcess struct {
	pid     int
	mem     map[uint64][]byte
	next    uint64
	resumed bool
	killed  bool
	closed  bool
	onCall  func(block []byte) (uint32, []byte)
}

func (p *fakeProcess) PID() int { return p.pid }
func (p *fakeProcess) Alloc(n int) (uint64, error) {
	if p.next == 0 {
		p.next = 0x100000
	}
	addr := p.next
	p.next += uint64((n + 0xFFF) &^ 0xFFF)
	p.mem[addr] = make([]byte, n)
	return addr, nil
}
func (p *fakeProcess) WriteMemory(addr uint64, data []byte) error {
	for base, buf := range p.mem {
		if addr >= base && addr+uint64(len(data)) <= base+uint64(len(buf)) {
			copy(buf[addr-base:], data)
			return nil
		}
	}
	return os.ErrInvalid
}
func (p *fakeProcess) ReadMemory(addr uint64, n int) ([]byte, error) {
	for base, buf := range p.mem {
		if addr >= base && addr+uint64(n) <= base+uint64(len(buf)) {
			out := make([]byte, n)
			copy(out, buf[addr-base:addr-base+uint64(n)])
			return out, nil
		}
	}
	return nil, os.ErrInvalid
}
func (p *fakeProcess) LoadLibrary(string, time.Duration) (uint64, error) { return 0x70000000, nil }
func (p *fakeProcess) Call(_ uint64, arg uint64, _ time.Duration) (uint32, error) {
	block := p.mem[arg]
	status, ans := p.onCall(block)
	copy(block[len(block)-answerSize:], ans)
	return status, nil
}
func (p *fakeProcess) Resume() error { p.resumed = true; return nil }
func (p *fakeProcess) Kill() error   { p.killed = true; return nil }
func (p *fakeProcess) Wait(time.Duration) (uint32, bool, error) {
	return 0, true, nil
}
func (p *fakeProcess) Close() error { p.closed = true; return nil }

type fakeSystem struct {
	proc *fakeProcess
}

func (s *fakeSystem) Start(string, []string, string) (Process, error) { return s.proc, nil }

func makeOKAnswer(relayState uint8) []byte {
	b := make([]byte, answerSize)
	binary.LittleEndian.PutUint32(b[0:], answerMagic)
	binary.LittleEndian.PutUint32(b[4:], StatusOK)
	binary.LittleEndian.PutUint16(b[8:], PolicyHooks)
	binary.LittleEndian.PutUint16(b[10:], PolicyHooks)
	b[12] = relayState
	b[13] = 1
	binary.LittleEndian.PutUint32(b[20:], ABI)
	copy(b[32:], "testcommit")
	return b
}

func TestRelayBuildSpecValidationAndDefaults(t *testing.T) {
	saved := DefaultRelayBuild()
	defer SetDefaultRelayBuild(saved)

	if (RelayBuildSpec{}).Valid() {
		t.Fatal("zero RelayBuildSpec reported Valid")
	}
	spec := syntheticRelayBuild()
	if !spec.Valid() {
		t.Fatal("complete synthetic RelayBuildSpec reported invalid")
	}
	SetDefaultRelayBuild(spec)
	if got := DefaultRelayBuild(); got != spec {
		t.Fatalf("DefaultRelayBuild() mismatch")
	}

	broken := spec
	broken.SSLSlots[14] = 0
	if broken.Valid() {
		t.Fatal("RelayBuildSpec with zero SSL slot reported Valid")
	}
}

func TestRequestSerializesRelayBuildAndSettingsRedirect(t *testing.T) {
	spec := syntheticRelayBuild()
	req := Request{
		Log:              `C:\temp\game.log`,
		Instance:         1,
		RelayPort:        21119,
		BnetPort:         1119,
		RelayBuild:       spec,
		SettingsRedirect: true,
	}
	text, err := req.Text()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"relay-pe 12345678 10000 abcdef\n",
		"relay-vtable 1000 2000\n",
		"relay-stream-slots 4000,4010,4020,4030,4040,4050,4060,4070,4080,4090\n",
		"relay-ssl-slots 5000,5010,5020,5030,5040,5050,5060,5070,5080,5090,50a0,50b0,50c0,50d0,50e0\n",
		"relay-offsets 48,80,a8,88,8,18,28\n",
		"settings-redirect on\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("request text missing %q:\n%s", want, text)
		}
	}
	blk, err := req.Bytes()
	if err != nil || len(blk) < headerSize+len(text)+answerSize {
		t.Fatalf("Bytes() failed: len=%d err=%v", len(blk), err)
	}
}

func TestLaunchRequiresPreparedRelayBuildAndEnablesSettingsRedirectByDefault(t *testing.T) {
	savedID := DefaultIdentity()
	savedRelay := DefaultRelayBuild()
	SetDefaultIdentity(Identity{})
	SetDefaultRelayBuild(RelayBuildSpec{})
	defer func() {
		SetDefaultIdentity(savedID)
		SetDefaultRelayBuild(savedRelay)
	}()

	dir := t.TempDir()
	gameExe := filepath.Join(dir, "client.exe")
	if err := os.WriteFile(gameExe, makeSyntheticPE(0x20b, 512), 0o644); err != nil {
		t.Fatal(err)
	}
	dllPath := filepath.Join(dir, "openwatch.dll")
	makeSyntheticDLL(t, dllPath)

	var seenRequest string
	fp := &fakeProcess{
		pid: 4242,
		mem: map[uint64][]byte{},
		onCall: func(block []byte) (uint32, []byte) {
			reqLen := binary.LittleEndian.Uint32(block[12:16])
			seenRequest = string(block[headerSize : headerSize+reqLen])
			return StatusOK, makeOKAnswer(RelayArmed)
		},
	}
	l := &Launcher{Sys: &fakeSystem{proc: fp}}

	// RelayPort set without RelayBuild must fail with the prepared-profile error before starting the process.
	_, err := l.Launch(Config{
		Game:   gameExe,
		DLL:    dllPath,
		Bnet:   "127.0.0.1:1119",
		Locale: LocaleNone,
		Request: Request{
			Log:       filepath.Join(dir, "game.log"),
			Instance:  1,
			RelayPort: 21119,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "client profile is not prepared: run 'openwatch client prepare --game <path>'") {
		t.Fatalf("expected unprepared profile error, got %v", err)
	}

	// Supplying RelayBuild via DefaultRelayBuild succeeds and enables settings-redirect on by default.
	SetDefaultRelayBuild(syntheticRelayBuild())
	g, err := l.Launch(Config{
		Game:   gameExe,
		DLL:    dllPath,
		Bnet:   "127.0.0.1:1119",
		Locale: LocaleNone,
		Request: Request{
			Log:       filepath.Join(dir, "game.log"),
			Instance:  1,
			RelayPort: 21119,
			BnetPort:  1119,
		},
	})
	if err != nil {
		t.Fatalf("Launch failed: %v", err)
	}
	if !fp.resumed || g.PID != 4242 {
		t.Fatalf("unexpected game state: resumed=%v pid=%d", fp.resumed, g.PID)
	}
	if !strings.Contains(seenRequest, "settings-redirect on\n") || !strings.Contains(seenRequest, "relay-pe 12345678 10000 abcdef\n") {
		t.Fatalf("request missing expected lines:\n%s", seenRequest)
	}
}
