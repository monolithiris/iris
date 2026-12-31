// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gameroute

import (
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The Winsock values syscall does not name.
const (
	soRcvTimeo  = 0x1006                // SO_RCVTIMEO: a blocking receive's limit, in ms
	wsaTimedOut = syscall.Errno(10060)  // WSAETIMEDOUT: the limit passed
	wsaConnRset = syscall.Errno(10054)  // WSAECONNRESET: an earlier send met a closed port
	wsaNetRset  = syscall.Errno(10052)  // WSAENETRESET
	sysPoll     = 50 * time.Millisecond // how often a blocked read looks at its deadline and at Close
)

// sysConn is a UDP socket made with socket, bind, WSASendTo and WSARecvFrom, the calls Wine has, and none of the ioctls
// Go's net adds. A read blocks sysPoll at a time (SO_RCVTIMEO), so a deadline or a Close ends it within that.
type sysConn struct {
	fd       syscall.Handle
	peer     netip.AddrPort // a dialed socket's server: Write sends there, Read takes only its datagrams
	local    *net.UDPAddr
	closed   atomic.Bool
	deadline atomic.Int64 // unix nanoseconds, 0 for none
	// use is held (read) by each call on fd and (write) by Close, so a handle Close freed, which the system may give a new
	// socket, is never read or written.
	use sync.RWMutex
}

func sysOpen(bind netip.AddrPort) (*sysConn, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_UDP)
	if err != nil {
		return nil, err
	}
	c := &sysConn{fd: fd}
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Port: int(bind.Port()), Addr: bind.Addr().As4()}); err != nil {
		c.Close()
		return nil, err
	}
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, soRcvTimeo, int(sysPoll/time.Millisecond)); err != nil {
		c.Close()
		return nil, err
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		c.Close()
		return nil, err
	}
	if in, ok := sa.(*syscall.SockaddrInet4); ok {
		c.local = &net.UDPAddr{IP: net.IP(in.Addr[:]).To16(), Port: in.Port}
	}
	return c, nil
}

func sysDial(server netip.AddrPort) (Conn, error) {
	c, err := sysOpen(netip.AddrPortFrom(netip.IPv4Unspecified(), 0))
	if err != nil {
		return nil, err
	}
	c.peer = server
	return c, nil
}

func sysListen(addr netip.AddrPort) (Conn, error) {
	if !addr.Addr().IsValid() {
		addr = netip.AddrPortFrom(netip.IPv4Unspecified(), addr.Port())
	}
	c, err := sysOpen(addr)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (c *sysConn) Read(b []byte) (int, error) {
	for {
		n, from, err := c.ReadFromUDPAddrPort(b)
		if err != nil || from == c.peer {
			return n, err
		}
	}
}

func (c *sysConn) Write(b []byte) (int, error) { return c.WriteToUDPAddrPort(b, c.peer) }

func (c *sysConn) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	for {
		if c.closed.Load() {
			return 0, netip.AddrPort{}, net.ErrClosed
		}
		if d := c.deadline.Load(); d != 0 && time.Now().UnixNano() >= d {
			return 0, netip.AddrPort{}, timeoutError{}
		}
		var rsa syscall.RawSockaddrAny
		size := int32(unsafe.Sizeof(rsa))
		var got, flags uint32
		buf := syscall.WSABuf{Len: uint32(len(b)), Buf: unsafe.SliceData(b)}
		c.use.RLock()
		if c.closed.Load() {
			c.use.RUnlock()
			return 0, netip.AddrPort{}, net.ErrClosed
		}
		err := syscall.WSARecvFrom(c.fd, &buf, 1, &got, &flags, &rsa, &size, nil, nil)
		c.use.RUnlock()
		switch {
		case err == nil:
			if rsa.Addr.Family != syscall.AF_INET {
				continue
			}
			in := (*syscall.RawSockaddrInet4)(unsafe.Pointer(&rsa))
			port := uint16(in.Port>>8 | in.Port<<8) // network order
			return int(got), netip.AddrPortFrom(netip.AddrFrom4(in.Addr), port), nil
		case errors.Is(err, wsaTimedOut), errors.Is(err, wsaConnRset), errors.Is(err, wsaNetRset):
			continue // the poll's limit, or an earlier send's reset: read on
		case c.closed.Load():
			return 0, netip.AddrPort{}, net.ErrClosed
		default:
			return 0, netip.AddrPort{}, err
		}
	}
}

func (c *sysConn) WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error) {
	c.use.RLock()
	defer c.use.RUnlock()
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	var sent uint32
	buf := syscall.WSABuf{Len: uint32(len(b)), Buf: unsafe.SliceData(b)}
	err := syscall.WSASendto(c.fd, &buf, 1, &sent, 0, &syscall.SockaddrInet4{Port: int(to.Port()), Addr: to.Addr().Unmap().As4()}, nil, nil)
	return int(sent), err
}

func (c *sysConn) SetReadDeadline(t time.Time) error {
	if t.IsZero() {
		c.deadline.Store(0)
	} else {
		c.deadline.Store(t.UnixNano())
	}
	return nil
}

func (c *sysConn) LocalAddr() net.Addr { return c.local }

func (c *sysConn) Close() error {
	if c.closed.Swap(true) {
		return net.ErrClosed
	}
	c.use.Lock() // a read under way ends within sysPoll
	defer c.use.Unlock()
	return syscall.Closesocket(c.fd)
}

// timeoutError is a read that passed its deadline, as net's own is: a net.Error whose Timeout is true.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
