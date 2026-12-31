// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package netowner

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"syscall"
	"unsafe"
)

var (
	iphlpapi                     = syscall.NewLazyDLL("iphlpapi.dll")
	procGetExtendedTcpTable      = iphlpapi.NewProc("GetExtendedTcpTable")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procQueryFullProcessImageNam = kernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	afInet                         = 2
	tcpTableOwnerPIDAll            = 5
	errorInsufficientBuffer        = 122
	processQueryLimitedInformation = 0x1000
	errorInvalidParameter          = syscall.Errno(87) // OpenProcess's answer for an id no process has
	rowSize                        = 24                // MIB_TCPROW_OWNER_PID: state, local address and port, remote address and port, pid
)

// owner returns the process that owns the socket whose own end is self and whose other end is other.
func owner(self, other netip.AddrPort) (Process, error) {
	table, err := tcpTable()
	if err != nil {
		return Process{}, err
	}
	if len(table) < 4 {
		return Process{}, fmt.Errorf("netowner: a TCP table of %d bytes", len(table))
	}
	rows := int(binary.LittleEndian.Uint32(table))
	if rows < 0 || 4+rows*rowSize > len(table) {
		return Process{}, fmt.Errorf("netowner: a TCP table of %d rows in %d bytes", rows, len(table))
	}
	for i := range rows {
		row := table[4+i*rowSize : 4+(i+1)*rowSize]
		if endpoint(row[4:8], row[8:12]) == self && endpoint(row[12:16], row[16:20]) == other {
			return lookup(binary.LittleEndian.Uint32(row[20:24]))
		}
	}
	return Process{}, ErrNotFound
}

// endpoint reads an address in network order and a port whose two low bytes are in network order.
func endpoint(addr, port []byte) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte(addr)), uint16(port[0])<<8|uint16(port[1]))
}

func tcpTable() ([]byte, error) {
	size := uint32(16 << 10)
	for range 8 {
		buf := make([]byte, size)
		r, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0,
			afInet, tcpTableOwnerPIDAll, 0)
		switch r {
		case 0:
			return buf[:size], nil
		case errorInsufficientBuffer:
			size += 4 << 10 // connections may open between the two calls
			continue
		default:
			return nil, fmt.Errorf("netowner: GetExtendedTcpTable: %w", syscall.Errno(r))
		}
	}
	return nil, fmt.Errorf("netowner: the TCP table kept growing")
}

func lookup(pid uint32) (Process, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation|syscall.SYNCHRONIZE, false, pid)
	if errors.Is(err, errorInvalidParameter) {
		return Process{}, fmt.Errorf("process %d: %w", pid, ErrEnded) // no process has the id
	}
	if err != nil {
		return Process{}, fmt.Errorf("netowner: process %d: %w", pid, err)
	}
	defer syscall.CloseHandle(h)
	if event, _ := syscall.WaitForSingleObject(h, 0); event == syscall.WAIT_OBJECT_0 {
		return Process{}, fmt.Errorf("process %d: %w", pid, ErrEnded)
	}
	buf := make([]uint16, syscall.MAX_LONG_PATH)
	n := uint32(len(buf))
	r, _, callErr := procQueryFullProcessImageNam.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return Process{}, fmt.Errorf("netowner: the image of process %d: %w", pid, callErr)
	}
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return Process{}, fmt.Errorf("netowner: the start of process %d: %w", pid, err)
	}
	return Process{PID: pid, Image: syscall.UTF16ToString(buf[:n]), Started: created.Nanoseconds()}, nil
}
