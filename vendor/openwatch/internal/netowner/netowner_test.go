// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package netowner

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The other end of a connection from another process is that process, not this one.
//
// Catches: another program of this PC is taken for the game when it signs in.
// Oracle: the owners in Windows' own TCP table, for a connection that a real child process opened.
func TestThePeerIsTheOtherProcess(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the lookup is for Windows")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(self)
	child.Env = append(os.Environ(), childAddress+"="+l.Addr().String())
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stdin.Close()
		_ = child.Wait()
	}()
	accepted, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	p, err := Peer(accepted)
	if err != nil {
		t.Fatal(err)
	}
	if p.PID != uint32(child.Process.Pid) || p.PID == uint32(os.Getpid()) || !samePath(p.Image, self) {
		t.Fatalf("process %d %q, want the child %d %q", p.PID, p.Image, child.Process.Pid, self)
	}
	if byID, err := Lookup(p.PID); err != nil || byID != p || p.Started == 0 {
		t.Fatalf("the child by its id: %+v, %v; by the connection %+v", byID, err, p)
	}
	if mine, err := Lookup(uint32(os.Getpid())); err != nil || mine.Started == p.Started || !samePath(mine.Image, self) {
		t.Fatalf("this process by its id: %+v, %v; the child %+v", mine, err, p)
	}
}

const childAddress = "OPENWATCH_NETOWNER_DIAL"

// TestMain runs the child of TestThePeerIsTheOtherProcess when it is asked to: dial, then hold the connection until
// the child's input ends.
func TestMain(m *testing.M) {
	if addr := os.Getenv(childAddress); addr != "" {
		conn, err := net.Dial("tcp4", addr)
		if err != nil {
			os.Exit(2)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		conn.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
