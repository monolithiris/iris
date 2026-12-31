// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"errors"
	"net"
	"sync"

	"openwatch/internal/bnet/rpc"
	"openwatch/internal/signon"
)

// channelListener hands the sealed channels the sign-in service opens to the login RPC that serves joined games,
// as a listener whose connections are those channels.
type channelListener struct {
	conns chan *handedChannel
	done  chan struct{}
	once  sync.Once
	addr  net.Addr
}

func newChannelListener(signOn net.Addr) *channelListener {
	return &channelListener{conns: make(chan *handedChannel), done: make(chan struct{}), addr: channelsAddr{signOn}}
}

// channelsAddr is where the channels come from: the password sign-in, which listens; the listener of channels does not.
type channelsAddr struct{ signOn net.Addr }

func (a channelsAddr) Network() string { return "signon" }

func (a channelsAddr) String() string {
	return "the sealed channels of the password sign-in at " + a.signOn.String()
}

func (l *channelListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *channelListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *channelListener) Addr() net.Addr { return l.addr }

// hand gives a channel to the RPC and returns once the RPC has closed it, so that the sign-in service holds the channel
// until then.
func (l *channelListener) hand(ch *signon.Channel) {
	c := &handedChannel{Channel: ch, closed: make(chan struct{})}
	select {
	case l.conns <- c:
		<-c.closed
	case <-l.done:
		ch.Close()
	}
}

// handedChannel is a channel the RPC serves; its Close tells hand the RPC is done with it.
type handedChannel struct {
	*signon.Channel
	once   sync.Once
	closed chan struct{}
}

func (c *handedChannel) Close() error {
	err := c.Channel.Close()
	c.once.Do(func() { close(c.closed) })
	return err
}

// channelAccount is the account whose password sign-in opened the channel a joined game's login connection came
// through; any other connection is refused.
func channelAccount(p rpc.Peer) (string, error) {
	c, ok := p.Conn.(*handedChannel)
	if !ok {
		return "", errors.New("not a channel of a password sign-in")
	}
	return c.Account(), nil
}

// channelPatched and localPatched always report false: OpenWatch serves stock
// 1.74 built-in events only and never patches client game installs.
func (s *Server) channelPatched(rpc.Peer) bool { return false }

func (s *Server) localPatched(rpc.Peer) bool { return false }
